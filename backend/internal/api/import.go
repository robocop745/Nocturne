package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/url"
	"nocturne/internal/crypto"
	"nocturne/internal/imaging"
	"nocturne/internal/scanner"
	"nocturne/internal/whisparr"

	"path/filepath"
	"strconv"
	"strings"
)

func (s *server) current(r *http.Request) (user, error) {
	var u user
	c, e := r.Cookie(cookieName)
	if e != nil {
		return u, e
	}
	e = s.db.QueryRowContext(r.Context(), `WITH touched AS (
 UPDATE sessions SET last_seen=now() WHERE digest=$1 AND last_seen<now()-interval '30 seconds')
 SELECT id,username,role,totp_secret IS NOT NULL,language FROM sessions JOIN users ON user_id=id WHERE enabled AND digest=$1 AND expires_at>now()`, digest(c.Value)).Scan(&u.ID, &u.Name, &u.Role, &u.MFA, &u.Language)
	u.Enroll = s.required(u)
	if u.Enroll {
		switch r.URL.Path {
		case "/api/auth/me", "/api/auth/setup", "/api/auth/activate":
		default:
			return user{}, sql.ErrNoRows
		}
	}
	return u, e
}
func (s *server) registerImport(router chi.Router, vault *crypto.Vault) {

	worker := &whisparr.Worker{Preview: func(id int64) { s.previews.Queue(id, false) }, Changed: s.index.Changed, Recheck: func(scene int64) { s.recheckStreams(0, scene) }, DB: s.db, Vault: vault, Root: "/media", Cache: imaging.Cache{Dir: "/appdata/cache/images", Budget: s.budget}}
	if vault != nil {
		worker.Recover(s.ctx)
	}
	s.importRoutes(router, worker)
	s.photoRoutes(router, worker)
}
func (s *server) importRoutes(router chi.Router, worker *whisparr.Worker) {
	s.importer = worker
	router.Route("/api/admin/whisparr", func(a chi.Router) {
		a.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u, e := s.current(r)
				if e != nil {
					w.WriteHeader(401)
					return
				}
				if u.Role != "admin" {
					w.WriteHeader(403)
					return
				}
				if worker.Vault == nil {
					http.Error(w, "configure ENCRYPTION_KEY", 503)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		a.Get("/", func(w http.ResponseWriter, r *http.Request) {
			rows, e := s.db.QueryContext(r.Context(), "SELECT id,url,mappings FROM whisparr_instances ORDER BY id")
			if e != nil {
				w.WriteHeader(503)
				return
			}
			defer rows.Close()
			list := []whisparr.Instance{}
			for rows.Next() {
				var i whisparr.Instance
				var b []byte
				if rows.Scan(&i.ID, &i.URL, &b) != nil || json.Unmarshal(b, &i.Mappings) != nil {
					w.WriteHeader(500)
					return
				}
				list = append(list, i)
			}
			if rows.Err() != nil {
				w.WriteHeader(503)
				return
			}
			respond(w, 200, list)
		})
		a.Get("/status", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, worker.Status()) })
		handle := func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			var in struct {
				whisparr.Instance
				APIKey string `json:"api_key"`
			}
			if r.Method == "DELETE" {
				in.ID, _ = strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
			}
			if in.ID == 0 && json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			if r.Method == "DELETE" {
				if in.ID <= 0 {
					w.WriteHeader(400)
					return
				}
				if worker.Status().Running {
					w.WriteHeader(409)
					return
				}
				result, e := s.db.ExecContext(ctx, `WITH cleared AS (DELETE FROM media_issues WHERE instance_id=$1), detached AS (UPDATE scenes SET instance_id=NULL,whisparr_id=NULL,file_id=NULL WHERE manual AND instance_id=$1) DELETE FROM whisparr_instances WHERE id=$1`, in.ID)
				if e != nil {
					w.WriteHeader(503)
					return
				}
				if n, _ := result.RowsAffected(); n == 0 {
					w.WriteHeader(404)
					return
				}
				s.recheckStreams(0, 0)
				w.WriteHeader(204)
				return
			}
			if in.ID > 0 {
				old, e := worker.Instance(ctx, in.ID)
				if e != nil {
					w.WriteHeader(404)
					return
				}
				if strings.HasSuffix(r.URL.Path, "/sync") {
					if !worker.Start(in.ID, 0, 0, "") {
						w.WriteHeader(409)
						return
					}
					w.WriteHeader(202)
					return
				}
				if in.URL == "" {
					in.URL = old.URL
				}
				if in.Mappings == nil {
					in.Mappings = old.Mappings
				}
				if in.APIKey == "" && in.URL == old.URL {
					in.APIKey = old.Key
				}
			}
			if strings.HasSuffix(r.URL.Path, "/sync") || r.Method == "PUT" && in.ID <= 0 {
				w.WriteHeader(400)
				return
			}
			in.URL = strings.TrimRight(in.URL, "/")
			u, e := url.Parse(in.URL)
			if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(in.APIKey) == "" {
				w.WriteHeader(400)
				return
			}
			for _, m := range in.Mappings {
				to := filepath.Clean(m.To)
				if !filepath.IsAbs(m.From) || (to != "/media" && !strings.HasPrefix(to, "/media/")) {
					w.WriteHeader(400)
					return
				}
			}
			in.Key = in.APIKey
			if e = in.Test(ctx); e != nil {
				w.WriteHeader(502)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/test") {
				w.WriteHeader(204)
				return
			}
			if in.Mappings == nil {
				in.Mappings = []scanner.Mapping{}
			}
			mappings, _ := json.Marshal(in.Mappings)
			if r.Method == "PUT" {
				if worker.Status().Running {
					w.WriteHeader(409)
					return
				}
				_, e = s.db.ExecContext(ctx, "UPDATE whisparr_instances SET url=$1,api_key_encrypted=$2,mappings=$3 WHERE id=$4", in.URL, worker.Vault.Seal(in.ID, in.Key), string(mappings), in.ID)
				if e != nil {
					w.WriteHeader(409)
					return
				}
				respond(w, 200, in.Instance)
				return
			}
			token := rand.Text()
			if e = s.db.QueryRowContext(ctx, "SELECT nextval(pg_get_serial_sequence('whisparr_instances','id'))").Scan(&in.ID); e != nil {
				w.WriteHeader(503)
				return
			}
			_, e = s.db.ExecContext(ctx, "INSERT INTO whisparr_instances(id,url,api_key_encrypted,mappings,webhook_digest) VALUES($1,$2,$3,$4,$5)", in.ID, in.URL, worker.Vault.Seal(in.ID, in.Key), string(mappings), digest(token))
			if e != nil {
				w.WriteHeader(409)
				return
			}
			respond(w, 201, map[string]any{"instance": in.Instance, "webhook_token": token})
		}
		a.Post("/", handle)
		a.Put("/", handle)
		a.Delete("/", handle)
		a.Post("/test", handle)
		a.Post("/sync", handle)
		a.Post("/scan", func(w http.ResponseWriter, r *http.Request) {
			rows, e := s.db.QueryContext(r.Context(), "SELECT id FROM whisparr_instances ORDER BY id")
			if e != nil {
				w.WriteHeader(503)
				return
			}
			defer rows.Close()
			var ids []int64
			for rows.Next() {
				var id int64
				if rows.Scan(&id) != nil {
					w.WriteHeader(503)
					return
				}
				ids = append(ids, id)
			}
			if rows.Err() != nil {
				w.WriteHeader(503)
				return
			}
			if len(ids) == 0 {
				w.WriteHeader(422)
				return
			}
			if !worker.Scan(ids) {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(202)
		})
		a.Post("/rotate", func(w http.ResponseWriter, r *http.Request) {
			var in struct{ ID int64 }
			if !decode(w, r, &in) {
				return
			}
			token := rand.Text()
			res, e := s.db.ExecContext(r.Context(), "UPDATE whisparr_instances SET webhook_digest=$1 WHERE id=$2", digest(token), in.ID)
			if e != nil {
				w.WriteHeader(503)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				w.WriteHeader(404)
				return
			}
			respond(w, 200, obj{"webhook_token": token})
		})
	})
	router.Post("/api/webhooks/whisparr", func(w http.ResponseWriter, r *http.Request) {
		var id int64
		token := r.Header.Get("X-Webhook-Token")
		if token == "" || s.db.QueryRowContext(r.Context(), "SELECT id FROM whisparr_instances WHERE webhook_digest=$1", digest(token)).Scan(&id) != nil {
			w.WriteHeader(401)
			return
		}
		if worker.Vault == nil {
			w.WriteHeader(503)
			return
		}
		var event struct {
			EventType        string
			DeleteReason     json.RawMessage
			Movie, MovieFile struct{ ID int64 }
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&event) != nil {
			worker.Report(r.Context(), id, 0, "Webhook", "", "payload")
			w.WriteHeader(400)
			return
		}
		switch event.EventType {
		case "Test":
			w.WriteHeader(204)
			return
		case "Download", "Rename", "MovieFileDelete":
		default:
			worker.Report(r.Context(), id, 0, "Webhook", "", "payload")
			w.WriteHeader(400)
			return
		}
		if event.Movie.ID <= 0 || event.MovieFile.ID < 0 {
			worker.Report(r.Context(), id, 0, "Webhook", "", "payload")
			w.WriteHeader(400)
			return
		}
		// Upgrade deletes precede the replacement download. Preserve the scene ID.
		if event.EventType == "MovieFileDelete" && (strings.EqualFold(string(event.DeleteReason), `"upgrade"`) || string(event.DeleteReason) == "2") {
			w.WriteHeader(204)
			return
		}
		if !worker.Accept(r.Context(), id, event.Movie.ID, event.MovieFile.ID, event.EventType) {
			worker.Report(r.Context(), id, event.Movie.ID, event.EventType, "", "queue")
			w.Header().Set("Retry-After", "10")
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(202)
	})
}
