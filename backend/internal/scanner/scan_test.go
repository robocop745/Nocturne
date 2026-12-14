package scanner

import (
	"nocturne/internal/imaging"
	"os"
	"testing"
)

func TestMapping(t *testing.T) {
	m := []Mapping{{"/data", "/media"}, {"/data/films", "/media/movies"}}
	p, e := Resolve("/data/films/a", m)
	if e != nil || p != "/media/movies/a" {
		t.Fatal(p, e)
	}
	if _, e = Resolve("/data2/a", m); e == nil {
		t.Fatal("sibling path")
	}
	if !natural("img_2", "img_10") {
		t.Fatal("order")
	}
}
func TestScan(t *testing.T) {
	root := os.Getenv("TEST_MEDIA")
	if root == "" {
		t.Skip("requires movie.mp4 with img_2.jpg and img_10.jpg")
	}
	m, e := Scan(t.Context(), root, "/media/movie.mp4", imaging.Cache(t.TempDir()))
	if e != nil || len(m.Pictures) != 2 || m.FPS == 0 || m.Pictures[0].Path != "/media/PictURES/img_2.jpg" {
		t.Fatal(m, e)
	}
}
