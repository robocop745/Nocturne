package whisparr

import (
	"context"
	"nocturne/internal/scanner"
	"time"
)

type PhotoStatus struct {
	Running   bool       `json:"running"`
	Processed int        `json:"processed"`
	Total     int        `json:"total"`
	Failed    int        `json:"failed"`
	Finished  *time.Time `json:"finished,omitempty"`
}

func (w *Worker) PhotoStatus() PhotoStatus { w.mu.Lock(); defer w.mu.Unlock(); return w.photos }

// Use the same admission lock as imports so path changes cannot race reconciliation.
func (w *Worker) StartPhotos() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state.Running {
		return false
	}
	w.photos = PhotoStatus{Running: true}
	w.state.Running = true
	go w.drain(job{event: "Photos"})
	return true
}
func (w *Worker) scanPhotos(ctx context.Context) {
	var status PhotoStatus
	defer func() {
		end := time.Now().UTC()
		status.Finished = &end
		status.Running = false
		w.mu.Lock()
		w.photos = status
		w.mu.Unlock()
	}()
	library, e := w.LibraryPath(ctx)
	if e != nil {
		status.Failed++
		return
	}
	rows, e := w.DB.QueryContext(ctx, `SELECT id,instance_id,whisparr_id,path,has_pictures FROM scenes
 WHERE instance_id IS NOT NULL AND NOT photo_only AND starts_with(path,$1) ORDER BY id`, library+"/")
	if e != nil {
		status.Failed++
		return
	}
	defer rows.Close()
	type source struct {
		id, instance, movie int64
		path                string
		pictures            bool
	}
	var items []source
	for rows.Next() {
		var s source
		if rows.Scan(&s.id, &s.instance, &s.movie, &s.path, &s.pictures) != nil {
			status.Failed++
			return
		}
		items = append(items, s)
	}
	if rows.Err() != nil {
		status.Failed++
		return
	}
	status.Total = len(items)
	status.Running = true
	for _, s := range items {
		if ctx.Err() != nil {
			status.Failed++
			return
		}
		var previous map[string]scanner.Picture
		if s.pictures {
			previous = w.previousPictures(ctx, s.id)
		}
		info, err := scanner.Photos(ctx, w.Root, s.path, w.Cache, previous)
		if err == nil && (s.pictures || len(info.Pictures)+len(info.Issues) > 0) {
			err = w.replacePhotos(ctx, s.id, s.instance, s.movie, s.path, info)
			if err == nil && w.Changed != nil {
				w.Changed()
			}
		} else if err == nil {
			_, err = w.DB.ExecContext(ctx, "DELETE FROM media_issues WHERE instance_id=$1 AND movie_id=$2 AND event='Photo'", s.instance, s.movie)
		}
		if err != nil {
			reason := "read"
			if f, ok := err.(scanner.Failure); ok {
				reason = f.Reason
			}
			w.Report(ctx, s.instance, s.movie, "Photo", s.path, reason)
			status.Failed++
		} else if len(info.Issues) > 0 {
			status.Failed++
		}
		status.Processed++
		w.mu.Lock()
		w.photos = status
		w.mu.Unlock()
	}
}
func (w *Worker) replacePhotos(ctx context.Context, id, instance, movie int64, path string, info scanner.Info) error {
	tx, e := w.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		if e == nil {
			_, e = tx.ExecContext(ctx, q, args...)
		}
	}
	key := func(q string, args ...any) int64 {
		var k int64
		if e == nil {
			e = tx.QueryRowContext(ctx, q, args...).Scan(&k)
		}
		return k
	}
	exec("SELECT pg_advisory_xact_lock(706027)")
	key("SELECT id FROM scenes WHERE id=$1 AND path=$2 AND instance_id=$3 AND whisparr_id=$4 FOR UPDATE", id, path, instance, movie)
	savePhotos(exec, key, id, instance, movie, info)
	if e != nil {
		return e
	}
	return tx.Commit()
}

// Cache misses (including an unavailable cache lookup) fall back to probing the image.
func (w *Worker) previousPictures(ctx context.Context, id int64) map[string]scanner.Picture {
	rows, e := w.DB.QueryContext(ctx, `SELECT p.path,p.fingerprint,p.width,p.height,p.thumbnail_webp_path
 FROM picture_sets ps JOIN pictures p ON ps.id=p.set_id WHERE ps.scene_id=$1 AND NOT ps.manual AND p.fingerprint IS NOT NULL`, id)
	if e != nil {
		return nil
	}
	defer rows.Close()
	result := map[string]scanner.Picture{}
	for rows.Next() {
		var p scanner.Picture
		if rows.Scan(&p.Path, &p.Fingerprint, &p.Width, &p.Height, &p.Thumbnail) == nil {
			result[p.Path] = p
		}
	}
	return result
}
