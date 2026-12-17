package api

import (
	"bytes"
	"net/http/httptest"
	"nocturne/internal/imaging"
	"nocturne/internal/scanner"
	"os"
	"os/exec"
	"testing"
)

func TestTIFFInJPGSidecar(t *testing.T) {
	root := t.TempDir()
	cache := imaging.Cache{Dir: t.TempDir()}
	if err := os.MkdirAll(root+"/Pictures/Set", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+"/movie.mp4", nil, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=gray:s=640x480", "-frames:v", "1", "-threads", "1", "-c:v", "tiff", "-f", "image2pipe", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"1.jpg", "2.TIF", "3.tiff"} {
		if err := os.WriteFile(root+"/Pictures/Set/"+name, data, 0400); err != nil {
			t.Fatal(err)
		}
	}
	info, err := scanner.Photos(t.Context(), root, "/media/movie.mp4", cache, nil)
	if err != nil || len(info.Issues) > 0 || len(info.Pictures) != 3 {
		t.Fatal(info, err)
	}
	pic := info.Pictures[0]
	if pic.Width != 640 || pic.Height != 480 || pic.Thumbnail == "" {
		t.Fatal(pic)
	}
	f, err := scanner.OpenImage(root, pic.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, view := range []bool{true, true, false} {
		w := httptest.NewRecorder()
		servePhoto(w, httptest.NewRequest("GET", "/", nil), cache, f, pic.Path, view)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		if view {
			if w.Header().Get("Content-Type") != "image/webp" || !bytes.Contains(w.Body.Bytes(), []byte("WEBP")) {
				t.Fatal("missing WebP view")
			}
		} else if w.Header().Get("Content-Type") != "image/tiff" || w.Header().Get("Content-Disposition") != "attachment; filename=1.tiff" || !bytes.Equal(data, w.Body.Bytes()) {
			t.Fatal("original TIFF download changed")
		}
	}
}
