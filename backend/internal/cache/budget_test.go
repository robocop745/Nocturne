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
