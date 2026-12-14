package streaming

import (
	"io"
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
			s := strings.Join(args(q, enc, 12.5), " ")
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
	m := New(ctx, root, cache, true, 15*time.Second)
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
	list := read(next, "index.m3u8")
	if !strings.Contains(list, "#EXTINF:2.") || !strings.Contains(list, "#EXT-X-ENDLIST") {
		t.Fatal(list)
	}
}
func TestReaper(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	m := New(t.Context(), root, cache, false, 120*time.Millisecond)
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
	m := New(t.Context(), root, cache, true, time.Minute)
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
