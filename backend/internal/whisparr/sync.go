package whisparr

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"nocturne/internal/crypto"
	"nocturne/internal/imaging"
	"nocturne/internal/scanner"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type ScanStatus struct {
	Running   bool       `json:"running"`
	Started   *time.Time `json:"started_at,omitempty"`
	Finished  *time.Time `json:"finished_at,omitempty"`
	Instances int        `json:"instances"`
	Completed int        `json:"completed"`
	Processed int        `json:"processed"`
	Failed    int        `json:"failed"`
	Error     string     `json:"error,omitempty"`
}
type Status struct {
	Scan      ScanStatus `json:"scan"`
	Queued    int        `json:"queued"`
	Running   bool       `json:"running"`
	Processed int        `json:"processed"`
	Failed    int        `json:"failed"`
	Error     string     `json:"error,omitempty"`
}
type job struct {
	delivery           int64
	attempts           int
	instance, id, file int64
	event              string
}
type Worker struct {
	photos     PhotoStatus
	Preview    func(int64)
	Changed    func()
	Recheck    func(int64)
	queue      []job
	recovering bool
	DB         *sql.DB
	Vault      *crypto.Vault
	Cache      imaging.Cache
	Root       string
	mu         sync.Mutex
	state      Status
}

func (w *Worker) Instance(ctx context.Context, id int64) (Instance, error) {
	var i Instance
	var data, m []byte
	i.ID = id
	e := w.DB.QueryRowContext(ctx, "SELECT url,api_key_encrypted,mappings FROM whisparr_instances WHERE id=$1", id).Scan(&i.URL, &data, &m)
	if e != nil {
		return i, e
	}
	if e = json.Unmarshal(m, &i.Mappings); e != nil {
		return i, e
	}
	i.Key, e = w.Vault.Open(id, data)
	return i, e
}
func (w *Worker) Status() Status { w.mu.Lock(); defer w.mu.Unlock(); return w.state }
func (w *Worker) Start(instance, id, file int64, event string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.schedule(job{instance: instance, id: id, file: file, event: event})
}
func (w *Worker) schedule(task job) bool {
	id := task.id
	if w.state.Running {
		if id == 0 || (task.delivery == 0 && len(w.queue) >= 256) {
			return false
		}
		w.queue = append(w.queue, task)
		w.state.Queued = len(w.queue)
		return true
	}
	w.state = Status{Running: true, Scan: w.state.Scan}
	if id == 0 {
		w.beginScan(1)
	}
	go w.drain(task)
	return true
}
func (w *Worker) beginScan(n int) {
	now := time.Now().UTC()
	w.state.Scan = ScanStatus{Running: true, Started: &now, Instances: n}
}

// Queue the entire library atomically, before accepting subsequent webhooks.
func (w *Worker) Scan(ids []int64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Instance zero represents an inventory-only scan without upstream requests.
	if len(ids) == 0 {
		ids = []int64{0}
	}
	if w.state.Running {
		return false
	}
	for _, id := range ids[1:] {
		w.queue = append(w.queue, job{instance: id})
	}
	w.state = Status{Running: true, Queued: len(w.queue)}
	w.beginScan(len(ids))
	go w.drain(job{instance: ids[0]})
	return true
}

