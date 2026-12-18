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
	// Fail the first completion transaction only. Sequence increments survive rollback.
	if _, err = pool.Exec(`CREATE SEQUENCE test_preview_sequence;
 CREATE FUNCTION reject_completion() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF nextval('test_preview_sequence')=1 THEN RAISE EXCEPTION 'transient failure'; END IF;
  RETURN OLD;
 END $$;
 CREATE TRIGGER reject_completion BEFORE DELETE ON preview_jobs FOR EACH ROW EXECUTE FUNCTION reject_completion()`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("DROP TRIGGER reject_completion ON preview_jobs;DROP FUNCTION reject_completion();DROP SEQUENCE test_preview_sequence")

	if err = w.Pause(ctx, false); err != nil {
		t.Fatal(err)
	}
	wait(false)
	var attempts int
	if err = pool.QueryRow("SELECT last_value FROM test_preview_sequence").Scan(&attempts); err != nil || attempts < 2 {
		t.Fatal("missing completion retry", attempts, err)
	}
	var ready bool
	if err = pool.QueryRow("SELECT EXISTS(SELECT FROM preview_ready WHERE scene_id=$1) AND NOT EXISTS(SELECT FROM preview_jobs WHERE scene_id=$1)", id).Scan(&ready); err != nil || !ready {
		t.Fatal("inconsistent preview state", err)
	}
	// An acknowledgement outage can outlast all local retries. Orphaned
	// reservations must also be freed while the queue is manually paused.
	if err = w.Pause(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec("INSERT INTO preview_jobs(scene_id,running,claim,lease_until) VALUES($1,true,gen_random_uuid(),now()-interval '1 minute')", id); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		var free bool
		if err = pool.QueryRow("SELECT NOT running AND claim IS NULL FROM preview_jobs WHERE scene_id=$1", id).Scan(&free); err != nil {
			t.Fatal(err)
		}
		if free {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("orphaned reservation not released")
}

// Cache cleanup may remove a sheet while background generation is paused.
// The SQL filter must eventually reflect that without visiting any media path.
func TestPreviewInventory(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable database")
	}
	pool, err := db.Open(config.Config{DSN: dsn, Admin: "admin", Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var id int64
	if err = pool.QueryRow("INSERT INTO scenes(title,path,duration_seconds,manual) VALUES('inventory','/media/inventory.mp4',12,true) RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("DELETE FROM scenes WHERE id=$1", id)
	if _, err = pool.Exec("INSERT INTO preview_ready VALUES($1,'missing','/media/inventory.mp4');UPDATE preview_control SET paused=true", id); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("UPDATE preview_control SET paused=false")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cache := t.TempDir()
	root := t.TempDir()
	trickplay.Start(ctx, pool, root, cache, nil, 1, false)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		var missing bool
		if err = pool.QueryRow("SELECT NOT EXISTS(SELECT FROM preview_ready WHERE scene_id=$1)", id).Scan(&missing); err != nil {
			t.Fatal(err)
		}
		if missing {
			cancel()
			for _, ext := range []string{".vtt", ".webp"} {
				if err := os.WriteFile(cache+"/missing"+ext, []byte("restored"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// A second pass must find the cache even with the media mount offline.
			retry, stop := context.WithCancel(t.Context())
			defer stop()
			trickplay.Start(retry, pool, root, cache, nil, 1, false)
			for time.Now().Before(end) {
				var ready bool
				if err = pool.QueryRow(`SELECT EXISTS(SELECT FROM preview_ready WHERE scene_id=$1 AND cache_key='missing')
 AND NOT EXISTS(SELECT FROM preview_inventory WHERE scene_id=$1)`, id).Scan(&ready); err != nil {
					t.Fatal(err)
				}
				if ready {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("restored cache not rediscovered")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("missing cache entry still advertised")
}
