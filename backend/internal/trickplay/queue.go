package trickplay

import (
	"cmp"
	"context"
	"database/sql"
	"log"
	"nocturne/internal/cache"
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
			w.mu.Lock()
			err := db.QueryRowContext(ctx, "SELECT paused FROM preview_control").Scan(&paused)
			if err == nil {
				_, err = db.ExecContext(ctx, "UPDATE preview_jobs SET running=false WHERE running")
			}
			if err == nil {
				w.paused = paused
			}
			w.mu.Unlock()
			if err == nil {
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
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.db.ExecContext(ctx, "UPDATE preview_control SET paused=$1", p); err != nil {
		return err
	}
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
	err := w.db.QueryRowContext(ctx, "SELECT count(*) FILTER(WHERE NOT failed AND NOT running),count(*) FILTER(WHERE failed) FROM preview_jobs").Scan(&s.Pending, &s.Failed)
	w.mu.Lock()
	defer w.mu.Unlock()
	s.Running = len(w.active)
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
func (w *Worker) next(ctx context.Context) bool {
	var id, rev int64
	var priority int
	var path string
	var duration float64
	w.mu.Lock()
	if w.paused || time.Now().Before(w.holdUntil) {
		w.mu.Unlock()
		return false
	}
	err := w.db.QueryRowContext(ctx, `UPDATE preview_jobs j SET running=true FROM scenes s
 WHERE s.id=j.scene_id AND j.scene_id=(SELECT scene_id FROM preview_jobs WHERE NOT running AND NOT failed
 ORDER BY priority DESC,queued_at,scene_id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING j.scene_id,j.revision,j.priority,s.path,coalesce(s.duration_seconds,0)`).Scan(&id, &rev, &priority, &path, &duration)
	if err != nil {
		w.mu.Unlock()
		if err != sql.ErrNoRows && ctx.Err() == nil {
			log.Print("preview claim failed")
		}
		return false
	}
	task, cancel := context.WithCancel(ctx)
	start := time.Now()
	w.active[id] = &taskInfo{Scene: id, started: start, cancel: cancel}
	w.mu.Unlock()
	err = w.Generate(task, id, path, duration, priority == 2)
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.active, id)
	interrupted := task.Err() != nil
	cancel()
	if err != nil && !interrupted {
		log.Printf("trickplay generation failed for scene %d", id)
	}
	// A requeue during generation advances revision and must survive the old result.
	_, dbErr := w.db.ExecContext(ctx, `WITH finished AS (
 DELETE FROM preview_jobs WHERE scene_id=$1 AND revision=$2 AND $3 RETURNING scene_id)
 UPDATE preview_jobs SET running=false,failed=(revision=$2 AND $4)
 WHERE scene_id=$1 AND NOT EXISTS(SELECT FROM finished)`, id, rev, err == nil && !interrupted, err != nil && !interrupted)
	if dbErr != nil {
		log.Printf("preview completion failed scene=%d", id)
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