func (w *Worker) drain(task job) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		var err error
		if task.event == "Photos" {
			w.scanPhotos(ctx)
		} else if task.instance != 0 {
			err = w.run(ctx, task.instance, task.id, task.file, task.event)
		}
		if task.delivery != 0 {
			if w.acknowledge(&task, err) {
				cancel()
				continue
			}
		} else if err != nil {
			event := task.event
			if event == "" {
				event = "Sync"
			}
			reason, path := failureDetails(err)
			reportCtx, finish := context.WithTimeout(context.Background(), 5*time.Second)
			w.Report(reportCtx, task.instance, task.id, event, path, reason)
			finish()
		} else if task.instance != 0 && task.id == 0 {
			w.resolve(ctx, task.instance, task.id)
		}
		if task.id == 0 && task.event != "Photos" {
			scan := w.Status().Scan
			if scan.Completed+1 == scan.Instances {
				if failure := w.inventory(ctx); failure != nil {
					reportCtx, finish := context.WithTimeout(context.Background(), 5*time.Second)
					path, _ := w.LibraryPath(reportCtx)
					w.Report(reportCtx, 0, 0, "Inventory", path, "read")
					finish()
					err = failure
				}
			}
		}
		cancel()
		w.mu.Lock()
		if err != nil {
			w.state.Failed++
			w.state.Error = "sync failed: check instance, credentials and metadata"
		}
		if task.id == 0 && task.event != "Photos" {
			scan := &w.state.Scan
			scan.Completed++
			scan.Failed = w.state.Failed
			if err != nil {
				scan.Error = fmt.Sprintf("Instanz %d konnte nicht gelesen werden. Verbindung und API-Key prüfen.", task.instance)
			}
			if scan.Completed == scan.Instances {
				end := time.Now().UTC()
				scan.Finished = &end
				scan.Running = false
			}
		}
		if len(w.queue) == 0 {
			w.state.Running = false
			w.mu.Unlock()
			return
		}
		task = w.queue[0]
		w.queue = w.queue[1:]
		w.state.Queued = len(w.queue)
		w.mu.Unlock()
	}
}

type refs struct {
	tags      map[int64]string
	people    map[string]person
	studios   map[string]studio
	portraits map[string]string
}

// Only clear diagnostics when this delivery actually matched a row.
// The importer serializes upstream lookups and all changes to file IDs.
func (w *Worker) removeFile(ctx context.Context, instance, movie int64, file *int64) error {
	var changed int64
	err := w.DB.QueryRowContext(ctx, `WITH detached AS (
 UPDATE scenes SET instance_id=NULL,whisparr_id=NULL,file_id=NULL
 WHERE manual AND instance_id=$1 AND whisparr_id=$2 AND ($3::bigint IS NULL OR file_id=$3) RETURNING id),
 removed AS (DELETE FROM scenes WHERE NOT manual AND instance_id=$1 AND whisparr_id=$2
 AND ($3::bigint IS NULL OR file_id=$3) RETURNING id),
 matched AS (SELECT id FROM detached UNION ALL SELECT id FROM removed),
 cleared AS (DELETE FROM media_issues WHERE instance_id=$1 AND movie_id=$2 AND EXISTS(SELECT FROM matched))
 SELECT coalesce((SELECT id FROM matched),0)`, instance, movie, file).Scan(&changed)
	if err == nil && changed > 0 {
		if w.Recheck != nil {
			w.Recheck(changed)
		}
		if w.Changed != nil {
			w.Changed()
		}
	}
	return err
}

