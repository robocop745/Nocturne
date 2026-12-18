package trickplay

import (
	"bytes"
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
	"strconv"
	"strings"
	"sync"
	"time"
)

type Worker struct {
	budget                      *cache.Budget
	db                          *sql.DB
	root, cache                 string
	mu                          sync.Mutex
	control                     sync.Mutex
	active                      map[int64]*taskInfo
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

func (w *Worker) Available(id int64, path string) bool { return w.availableKey(id, path) != "" }
func (w *Worker) availableKey(id int64, path string) string {
	key := w.sourceKey(id, path)
	if key != "" && w.complete(key) {
		return key
	}
	return ""
}
func (w *Worker) sourceKey(id int64, path string) string {
	rel, ok := strings.CutPrefix(path, "/media/")
	if !ok || filepath.Clean(path) != path || !filepath.IsLocal(rel) {
		return ""
	}
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return ""
	}
	defer root.Close()
	st, err := root.Stat(rel)
	if err == nil && st.Mode().IsRegular() {
		return versionKey(id, path, st)
	}
	return ""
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
	method, starts, err := w.render(ctx, id, tmp, f, step, count, cols, rows, duration)
	if err != nil {
		return err
	}
	var b strings.Builder
	// An incomplete last row may be entirely padding. Record the actual canvas.
	fmt.Fprintf(&b, "WEBVTT\n\nNOTE sheet-size %d %d\n\n", cols*160, rows*90)
	for i, start := range starts {
		end := int64(math.Round(duration * 1000))
		if i+1 < len(starts) {
			end = int64(starts[i+1]) * 1000
		}
		fmt.Fprintf(&b, "%s --> %s\nsheet.webp#xywh=%d,%d,160,90\n\n", stamp(int64(start)*1000), stamp(end), i%cols*160, i/cols*90)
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

// Pick the first keyframe in each occupied interval. A gap must not
// prevent later intervals from being selected or shift their sprite indices.
func cueStarts(out []byte, step int, duration float64) []int {
	var starts []int
	var last int
	for _, line := range bytes.Split(out, []byte("\n")) {
		if !bytes.HasPrefix(line, []byte("frame:")) {
			continue
		}
		_, raw, ok := strings.Cut(string(line), "pts:")
		fields := strings.Fields(raw)
		if !ok || len(fields) == 0 {
			return nil
		}
		ms, err := strconv.Atoi(fields[0])
		if err != nil || ms < 0 || float64(ms) >= duration*1000 {
			return nil
		}
		start := ms / (1000 * step) * step
		if len(starts) == 0 {
			if start != 0 {
				return nil
			}
		} else {
			prev := starts[len(starts)-1]
			if start <= prev || start-prev > 2*step {
				return nil
			}
			// Bridge only an isolated gap with a nearby preceding sample.
			if start-prev > step && ms-last > 1500*step {
				return nil
			}
		}
		starts = append(starts, start)
		last = ms
	}
	if len(starts) == 0 || duration-float64(starts[len(starts)-1]) > 1.5*float64(step) {
		return nil
	}
	return starts
}

func (w *Worker) render(ctx context.Context, id int64, dir string, f *os.File, step, count, cols, rows int, duration float64) (string, []int, error) {
	methods := []string{"cpu-keyframes", "cpu-full"}
	if w.cuda {
		methods = []string{"cuda-keyframes", "cpu-keyframes", "cuda-full", "cpu-full"}
	}
	layout := fmt.Sprintf("scale=160:90:force_original_aspect_ratio=decrease,pad=160:90:(ow-iw)/2:(oh-ih)/2,tile=%dx%d", cols, rows)
	sheet := filepath.Join(dir, "sheet.webp")
	for _, method := range methods {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		if _, err := f.Seek(0, 0); err != nil {
			return "", nil, err
		}
		if err := os.Remove(sheet); err != nil && !os.IsNotExist(err) {
			return "", nil, err
		}
		args := []string{"-v", "error", "-nostdin", "-threads", "2", "-filter_threads", "1"}
		if strings.HasPrefix(method, "cuda-") {
			args = append(args, "-hwaccel", "cuda")
		}
		filter := fmt.Sprintf("fps=1/%d:start_time=0:round=up,", step)
		keyframes := strings.HasSuffix(method, "-keyframes")
		if keyframes {
			args = append(args, "-skip_frame", "nokey")
			filter = fmt.Sprintf("settb=1/1000,select='gte(pts,0)*lt(pts,%f)*if(isnan(prev_selected_pts),1,gt(floor(pts/%d),floor(prev_selected_pts/%d)))',", duration*1000, step*1000, step*1000)
		}
		filter += "metadata=mode=add:key=sample:value=1,metadata=mode=print:key=sample:file=-,"
		w.mu.Lock()
		if job := w.active[id]; job != nil {
			job.Method = method
		}
		w.mu.Unlock()
		args = append(args, streaming.Input()...)
		args = append(args, "-map", "0:V:0", "-vf", filter+layout, "-frames:v", "1", "-c:v", "libwebp", "sheet.webp")
		cmd := exec.CommandContext(ctx, "ffmpeg", args...)
		cmd.Dir = dir
		cmd.ExtraFiles = []*os.File{f}
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		reason := "empty_sheet"
		if err != nil {
			reason = "ffmpeg_exit"
		} else if info, e := os.Stat(sheet); e == nil && info.Size() > 0 {
			if keyframes {
				if starts := cueStarts(out, step, duration); len(starts) > 0 {
					return method, starts, nil
				}
				reason = "keyframe_coverage"
			} else {
				n := min(count, bytes.Count(out, []byte("sample=1\n")))
				if n > 0 {
					starts := make([]int, n)
					for i := range starts {
						starts[i] = i * step
					}
					return method, starts, nil
				}
				reason = "no_frames"
			}
		}
		log.Printf("trickplay scene=%d method=%s reason=%s samples=%d expected=%d", id, method, reason, bytes.Count(out, []byte("sample=1\n")), count)
	}
	return "", nil, fmt.Errorf("ffmpeg produced no preview")
}
