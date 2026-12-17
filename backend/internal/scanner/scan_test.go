package scanner

import (
	"image"
	"image/jpeg"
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
	if err := os.Symlink("../../outside", base+"/Pictures/escape"); err != nil {
		t.Fatal(err)
	}
	f, e := OpenImage(base, "/media/Pictures/link/01.JPG")
	if e != nil {
		t.Fatal(e)
	}
	f.Close()
	for _, path := range []string{"/media/Pictures/Set 2/../Set 2/01.JPG", "/media/Pictures/escape/01.JPG", "/media2/Pictures/Set 2/01.JPG", "/media/../../01.JPG"} {
		if f, e := OpenImage(base, path); e == nil {
			f.Close()
			t.Fatal(path)
		}
	}
}

func TestLinkedPhotos(t *testing.T) {
	base := t.TempDir()
	for _, d := range []string{"scene", "source/set"} {
		if e := os.MkdirAll(base+"/"+d, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for name, target := range map[string]string{"scene/pictures": "../source", "source/set/back": "..", "source/set/01.jpg": "../real.jpg", "source/escape.jpg": "../../secret.jpg"} {
		if err := os.Symlink(target, base+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	if e := os.WriteFile(base+"/scene/movie.mp4", nil, 0600); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(base + "/source/real.jpg")
	if e != nil {
		t.Fatal(e)
	}
	if e = jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 64, 64)), nil); e != nil {
		t.Fatal(e)
	}
	f.Close()
	m, e := Photos(t.Context(), base, "/media/scene/movie.mp4", imaging.Cache{Dir: t.TempDir()}, nil)
	if e != nil || len(m.Pictures) != 2 || len(m.Issues) == 0 {
		t.Fatal(m, e)
	}
	for _, p := range m.Pictures {
		f, e := OpenImage(base, p.Path)
		if e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
}

func TestReuseUnchangedVideo(t *testing.T) {
	base := t.TempDir()
	path := base + "/a.mp4"
	if err := os.WriteFile(path, []byte("not video"), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cached := Info{Fingerprint: Fingerprint("/media/a.mp4", st), Duration: 8, Video: "h264"}
	got, e := ScanCached(t.Context(), base, "/media/a.mp4", imaging.Cache{}, cached)
	if e != nil || got.Duration != 8 {
		t.Fatal(got, e)
	}
	if err = os.WriteFile(path, []byte("new invalid movie"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = ScanCached(t.Context(), base, "/media/a.mp4", imaging.Cache{}, cached); e == nil {
		t.Fatal("reused stale probe")
	}
}
