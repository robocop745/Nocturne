package trickplay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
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
	budget                      *cache.Budget
	db                          *sql.DB
	root, cache                 string
	mu                          sync.Mutex
	active                      map[int64]context.CancelFunc
	paused                      bool
	holdUntil                   time.Time
	cuda, cudaRequested         bool
	lastMethod                  string
	workers, completed, checked int
	elapsed                     time.Duration
	ctx                         context.Context
	wake                        chan struct{}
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
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	method, samples, err := render(ctx, tmp, f, step, count, cols, rows, duration, w.cuda)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := 0; i < samples; i++ {
		end := int64(math.Round(duration * 1000))
		if i+1 < samples {
			end = int64((i+1)*step) * 1000
		}
		fmt.Fprintf(&b, "%s --> %s\nsheet.webp#xywh=%d,%d,160,90\n\n", stamp(int64(i*step)*1000), stamp(end), i%cols*160, i/cols*90)
	}
	if e = os.WriteFile(filepath.Join(tmp, "sheet.vtt"), []byte(b.String()), 0600); e != nil {
		return e
	}
	for _, ext := range []string{".webp", ".vtt"} {
		if e = w.budget.Publish(filepath.Join(tmp, "sheet"+ext), target+ext); e != nil {
			return e
		}
	}
	w.mu.Lock()
	w.lastMethod = method
	w.mu.Unlock()
	return nil
}

func cudaAvailable(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-init_hw_device", "cuda=gpu:0", "-f", "lavfi", "-i", "color=size=32x32", "-frames:v", "1", "-f", "null", "-").Run() == nil
}

func render(ctx context.Context, dir string, f *os.File, step, count, cols, rows int, duration float64, cuda bool) (string, int, error) {
	methods := []string{"cpu-keyframes", "cpu-full"}
	if cuda {
		methods = append([]string{"cuda-keyframes"}, methods...)
	}
	layout := fmt.Sprintf("scale=160:90:force_original_aspect_ratio=decrease,pad=160:90:(ow-iw)/2:(oh-ih)/2,tile=%dx%d", cols, rows)
	sheet := filepath.Join(dir, "sheet.webp")
	for _, method := range methods {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		if _, err := f.Seek(0, 0); err != nil {
			return "", 0, err
		}
		if err := os.Remove(sheet); err != nil && !os.IsNotExist(err) {
			return "", 0, err
		}
		args := []string{"-v", "error", "-nostdin", "-threads", "2", "-filter_threads", "1"}
		if method == "cuda-keyframes" {
			args = append(args, "-hwaccel", "cuda")
		}
		filter := fmt.Sprintf("fps=1/%d:start_time=0:round=up,", step)
		if method != "cpu-full" {
			args = append(args, "-skip_frame", "nokey")
			// Count selected frames before tile pads empty cells. A missing interval
			// would silently shift all subsequent VTT coordinates.
			filter = fmt.Sprintf("select='lt(t,%f)*eq(floor(t/%d),selected_n)',metadata=mode=add:key=sample:value=1,metadata=mode=print:key=sample:file=-,", duration, step)
		}
		args = append(args, streaming.Input()...)
		args = append(args, "-map", "0:V:0", "-vf", filter+layout, "-frames:v", "1", "-c:v", "libwebp", "sheet.webp")
		cmd := exec.CommandContext(ctx, "ffmpeg", args...)
		cmd.Dir = dir
		cmd.ExtraFiles = []*os.File{f}
		out, err := cmd.Output()
		if err != nil {
			if method == "cpu-full" {
				return "", 0, err
			}
			continue
		}
		if info, err := os.Stat(sheet); err != nil || info.Size() == 0 {
			continue
		}
		if method == "cpu-full" {
			return method, count, nil
		}
		n := bytes.Count(out, []byte("sample=1\n"))
		if n == count {
			return method, n, nil
		}
		// A short final interval may have no keyframe. Only extend the last cue
		// if samples cover all preceding intervals in order.
		if n > 0 && n == count-1 && duration-float64(n*step) <= float64(step)/2 {
			return method, n, nil
		}
	}
	return "", 0, fmt.Errorf("ffmpeg produced no preview")
}
