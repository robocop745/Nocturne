package streaming

import (
	"io"
	"nocturne/internal/cache"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMode(t *testing.T) {
	for _, tc := range []struct{ path, v, a, q, want string }{
		{"a.mp4", "h264", "aac", "original", "direct"}, {"a.mp4", "h264", "ac3", "original", "remux"}, {"a.mkv", "h264", "aac", "original", "remux"}, {"a.mp4", "hevc", "aac", "original", "transcode"}, {"a.mp4", "h264", "mp3", "480", "transcode"},
	} {
		if (Source{Path: tc.path, Video: tc.v, Audio: tc.a}).Mode(tc.q) != tc.want {
			t.Fatal(tc)
		}
	}
	if Probe(t.Context(), "cpu") {
		t.Fatal("forced CPU")
	}
	for _, q := range []string{"480", "720", "1080"} {
		for _, enc := range []string{"cuda", "nvenc", "cpu"} {
			s := strings.Join(encodeArgs(q, enc, 12.5, "", 0, false), " ")
			if !strings.Contains(s, "-ss 12.500") || strings.Index(s, "-ss") > strings.Index(s, "-i ") || !strings.Contains(s, ":"+q) {
				t.Fatal(s)
			}
		}
	}
}
func TestRealHLS(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("requires ffmpeg")
	}
	root, cache := t.TempDir(), t.TempDir()
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=480x270:rate=15", "-f", "lavfi", "-i", "sine", "-t", "12", "-g", "30", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "ac3", filepath.Join(root, "a.mkv"))
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	ctx := t.Context()
	s := Source{ID: 1, Path: "/media/a.mkv", Video: "h264", Audio: "ac3"}
	at := Keyframe(ctx, root, s.Path, 6.6)
	if at < 3.9 || at > 6.6 {
		t.Fatalf("keyframe %v", at)
	}
	m := New(ctx, root, cache, true, 15*time.Second, nil)
	defer m.Stop("A")
	id, e := m.Start("A", s, "original", at)
	if e != nil {
		t.Fatal(e)
	}
	read := func(job, name string) string {
		f, e := m.Asset(ctx, "A", job, 1, name)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		b, e := io.ReadAll(f)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	if !strings.Contains(read(id, "index.m3u8"), "#EXT-X-MAP") {
		t.Fatal("missing initialization")
	}
	if !strings.Contains(read(id, "init.mp4"), "avc1") {
		t.Fatal("missing video")
	}
	if !strings.Contains(read(id, "seg0.m4s"), "moof") {
		t.Fatal("missing fragment")
	}
	next, e := m.Start("A", s, "480", 9.25)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.Asset(ctx, "A", id, 1, "seg0.m4s"); e == nil {
		t.Fatal("obsolete session")
	}
	if _, e = m.Asset(ctx, "B", next, 1, "index.m3u8"); e == nil {
		t.Fatal("client isolation")
	}
	// The first two-second fragment can be published before the final 0.75 seconds.
	if first := read(next, "index.m3u8"); !strings.Contains(first, "#EXTINF:2.") {
		t.Fatal(first)
	}
	m.mu.Lock()
	done := m.jobs["A"].done
	m.mu.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("transcode did not finish")
	}
	list := read(next, "index.m3u8")
	if strings.Count(list, "#EXTINF:") != 2 || !strings.Contains(list, "#EXT-X-ENDLIST") {
		t.Fatal(list)
	}
}
func TestReaper(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	m := New(t.Context(), root, cache, false, 120*time.Millisecond, nil)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, e := m.Start("A", Source{Path: "/media/missing"}, "720", 0); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		files, e := os.ReadDir(cache)
		if e != nil {
			t.Fatal(e)
		}
		if len(files) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session directory not cleaned up")
}

func TestTenBitFallback(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	root, cache := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "ten.mkv")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=5,format=yuv420p10le", "-t", "2", "-c:v", "ffv1", path)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	m := New(t.Context(), root, cache, true, time.Minute, nil)
	defer m.Stop("client")
	id, err := m.Start("client", Source{ID: 2, Path: "/media/ten.mkv", Video: "ffv1"}, "original", 0)
	if err != nil {
		t.Fatal(err)
	}
	init, err := m.Asset(t.Context(), "client", id, 2, "init.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer init.Close()
	data, err := io.ReadAll(init)
	if err != nil || !strings.Contains(string(data), "avc1") {
		t.Fatal("expected H.264 after 10-bit conversion", err)
	}
}

