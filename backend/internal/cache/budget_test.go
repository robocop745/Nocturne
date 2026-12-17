package cache

import (
	"os"
	"testing"
)

func TestBudget(t *testing.T) {
	root := t.TempDir()
	b := &Budget{Root: root, Max: 10}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(root+name, []byte("12345"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"/images", "/transcode"} {
		if err := os.Mkdir(root+dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("/images/a")
	if err := b.Check(true); err != nil {
		t.Fatal(err)
	}
	write("/tmp")
	if err := b.Publish(root+"/tmp", root+"/images/a"); err != nil {
		t.Fatal(err)
	}
	write("/tmp")
	if err := b.Publish(root+"/tmp", root+"/images/b"); err != ErrFull {
		t.Fatal(err)
	}
	write("/transcode/segment")
	if err := b.Check(true); err != ErrFull {
		t.Fatal(err)
	}
	b.Max = 100
	b.Reserve = 1 << 62
	if err := b.Check(true); err != ErrFull {
		t.Fatal(err)
	}
}

func TestDriverCache(t *testing.T) {
	root := t.TempDir()
	b := &Budget{Root: root, Max: 10}
	if err := b.Check(false); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root+"/cuda", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+"/cuda/kernel", make([]byte, 10), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.Check(true); err != ErrFull {
		t.Fatal(err)
	}
	for range 2 {
		if s := b.Stats(); s["used"] != 10 || s["cuda"] != 10 || s["hls"] != 0 {
			t.Fatal(s)
		}
	}
	if err := os.Truncate(root+"/cuda/kernel", 1); err != nil {
		t.Fatal(err)
	}
	if err := b.Check(true); err != nil {
		t.Fatal(err)
	}
}
