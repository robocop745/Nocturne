package api

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var playbackID = regexp.MustCompile("^[0-9a-f]{32}$")

func (s *server) writeRoutes(router chi.Router) {
	reindex := func(w http.ResponseWriter, r *http.Request) {
		u, e := s.current(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		if u.Role != "admin" {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" {
			respond(w, 200, s.index.Status())
			return
		}
		if !s.index.StartReindex(s.ctx) {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(202)
	}
	router.Post("/api/admin/search/reindex", reindex)
	router.Get("/api/admin/search/status", reindex)
	for _, action := range []string{"tags", "interaction"} {
		router.Post("/api/scenes/{id}/"+action, func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			u, e := s.current(r)
			if e != nil {
				w.WriteHeader(401)
				return
			}
			id, e := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
			if e != nil || id <= 0 {
				w.WriteHeader(404)
				return
			}
			tx, e := s.db.BeginTx(ctx, nil)
			if e != nil {
				w.WriteHeader(503)
				return
			}
			defer tx.Rollback()
			var duration float64
			if tx.QueryRowContext(ctx, "SELECT coalesce(duration_seconds,0) FROM scenes WHERE id=$1 AND visible_scene($2,id) FOR UPDATE", id, u.ID).Scan(&duration) != nil {
				w.WriteHeader(404)
				return
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if action == "tags" {
				var in struct{ Name string }
				if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
					w.WriteHeader(400)
					return
				}
				name := strings.TrimSpace(in.Name)
				if name == "" || utf8.RuneCountInString(name) > 64 {
					w.WriteHeader(400)
					return
				}
				var tag int64
				e = tx.QueryRowContext(ctx, `INSERT INTO tags(name,source,owner_id) VALUES($1,'custom',$2)
 ON CONFLICT(owner_id,lower(name)) WHERE owner_id IS NOT NULL DO UPDATE SET name=tags.name RETURNING id,name`, name, u.ID).Scan(&tag, &name)
				if e == nil {
					_, e = tx.ExecContext(ctx, "INSERT INTO scene_tags VALUES($1,$2) ON CONFLICT DO NOTHING", id, tag)
				}
				if e != nil || tx.Commit() != nil {
					w.WriteHeader(503)
					return
				}
				s.index.Changed()
				respond(w, 201, obj{"id": tag, "name": name, "source": "custom"})
				return
			}
			var in struct {
				Favorite   *bool
				Rating     json.RawMessage
				Progress   *float64 `json:"progress_seconds"`
				Ended      bool
				PlaybackID string `json:"playback_id"`
			}
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || (in.Favorite == nil && in.Rating == nil && in.Progress == nil) || (in.Ended && in.Progress == nil) {
				w.WriteHeader(400)
				return
			}
			var rating *int
			if in.Rating != nil && (json.Unmarshal(in.Rating, &rating) != nil || rating != nil && (*rating < 1 || *rating > 5)) {
				w.WriteHeader(400)
				return
			}
			if in.Progress != nil {
				if *in.Progress < 0 || *in.Progress > 999999999 {
					w.WriteHeader(400)
					return
				}
				if in.Ended {
					*in.Progress = 0
				} else if duration > 0 {
					*in.Progress = min(*in.Progress, duration)
				}
			}
			// Legacy clients omit the key. New clients reuse one ID for all
			// retries, including a lost response after a successful commit.
			if in.PlaybackID != "" {
				if !in.Ended || !playbackID.MatchString(in.PlaybackID) || in.Favorite != nil || in.Rating != nil {
					w.WriteHeader(400)
					return
				}
				res, err := tx.ExecContext(ctx, "INSERT INTO playback_completions(user_id,scene_id,playback_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", u.ID, id, in.PlaybackID)
				if err != nil {
					w.WriteHeader(503)
					return
				}
				if n, _ := res.RowsAffected(); n == 0 {
					w.WriteHeader(204)
					return
				}
			}
			_, e = tx.ExecContext(ctx, `INSERT INTO user_scene_interactions AS i(user_id,scene_id,favorite,rating,progress_seconds,watch_count)
 VALUES($1,$2,coalesce($3::boolean,false),$4,coalesce($5::numeric,0),$6::boolean::int)
 ON CONFLICT(user_id,scene_id) DO UPDATE SET favorite=coalesce($3,i.favorite),rating=CASE WHEN $7 THEN excluded.rating ELSE i.rating END,
 progress_seconds=coalesce($5,i.progress_seconds),watch_count=i.watch_count+excluded.watch_count,updated_at=now()`, u.ID, id, in.Favorite, rating, in.Progress, in.Ended, in.Rating != nil)
			if e != nil || tx.Commit() != nil {
				w.WriteHeader(503)
				return
			}
			if in.Progress != nil && !in.Ended {
				s.previews.Playback()
			}
			w.WriteHeader(204)
		})
	}
}
