package api

import (
	"context"
	"database/sql"
	"github.com/go-chi/chi/v5"
	"log"
	"net/http"
	"nocturne/internal/auth"
	"nocturne/internal/imaging"
	"nocturne/internal/scanner"
	"os"
	"strings"
)

func (s *server) adminRoutes(r chi.Router) {
	r.Group(func(a chi.Router) {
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
				next.ServeHTTP(w, r)
			})
		})
		s.operationRoutes(a)
		a.Get("/api/admin/issues", func(w http.ResponseWriter, r *http.Request) {
			jsonRow(w, r, s.db, `SELECT json_build_object('issues',coalesce(json_agg(i),'[]')) FROM (SELECT instance_id,movie_id,event,path,reason,seen_at,NULL::bigint delivery_id,NULL::bigint file_id,NULL::int attempts FROM media_issues
 UNION ALL SELECT instance_id,movie_id,event,coalesce(failure_path,''),coalesce(failure_reason,'upstream'),coalesce(failed_at,received_at),id,file_id,attempts
 FROM webhook_inbox WHERE failed ORDER BY seen_at DESC,delivery_id DESC LIMIT 500) i`)
		})
		a.Get("/api/admin/users", func(w http.ResponseWriter, r *http.Request) {
			jsonRow(w, r, s.db, `SELECT json_build_object('users',(SELECT json_agg(a) FROM
 (SELECT id,username,role,enabled,max_mbps,mobile_mbps,max_height,max_transcodes,output_codec,whitelist_enabled AS whitelist,totp_secret IS NOT NULL AS mfa,
 ARRAY(SELECT tag_id FROM user_tag_rules WHERE user_id=u.id AND policy='allow') AS allowed,
 ARRAY(SELECT tag_id FROM user_tag_rules WHERE user_id=u.id AND policy='deny') AS blocked
 FROM users u ORDER BY lower(username)) a),
 'tags',coalesce((SELECT json_agg(t) FROM (SELECT id,name,source FROM tags WHERE source IN ('stashdb','local') ORDER BY lower(name)) t),'[]'))`)
		})
		a.Post("/api/admin/users", s.saveUser)
		a.Get("/api/admin/system", func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			busy := s.maintenance
			s.mu.Unlock()
			respond(w, 200, obj{"operations": s.operations(r.Context()), "nvenc": s.streams.GPU(), "streams": s.streams.Status(), "maintenance": busy, "require_all": s.requireAll, "require_admins": s.requireAdmins})
		})
		a.Post("/api/admin/cache", func(w http.ResponseWriter, r *http.Request) {
			s.streams.Clear()
			w.WriteHeader(204)
		})
		a.Post("/api/admin/previews", func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.maintenance {
				w.WriteHeader(409)
				return
			}
			s.maintenance = true
			go func() {
				defer func() { s.mu.Lock(); s.maintenance = false; s.mu.Unlock() }()
				if e := s.repair(s.ctx, "/media", imaging.Cache{Dir: "/appdata/cache/images", Budget: s.budget}); e != nil {
					log.Print("preview maintenance failed")
				}
			}()
			w.WriteHeader(202)
		})
	})
}

