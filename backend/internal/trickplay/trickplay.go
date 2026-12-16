package trickplay

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log"
	"math"
	"nocturne/internal/cache"
	"nocturne/internal/streaming"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Worker struct {
	budget      *cache.Budget
	db          *sql.DB
	root, cache string
	mu          sync.Mutex
	pending     map[int64]bool
	wake        chan struct{}
}

func New(ctx context.Context, db *sql.DB, root, cacheDir string, budget *cache.Budget) *Worker {
	w := &Worker{db: db, root: root, cache: cacheDir, budget: budget, pending: map[int64]bool{}, wake: make(chan struct{}, 1)}
	go w.run(ctx)
	return w
}
func (w *Worker) Queue(id int64, force bool) {
	w.mu.Lock()
	w.pending[id] = w.pending[id] || force
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *Worker) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		}
		for ctx.Err() == nil {
			var id int64
			var force bool
			w.mu.Lock()
			for id, force = range w.pending {
				delete(w.pending, id)
				break
			}
			w.mu.Unlock()
			if id == 0 {
				break
			}
			var path string
			var duration float64
			if w.db.QueryRowContext(ctx, "SELECT path,duration_seconds FROM scenes WHERE NOT photo_only AND id=$1", id).Scan(&path, &duration) != nil {
				continue
			}
			if err := w.Generate(ctx, id, path, duration, force); err != nil {
				log.Printf("trickplay generation failed for scene %d", id)
			}
		}
	}
}
func stamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
func (w *Worker) version(id int64, path string, f *os.File) (string, error) {
	st, e := f.Stat()
	if e != nil {
		return "", e
	}
	return versionKey(id, path, st), nil
}
func versionKey(id int64, path string, st os.FileInfo) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%d:%d", id, path, st.Size(), st.ModTime().UnixNano())))
	return fmt.Sprintf("%x", sum)
}
func (w *Worker) Open(id int64, path, ext string) (*os.File, error) {
	f, e := streaming.Open(w.root, path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	key, e := w.version(id, path, f)
	if e != nil {
		return nil, e
	}
	return os.OpenInRoot(w.cache, key+ext)
}

// A metadata search only needs a stat, without opening each video for playback.
func (w *Worker) Available(id int64, path string) bool {
	rel, ok := strings.CutPrefix(path, "/media/")
	if !ok || filepath.Clean(path) != path || !filepath.IsLocal(rel) {
		return false
	}
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return false
	}
	defer root.Close()
	st, err := root.Stat(rel)
	return err == nil && st.Mode().IsRegular() && w.complete(versionKey(id, path, st))
}
func (w *Worker) complete(key string) bool {
	root, err := os.OpenRoot(w.cache)
	if err != nil {
		return false
	}
	defer root.Close()
	for _, ext := range []string{".vtt", ".webp"} {
		info, err := root.Stat(key + ext)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}
func (w *Worker) Generate(ctx context.Context, id int64, path string, duration float64, force bool) error {
	if duration <= 0 {
		return os.ErrInvalid
	}
	f, e := streaming.Open(w.root, path)
	if e != nil {
		return e
	}
	defer f.Close()
	key, e := w.version(id, path, f)
	if e != nil {
		return e
	}
	target := filepath.Join(w.cache, key)
	if !force && w.complete(key) {
		return nil
	}
	if e = w.budget.Check(false); e != nil {
		return e
	}
	if e = os.MkdirAll(w.cache, 0700); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(w.cache, ".sheet-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	// Keep both WebP dimensions below 16384, even for long recordings.
	step := max(10, int(math.Ceil(duration/1600)))
	count := int(math.Ceil(duration / float64(step)))
	cols := min(10, count)
	rows := (count + cols - 1) / cols
	filter := fmt.Sprintf("fps=1/%d:start_time=0:round=up,scale=160:90:force_original_aspect_ratio=decrease,pad=160:90:(ow-iw)/2:(oh-ih)/2,tile=%dx%d", step, cols, rows)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	args := append([]string{"-v", "error", "-nostdin", "-threads", "2"}, streaming.Input()...)
	args = append(args, "-map", "0:V:0", "-vf", filter, "-frames:v", "1", "-c:v", "libwebp", "sheet.webp")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Dir = tmp
	cmd.ExtraFiles = []*os.File{f}
	if e = cmd.Run(); e != nil {
		return e
	}
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&b, "%s --> %s\nsheet.webp#xywh=%d,%d,160,90\n\n", stamp(int64(i*step)*1000), stamp(min(int64((i+1)*step)*1000, int64(math.Round(duration*1000)))), i%cols*160, i/cols*90)
	}
	if e = os.WriteFile(filepath.Join(tmp, "sheet.vtt"), []byte(b.String()), 0600); e != nil {
		return e
	}
	for _, ext := range []string{".webp", ".vtt"} {
		if e = w.budget.Publish(filepath.Join(tmp, "sheet"+ext), target+ext); e != nil {
			return e
		}
	}
	return nil
}
