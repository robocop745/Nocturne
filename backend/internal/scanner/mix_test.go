package scanner

import (
	"nocturne/internal/imaging"
	"os"
	"testing"
)

func TestFormats(t *testing.T) {
	if os.Getenv("TEST_FORMATS") == "" {
		t.Skip("requires five sidecar formats")
	}
	m, e := Scan(t.Context(), os.Getenv("TEST_FORMATS"), "/media/movie.mp4", imaging.Cache{Dir: t.TempDir()})
	if e != nil || len(m.Pictures) != 5 {
		t.Fatal(m, e)
	}
}
