package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"nocturne/internal/scanner"
	"nocturne/internal/whisparr"
)

func (s *server) curationRoutes(router chi.Router, worker *whisparr.Worker) {
	type handler func(http.ResponseWriter, *http.Request, user)
	guard := func(admin bool, next handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			u, e := s.current(r)
			if e != nil {
				w.WriteHeader(401)
				return
			}
			if admin && u.Role != "admin" {
				w.WriteHeader(403)
				return
			}
			next(w, r, u)
		}
	}
	router.Get("/api/labels", guard(false, func(w http.ResponseWriter, r *http.Request, u user) {
		jsonRow(w, r, s.db, `SELECT coalesce(json_agg(t ORDER BY lower(name)),'[]') FROM
   (SELECT id,name,source FROM tags WHERE owner_id=$1 OR ($2 AND source='local')) t`, u.ID, u.Role == "admin")
	}))
	router.Post("/api/labels", guard(false, s.labels))
	if worker == nil {
		return
	}
	router.Get("/api/admin/library", guard(true, func(w http.ResponseWriter, r *http.Request, u user) {
		path, err := worker.LibraryPath(r.Context())
		if err != nil {
			w.WriteHeader(503)
			return
		}
		respond(w, 200, obj{"path": path})
	}))
	router.Post("/api/admin/library", guard(true, func(w http.ResponseWriter, r *http.Request, u user) {
		var in struct {
			Path string `json:"path"`
		}
		if !decode(w, r, &in) {
			return
		}
		switch worker.SetLibraryPath(r.Context(), in.Path) {
		case nil:
			w.WriteHeader(204)
		case whisparr.ErrLibraryPath:
			w.WriteHeader(422)
		case whisparr.ErrLibraryBusy:
			w.WriteHeader(409)
		default:
			w.WriteHeader(503)
		}
	}))
	router.Post("/api/admin/inventory", guard(true, func(w http.ResponseWriter, r *http.Request, u user) {
		if !worker.Scan(nil) {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(202)
	}))
	router.Get("/api/admin/inventory", guard(true, func(w http.ResponseWriter, r *http.Request, u user) {
		jsonRow(w, r, s.db, `SELECT json_build_object('running',$1::boolean,'paths',coalesce(json_agg(path),'[]')) FROM
   (SELECT path FROM media_issues WHERE instance_id=0 AND reason='unassigned' AND strpos(lower(path),lower($2))>0
   ORDER BY path LIMIT 500) a`, worker.Status().Running, r.URL.Query().Get("q"))
	}))
	router.Post("/api/admin/curate", guard(true, func(w http.ResponseWriter, r *http.Request, u user) {
		s.curate(w, r, u, worker)
	}))
}

func validName(name string, n int) bool {
	return name != "" && !strings.ContainsRune(name, 0) && utf8.RuneCountInString(name) <= n
}

