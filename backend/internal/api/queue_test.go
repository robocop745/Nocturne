package api

import (
	"context"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"nocturne/internal/config"
	"nocturne/internal/db"
	"nocturne/internal/trickplay"
)

// Simulate a process exit mid-generation. A pause must survive startup, and
// resuming must reclaim the interrupted row without another library scan.
func TestPreviewRecovery(t *testing.T) {
	dsn, root := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_MEDIA")
	if dsn == "" || root == "" {
		t.Skip("requires disposable database and test media")
	}
	pool, err := db.Open(config.Config{DSN: dsn, Admin: "admin", Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var id int64
	if err = pool.QueryRow("INSERT INTO scenes(title,path,duration_seconds,manual) VALUES('preview','/media/movie.mp4',12,true) RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("DELETE FROM scenes WHERE id=$1", id)
	if _, err = pool.Exec("UPDATE preview_control SET paused=true"); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("UPDATE preview_control SET paused=false")
	if _, err = pool.Exec("INSERT INTO preview_jobs(scene_id,running) VALUES($1,true)", id); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := trickplay.Start(ctx, pool, root, t.TempDir(), nil, 2, false)
	wait := func(paused bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
			state, err := w.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if paused && state.Paused && state.Pending > 0 {
				return
			}
			if !paused && state.Completed > 0 && w.Available(id, "/media/movie.mp4") {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatal("preview recovery timeout", paused)
	}
	wait(true)
	if err = w.Pause(ctx, false); err != nil {
		t.Fatal(err)
	}
	wait(false)
}
