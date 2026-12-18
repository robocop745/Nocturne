package trickplay

import (
	"cmp"
	"context"
	"database/sql"
	"log"
	"nocturne/internal/cache"
	"os"
	"slices"
	"time"
)

func New(ctx context.Context, db *sql.DB, root, cacheDir string, budget *cache.Budget) *Worker {
	return Start(ctx, db, root, cacheDir, budget, 1, false)
}

// One backend owns the local cache. Recover interrupted claims before starting workers.
func Start(ctx context.Context, db *sql.DB, root, cacheDir string, budget *cache.Budget, n int, cuda bool) *Worker {
	w := &Worker{
		cudaRequested: cuda, cuda: cuda && cudaAvailable(ctx),
		ctx: ctx, db: db, root: root, cache: cacheDir, budget: budget,
		active: map[int64]*taskInfo{}, workers: max(1, n),
		wake: make(chan struct{}, max(1, n)),
	}
	if cuda {
		log.Printf("trickplay CUDA available=%t", w.cuda)
	}
	go func() {
		for ctx.Err() == nil {
			var paused bool
			w.control.Lock()
			child, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := db.QueryRowContext(child, "SELECT paused FROM preview_control").Scan(&paused)
			if err == nil {
				_, err = db.ExecContext(child, "UPDATE preview_jobs SET running=false,claim=NULL,lease_until=NULL WHERE running")
			}
			if err == nil {
				w.mu.Lock()
				w.paused = paused
				w.mu.Unlock()
			}
			cancel()
			w.control.Unlock()
			if err == nil {
				go w.inventory(ctx)
				go w.maintain(ctx)
				for range w.workers {
					go w.run(ctx)
				}
				return
			}
			log.Print("trickplay queue recovery failed")
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
	return w
}
func (w *Worker) notify() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *Worker) Queue(id int64, force bool) {
	priority := 0
	if force {
		priority = 2
	}
	w.enqueue(id, priority)
}
func (w *Worker) Prefer(id int64) { w.enqueue(id, 1) }
func (w *Worker) enqueue(id int64, priority int) {
	_, err := w.db.ExecContext(w.ctx, `INSERT INTO preview_jobs(scene_id,priority)
 SELECT id,$2 FROM scenes WHERE id=$1 AND NOT photo_only
 ON CONFLICT(scene_id) DO UPDATE SET failed=false,priority=greatest(preview_jobs.priority,excluded.priority),
 revision=preview_jobs.revision+1 WHERE NOT preview_jobs.running OR excluded.priority<>1`, id, priority)
	if err != nil {
		log.Printf("cannot queue preview scene=%d", id)
		return
	}
	w.notify()
}
func (w *Worker) Pause(ctx context.Context, p bool) error {
	w.control.Lock()
	defer w.control.Unlock()
	if _, err := w.db.ExecContext(ctx, "UPDATE preview_control SET paused=$1", p); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = p
	if p {
		for _, job := range w.active {
			job.cancel()
		}
	} else {
		for range w.workers {
			w.notify()
		}
	}
	return nil
}

// A progress heartbeat also covers buffered playback with no segment requests.
// Interruptions release claims through next(), without changing the saved pause.
func (w *Worker) Playback() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if !now.Before(w.holdUntil) {
		for _, job := range w.active {
			job.cancel()
		}
	}
	w.holdUntil = now.Add(20 * time.Second)
}

type taskInfo struct {
	Scene   int64  `json:"scene_id"`
	Method  string `json:"method"`
	Seconds int    `json:"seconds"`
	claim   string
	started time.Time
	cancel  context.CancelFunc
}

type Status struct {
	Active        []taskInfo `json:"active,omitempty"`
	PlaybackHold  bool       `json:"playback_hold"`
	CUDARequested bool       `json:"cuda_requested"`
	CUDA          bool       `json:"cuda"`
	LastMethod    string     `json:"last_method"`
	Paused        bool       `json:"paused"`
	Workers       int        `json:"workers"`
	Running       int        `json:"running"`
	Pending       int        `json:"pending"`
	Failed        int        `json:"failed"`
	Completed     int        `json:"completed"`
	Checked       int        `json:"checked"`
	ETA           int        `json:"eta_seconds"`
}

func (w *Worker) Status(ctx context.Context) (Status, error) {
	var s Status
	err := w.db.QueryRowContext(ctx, "SELECT count(*) FILTER(WHERE NOT failed),count(*) FILTER(WHERE failed) FROM preview_jobs").Scan(&s.Pending, &s.Failed)
	w.mu.Lock()
	defer w.mu.Unlock()
	s.Running = len(w.active)
	s.Pending = max(0, s.Pending-s.Running)
	var longest time.Duration
	for _, job := range w.active {
		elapsed := time.Since(job.started)
		longest = max(longest, elapsed)
		s.Active = append(s.Active, taskInfo{Scene: job.Scene, Method: job.Method, Seconds: int(elapsed.Seconds())})
	}
	slices.SortFunc(s.Active, func(a, b taskInfo) int { return cmp.Compare(a.Scene, b.Scene) })
	s.Paused = w.paused
	s.PlaybackHold = time.Now().Before(w.holdUntil)
	s.CUDARequested, s.CUDA, s.LastMethod = w.cudaRequested, w.cuda, w.lastMethod
	s.Workers = w.workers
	s.Completed = w.completed
	s.Checked = w.checked
	// Do not extrapolate a handful of fast jobs while a much longer job is still running.
	if w.completed >= 5 && !w.paused && !s.PlaybackHold && longest <= 3*(w.elapsed/time.Duration(w.completed)) {
		s.ETA = int(w.elapsed.Seconds() * float64(s.Pending+s.Running) / float64(w.completed*w.workers))
	}
	return s, err
}

