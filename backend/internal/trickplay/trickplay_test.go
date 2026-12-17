package trickplay

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSprite(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("requires ffmpeg")
	}
	root := t.TempDir()
	if b, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=256x144:rate=2", "-t", "23", "-c:v", "libx264", filepath.Join(root, "movie.mp4")).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	w := Worker{root: root, cache: t.TempDir()}
	path := "/media/movie.mp4"
	if e := w.Generate(t.Context(), 1, path, 23, false); e != nil {
		t.Fatal(e)
	}
	for _, ext := range []string{".vtt", ".webp"} {
		f, e := w.Open(1, path, ext)
		if e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
	if !w.Available(1, path) {
		t.Fatal("complete sprite missing")
	}
	files, _ := os.ReadDir(w.cache)
	for _, file := range files {
		path := filepath.Join(w.cache, file.Name())
		if filepath.Ext(path) == ".vtt" {
			data, _ := os.ReadFile(path)
			if !strings.Contains(string(data), "00:00:20.000 --> 00:00:23.000\nsheet.webp#xywh=320,0,160,90") {
				t.Fatal(string(data))
			}
		} else {
			out, e := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", path).Output()
			if e != nil || strings.TrimSpace(string(out)) != "480,90" {
				t.Fatal(e, string(out))
			}
		}
	}
	if err := os.Remove(filepath.Join(w.cache, files[0].Name())); err != nil {
		t.Fatal(err)
	}
	if w.Available(1, path) {
		t.Fatal("partial sprite reported as available")
	}
}

func TestKeyframeRendering(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	for _, tc := range []struct{ gop, method string }{{"4", "cpu-keyframes"}, {"100", "cpu-full"}} {
		t.Run(tc.method, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "movie.mp4")
			if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=256x144:rate=2", "-t", "23", "-g", tc.gop, "-c:v", "libx264", path).CombinedOutput(); err != nil {
				t.Fatal(err, string(b))
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			method, n, err := render(t.Context(), dir, f, 10, 3, 3, 1, 23, false)
			if err != nil || method != tc.method || n != 3 {
				t.Fatal(method, n, err)
			}
			if tc.method == "cpu-keyframes" {
				// Force a device error even on hosts with a CUDA driver.
				t.Setenv("CUDA_VISIBLE_DEVICES", "-1")
				method, n, err = render(t.Context(), dir, f, 10, 3, 3, 1, 23, true)
				if err != nil || method != "cpu-keyframes" || n != 3 {
					t.Fatal("failed CUDA fallback", method, n, err)
				}
			}
		})
	}
}

func TestPlaybackHold(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := Worker{active: map[int64]context.CancelFunc{1: cancel}}
	w.Playback()
	if ctx.Err() == nil || w.next(t.Context()) || w.paused {
		t.Fatal("playback did not suspend work independently")
	}
	w.holdUntil = time.Now().Add(-time.Second)
	w.Playback()
	if !time.Now().Before(w.holdUntil) {
		t.Fatal("heartbeat did not renew hold")
	}
}