func (w *Worker) run(ctx context.Context, instance, id, file int64, event string) error {
	i, e := w.Instance(ctx, instance)
	if e != nil {
		return e
	}
	if event == "MovieFileDelete" && file > 0 {
		return w.removeFile(ctx, instance, id, &file)
	}
	library, e := w.LibraryPath(ctx)
	if e != nil {
		return e
	}
	var movies []movie
	if id == 0 {
		e = i.get(ctx, "movie", &movies)
	} else {
		var m movie
		e = i.get(ctx, fmt.Sprintf("movie/%d", id), &m)
		if e == nil && m.ID != id {
			return errors.New("id mismatch")
		}
		if e == nil {
			// A missing event file ID is never a wildcard. Only an explicit,
			// consistent no-file response authorizes removal by movie ID.
			hasReference := m.MovieFileID != 0 || m.MovieFile.ID != 0 || m.MovieFile.Path != "" || m.MovieFile.RelativePath != ""
			if event == "MovieFileDelete" && m.HasFile != nil && !*m.HasFile && !hasReference {
				return w.removeFile(ctx, instance, id, nil)
			}
			if event == "Download" || event == "MovieFileDelete" {
				if (m.HasFile != nil && !*m.HasFile) || (m.MovieFile.Path == "" && m.MovieFile.RelativePath == "") {
					return errFilePending
				}
			}
		}
		movies = []movie{m}
	}
	if e != nil {
		return e
	}
	var tags []struct {
		ID    int64
		Label string
	}
	var people []person
	var studios []studio
	if e = i.get(ctx, "tag", &tags); e != nil {
		return e
	}
	if e = i.get(ctx, "performer", &people); e != nil {
		return e
	}
	if e = i.get(ctx, "studio", &studios); e != nil {
		return e
	}
	refs := refs{tags: map[int64]string{}, people: map[string]person{}, studios: map[string]studio{}, portraits: map[string]string{}}
	for _, t := range tags {
		refs.tags[t.ID] = t.Label
	}
	for _, p := range people {
		if p.ForeignID != "" {
			refs.people[p.ForeignID] = p
		}
	}
	for _, s := range studios {
		if s.ForeignID != "" {
			refs.studios[s.ForeignID] = s
		}
	}
	for _, m := range movies {
		// Eros may omit the nullable flag while returning a concrete movieFile.
		if (m.HasFile != nil && !*m.HasFile) || (m.HasFile == nil && m.MovieFileID == 0 && m.MovieFile.ID == 0 && m.MovieFile.Path == "" && m.MovieFile.RelativePath == "") {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := w.importMovie(ctx, i, m, refs, library)
		if errors.Is(err, errOutsideLibrary) {
			continue
		}
		if err != nil {
			reason := scanner.Failure{Path: m.MovieFile.Path, Reason: "metadata"}
			errors.As(err, &reason)
			label := event
			if label == "" {
				label = "Sync"
			}
			if id != 0 {
				return err
			}
			w.Report(ctx, instance, m.ID, label, reason.Path, reason.Reason)
		}
		if err == nil && w.Changed != nil {
			w.Changed()
		}
		w.mu.Lock()
		if err != nil {
			w.state.Failed++
			w.state.Error = fmt.Sprintf("movie %d: %s", m.ID, err)
		} else {
			w.state.Processed++
		}
		if id == 0 {
			w.state.Scan.Processed = w.state.Processed
			w.state.Scan.Failed = w.state.Failed
			if err != nil {
				w.state.Scan.Error = fmt.Sprintf("Instanz %d, Film %d konnte nicht importiert werden. Pfad, Leserechte und Metadaten prüfen.", instance, m.ID)
			}
		}
		w.mu.Unlock()
	}
	return nil
}
func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var uuid = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func stash(s string) any {
	if uuid.MatchString(s) {
		return s
	}
	return nil
}

var errOutsideLibrary = errors.New("outside library")

func (w *Worker) importMovie(ctx context.Context, i Instance, m movie, r refs, library string) error {
	if m.ID <= 0 {
		return errors.New("invalid id")
	}
	raw := m.MovieFile.Path
	if raw == "" && filepath.IsLocal(m.MovieFile.RelativePath) {
		raw = filepath.Join(m.Path, m.MovieFile.RelativePath)
	}
	path, e := scanner.Resolve(raw, i.Mappings)
	if e != nil {
		return scanner.Failure{Path: raw, Reason: "mapping"}
	}
	if !strings.HasPrefix(path, library+"/") {
		return errOutsideLibrary
	}
	var old scanner.Info
	var oldID int64
	var hasPhotos bool
	if err := w.DB.QueryRowContext(ctx, `SELECT s.id,s.has_pictures,fingerprint,duration_seconds,width,height,video_codec,coalesce(audio_codec,''),coalesce(bitrate,0),coalesce(fps,0)
 FROM scenes s JOIN video_probes v ON v.scene_id=s.id WHERE instance_id=$1 AND whisparr_id=$2 AND path=$3`, i.ID, m.ID, path).Scan(&oldID, &hasPhotos, &old.Fingerprint, &old.Duration, &old.Width, &old.Height, &old.Video, &old.Audio, &old.Bitrate, &old.FPS); err != nil {
		old = scanner.Info{}
	}
	if hasPhotos {
		old.Previous = w.previousPictures(ctx, oldID)
	}
	info, e := scanner.ScanCached(ctx, w.Root, path, w.Cache, old)
	if e != nil {
		var failure scanner.Failure
		if errors.As(e, &failure) {
			return failure
		}
		if errors.Is(e, os.ErrNotExist) {
			return scanner.Failure{Path: path, Reason: "missing"}
		}
		return scanner.Failure{Path: path, Reason: "read"}
	}
	images := append(m.Images, image{CoverType: "poster", RemoteURL: m.RemotePoster})
	poster := i.cover(ctx, w.Cache, images, "poster", 1000)
	if poster == "" {
		poster = i.cover(ctx, w.Cache, m.Images, "screenshot", 1000)
	}
	fanart := i.cover(ctx, w.Cache, images, "fanart", 1920)
	studio := r.studios[m.StudioForeignID]
	studioName := first(m.StudioTitle, studio.Title, studio.Name)
	studioImage := i.cover(ctx, w.Cache, studio.Images, "", 600)
	type performer struct {
		person
		ref, display, photo string
	}
	var cast []performer
	credits, complete := i.credits(ctx, m, r.people)
	for _, c := range credits {
		ref := first(c.PerformerForeignID, c.Performer.ForeignID)
		p := r.people[ref]
		name := first(p.FullName, p.Name, c.Performer.Name, c.Performer.FullName)
		if name == "" {
			continue
		}
		p.Gender = first(p.Gender, c.Performer.Gender)
		p.StashID = first(p.StashID, c.Performer.StashID, ref)
		if len(p.Aliases) == 0 {
			p.Aliases = c.Performer.Aliases
		}
		if p.Aliases == nil {
			p.Aliases = []string{}
		}
		photo := r.portraits[ref]
		if photo == "" {
			photo = i.cover(ctx, w.Cache, append(p.Images, c.Performer.Images...), "", 500)
			if photo != "" && ref != "" {
				r.portraits[ref] = photo
			}
		}
		cast = append(cast, performer{p, first(ref, "name:"+name), name, photo})
	}
	if m.MovieFileID == 0 {
		m.MovieFileID = m.MovieFile.ID
	}
	tx, e := w.DB.BeginTx(ctx, nil)
	if e != nil {
		return errors.New("database unavailable")
	}
	defer tx.Rollback()
	var failure error
	exec := func(q string, args ...any) {
		if failure == nil {
			_, failure = tx.ExecContext(ctx, q, args...)
		}
	}
	key := func(q string, args ...any) int64 {
		var k int64
		if failure == nil {
			failure = tx.QueryRowContext(ctx, q, args...).Scan(&k)
		}
		return k
	}
	// Acquire the path lock before any catalog trigger takes the revision row.
	exec("SELECT pg_advisory_xact_lock(706027)")
	var studioID any
	if studioName != "" {
		studioID = key(`INSERT INTO studios(name,external_ref,stash_id,image) VALUES($1,$2,$3,NULLIF($4,''))
 ON CONFLICT(external_ref) DO UPDATE SET name=excluded.name,image=coalesce(excluded.image,studios.image) RETURNING id`, studioName, first(m.StudioForeignID, "name:"+studioName), stash(m.StudioForeignID), studioImage)
	}
	// Adopt a curated video in place.
	exec("UPDATE scenes SET instance_id=$1,whisparr_id=$2 WHERE manual AND NOT photo_only AND instance_id IS NULL AND path=$3", i.ID, m.ID, path)
	sid := key(`INSERT INTO scenes(instance_id,whisparr_id,title,path,duration_seconds,width,height,video_codec,audio_codec,bitrate,fps,release_date,stash_id,studio_id,has_pictures,picture_count,poster,fanart,description,file_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,'')::date,$13,$14,$15,$16,NULLIF($17,''),NULLIF($18,''),$19,$20)
 ON CONFLICT(instance_id,whisparr_id) DO UPDATE SET title=CASE WHEN scenes.manual THEN scenes.title ELSE excluded.title END,path=excluded.path,duration_seconds=excluded.duration_seconds,width=excluded.width,height=excluded.height,video_codec=excluded.video_codec,audio_codec=excluded.audio_codec,bitrate=excluded.bitrate,fps=excluded.fps,release_date=excluded.release_date,stash_id=excluded.stash_id,studio_id=excluded.studio_id,has_pictures=excluded.has_pictures,picture_count=excluded.picture_count,poster=coalesce(excluded.poster,scenes.poster),fanart=coalesce(excluded.fanart,scenes.fanart),description=CASE WHEN scenes.manual THEN scenes.description ELSE excluded.description END,file_id=excluded.file_id RETURNING id`, i.ID, m.ID, m.Title, path, info.Duration, info.Width, info.Height, info.Video, info.Audio, info.Bitrate, info.FPS, strings.Split(m.ReleaseDate, "T")[0], stash(first(m.StashID, m.ForeignID)), studioID, len(info.Pictures) > 0, len(info.Pictures), poster, fanart, m.Overview, m.MovieFileID)
	performers := make([]int64, 0, len(cast))
	for _, p := range cast {
		aliases, _ := json.Marshal(p.Aliases)
		pid := key(`INSERT INTO performers(name,external_ref,stash_id,aliases,gender,image) VALUES($1,$2,$3,$4,$5,NULLIF($6,'')) ON CONFLICT(external_ref) DO UPDATE SET name=excluded.name,aliases=CASE WHEN excluded.aliases='[]'::jsonb THEN performers.aliases ELSE excluded.aliases END,
 gender=coalesce(nullif(excluded.gender,''),performers.gender),image=coalesce(excluded.image,performers.image),stash_id=coalesce(excluded.stash_id,performers.stash_id) RETURNING id`, p.display, p.ref, stash(p.StashID), string(aliases), p.Gender, p.photo)
		performers = append(performers, pid)
	}
	if complete && len(performers) > 0 {
		exec("DELETE FROM scene_performers WHERE scene_id=$1 AND NOT (performer_id=ANY($2::bigint[]))", sid, performers)
	}
	if len(performers) > 0 {
		exec(`INSERT INTO scene_performers SELECT DISTINCT $1::bigint,p FROM unnest($2::bigint[]) p
        WHERE NOT EXISTS(SELECT FROM scene_performers WHERE scene_id=$1 AND performer_id=p)
        ON CONFLICT DO NOTHING`, sid, performers)
	}
	// A missing list is not proof of removal. Never silently drop a deny rule
	// when an upstream response contains only a subset of the previous tags.
	genres, system := map[string]string{}, map[string]string{}
	genresOK, tagsOK := len(m.Genres) > 0, len(m.Tags) > 0
	for _, name := range m.Genres {
		name = strings.TrimSpace(name)
		if name == "" {
			genresOK = false
			continue
		}
		genres[strings.ToLower(name)] = name
	}
	for _, id := range m.Tags {
		name := strings.TrimSpace(r.tags[id])
		if name == "" {
			tagsOK = false
			continue
		}
		system[fmt.Sprint(id)] = name
	}
	syncTags(exec, sid, "stashdb", nil, genres, genresOK)
	syncTags(exec, sid, "whisparr", i.ID, system, tagsOK)
	exec("DELETE FROM media_issues WHERE instance_id=$1 AND movie_id=$2", i.ID, m.ID)
	exec("INSERT INTO video_probes VALUES($1,$2) ON CONFLICT(scene_id) DO UPDATE SET fingerprint=excluded.fingerprint", sid, info.Fingerprint)
	savePhotos(exec, key, sid, i.ID, m.ID, info)
	if !complete {
		exec("INSERT INTO media_issues(instance_id,movie_id,event,path,reason) VALUES($1,$2,'Credits',$3,'upstream')", i.ID, m.ID, displayPath(path))
	}
	if poster == "" {
		for _, img := range images {
			if (strings.EqualFold(img.CoverType, "poster") || strings.EqualFold(img.CoverType, "screenshot")) && (img.URL != "" || img.RemoteURL != "") {
				exec("INSERT INTO media_issues(instance_id,movie_id,event,path,reason) VALUES($1,$2,'Poster',$3,'thumbnail')", i.ID, m.ID, displayPath(path))
				break
			}
		}
	}
	if failure != nil || tx.Commit() != nil {
		return errors.New("database upsert failed")
	}
	if w.Recheck != nil {
		w.Recheck(sid)
	}
	if w.Preview != nil {
		w.Preview(sid)
	}
	return nil
}

// Resolve a source in bulk and change only links that differ. A sparse
// upstream response may add known tags but cannot authorize removals.
func syncTags(exec func(string, ...any), scene int64, source string, instance any, labels map[string]string, complete bool) {
	if len(labels) == 0 {
		return
	}
	ids, names := make([]string, 0, len(labels)), make([]string, 0, len(labels))
	for id, name := range labels {
		ids = append(ids, id)
		names = append(names, name)
	}
	exec(`INSERT INTO tags(source,instance_id,external_id,name)
 SELECT $1,$2,x.external_id,x.name FROM unnest($3::text[],$4::text[]) x(external_id,name)
 WHERE NOT EXISTS (SELECT FROM tags t WHERE t.source=$1 AND t.instance_id IS NOT DISTINCT FROM $2::bigint
 AND t.external_id=x.external_id AND t.name=x.name)
 ORDER BY x.external_id
 ON CONFLICT(source,instance_id,external_id) WHERE external_id IS NOT NULL
 DO UPDATE SET name=excluded.name WHERE tags.name IS DISTINCT FROM excluded.name`, source, instance, ids, names)
	if complete {
		exec(`DELETE FROM scene_tags st USING tags t WHERE st.scene_id=$1 AND st.tag_id=t.id AND t.source=$2
 AND (t.instance_id IS DISTINCT FROM $3::bigint OR NOT(t.external_id=ANY($4::text[])))
 AND NOT EXISTS(SELECT FROM user_tag_rules WHERE tag_id=t.id AND policy='deny')`, scene, source, instance, ids)
	}
	exec(`INSERT INTO scene_tags SELECT $1,t.id FROM tags t
 WHERE t.source=$2 AND t.instance_id IS NOT DISTINCT FROM $3::bigint AND t.external_id=ANY($4::text[])
 AND NOT EXISTS(SELECT FROM scene_tags st WHERE st.scene_id=$1 AND st.tag_id=t.id)
 ON CONFLICT DO NOTHING`, scene, source, instance, ids)
}

func savePhotos(exec func(string, ...any), key func(string, ...any) int64, sid, instance, movie int64, info scanner.Info) {
	// Reuse a single renamed sidecar only when its relative file list matches.
	dirs := map[string][]string{}
	for _, p := range info.Pictures {
		dirs[p.Directory] = append(dirs[p.Directory], strings.TrimPrefix(p.Path, p.Directory+"/"))
	}
	// Do not infer a rename or removal from an incomplete snapshot.
	protected := []string{}
	for _, issue := range info.Issues {
		if issue.Reason != "ambiguous" {
			protected = append(protected, issue.Path)
		}
	}
	protected = append(protected, info.Unreadable...)
	keep, _ := json.Marshal(protected)
	if len(dirs) == 1 {
		for dir, names := range dirs {
			exec(`UPDATE picture_sets ps SET directory=$2 WHERE scene_id=$1 AND NOT manual AND directory<>$2
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text($4::jsonb) AS keep(path)
 WHERE ps.directory=keep.path OR starts_with(keep.path,ps.directory||'/'))
 AND (SELECT count(*) FROM picture_sets WHERE scene_id=$1 AND NOT manual)=1
 AND (SELECT array_agg(substr(path,length(ps.directory)+2) ORDER BY ordinal,id) FROM pictures WHERE set_id=ps.id)=$3::text[]`, sid, dir, names, string(keep))
		}
	}
	sets := map[string]int64{}
	for _, p := range info.Pictures {
		dir := p.Directory
		if sets[dir] == 0 {
			sets[dir] = key("INSERT INTO picture_sets(scene_id,directory) VALUES($1,$2) ON CONFLICT(scene_id,directory) DO UPDATE SET directory=excluded.directory RETURNING id", sid, dir)
		}
		exec(`INSERT INTO pictures(set_id,path,width,height,thumbnail_webp_path,ordinal,fingerprint)
 SELECT $1,$2,$3,$4,$5,$6,$7 WHERE NOT EXISTS(SELECT FROM pictures p JOIN picture_sets ps ON ps.id=p.set_id WHERE p.path=$2 AND ps.manual) ON CONFLICT(set_id,path) DO UPDATE SET width=excluded.width,height=excluded.height,ordinal=excluded.ordinal,thumbnail_webp_path=excluded.thumbnail_webp_path,fingerprint=excluded.fingerprint`, sets[dir], p.Path, p.Width, p.Height, p.Thumbnail, p.Order, p.Fingerprint)
	}
	paths := []string{}
	for _, p := range info.Pictures {
		paths = append(paths, p.Path)
	}
	list, _ := json.Marshal(paths)
	exec("DELETE FROM pictures p USING picture_sets s WHERE s.scene_id=$1 AND s.id=p.set_id AND NOT s.manual AND p.path NOT IN (SELECT jsonb_array_elements_text($2::jsonb)) AND NOT EXISTS (SELECT FROM jsonb_array_elements_text($3::jsonb) AS keep(path) WHERE p.path=keep.path OR starts_with(p.path,keep.path||'/'))", sid, string(list), string(keep))
	exec("DELETE FROM picture_sets s WHERE scene_id=$1 AND NOT manual AND NOT EXISTS(SELECT FROM set_tags WHERE set_id=s.id) AND NOT EXISTS(SELECT FROM pictures WHERE set_id=s.id)", sid)
	exec(`UPDATE scenes SET (picture_count,has_pictures)=(SELECT count(*),count(*)>0 FROM pictures p JOIN picture_sets ps ON ps.id=p.set_id WHERE ps.scene_id=$1) WHERE id=$1`, sid)
	// Replace previous import diagnostics atomically with the new snapshot.
	exec("DELETE FROM media_issues WHERE instance_id=$1 AND movie_id=$2 AND event IN ('Photo','Sidecar')", instance, movie)
	exec(`INSERT INTO media_issues(instance_id,movie_id,event,path,reason)
 SELECT $1,$2,'Sidecar',directory,'retained' FROM picture_sets ps WHERE scene_id=$3 AND NOT manual
 AND NOT EXISTS(SELECT FROM pictures WHERE set_id=ps.id)`, instance, movie, sid)
	for _, issue := range info.Issues {
		exec(`INSERT INTO media_issues(instance_id,movie_id,event,path,reason) VALUES($1,$2,'Photo',$3,$4) ON CONFLICT DO NOTHING`, instance, movie, displayPath(issue.Path), issue.Reason)
	}
}
