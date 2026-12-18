package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"mime"
	"net/http"
	"nocturne/internal/imaging"
	"nocturne/internal/scanner"
	"nocturne/internal/whisparr"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type photoSet struct {
	ID       int64           `json:"id"`
	Scene    int64           `json:"scene_id"`
	Title    string          `json:"title"`
	Count    int             `json:"count"`
	Cover    string          `json:"cover"`
	Tags     json.RawMessage `json:"tags,omitempty"`
	Pictures []photo         `json:"pictures,omitempty"`
}
type photo struct {
	RelativePath string `json:"relative_path,omitempty"`
	ID           int64  `json:"id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Thumbnail    string `json:"thumbnail"`
	View         string `json:"view"`
	Original     string `json:"original"`
}

var imageKey = regexp.MustCompile(`^[a-f0-9]{64}\.webp$`)

type signingKey []byte

func (k signingKey) mac(r *http.Request, path, expiry string) string {
	c, _ := r.Cookie(cookieName)
	h := hmac.New(sha256.New, k)
	fmt.Fprintf(h, "GET\n%s\n%s\n%s", path, expiry, c.Value)
	return hex.EncodeToString(h.Sum(nil))
}
func (k signingKey) url(r *http.Request, kind string, id int64) string {
	path := fmt.Sprintf("/api/media/%s/%d", kind, id)
	return k.sign(r, path, time.Hour)
}
func (k signingKey) sign(r *http.Request, path string, ttl time.Duration) string {
	expiry := strconv.FormatInt(time.Now().Add(ttl).Unix(), 10)
	return path + "?expires=" + expiry + "&sig=" + k.mac(r, path, expiry)
}

// Select the authorized page before computing picture counts and signing covers.
// The scene detail endpoint still loads the full album for its gallery.
func (s *server) covers(r *http.Request, k signingKey, uid int64, kind string, id int64, limit, offset int) ([]photoSet, int, error) {
	scope := map[string]string{
		"performers": " AND EXISTS(SELECT FROM scene_performers x WHERE x.scene_id=s.id AND x.performer_id=$2)",
		"studios":    " AND (s.studio_id=$2 OR s.studio_id IN (SELECT id FROM studios WHERE parent_id=$2))",
		"":           " AND $2::bigint=0",
	}[kind]
	if scope == "" {
		return nil, 0, os.ErrInvalid
	}
	rows, e := s.db.QueryContext(r.Context(), `WITH authorized AS MATERIALIZED (
 SELECT ps.id,ps.scene_id,ps.added_at FROM picture_sets ps JOIN scenes s ON s.id=ps.scene_id
 WHERE ps.scene_id IN (SELECT scene_id FROM visible_ids($1)) AND EXISTS (SELECT FROM pictures p WHERE p.set_id=ps.id)`+scope+`
 ), page AS (SELECT * FROM authorized ORDER BY added_at DESC,id LIMIT $3 OFFSET $4)
 SELECT coalesce(a.id,0),coalesce(a.scene_id,0),coalesce(s.title,''),(SELECT count(*) FROM pictures WHERE set_id=a.id),
 coalesce((SELECT id FROM pictures WHERE set_id=a.id ORDER BY ordinal,id LIMIT 1),0),counts.total
 FROM (SELECT count(*) AS total FROM authorized) counts
 LEFT JOIN page a ON true LEFT JOIN scenes s ON s.id=a.scene_id ORDER BY a.added_at DESC,a.id`, uid, id, limit, offset)
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	sets := []photoSet{}
	var total int
	for rows.Next() {
		var set photoSet
		var cover int64
		if e = rows.Scan(&set.ID, &set.Scene, &set.Title, &set.Count, &cover, &total); e != nil {
			return nil, 0, e
		}
		// The outer join supplies a count even for an empty page.
		if set.ID == 0 {
			continue
		}
		set.Cover = k.url(r, "thumb", cover)
		sets = append(sets, set)
	}
	return sets, total, rows.Err()
}

func (s *server) sets(r *http.Request, k signingKey, uid, id int64) ([]photoSet, error) {
	rows, e := s.db.QueryContext(r.Context(), `SELECT set_id,scene_id,title,id,width,height,total,directory,path,manual,
 CASE WHEN $2::bigint<>0 AND pos=1 THEN coalesce((SELECT json_agg(json_build_object('id',t.id,'name',t.name,'source',t.source) ORDER BY t.name) FROM tags t JOIN set_tags a ON a.tag_id=t.id WHERE a.set_id=ranked.set_id AND (t.owner_id IS NULL OR t.owner_id=$1)),'[]') END FROM (SELECT ps.id AS set_id,s.id AS scene_id,s.title,ps.directory,p.path,ps.manual,p.id,p.width,p.height,ps.added_at,p.ordinal,count(*) OVER(PARTITION BY ps.id) AS total,row_number() OVER(PARTITION BY ps.id ORDER BY p.ordinal,p.id) AS pos
 FROM picture_sets ps JOIN scenes s ON s.id=ps.scene_id JOIN pictures p ON p.set_id=ps.id
 WHERE ($2::bigint=0 OR s.id=$2) AND s.id IN (SELECT scene_id FROM visible_ids($1))
  ) AS ranked WHERE $2<>0 OR pos=1 ORDER BY added_at DESC,set_id,ordinal,id`, uid, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	sets := []photoSet{}
	for rows.Next() {
		var set photoSet
		var p photo
		var tags []byte
		var directory, path string
		var manual bool
		if e = rows.Scan(&set.ID, &set.Scene, &set.Title, &p.ID, &p.Width, &p.Height, &set.Count, &directory, &path, &manual, &tags); e != nil {
			return nil, e
		}
		if len(sets) == 0 || sets[len(sets)-1].ID != set.ID {
			set.Tags = tags
			set.Cover = k.url(r, "thumb", p.ID)
			sets = append(sets, set)
		}
		if id != 0 {
			if !manual && strings.HasPrefix(directory, "/media/") && filepath.Clean(directory) == directory && filepath.Clean(path) == path {
				if rel, ok := strings.CutPrefix(path, directory+"/"); ok && filepath.IsLocal(rel) {
					p.RelativePath = rel
				}
			}
			p.Thumbnail = k.url(r, "thumb", p.ID)
			p.View = k.url(r, "view", p.ID)
			p.Original = k.url(r, "original", p.ID)
			last := &sets[len(sets)-1]
			last.Pictures = append(last.Pictures, p)
		}
	}
	return sets, rows.Err()
}
func (s *server) photoRoutes(router chi.Router, worker *whisparr.Worker) {
	key := signingKey(rand.Text())
	var images string
	if worker != nil {
		images = worker.Cache.Dir
	}
	s.catalogRoutes(router, key, images)
	s.mixRoutes(router)
	s.curationRoutes(router, worker)
	if s.streams != nil {
		s.videoRoutes(router, key, worker.Root)
	}
	router.Get("/api/photos", func(w http.ResponseWriter, r *http.Request) {
		u, e := s.current(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		offset, e := pageOffset(r, "page")
		if e != nil {
			w.WriteHeader(400)
			return
		}
		list, total, e := s.covers(r, key, u.ID, "", 0, pageSize, offset)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		if r.URL.Query().Has("page") {
			respond(w, 200, obj{"sets": list, "total": total})
			return
		}
		respond(w, 200, list)
	})
	router.Get("/api/scenes/{id}", func(w http.ResponseWriter, r *http.Request) {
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
		var raw, cast []byte
		var poster, fanart bool
		e = s.db.QueryRowContext(r.Context(), `SELECT jsonb_strip_nulls(jsonb_build_object(
 'id',s.id,'title',title,'manual',manual,'photo_only',photo_only,'duration_seconds',coalesce(duration_seconds,0),'width',coalesce(width,0),'height',coalesce(height,0),
 'video_codec',video_codec,'audio_codec',audio_codec,'release_date',release_date,'bitrate',bitrate,'fps',fps,'description',description,
 'studio',(SELECT jsonb_build_object('id',id,'name',name) FROM studios WHERE id=s.studio_id),
 'has_pictures',has_pictures,'picture_count',picture_count,'can_tag',true,
 'favorite',coalesce(favorite,false),'progress_seconds',coalesce(progress_seconds,0),'rating',rating,
 'tags',coalesce((SELECT jsonb_agg(jsonb_build_object('id',t.id,'name',name,'source',source) ORDER BY name) FROM tags t JOIN scene_tags st ON t.id=st.tag_id WHERE st.scene_id=s.id AND (owner_id IS NULL OR owner_id=$1)),'[]'))),
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',p.id,'name',name,'photo',image IS NOT NULL)) FROM performers p JOIN scene_performers sp ON p.id=sp.performer_id WHERE sp.scene_id=s.id),'[]'),poster IS NOT NULL,fanart IS NOT NULL
 FROM scenes s LEFT JOIN user_scene_interactions i ON i.scene_id=s.id AND i.user_id=$1 WHERE s.id=$2 AND visible_scene($1,s.id)`, u.ID, id).Scan(&raw, &cast, &poster, &fanart)
		if e != nil {
			w.WriteHeader(404)
			return
		}
		var data map[string]any
		var people []struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Photo bool   `json:"photo,omitempty"`
			Image string `json:"image,omitempty"`
		}
		if json.Unmarshal(raw, &data) != nil || json.Unmarshal(cast, &people) != nil {
			w.WriteHeader(500)
			return
		}
		for i, p := range people {
			if p.Photo {
				people[i].Image = key.url(r, "performer", p.ID)
				people[i].Photo = false
			}
		}
		data["performers"] = people
		if poster {
			data["poster"] = key.url(r, "poster", id)
		}
		if fanart {
			data["fanart"] = key.url(r, "fanart", id)
		}
		sets, e := s.sets(r, key, u.ID, id)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		data["sets"] = sets
		if s.previews != nil && data["photo_only"] != true {
			data["trickplay"] = key.sign(r, fmt.Sprintf("/api/media/video/%d/preview.vtt", id), time.Hour)
		}
		respond(w, 200, data)
	})
	router.Get("/api/media/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		u, e := s.current(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		if !key.valid(r) {
			w.WriteHeader(403)
			return
		}
		root := worker.Cache.Dir
		kind := chi.URLParam(r, "kind")
		var query string
		switch kind {
		case "original", "view":
			var path, fingerprint, thumb string
			var manual bool
			id := chi.URLParam(r, "id")
			err := s.db.QueryRowContext(r.Context(), `SELECT p.path,coalesce(p.fingerprint,''),ps.manual,coalesce(p.thumbnail_webp_path,'')
 FROM pictures p JOIN picture_sets ps ON ps.id=p.set_id WHERE p.id=$2 AND visible_scene($1,ps.scene_id)`, u.ID, id).Scan(&path, &fingerprint, &manual, &thumb)
			if err != nil {
				w.WriteHeader(404)
				return
			}
			if fingerprint == "" && manual {
				fingerprint, err = scanner.LegacyFingerprint(r.Context(), worker.Root, path, thumb, worker.Cache)
				if err == nil {
					err = s.db.QueryRowContext(r.Context(), `UPDATE pictures p SET fingerprint=$1 FROM picture_sets ps
 WHERE p.id=$2 AND p.path=$3 AND ps.id=p.set_id AND ps.manual AND visible_scene($4,ps.scene_id)
 AND (p.fingerprint IS NULL OR p.fingerprint=$1) AND p.thumbnail_webp_path=$5 RETURNING p.fingerprint`, fingerprint, id, path, u.ID, thumb).Scan(&fingerprint)
				}
				if err != nil {
					w.WriteHeader(404)
					return
				}
			}
			f, err := scanner.VerifiedImage(worker.Root, path, fingerprint)
			if err != nil {
				w.WriteHeader(404)
				return
			}
			defer f.Close()
			servePhoto(w, r, worker.Cache, f, path, kind == "view")
			return
		case "thumb":
			query = "SELECT p.thumbnail_webp_path FROM pictures p JOIN picture_sets ps ON ps.id=p.set_id WHERE p.id=$2 AND visible_scene($1,ps.scene_id)"
		case "poster", "fanart":
			query = "SELECT " + kind + " FROM scenes WHERE id=$2 AND visible_scene($1,id)"
		case "studio":
			query = "SELECT image FROM studios p WHERE p.id=$2 AND EXISTS(SELECT FROM scenes s JOIN studios st ON st.id=s.studio_id WHERE (st.id=p.id OR st.parent_id=p.id) AND visible_scene($1,s.id))"
		case "performer":
			query = "SELECT image FROM performers p JOIN scene_performers sp ON sp.performer_id=p.id WHERE p.id=$2 AND visible_scene($1,sp.scene_id) LIMIT 1"
		default:
			w.WriteHeader(404)
			return
		}
		var file string
		if s.db.QueryRowContext(r.Context(), query, u.ID, chi.URLParam(r, "id")).Scan(&file) != nil {
			w.WriteHeader(404)
			return
		}
		if !imageKey.MatchString(file) {
			w.WriteHeader(404)
			return
		}
		f, e := os.OpenInRoot(root, file)
		if e != nil {
			w.WriteHeader(404)
			return
		}
		defer f.Close()
		if st, e := f.Stat(); e != nil || !st.Mode().IsRegular() {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeContent(w, r, file, time.Time{}, f)
	})
}

// The caller authenticates the signed route and opens the original under the media root.
func servePhoto(w http.ResponseWriter, r *http.Request, images imaging.Cache, f *os.File, path string, view bool) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	name := filepath.Base(path)
	disposition := "inline"
	if imaging.IsTIFF(f) {
		if view {
			st, err := f.Stat()
			if err != nil {
				w.WriteHeader(404)
				return
			}
			key, err := images.TIFFView(r.Context(), f, scanner.Fingerprint(path, st))
			if err != nil {
				w.WriteHeader(503)
				return
			}
			webp, err := os.OpenInRoot(images.Dir, key)
			if err != nil {
				w.WriteHeader(404)
				return
			}
			defer webp.Close()
			w.Header().Set("Content-Type", "image/webp")
			http.ServeContent(w, r, key, time.Time{}, webp)
			return
		}
		w.Header().Set("Content-Type", "image/tiff")
		disposition = "attachment"
		name = strings.TrimSuffix(name, filepath.Ext(name)) + ".tiff"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	http.ServeContent(w, r, name, time.Time{}, f)
}

func (k signingKey) valid(r *http.Request) bool {
	q := r.URL.Query()
	expires := q.Get("expires")
	until, e := strconv.ParseInt(expires, 10, 64)
	return e == nil && until > time.Now().Unix() && hmac.Equal([]byte(q.Get("sig")), []byte(k.mac(r, r.URL.Path, expires)))
}