func TestHEVC(t *testing.T) {
	encoders, err := exec.Command("ffmpeg", "-hide_banner", "-encoders").Output()
	if err != nil || !strings.Contains(string(encoders), "libx265") {
		t.Skip("requires FFmpeg with libx265")
	}
	for _, tc := range []struct{ name, pix, trc, prim, matrix string }{
		{"main", "yuv420p", "bt709", "bt709", "bt709"},
		{"main10", "yuv420p10le", "bt709", "bt709", "bt709"},
		{"pq", "yuv420p10le", "smpte2084", "bt2020", "bt2020nc"},
		{"hlg", "yuv420p10le", "arib-std-b67", "bt2020", "bt2020nc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=8,format="+tc.pix, "-t", "2", "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "pools=1:frame-threads=1:colorprim="+tc.prim+":transfer="+tc.trc+":colormatrix="+tc.matrix, "-colorspace", tc.matrix, "-color_primaries", tc.prim, "-color_trc", tc.trc, filepath.Join(root, "input.mkv"))
			if out, e := cmd.CombinedOutput(); e != nil {
				t.Fatal(e, string(out))
			}
			s := Source{ID: 1, Path: "/media/input.mkv", Video: "hevc"}
			ctx := t.Context()
			m := New(ctx, root, t.TempDir(), false, time.Minute, nil)
			defer m.Stop("A")
			job, e := m.Start("A", s, "original", 0.25)
			if e != nil {
				t.Fatal(e)
			}
			f, e := m.Asset(ctx, "A", job, 1, "index.m3u8")
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			if out, e := exec.Command("ffmpeg", "-v", "error", "-xerror", "-i", f.Name(), "-frames:v", "1", "-f", "null", "-").CombinedOutput(); e != nil {
				t.Fatal("HLS decode failed", e, string(out))
			}
			cmd = exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name,pix_fmt,color_space,color_transfer,color_primaries", "-of", "default=nw=1", f.Name())
			out, e := cmd.CombinedOutput()
			if e != nil {
				t.Fatal(e, string(out))
			}
			for _, prop := range []string{"codec_name=h264", "pix_fmt=yuv420p\n", "color_space=bt709", "color_transfer=bt709", "color_primaries=bt709"} {
				if !strings.Contains(string(out), prop) {
					t.Fatalf("missing %s in %s", prop, out)
				}
			}
		})
	}
}

func TestOutputPolicy(t *testing.T) {
	s := Source{ID: 5, Owner: 4, Path: "/media/input.mp4", Video: "h264", Height: 1080, MaxHeight: 480, MaxTranscodes: 1, Mbps: 1, Codec: "hevc"}
	if s.Mode("original") != "transcode" || s.Limit("720") != "480" || s.Limit("original") != "480" {
		t.Fatal("height cap not enforced")
	}
	line := strings.Join(encodeArgs("480", "cpu", 0, "", 1, true), " ")
	if !strings.Contains(line, "-maxrate 780k") || !strings.Contains(line, "-b:v 780k") {
		t.Fatal(line)
	}
	encoders, _ := exec.Command("ffmpeg", "-hide_banner", "-encoders").Output()
	if !strings.Contains(string(encoders), "libx265") {
		t.Skip("requires libx265")
	}
	root := t.TempDir()
	if out, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x540:rate=5", "-t", "1", "-c:v", "libx264", filepath.Join(root, "input.mp4")).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	ctx := t.Context()
	m := New(ctx, root, t.TempDir(), false, time.Minute, nil)
	defer m.Clear()
	id, e := m.Start("a", s, "original", 0)
	if e != nil {
		t.Fatal(e)
	}
	f, e := m.Asset(ctx, "a", id, s.ID, "index.m3u8")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	out, e := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name,height", "-of", "csv=p=0", f.Name()).CombinedOutput()
	if e != nil || !strings.Contains(string(out), "hevc,480") || m.Codec(ctx, "a", id, s.ID) != "hevc" {
		t.Fatal(e, string(out))
	}
	if _, e = m.Start("b", s, "720", 0); e != ErrLimit {
		t.Fatal("second stream admitted", e)
	}
	m.StopOwner(4)
	if len(m.Status()) != 0 {
		t.Fatal("owner still streaming")
	}
}

func TestCachePressureStopsHLSAndKeepsDirectPlay(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "transcode")
	budget := &cache.Budget{Root: root, Max: 1024}
	m := New(t.Context(), t.TempDir(), dir, false, time.Minute, budget)
	// Simulate an encoder publishing a growing segment, without timing a real encode.
	folder := filepath.Join(dir, "hls-1")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	m.mu.Lock()
	m.jobs["test"] = &job{dir: folder, last: time.Now(), cancel: func() { close(done) }, done: done}
	m.mu.Unlock()
	if err := os.WriteFile(filepath.Join(folder, "seg0.m4s"), make([]byte, 2048), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("cache monitor did not stop HLS")
	}
	for deadline := time.Now().Add(time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(folder); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("session not cleaned")
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "occupied"), make([]byte, 2048), 0600); err != nil {
		t.Fatal(err)
	}
	src := Source{Video: "h264", Path: "/media/film.mp4"}
	if _, err := m.Start("other", src, "720", 0); err != cache.ErrFull {
		t.Fatal(err)
	}
	if _, err := m.Start("other", src, "original", 0); err != nil {
		t.Fatal(err)
	}
}
