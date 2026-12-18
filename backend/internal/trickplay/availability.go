package trickplay

import (
	"context"
	"log"
	"time"
)

// Inventory the pre-migration cache once, including while generation is paused.
// Subsequent passes only stat media whose version is still unknown. Imports
// invalidate changed probes and successful jobs publish the new version.
func (w *Worker) inventory(ctx context.Context) {
	for ctx.Err() == nil {
		err := w.reconcile(ctx)
		delay := 30 * time.Minute
		if err != nil {
			delay = time.Minute
			if ctx.Err() == nil {
				log.Print("preview inventory failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func (w *Worker) reconcile(ctx context.Context) error {
	var last int64
	for {
		rows, err := w.db.QueryContext(ctx, `SELECT s.id,s.path,coalesce(r.cache_key,i.cache_key,''),r.scene_id IS NOT NULL
   FROM scenes s LEFT JOIN preview_ready r ON r.scene_id=s.id AND r.path=s.path
   LEFT JOIN preview_inventory i ON i.scene_id=s.id
   WHERE s.id>$1 AND NOT s.photo_only AND (r.scene_id IS NOT NULL OR i.scene_id IS NOT NULL)
   ORDER BY s.id LIMIT 200`, last)
		if err != nil {
			return err
		}
		type entry struct {
			id        int64
			path, key string
			ready     bool
		}
		var batch []entry
		for rows.Next() {
			var e entry
			if err = rows.Scan(&e.id, &e.path, &e.key, &e.ready); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, e)
		}
		rows.Close()
		if err = rows.Err(); err != nil || len(batch) == 0 {
			return err
		}
		for _, e := range batch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			last = e.id
			key := e.key
			if key == "" {
				key = w.sourceKey(e.id, e.path)
				if key == "" {
					continue
				}
			}
			complete := w.complete(key)
			switch {
			case e.ready && !complete:
				_, err = w.db.ExecContext(ctx, `WITH missing AS (
 DELETE FROM preview_ready WHERE scene_id=$1 AND cache_key=$2 AND path=$3 RETURNING scene_id,cache_key)
 INSERT INTO preview_inventory(scene_id,cache_key) SELECT * FROM missing
 ON CONFLICT(scene_id) DO UPDATE SET cache_key=excluded.cache_key`, e.id, key, e.path)
			case !e.ready && complete:
				_, err = w.db.ExecContext(ctx, `WITH checked AS (
 DELETE FROM preview_inventory WHERE scene_id=$1 AND (cache_key IS NULL OR cache_key=$2) RETURNING scene_id)
 INSERT INTO preview_ready SELECT s.id,$2,s.path FROM checked c JOIN scenes s ON s.id=c.scene_id WHERE s.path=$3
 ON CONFLICT DO NOTHING`, e.id, key, e.path)
			case e.key == "":
				_, err = w.db.ExecContext(ctx, "UPDATE preview_inventory SET cache_key=$2 WHERE scene_id=$1 AND cache_key IS NULL", e.id, key)
			}
			if err != nil {
				return err
			}
		}
	}
}