func (w *Worker) run(ctx context.Context) {
	for ctx.Err() == nil {
		if w.next(ctx) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-time.After(10 * time.Second):
		}
	}
}

// A single backend owns the cache. Renew live tokens before releasing expired
// reservations, including claims where the database reply was lost.
func (w *Worker) maintain(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		w.mu.Lock()
		claims := []string{}
		for _, job := range w.active {
			claims = append(claims, job.claim)
		}
		w.mu.Unlock()
		child, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := w.db.ExecContext(child, `UPDATE preview_jobs SET
   running=coalesce(claim=ANY($1::uuid[]),false),
   lease_until=CASE WHEN claim=ANY($1::uuid[]) THEN now()+interval '1 minute' END,
   claim=CASE WHEN claim=ANY($1::uuid[]) THEN claim END
   WHERE running AND (claim=ANY($1::uuid[]) OR lease_until IS NULL OR lease_until<=now())`, claims)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Print("preview lease renewal failed")
		}
	}
}

func (w *Worker) next(ctx context.Context) bool {
	var id, rev int64
	var priority int
	var path, claim string
	var duration float64
	w.mu.Lock()
	blocked := w.paused || time.Now().Before(w.holdUntil)
	w.mu.Unlock()
	if blocked {
		return false
	}
	child, stop := context.WithTimeout(ctx, 5*time.Second)
	err := w.db.QueryRowContext(child, `UPDATE preview_jobs j SET running=true,claim=gen_random_uuid(),lease_until=now()+interval '1 minute' FROM scenes s
 WHERE s.id=j.scene_id AND j.scene_id=(SELECT scene_id FROM preview_jobs WHERE NOT running AND NOT failed
 ORDER BY priority DESC,queued_at,scene_id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING j.scene_id,j.revision,j.priority,s.path,coalesce(s.duration_seconds,0),j.claim::text`).Scan(&id, &rev, &priority, &path, &duration, &claim)
	stop()
	if err != nil {
		if err != sql.ErrNoRows && ctx.Err() == nil {
			log.Print("preview claim failed")
		}
		return false
	}
	task, cancel := context.WithCancel(ctx)
	start := time.Now()
	w.mu.Lock()
	if w.paused || time.Now().Before(w.holdUntil) {
		cancel()
	}
	w.active[id] = &taskInfo{Scene: id, started: start, cancel: cancel, claim: claim}
	w.mu.Unlock()
	err = task.Err()
	if err == nil {
		err = w.Generate(task, id, path, duration, priority == 2)
	}
	interrupted := task.Err() != nil
	cancel()
	if err != nil && !interrupted {
		log.Printf("trickplay generation failed for scene %d", id)
	}
	key := ""
	if !interrupted && err == nil {
		key = w.availableKey(id, path)
		if key == "" {
			err = os.ErrNotExist
			log.Printf("preview changed before publication scene=%d", id)
		}
	}
	// Retry the same token. A newer revision stays queued, even if the previous
	// completion committed but the acknowledgement never reached this worker.
	var applied bool
	for attempt := 0; attempt < 3 && ctx.Err() == nil; attempt++ {
		child, stop := context.WithTimeout(ctx, 5*time.Second)
		dbErr := w.db.QueryRowContext(child, `WITH finished AS (
   DELETE FROM preview_jobs WHERE scene_id=$1 AND revision=$2 AND claim=$3 AND $4 RETURNING scene_id),
   released AS (UPDATE preview_jobs SET running=false,claim=NULL,lease_until=NULL,failed=(revision=$2 AND $5)
    WHERE scene_id=$1 AND claim=$3 AND NOT(revision=$2 AND $4) RETURNING scene_id),
   inventoried AS (DELETE FROM preview_inventory USING finished WHERE preview_inventory.scene_id=finished.scene_id),
       published AS (INSERT INTO preview_ready SELECT s.id,$6,s.path FROM finished f JOIN scenes s ON s.id=f.scene_id
    WHERE s.path=$7 AND $6<>'' ON CONFLICT(scene_id) DO UPDATE SET cache_key=excluded.cache_key,path=excluded.path)
   SELECT EXISTS(SELECT FROM finished UNION ALL SELECT FROM released)`, id, rev, claim, err == nil && !interrupted, err != nil && !interrupted, key, path).Scan(&applied)
		stop()
		if dbErr == nil {
			break
		}
		log.Printf("preview completion failed scene=%d", id)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second << attempt):
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if job := w.active[id]; job != nil && job.claim == claim {
		delete(w.active, id)
	}
	if !applied {
		return false
	}
	if !interrupted {
		w.checked++
	}
	if err == nil && !interrupted {
		w.completed++
		w.elapsed += time.Since(start)
	}
	return true
}