func localLabel(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO tags(name,source,external_id) VALUES($1,'local',gen_random_uuid()::text)
 ON CONFLICT(lower(name)) WHERE source='local' DO UPDATE SET name=tags.name RETURNING id`, name).Scan(&id)
	return id, err
}

func (s *server) commitCatalog(tx *sql.Tx, w http.ResponseWriter, id, scene int64) bool {
	if tx.Commit() != nil {
		w.WriteHeader(503)
		return false
	}
	if scene > 0 {
		s.recheckStreams(0, scene)
	}
	if s.index != nil {
		s.index.Changed()
	}
	respond(w, 200, obj{"id": id})
	return true
}

func (s *server) labels(w http.ResponseWriter, r *http.Request, u user) {
	var in struct {
		Action, Name   string
		Shared         bool
		ID, Scene, Set int64
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if (in.Action == "create" || in.Action == "rename") && !validName(in.Name, 64) {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback()
	if in.Action == "create" {
		if in.Shared {
			if u.Role != "admin" {
				w.WriteHeader(403)
				return
			}
			in.ID, err = localLabel(ctx, tx, in.Name)
		} else {
			err = tx.QueryRowContext(ctx, `INSERT INTO tags(source,name,owner_id) VALUES('custom',$1,$2)
    ON CONFLICT(owner_id,lower(name)) WHERE owner_id IS NOT NULL DO UPDATE SET name=tags.name RETURNING id`, in.Name, u.ID).Scan(&in.ID)
		}
	} else {
		var id int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM tags WHERE id=$1 AND (owner_id=$2 OR (source='local' AND $3)) FOR UPDATE", in.ID, u.ID, u.Role == "admin").Scan(&id)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		switch in.Action {
		case "rename":
			_, err = tx.ExecContext(ctx, "UPDATE tags SET name=$1 WHERE id=$2", in.Name, id)
		case "delete":
			err = tx.QueryRowContext(ctx, "DELETE FROM tags WHERE id=$1 AND NOT EXISTS(SELECT FROM user_tag_rules WHERE tag_id=$1) RETURNING id", id).Scan(&id)
		case "assign", "remove":
			if in.Scene <= 0 || in.Set < 0 {
				w.WriteHeader(400)
				return
			}
			var sid int64
			err = tx.QueryRowContext(ctx, `SELECT id FROM scenes WHERE id=$1 AND visible_scene($2,id)
    AND ($3::bigint=0 OR EXISTS(SELECT FROM picture_sets WHERE id=$3 AND scene_id=$1)) FOR UPDATE`, in.Scene, u.ID, in.Set).Scan(&sid)
			if err != nil {
				w.WriteHeader(404)
				return
			}
			stmt := "INSERT INTO scene_tags VALUES($1,$2) ON CONFLICT DO NOTHING"
			if in.Action == "remove" {
				stmt = "DELETE FROM scene_tags WHERE scene_id=$1 AND tag_id=$2"
			}
			if in.Set != 0 {
				sid = in.Set
				stmt = "INSERT INTO set_tags VALUES($1,$2) ON CONFLICT DO NOTHING"
				if in.Action == "remove" {
					stmt = "DELETE FROM set_tags WHERE set_id=$1 AND tag_id=$2"
				}
			}
			_, err = tx.ExecContext(ctx, stmt, sid, id)
		default:
			w.WriteHeader(400)
			return
		}
	}
	if err != nil {
		w.WriteHeader(409)
		return
	}
	s.commitCatalog(tx, w, in.ID, in.Scene)
}

type curation struct {
	ID                 int64
	Title, Description string
	Paths, Tags        []string
}

func (s *server) curate(w http.ResponseWriter, r *http.Request, u user, worker *whisparr.Worker) {
	var in curation
	if !decodeLimited(w, r, &in, 1<<20) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if !validName(in.Title, 240) || len(in.Description) > 8192 || len(in.Tags) > 64 || len(in.Paths) > 500 || in.ID < 0 || (in.ID == 0) != (len(in.Paths) > 0) {
		w.WriteHeader(400)
		return
	}
	for i, t := range in.Tags {
		in.Tags[i] = strings.TrimSpace(t)
		if !validName(in.Tags[i], 64) {
			w.WriteHeader(400)
			return
		}
	}
	// A batch of high-resolution pictures may take longer than the ordinary API deadline.
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	var info scanner.Info
	var video string
	if in.ID == 0 {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(245 * time.Second))
		var count int
		if e := s.db.QueryRowContext(ctx, `SELECT count(*) FROM media_issues WHERE instance_id=0 AND event='Inventory' AND reason='unassigned' AND path=ANY($1::text[])`, in.Paths).Scan(&count); e != nil {
			w.WriteHeader(503)
			return
		}
		if count != len(in.Paths) {
			w.WriteHeader(409)
			return
		}
		var e error
		info, video, e = scanner.Inspect(ctx, worker.Root, in.Paths, worker.Cache)
		if e != nil {
			w.WriteHeader(422)
			return
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback()
	if in.ID > 0 {
		err = tx.QueryRowContext(ctx, "UPDATE scenes SET title=$1,description=$2 WHERE id=$3 AND manual AND visible_scene($4,id) RETURNING id", in.Title, in.Description, in.ID, u.ID).Scan(&in.ID)
	} else {
		// Claim exactly the open rows. Duplicates, stale inventory and invented paths fail closed.
		var n int
		err = tx.QueryRowContext(ctx, `WITH claimed AS (DELETE FROM media_issues WHERE instance_id=0 AND event='Inventory' AND reason='unassigned' AND path=ANY($1::text[]) RETURNING path)
    SELECT count(*) FROM claimed`, in.Paths).Scan(&n)
		if err != nil || n != len(in.Paths) {
			w.WriteHeader(409)
			return
		}
		in.ID, err = insertMedia(ctx, tx, in, info, video)
	}
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(404)
		return
	}
	for _, name := range in.Tags {
		if err != nil {
			break
		}
		var tid int64
		tid, err = localLabel(ctx, tx, name)
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO scene_tags VALUES($1,$2) ON CONFLICT DO NOTHING", in.ID, tid)
		}
	}
	if err != nil {
		w.WriteHeader(409)
		return
	}
	if s.commitCatalog(tx, w, in.ID, in.ID) && video != "" && worker.Preview != nil {
		worker.Preview(in.ID)
	}
}

func insertMedia(ctx context.Context, tx *sql.Tx, in curation, m scanner.Info, path string) (int64, error) {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(706027)"); err != nil {
		return 0, err
	}
	var taken bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM scenes WHERE path=ANY($1::text[]) UNION ALL SELECT FROM pictures WHERE path=ANY($1::text[]))`, in.Paths).Scan(&taken)
	if err != nil {
		return 0, err
	}
	if taken {
		return 0, errors.New("already catalogued")
	}
	album := path == ""
	if album {
		path = m.Pictures[0].Path
	}
	var poster any
	if len(m.Pictures) > 0 {
		poster = m.Pictures[0].Thumbnail
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO scenes(manual,photo_only,title,description,path,duration_seconds,width,height,video_codec,audio_codec,bitrate,fps,has_pictures,picture_count,poster)
 VALUES(true,$1,$2,$3,$4,$5,NULLIF($6,0),NULLIF($7,0),$8,$9,$10,$11,$12,$13,$14) RETURNING id`, album, in.Title, in.Description, path, m.Duration, m.Width, m.Height, m.Video, m.Audio, m.Bitrate, m.FPS, len(m.Pictures) > 0, len(m.Pictures), poster).Scan(&id)
	if err != nil || len(m.Pictures) == 0 {
		return id, err
	}
	var set int64
	err = tx.QueryRowContext(ctx, "INSERT INTO picture_sets(scene_id,directory,manual) VALUES($1,'local',true) RETURNING id", id).Scan(&set)
	if err != nil {
		return 0, err
	}
	for _, p := range m.Pictures {
		if _, err = tx.ExecContext(ctx, "INSERT INTO pictures(set_id,path,width,height,thumbnail_webp_path,ordinal,fingerprint) VALUES($1,$2,$3,$4,$5,$6,$7)", set, p.Path, p.Width, p.Height, p.Thumbnail, p.Order, p.Fingerprint); err != nil {
			return 0, err
		}
	}
	return id, nil
}
