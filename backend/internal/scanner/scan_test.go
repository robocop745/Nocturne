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
	m, e := Scan(t.Context(), root, "/media/movie.mp4", imaging.Cache{Dir: t.TempDir()})
	if e != nil || len(m.Pictures) != 2 || m.FPS == 0 || m.Pictures[0].Path != "/media/PictURES/img_2.jpg" {
		t.Fatal(m, e)
	}
}

func TestInspectSelection(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("secret.jpg", root+"/link.jpg"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/media/../secret.jpg", "/media/link.jpg", "/media2/secret.jpg", "/media/./file.jpg"} {
		if _, _, e := Inspect(t.Context(), root, []string{path}, imaging.Cache{Dir: t.TempDir()}); e == nil {
			t.Fatalf("accepted %s", path)
		}
	}
	if base := os.Getenv("TEST_MEDIA"); base != "" {
		info, video, e := Inspect(t.Context(), base, []string{"/media/PictURES/img_10.jpg", "/media/movie.mp4", "/media/PictURES/img_2.jpg"}, imaging.Cache{Dir: t.TempDir()})
		if e != nil || video != "/media/movie.mp4" || len(info.Pictures) != 2 || info.Pictures[0].Path != "/media/PictURES/img_2.jpg" {
			t.Fatal(video, info, e)
		}
	}
}

func TestOpenNestedImage(t *testing.T) {
	base := t.TempDir()
	if e := os.MkdirAll(base+"/Pictures/Set 2", 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(base+"/Pictures/Set 2/01.JPG", []byte("image"), 0400); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("Set 2", base+"/Pictures/link"); e != nil {
		t.Fatal(e)
	}
	f, e := OpenImage(base, "/media/Pictures/Set 2/01.JPG")
	if e != nil {
		t.Fatal(e)
	}
	f.Close()
	for _, path := range []string{"/media/Pictures/Set 2/../Set 2/01.JPG", "/media/Pictures/link/01.JPG", "/media2/Pictures/Set 2/01.JPG", "/media/../../01.JPG"} {
		if f, e := OpenImage(base, path); e == nil {
			f.Close()
			t.Fatal(path)
		}
	}
}