func (s *server) saveUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID                       int64
		Username, Role, Password string
		Enabled, Whitelist       *bool
		Allowed, Blocked         []int64
		Mbps                     *int    `json:"max_mbps"`
		Mobile                   *int    `json:"mobile_mbps"`
		Height                   *int    `json:"max_height"`
		Streams                  *int    `json:"max_transcodes"`
		Codec                    *string `json:"output_codec"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, e := s.current(r)
	if e != nil || u.Role != "admin" {
		w.WriteHeader(403)
		return
	}
	if in.ID < 0 || in.Enabled == nil || in.Whitelist == nil || in.Allowed == nil || in.Blocked == nil || in.Role != "admin" && in.Role != "user" || in.ID == 0 && (strings.TrimSpace(in.Username) != in.Username || in.Username == "" || len(in.Username) > 64) || len(in.Allowed) > 0 && !*in.Whitelist {
		w.WriteHeader(400)
		return
	}
	if in.ID == u.ID && (!*in.Enabled || in.Role != "admin") {
		w.WriteHeader(409)
		return
	}
	var hash string
	if in.Password != "" || in.ID == 0 {
		if len(in.Password) < 16 || len(in.Password) > 256 {
			w.WriteHeader(400)
			return
		}
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			w.WriteHeader(429)
			return
		}
		hash = auth.Hash(in.Password)
	}
	ctx := r.Context()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback()
	// Serialize changes to admin roles and revalidate the acting account under lock.
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(4684263)"); e != nil {
		w.WriteHeader(503)
		return
	}
	var actor int64
	c, _ := r.Cookie(cookieName)
	if tx.QueryRowContext(ctx, "SELECT id FROM users JOIN sessions ON id=user_id WHERE id=$1 AND role='admin' AND enabled AND digest=$2 AND expires_at>now() FOR UPDATE OF users", u.ID, digest(c.Value)).Scan(&actor) != nil {
		w.WriteHeader(403)
		return
	}
	revoked := false
	if in.ID == 0 {
		e = tx.QueryRowContext(ctx, "INSERT INTO users(username,password_hash,role,enabled,whitelist_enabled) VALUES($1,$2,$3,$4,$5) RETURNING id", in.Username, hash, in.Role, *in.Enabled, *in.Whitelist).Scan(&in.ID)
	} else {
		var role string
		e = tx.QueryRowContext(ctx, "SELECT role FROM users WHERE id=$1 FOR UPDATE", in.ID).Scan(&role)
		if e == sql.ErrNoRows {
			w.WriteHeader(404)
			return
		}
		if e == nil {
			_, e = tx.ExecContext(ctx, `UPDATE users SET enabled=$2,role=$3,whitelist_enabled=$4,password_hash=coalesce(nullif($5,''),password_hash) WHERE id=$1`, in.ID, *in.Enabled, in.Role, *in.Whitelist, hash)
		}
		if e == nil && (role != in.Role || !*in.Enabled || hash != "") {
			revoked = true
			_, e = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=$1", in.ID)
		}
		if e == nil {
			_, e = tx.ExecContext(ctx, "DELETE FROM user_tag_rules WHERE user_id=$1", in.ID)
		}
	}
	if e != nil {
		w.WriteHeader(409)
		return
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET max_mbps=coalesce($2,max_mbps),mobile_mbps=coalesce($3,mobile_mbps),max_height=coalesce($4,max_height),max_transcodes=coalesce($5,max_transcodes),output_codec=coalesce($6,output_codec)
 WHERE id=$1 AND (max_mbps,mobile_mbps,max_height,max_transcodes,output_codec) IS DISTINCT FROM (coalesce($2,max_mbps),coalesce($3,mobile_mbps),coalesce($4,max_height),coalesce($5,max_transcodes),coalesce($6,output_codec))`, in.ID, in.Mbps, in.Mobile, in.Height, in.Streams, in.Codec)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	changed, _ := res.RowsAffected()
	for policy, ids := range map[string][]int64{"allow": in.Allowed, "deny": in.Blocked} {
		for _, id := range ids {
			res, err := tx.ExecContext(ctx, "INSERT INTO user_tag_rules SELECT $1,id,$3 FROM tags WHERE source IN ('stashdb','local') AND id=$2", in.ID, id, policy)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				w.WriteHeader(400)
				return
			}
		}
	}
	if tx.Commit() != nil {
		w.WriteHeader(503)
		return
	}
	if (revoked || changed > 0) && s.streams != nil {
		s.streams.StopOwner(in.ID)
	} else {
		s.recheckStreams(in.ID, 0)
	}
	log.Printf("audit actor=%d updated_user=%d ip=%s", u.ID, in.ID, s.clientIP(r))
	w.WriteHeader(204)
}

func (s *server) repair(ctx context.Context, root string, cache imaging.Cache) error {
	if _, e := s.db.ExecContext(ctx, `INSERT INTO preview_jobs(scene_id) SELECT id FROM scenes WHERE NOT photo_only
 ON CONFLICT(scene_id) DO UPDATE SET failed=false WHERE preview_jobs.failed`); e != nil {
		return e
	}
	photos, e := s.db.QueryContext(ctx, "SELECT id,path,coalesce(thumbnail_webp_path,''),coalesce(fingerprint,'') FROM pictures")
	if e != nil {
		return e
	}
	defer photos.Close()
	for photos.Next() {
		var id int64
		var path, thumb, fingerprint string
		if e = photos.Scan(&id, &path, &thumb, &fingerprint); e != nil {
			return e
		}
		if imageKey.MatchString(thumb) {
			if f, err := os.OpenInRoot(cache.Dir, thumb); err == nil {
				f.Close()
				continue
			}
		}
		file, err := scanner.VerifiedImage(root, path, fingerprint)
		if err != nil {
			log.Printf("cannot open picture %d", id)
			continue
		}
		name, err := cache.Thumbnail(ctx, file, path)
		file.Close()
		if err != nil {
			log.Printf("cannot convert picture %d", id)
			continue
		}
		if _, err = s.db.ExecContext(ctx, "UPDATE pictures SET thumbnail_webp_path=$1 WHERE id=$2 AND path=$3 AND coalesce(thumbnail_webp_path,'')=$4 AND fingerprint=$5", name, id, path, thumb, fingerprint); err != nil {
			return err
		}
	}
	return photos.Err()
}
