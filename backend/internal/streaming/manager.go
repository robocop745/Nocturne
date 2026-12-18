package streaming

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"nocturne/internal/cache"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	budget      *cache.Budget
	responses   map[*response]struct{}
	mu          sync.Mutex
	ctx         context.Context
	root, cache string
	gpu         bool
	ttl         time.Duration
	jobs        map[string]*job
}
type job struct {
	mode, quality string
	id, dir       string
	owner, scene  int64
	mbps          int
	last          time.Time
	cancel        context.CancelFunc
	done          chan struct{}
	ready         chan struct{}
	published     string
}

func New(ctx context.Context, root, cacheDir string, gpu bool, ttl time.Duration, budget *cache.Budget) *Manager {
	m := &Manager{budget: budget, ctx: ctx, root: root, cache: cacheDir, gpu: gpu, ttl: ttl, jobs: map[string]*job{}}
	// This installation owns the session namespace. Retire orphaned jobs after a crash.
	sessionDir := regexp.MustCompile(`^hls-[0-9]+$`)
	if entries, e := os.ReadDir(cacheDir); e == nil {
		for _, d := range entries {
			if d.IsDir() && sessionDir.MatchString(d.Name()) {
				os.RemoveAll(filepath.Join(cacheDir, d.Name()))
			}
		}
	}
	go m.reap()
	if budget != nil {
		go m.watchStorage()
	}
	return m
}
func (m *Manager) reap() {
	ticker := time.NewTicker(min(m.ttl/2, 15*time.Second))
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-m.ctx.Done():
		}
		m.mu.Lock()
		for client, j := range m.jobs {
			if m.ctx.Err() != nil || time.Since(j.last) >= m.ttl {
				m.stop(client)
			}
		}
		m.mu.Unlock()
		if m.ctx.Err() != nil {
			return
		}
	}
}

// Caller holds mu. Never remove a directory before the child has exited.
func (m *Manager) stop(client string) {
	if old := m.jobs[client]; old != nil {
		delete(m.jobs, client)
		old.cancel()
		go func() {
			<-old.done
			os.RemoveAll(old.dir)
			_ = m.budget.Check(true)
		}()
	}
}
func (m *Manager) Stop(client string) { m.mu.Lock(); defer m.mu.Unlock(); m.stop(client) }

var ErrLimit = errors.New("transcode limit reached")

type response struct {
	owner, scene int64
	client       string
	direct       bool
	stop         func()
}

// Track open files separately from encoder jobs. Several range requests may
// be in flight for one tab when a session is revoked.
func (m *Manager) Track(owner, scene int64, client string, direct bool, stop func()) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.responses == nil {
		m.responses = make(map[*response]struct{})
	}
	r := &response{owner, scene, client, direct, stop}
	m.responses[r] = struct{}{}
	return func() { m.mu.Lock(); delete(m.responses, r); m.mu.Unlock() }
}
func (m *Manager) StopOwner(owner int64) {
	m.stopMatching(func(uid, scene int64, client string) bool { return uid == owner })
}
func (m *Manager) StopSession(prefix string) {
	m.stopMatching(func(uid, scene int64, client string) bool { return strings.HasPrefix(client, prefix) })
}
func (m *Manager) StopOthers(owner int64, keep string) {
	m.stopMatching(func(uid, scene int64, client string) bool { return uid == owner && !strings.HasPrefix(client, keep) })
}

// Recheck only active owner/scene pairs. Never wait for SQL holding the
// manager lock. New requests recheck their own access after registration.
func (m *Manager) Recheck(owner, scene int64, allowed func(int64, int64) bool) {
	type pair struct{ owner, scene int64 }
	m.mu.Lock()
	active := map[pair]bool{}
	add := func(uid, sid int64) {
		if (owner == 0 || owner == uid) && (scene == 0 || scene == sid) {
			active[pair{uid, sid}] = true
		}
	}
	for r := range m.responses {
		add(r.owner, r.scene)
	}
	for _, j := range m.jobs {
		add(j.owner, j.scene)
	}
	m.mu.Unlock()
	for p := range active {
		if allowed(p.owner, p.scene) {
			delete(active, p)
		}
	}
	if len(active) > 0 {
		m.stopMatching(func(uid, sid int64, _ string) bool { return active[pair{uid, sid}] })
	}
}

