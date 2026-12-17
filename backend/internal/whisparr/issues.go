package whisparr

import (
	"context"
	"io/fs"
	"log"
	"nocturne/internal/scanner"
	"os"
	"path/filepath"
	"strings"
)

func displayPath(path string) string {
	path = strings.ToValidUTF8(strings.ReplaceAll(path, "\x00", "�"), "�")
	if len(path) > 1800 {
		return strings.ToValidUTF8(path[:1800], "�") + "…"
	}
	return path
}

// Persist only controlled reasons. Upstream errors can include credentials or URLs.
func (w *Worker) Report(ctx context.Context, instance, movie int64, event, path, reason string) {
	path = displayPath(path)
	_, err := w.DB.ExecContext(ctx, `INSERT INTO media_issues(instance_id,movie_id,event,path,reason) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(instance_id,movie_id,event,path) DO UPDATE SET reason=excluded.reason,seen_at=now()`, instance, movie, event, path, reason)
	if err != nil {
		log.Print("cannot record media issue")
	}
}
func (w *Worker) resolve(ctx context.Context, instance, movie int64) {
	if _, err := w.DB.ExecContext(ctx, "DELETE FROM media_issues WHERE instance_id=$1 AND movie_id=$2", instance, movie); err != nil {
		log.Print("cannot resolve media issue")
	}
}

// Reconcile once after all instances have run, never during a partial webhook.
func (w *Worker) inventory(ctx context.Context) error {
	root, err := os.OpenRoot(w.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	library, err := w.LibraryPath(ctx)
	if err != nil {
		return err
	}
	start, err := libraryDir(root, library)
	if err != nil {
		return err
	}
	rows, err := w.DB.QueryContext(ctx, "SELECT path FROM scenes UNION ALL SELECT path FROM pictures")
	if err != nil {
		return err
	}
	defer rows.Close()
	known := map[string]bool{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		if strings.HasPrefix(path, library+"/") {
			known[path] = true
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	var paths, reasons []string
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM media_issues WHERE instance_id=0"); err != nil {
		return err
	}
	flush := func() error {
		if len(paths) == 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO media_issues(instance_id,movie_id,event,path,reason,seen_at)
 SELECT 0,0,'Inventory',p,r,clock_timestamp() FROM unnest($1::text[],$2::text[]) AS batch(p,r)
 ON CONFLICT DO NOTHING`, paths, reasons)
		paths = paths[:0]
		reasons = reasons[:0]
		return err
	}
	report := func(path, reason string) error {
		paths = append(paths, displayPath(path))
		reasons = append(reasons, reason)
		if len(paths) >= 500 {
			return flush()
		}
		return nil
	}
	err = fs.WalkDir(root.FS(), start, func(name string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		path := filepath.Join("/media", name)
		if walkErr != nil {
			return report(path, "read")
		}
		if known[path] {
			delete(known, path)
			if d.Type().IsRegular() {
				return nil
			}
			// Whisparr can import relative video links that resolve inside /media.
			if d.Type()&fs.ModeSymlink != 0 && (scanner.IsVideo(path) || scanner.IsImage(path)) {
				if target, err := root.Stat(name); err == nil && target.Mode().IsRegular() {
					return nil
				}
			}
			return report(path, "read")
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if scanner.IsVideo(path) || scanner.IsImage(path) {
			return report(path, "unassigned")
		}
		return nil
	})
	if err != nil {
		return err
	}
	for path := range known {
		// WalkDir skips linked directories. Recheck known photo paths inside the mount.
		if scanner.IsImage(path) {
			if st, e := root.Stat(strings.TrimPrefix(path, "/media/")); e == nil && st.Mode().IsRegular() {
				continue
			}
		}
		if err := report(path, "missing"); err != nil {
			return err
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return tx.Commit()
}
