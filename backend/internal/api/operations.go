package api

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http"
	"time"
)

func (s *server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		route := chi.RouteContext(r.Context()).RoutePattern()
		if route == "" {
			return
		}
		s.mu.Lock()
		if s.timings == nil {
			s.timings = map[string]int64{}
		}
		s.timings[route] = time.Since(start).Milliseconds()
		s.mu.Unlock()
	})
}
func (s *server) operations(ctx context.Context) obj {
	result := obj{}
	s.mu.Lock()
	times := map[string]int64{}
	for k, v := range s.timings {
		times[k] = v
	}
	s.mu.Unlock()
	result["api_ms"] = times
	if s.importer != nil {
		result["photos"] = s.importer.PhotoStatus()
	}
	if s.previews != nil {
		if status, e := s.previews.Status(ctx); e == nil {
			result["trickplay"] = status
		}
	}
	result["cache"] = s.budget.Stats()
	var scenes, people, posters, portraits, images int64
	if s.db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE nullif(poster,'') IS NULL),
 (SELECT count(*) FROM performers),(SELECT count(*) FROM performers WHERE nullif(image,'') IS NULL),(SELECT count(*) FROM pictures) FROM scenes`).Scan(&scenes, &posters, &people, &portraits, &images) == nil {
		result["database"] = obj{"scenes": scenes, "performers": people, "missing_posters": posters, "missing_portraits": portraits, "images": images, "connections": s.db.Stats().InUse}
	}
	if s.index != nil {
		if counts, e := s.index.Counts(ctx); e == nil {
			result["search"] = counts
		}
	}
	return result
}
func (s *server) operationRoutes(a chi.Router) {
	a.Post("/api/admin/photos", func(w http.ResponseWriter, r *http.Request) {
		if s.importer == nil || !s.importer.StartPhotos() {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(202)
	})
	a.Post("/api/admin/queue", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Paused *bool }
		if !decode(w, r, &in) {
			return
		}
		if in.Paused == nil {
			w.WriteHeader(400)
			return
		}
		if s.previews == nil || s.previews.Pause(r.Context(), *in.Paused) != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	a.Post("/api/admin/retry", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Instance int64 `json:"instance_id"`
			Movie    int64 `json:"movie_id"`
			Delivery int64 `json:"delivery_id"`
			Dismiss  bool  `json:"dismiss"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Instance <= 0 || in.Movie <= 0 || in.Delivery < 0 || (in.Dismiss && in.Delivery == 0) {
			w.WriteHeader(400)
			return
		}
		if in.Dismiss {
			result, err := s.db.ExecContext(r.Context(), "DELETE FROM webhook_inbox WHERE id=$1 AND instance_id=$2 AND movie_id=$3 AND failed", in.Delivery, in.Instance, in.Movie)
			if err != nil {
				w.WriteHeader(503)
				return
			}
			if n, _ := result.RowsAffected(); n != 1 {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(204)
			return
		}
		if s.importer == nil || s.importer.Vault == nil {
			w.WriteHeader(503)
			return
		}
		if in.Delivery > 0 {
			if !s.importer.Retry(r.Context(), in.Instance, in.Movie, in.Delivery) {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(202)
			return
		}
		var exists bool
		if s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT FROM media_issues WHERE instance_id=$1 AND movie_id=$2)", in.Instance, in.Movie).Scan(&exists) != nil || !exists {
			w.WriteHeader(404)
			return
		}
		if !s.importer.Start(in.Instance, in.Movie, 0, "Retry") {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(202)
	})
}
