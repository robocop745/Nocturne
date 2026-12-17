package trickplay

import (
	"context"
	"log"
	"time"
)

// Inventory the pre-migration cache once, including while generation is paused.
// Subsequent passes check only the cache, never spin up the media disks. Imports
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
		rows, err := w.db.QueryContext(ctx, `SELECT s.id,s.path,coalesce(r.cache_key,'')
   FROM scenes s LEFT JOIN preview_ready r ON r.scene_id=s.id AND r.path=s.path
   WHERE s.id>$1 AND NOT s.photo_only AND (r.scene_id IS NOT NULL OR EXISTS (SELECT FROM preview_inventory WHERE scene_id=s.id))
   ORDER BY s.id LIMIT 200`, last)
		if err != nil {
			return err
		}
		type entry struct {
			id        int64
			path, key string
		}
		var batch []entry
		for rows.Next() {
			var e entry
			if err = rows.Scan(&e.id, &e.path, &e.key); err != nil {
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
			if e.key == "" {
				key := w.availableKey(e.id, e.path)
				_, err = w.db.ExecContext(ctx, `WITH checked AS (DELETE FROM preview_inventory WHERE scene_id=$1 RETURNING scene_id)
     INSERT INTO preview_ready SELECT s.id,$2,s.path FROM checked c JOIN scenes s ON s.id=c.scene_id WHERE s.path=$3 AND $2<>'' ON CONFLICT DO NOTHING`, e.id, key, e.path)
			} else if !w.complete(e.key) {
				_, err = w.db.ExecContext(ctx, "DELETE FROM preview_ready WHERE scene_id=$1 AND cache_key=$2", e.id, e.key)
			}
			if err != nil {
				return err
			}
		}
	}
}