func (m *Manager) stopMatching(matches func(int64, int64, string) bool) {
	m.mu.Lock()
	var stop []func()
	for r := range m.responses {
		if matches(r.owner, r.scene, r.client) {
			delete(m.responses, r)
			stop = append(stop, r.stop)
		}
	}
	for client, j := range m.jobs {
		if matches(j.owner, j.scene, client) {
			m.stop(client)
		}
	}
	m.mu.Unlock()
	for _, fn := range stop {
		fn()
	}
}
func (m *Manager) Start(client string, s Source, q string, offset float64) (string, error) {
	// The first inventory may be large. Keep disk I/O outside the session lock.
	if s.Mode(q) != "direct" {
		if err := m.budget.Check(true); err != nil {
			return "", err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stop(client)
	if s.Mode(q) == "direct" {
		return "", nil
	}
	q = s.Limit(q)
	if s.Mode(q) == "transcode" && s.MaxTranscodes > 0 {
		count := 0
		for _, j := range m.jobs {
			if j.owner == s.Owner && j.mode == "transcode" {
				count++
			}
		}
		if count >= s.MaxTranscodes {
			return "", ErrLimit
		}
	}
	if len(m.jobs) >= 8 {
		return "", errors.New("capacity reached")
	}
	if err := os.MkdirAll(m.cache, 0700); err != nil {
		return "", err
	}
	dir, e := os.MkdirTemp(m.cache, "hls-")
	if e != nil {
		return "", e
	}
	ctx, cancel := context.WithCancel(m.ctx)
	j := &job{owner: s.Owner, mbps: s.Mbps, mode: s.Mode(q), quality: q, id: rand.Text(), scene: s.ID, dir: dir, last: time.Now(), cancel: cancel, done: make(chan struct{}), ready: make(chan struct{})}
	m.jobs[client] = j
	go func() {
		m.run(ctx, j, s, q, offset)
		select {
		case <-j.ready:
			return
		default:
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.jobs[client] == j {
			m.stop(client)
		}
	}()
	return j.id, nil
}
func (m *Manager) run(ctx context.Context, j *job, s Source, q string, offset float64) {
	defer close(j.done)
	started := time.Now()
	transfer := hdrTransfer(ctx, m.root, s)
	encoders := []string{"cpu"}
	if s.Mode(q) == "remux" {
		encoders = []string{"copy"}
	} else if m.gpu {
		encoders = []string{"cuda", "nvenc", "cpu"}
	}
	if transfer != "" {
		// Use software decoding for the floating-point filters. Keep a plain
		// CPU attempt for installations without libzimg or the tonemap filter.
		encoders = []string{"cpu-hdr", "cpu"}
		if m.gpu {
			encoders = append([]string{"nvenc-hdr"}, encoders...)
		}
	}
	if s.Codec == "hevc" && j.mode == "transcode" {
		var preferred []string
		for _, enc := range encoders {
			preferred = append(preferred, enc+"-hevc")
		}
		encoders = append(preferred, encoders...)
	}
	for _, enc := range encoders {
		if ctx.Err() != nil {
			return
		}
		dir := filepath.Join(j.dir, enc)
		if os.Mkdir(dir, 0700) != nil {
			return
		}
		f, e := Open(m.root, s.Path)
		if e != nil {
			return
		}
		enc, hevc := strings.CutSuffix(enc, "-hevc")
		encoder, hdr := strings.CutSuffix(enc, "-hdr")
		trc := ""
		if hdr {
			trc = transfer
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", encodeArgs(q, encoder, offset, trc, s.Mbps, hevc)...)
		cmd.Dir = dir
		cmd.ExtraFiles = []*os.File{f}
		// Keep diagnostics bounded. Do not copy arbitrary metadata or URLs to logs.
		var diag ffmpegDiagnostic
		cmd.Stderr = &diag
		e = cmd.Start()
		f.Close()
		if e != nil {
			continue
		}
		exit := make(chan error, 1)
		go func() {
			err := cmd.Wait()
			if err != nil && ctx.Err() == nil {
				log.Printf("ffmpeg scene=%d quality=%s encoder=%s exit=%v reason=%s", s.ID, q, encoder, err, diag.reason())
			}
			exit <- err
		}()
		tick := time.NewTicker(60 * time.Millisecond)
		for {
			var finished bool
			select {
			case e = <-exit:
				finished = true
			case <-tick.C:
			}
			if !finished || e == nil {
				if _, err := os.Stat(filepath.Join(dir, "index.m3u8")); err == nil {
					// Publish exactly one attempt. Switching after the client reads init.mp4 would mix tracks.
					j.published = dir
					close(j.ready)
					log.Printf("hls ready mode=%s encoder=%s quality=%s seek=%t startup_ms=%d", j.mode, enc, q, offset > 0, time.Since(started).Milliseconds())
					tick.Stop()
					if !finished {
						<-exit
					}
					return
				}
			}
			if finished {
				tick.Stop()
				break
			}
		}
	}
}

func (m *Manager) Codec(ctx context.Context, client, id string, scene int64) string {
	dir, _ := m.readyDir(ctx, client, id, scene)
	if strings.HasSuffix(dir, "-hevc") {
		return "hevc"
	}
	return "h264"
}

// Encoder reports the first successfully published rendition, including fallback.
func (m *Manager) Encoder(ctx context.Context, client, id string, scene int64) (string, error) {
	dir, e := m.readyDir(ctx, client, id, scene)
	if e != nil {
		return "", e
	}
	if strings.HasPrefix(filepath.Base(dir), "cpu") {
		return "cpu", nil
	}
	return "nvenc", nil
}

// Recheck caps on signed segments too, including a request racing a policy update.
func (m *Manager) Allowed(client, id string, s Source) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[client]
	if j == nil || j.id != id {
		return false
	}
	return j.owner == s.Owner && s.Limit(j.quality) == j.quality && (s.Mbps == 0 || j.mbps > 0 && j.mbps <= s.Mbps)
}

func (m *Manager) Asset(ctx context.Context, client, id string, scene int64, name string) (*os.File, error) {
	dir, e := m.readyDir(ctx, client, id, scene)
	if e != nil {
		return nil, e
	}
	return os.OpenInRoot(dir, name)
}
func (m *Manager) readyDir(ctx context.Context, client, id string, scene int64) (string, error) {
	m.mu.Lock()
	j := m.jobs[client]
	if j == nil || j.id != id || j.scene != scene {
		m.mu.Unlock()
		return "", os.ErrNotExist
	}
	j.last = time.Now()
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-j.ready:
	case <-j.done:
		select {
		case <-j.ready:
		default:
			return "", fmt.Errorf("encoder failed")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[client] != j {
		return "", os.ErrNotExist
	}
	return j.published, nil
}

func (m *Manager) GPU() bool { return m.gpu }

type Activity struct {
	Mode    string `json:"mode"`
	Quality string `json:"quality"`
	Encoder string `json:"encoder"`
}

func (m *Manager) Status() []Activity {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Activity{}
	for r := range m.responses {
		if !r.direct {
			continue
		}
		out = append(out, Activity{Mode: "direct", Quality: "original"})
	}
	for _, j := range m.jobs {
		a := Activity{Mode: j.mode, Quality: j.quality}
		select {
		case <-j.ready:
			if j.mode == "transcode" {
				a.Encoder = "nvenc"
				if strings.HasPrefix(filepath.Base(j.published), "cpu") {
					a.Encoder = "cpu"
				}
			}
		default:
			select {
			case <-j.done:
				continue
			default:
				a.Encoder = "starting"
			}
		}
		out = append(out, a)
	}
	return out
}
func (m *Manager) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for client := range m.jobs {
		m.stop(client)
	}
}

// Revoke HLS jobs as a group when the shared volume runs out of headroom.
// Recheck after cleanup so image writers can use the reclaimed space.
func (m *Manager) watchStorage() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-tick.C:
			m.mu.Lock()
			busy := len(m.jobs) > 0
			m.mu.Unlock()
			if busy {
				if err := m.budget.Check(true); err != nil {
					log.Printf("HLS stopped: %v", err)
					m.Clear()
				}
			}
		}
	}
}

type ffmpegDiagnostic []byte

func (d *ffmpegDiagnostic) Write(p []byte) (int, error) {
	*d = append(*d, p[:min(len(p), 4096-len(*d))]...)
	return len(p), nil
}
func (d ffmpegDiagnostic) reason() string {
	msg := strings.ToLower(string(d))
	for _, reason := range []string{"no space left", "permission denied", "invalid data", "unknown encoder", "error initializing", "unsupported", "not divisible", "no such filter", "failed to configure", "invalid argument", "cannot load", "error while decoding"} {
		if strings.Contains(msg, reason) {
			return reason
		}
	}
	return "encoder failed"
}
