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
			w := Worker{}
			method, n, err := w.render(t.Context(), 1, dir, f, 10, 3, 3, 1, 23)
			if err != nil || method != tc.method || len(n) != 3 {
				t.Fatal(method, n, err)
			}
			if tc.method == "cpu-keyframes" {
				// Force a device error even on hosts with a CUDA driver.
				t.Setenv("CUDA_VISIBLE_DEVICES", "-1")
				w.cuda = true
				method, n, err = w.render(t.Context(), 1, dir, f, 10, 3, 3, 1, 23)
				if err != nil || method != "cpu-keyframes" || len(n) != 3 {
					t.Fatal("failed CUDA fallback", method, n, err)
				}
			}
		})
	}
}

func TestPlaybackHold(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := Worker{active: map[int64]*taskInfo{1: {cancel: cancel}}}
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

func TestIsolatedGapKeepsLaterCuesAligned(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	root := t.TempDir()
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=1", "-t", "34", "-g", "100", "-sc_threshold", "0", "-force_key_frames", "0,19,30", "-c:v", "libx264", filepath.Join(root, "movie.mp4"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	w := Worker{root: root, cache: t.TempDir()}
	if err := w.Generate(t.Context(), 57, "/media/movie.mp4", 34, false); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(w.cache + "/*.vtt")
	if len(files) != 1 {
		t.Fatal(files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || w.lastMethod != "cpu-keyframes" || !strings.Contains(string(data), "NOTE sheet-size 640 90") || !strings.Contains(string(data), "00:00:30.000 --> 00:00:34.000\nsheet.webp#xywh=320,0,160,90") {
		t.Fatal(w.lastMethod, string(data), err)
	}
}

// Exercise the fallback order without requiring an NVIDIA device.
func TestFullCUDAAttemptBeforeSoftware(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case " $* " in
 *" -skip_frame nokey "*) exit 1 ;;
 *" -hwaccel cuda "*) printf 'sample=1\n'; echo test >sheet.webp ;;
 *) exit 2 ;;
esac
`
	if err := os.WriteFile(dir+"/ffmpeg", []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	f, err := os.CreateTemp(dir, "media")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := Worker{cuda: true, active: map[int64]*taskInfo{57: {Scene: 57}}}
	method, starts, err := w.render(t.Context(), 57, dir, f, 10, 1, 1, 1, 5)
	if err != nil || len(starts) != 1 || method != "cuda-full" || w.active[57].Method != method {
		t.Fatal(method, starts, err)
	}
}
