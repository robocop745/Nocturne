package api

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"nocturne/internal/search"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
)

type mix struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Query string `json:"query"`
}

// Only store filter values. Never persist search results, media links or an access scope.
func mixQuery(raw string) (string, error) {
	p, err := url.ParseQuery(raw)
	if err != nil || len(raw) > 4096 {
		return "", search.Invalid
	}
	p.Del("page")
	for key, vs := range p {
		switch key {
		case "tag", "exclude", "performer", "studio", "height", "year", "include_tags", "exclude_tags", "performers", "studios", "resolution", "release_year":
		case "manual", "q", "tag_mode", "performer_mode", "pictures", "unseen", "favorite", "has_pictures", "unwatched_only", "favorites_only", "missing", "min_year", "max_year", "min_duration", "max_duration", "duration":
			if len(vs) != 1 {
				return "", search.Invalid
			}
		default:
			return "", search.Invalid
		}
		for _, v := range vs {
			if !utf8.ValidString(v) || strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
				return "", search.Invalid
			}
		}
	}
	query := p.Encode()
	if query == "" || len(query) > 4096 {
		return "", search.Invalid
	}
	_, err = search.Parse(p, nil)
	return query, err
}

func (s *server) mixRoutes(router chi.Router) {
	type action func(http.ResponseWriter, *http.Request, int64)
	authenticated := func(next action) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			u, e := s.current(r)
			if e != nil {
				w.WriteHeader(401)
				return
			}
			next(w, r, u.ID)
		}
	}
	router.Get("/api/mixes", authenticated(func(w http.ResponseWriter, r *http.Request, uid int64) {
		jsonRow(w, r, s.db, `SELECT coalesce(json_agg(m ORDER BY id DESC),'[]') FROM (SELECT id,name,query FROM mixes WHERE user_id=$1) m`, uid)
	}))
	router.Post("/api/mixes/delete", authenticated(func(w http.ResponseWriter, r *http.Request, uid int64) {
		var in struct{ ID int64 }
		if !decode(w, r, &in) {
			return
		}
		res, err := s.db.ExecContext(r.Context(), "DELETE FROM mixes WHERE id=$1 AND user_id=$2", in.ID, uid)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(204)
	}))
	router.Post("/api/mixes", authenticated(func(w http.ResponseWriter, r *http.Request, uid int64) {
		var in struct{ Name, Query string }
		if !decode(w, r, &in) {
			return
		}
		m := mix{Name: strings.TrimSpace(in.Name)}
		var e error
		m.Query, e = mixQuery(in.Query)
		if e != nil || m.Name == "" || strings.ContainsRune(m.Name, 0) || utf8.RuneCountInString(m.Name) > 64 {
			w.WriteHeader(400)
			return
		}
		e = s.db.QueryRowContext(r.Context(), "INSERT INTO mixes(user_id,name,query) VALUES($1,$2,$3) ON CONFLICT DO NOTHING RETURNING id", uid, m.Name, m.Query).Scan(&m.ID)
		if errors.Is(e, sql.ErrNoRows) {
			w.WriteHeader(409)
			return
		}
		if e != nil {
			w.WriteHeader(503)
			return
		}
		respond(w, 201, m)
	}))
}
