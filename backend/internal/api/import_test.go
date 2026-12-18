package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"nocturne/internal/cache"
	"nocturne/internal/config"
	"nocturne/internal/crypto"
	"nocturne/internal/db"
	"nocturne/internal/imaging"
	"nocturne/internal/search"
	"nocturne/internal/streaming"
	"nocturne/internal/trickplay"
	"nocturne/internal/whisparr"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWhisparr(t *testing.T) {
	dsn, root := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_MEDIA")
	if dsn == "" || root == "" {
		t.Skip("requires disposable database and test media")
	}
	pool, e := db.Open(config.Config{DSN: dsn, Admin: "admin", Password: rand.Text()})
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	session := rand.Text()
	_, e = pool.Exec("INSERT INTO sessions SELECT $1,id,now()+interval '1 hour' FROM users WHERE role='admin' LIMIT 1", digest(session))
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Exec("DELETE FROM sessions WHERE digest=$1", digest(session))
	var incomplete, partialGenres, offline, removed88 atomic.Bool
	var calls88 atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			w.WriteHeader(401)
			return
		}
		m := `{"id":42,"movieFileId":21,"hasFile":true,"title":"Test","movieFile":{"path":"/data/movie.mp4"},"genres":["Blue"],"tags":[3],"studioForeignId":"a","credits":[{"performerForeignId":"b"}],"images":[{"coverType":"poster","url":"/cover"}]}`
		if incomplete.Load() {
			m = strings.Replace(m, `"genres":["Blue"],"tags":[3],`, `"tags":[],`, 1)
		}
		if partialGenres.Load() {
			m = strings.Replace(m, `"Blue"`, `"Other"`, 1)
		}
		switch r.URL.Path {
		case "/api/v3/system/status":
			fmt.Fprint(w, `{"version":"3.0"}`)
		case "/api/v3/movie":
			fmt.Fprint(w, "["+m+",{\"id\":66,\"hasFile\":false}]")
		case "/api/v3/movie/42":
			fmt.Fprint(w, m)
		case "/api/v3/movie/901":
			fmt.Fprint(w, `{"id":901,"hasFile":false,"movieFileId":4}`)
		case "/api/v3/movie/88":
			if calls88.Add(1) == 1 || removed88.Load() {
				fmt.Fprint(w, `{"id":88,"hasFile":false}`)
				return
			}
			fmt.Fprint(w, `{"id":88,"title":"Link","hasFile":true,"movieFile":{"path":"/data/Library/link.mp4"},"performerForeignIds":["person88"],"performerNames":["Test Cast"],"images":[{"coverType":"screenshot","url":"/screenshot"}]}`)
		case "/api/v3/credit":
			if r.URL.Query().Get("movieId") != "88" || offline.Load() {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `[{"personName":"Test Cast","performerId":6,"foreignId":"person88","type":"cast","images":[{"coverType":"headshot","url":"/cover"}]}]`)
		case "/screenshot":
			if offline.Load() {
				w.WriteHeader(503)
				return
			}
			http.ServeFile(w, r, root+"/PictURES/img_2.jpg")
		case "/api/v3/movie/77":
			fmt.Fprint(w, `{"id":77,"hasFile":true,"movieFile":{"path":"/data/unknown.mkv"}}`)
		case "/api/v3/tag":
			fmt.Fprint(w, `[{"id":3,"label":"System"}]`)
		case "/api/v3/performer":
			fmt.Fprint(w, `[{"foreignId":"b","fullName":"Test","gender":"female","aliases":["Alias"]}]`)
		case "/api/v3/studio":
			fmt.Fprint(w, `[{"foreignId":"a","title":"Studio"}]`)
		case "/cover":
			http.ServeFile(w, r, root+"/PictURES/img_2.jpg")
		default:
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	v, _ := crypto.New(strings.Repeat("aa", 32))
	worker := &whisparr.Worker{DB: pool, Root: root, Cache: imaging.Cache{Dir: filepath.Join(t.TempDir(), "images")}, Vault: v}
	router := chi.NewRouter()
	ctxVideo, stopVideo := context.WithCancel(t.Context())
	s := &server{ctx: ctxVideo, db: pool, streams: streaming.New(ctxVideo, root, t.TempDir(), false, time.Minute, nil), previews: trickplay.New(ctxVideo, pool, root, t.TempDir(), nil)}
	defer stopVideo()
	worker.Preview = func(id int64) { s.previews.Queue(id, false) }
	if endpoint := os.Getenv("TEST_MEILI_URL"); endpoint != "" {
		s.index = search.New(pool, endpoint, os.Getenv("TEST_MEILI_KEY"))
		if e = s.index.Sync(t.Context(), true); e != nil {
			t.Fatal(e)
		}
		worker.Changed = s.index.Changed
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); s.index.Run(ctx) }()
		defer func() { cancel(); <-done }()
	}
	s.adminRoutes(router)
	s.importRoutes(router, worker)
	s.photoRoutes(router, worker)
	var token string
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: cookieName, Value: session})
		r.Header.Set("X-Webhook-Token", token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: got %d expected %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for worker.Status().Running && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if st := worker.Status(); st.Running || st.Error != "" {
			t.Fatal(st)
		}
	}
	const base = "/api/admin/whisparr"
	const hook = "/api/webhooks/whisparr"
	call("POST", hook, "{}", 401)
	call("POST", base+"/scan", "{}", 422)
	data := call("POST", base, fmt.Sprintf(`{"url":%q,"api_key":"secret","mappings":[{"from":"/data","to":"/media"}]}`, mock.URL), 201)
	var created struct {
		Instance whisparr.Instance
		Token    string `json:"webhook_token"`
	}
	if json.Unmarshal([]byte(data), &created) != nil || created.Token == "" {
		t.Fatal("create")
	}
	token = created.Token
	id := created.Instance.ID
	defer pool.Exec("DELETE FROM whisparr_instances WHERE id=$1", id)
	if strings.Contains(call("GET", base, "", 200), "secret") {
		t.Fatal("secret leak")
	}
	body := fmt.Sprintf(`{"id":%d}`, id)
	rotated := call("POST", base+"/rotate", body, 200)
	call("POST", hook, `{"eventType":"Test"}`, 401)
	var rotation struct {
		Token string `json:"webhook_token"`
	}
	if json.Unmarshal([]byte(rotated), &rotation) != nil || rotation.Token == "" {
		t.Fatal("rotation")
	}
	token = rotation.Token
	// Restart with accepted deliveries on disk. A stale delete must not remove
	// the replacement, while the matching file must be removed.
	if _, err := pool.Exec(`INSERT INTO scenes(instance_id,whisparr_id,file_id,title,path) VALUES ($1,901,4,'keep','/media/keep.mp4'),($1,902,3,'remove','/media/remove.mp4');
 INSERT INTO webhook_inbox(instance_id,movie_id,file_id,event) VALUES ($1,901,3,'MovieFileDelete'),($1,902,3,'MovieFileDelete')`, id); err != nil {
		t.Fatal(err)
	}
	worker.Report(t.Context(), id, 901, "Photo", "/media/keep.jpg", "read")
	worker.Recover(t.Context())
	wait()
	var recovered bool
	if err := pool.QueryRow(`SELECT NOT EXISTS(SELECT FROM webhook_inbox) AND EXISTS(SELECT FROM scenes WHERE instance_id=$1 AND whisparr_id=901) AND NOT EXISTS(SELECT FROM scenes WHERE instance_id=$1 AND whisparr_id=902)`, id).Scan(&recovered); err != nil || !recovered {
		t.Fatal("webhook recovery", err)
	}
	if !strings.Contains(call("GET", "/api/admin/issues", "", 200), "keep.jpg") {
		t.Fatal("stale delete erased other issues")
	}
	// A contradictory response is no proof of removal. Resume the last
	// attempt and discard only its diagnostic, retaining the current file.
	if _, err := pool.Exec(`INSERT INTO webhook_inbox(instance_id,movie_id,file_id,event,attempts)
 VALUES($1,901,0,'MovieFileDelete',3)`, id); err != nil {
		t.Fatal(err)
	}
	worker.Recover(t.Context())
	for until := time.Now().Add(5 * time.Second); worker.Status().Running && time.Now().Before(until); {
		time.Sleep(20 * time.Millisecond)
	}
	var failedID int64
	if err := pool.QueryRow(`SELECT w.id FROM webhook_inbox w JOIN scenes s ON s.instance_id=w.instance_id AND s.whisparr_id=w.movie_id
 WHERE w.instance_id=$1 AND w.movie_id=901 AND w.failed AND w.failure_reason='file_pending' AND s.file_id=4`, id).Scan(&failedID); err != nil {
		t.Fatal("ambiguous deletion", err)
	}
	call("POST", "/api/admin/retry", fmt.Sprintf(`{"instance_id":%d,"movie_id":901,"delivery_id":%d,"dismiss":true}`, id, failedID), 204)
	// Terminal failures retain the original event, independent of other
	// issues. A manual retry cannot be replayed twice or change its target.
	var delivery int64
	if err := pool.QueryRow(`INSERT INTO webhook_inbox(instance_id,movie_id,file_id,event,failed,attempts)
 VALUES($1,901,4,'MovieFileDelete',true,4) RETURNING id`, id).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	if data := call("GET", "/api/admin/issues", "", 200); !strings.Contains(data, fmt.Sprintf(`"delivery_id":%d`, delivery)) {
		t.Fatal(data)
	}
	retryBody := fmt.Sprintf(`{"instance_id":%d,"movie_id":901,"delivery_id":%d}`, id, delivery)
	call("POST", "/api/admin/retry", fmt.Sprintf(`{"instance_id":%d,"movie_id":902,"delivery_id":%d,"dismiss":true}`, id, delivery), 404)
	call("POST", "/api/admin/retry", retryBody, 202)
	wait()
	call("POST", "/api/admin/retry", retryBody, 409)
	if err := pool.QueryRow(`SELECT NOT EXISTS(SELECT FROM scenes WHERE instance_id=$1 AND whisparr_id=901)
 AND NOT EXISTS(SELECT FROM webhook_inbox WHERE instance_id=$1) AND NOT EXISTS(SELECT FROM media_issues WHERE instance_id=$1 AND movie_id=901)`, id).Scan(&recovered); err != nil || !recovered {
		t.Fatal("failed delete was not retried", err)
	}
	call("POST", hook, `{"eventType":"Test"}`, 204)
	call("PUT", base, body, 200)
	call("POST", base+"/test", body, 204)
	const library = "/api/admin/library"
	defer pool.Exec("UPDATE library_settings SET path='/media'")
	if err := os.Symlink("PictURES", root+"/alias"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "/media2", "/media/../media", "/media/movie.mp4", "/media/alias", "/media/missing"} {
		call("POST", library, fmt.Sprintf(`{"path":%q}`, bad), 422)
	}
	call("POST", library, `{"path":"/media/PictURES/"}`, 204)
	if !strings.Contains(call("GET", library, "", 200), `"/media/PictURES"`) {
		t.Fatal("path not persisted")
	}
	call("POST", base+"/sync", body, 202)
	wait()
	if worker.Status().Processed != 0 {
		t.Fatal("out-of-scope movie imported")
	}
	paths := call("GET", "/api/admin/inventory", "", 200)
	if !strings.Contains(paths, "img_2.jpg") || strings.Contains(paths, "movie.mp4") {
		t.Fatal(paths)
	}
	// The link is in the library, its original is only a playback source.
	if err := os.Mkdir(root+"/Library", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../movie.mp4", root+"/Library/link.mp4"); err != nil {
		t.Fatal(err)
	}
	call("POST", library, `{"path":"/media/Library"}`, 204)
	if strings.Contains(call("GET", "/api/admin/inventory", "", 200), "img_2.jpg") {
		t.Fatal("stale open files")
	}
	call("POST", hook, `{"eventType":"Download","movie":{"id":88}}`, 202)
	wait()
	if worker.Status().Processed != 1 || calls88.Load() != 2 {
		t.Fatal(worker.Status())
	}
	call("POST", "/api/admin/inventory", "{}", 202)
	wait()
	if issues := call("GET", "/api/admin/issues", "", 200); strings.Contains(issues, "link.mp4") || strings.Contains(issues, "movie.mp4") {
		t.Fatal(issues)
	}
	// A sparse Eros movie receives its screenshot and flat credits in place.
	checkEros := func() {
		t.Helper()
		var ok bool
		err := pool.QueryRow(`SELECT count(*)=1 FROM scenes s JOIN scene_performers sp ON sp.scene_id=s.id JOIN performers p ON sp.performer_id=p.id
 WHERE s.instance_id=$1 AND s.whisparr_id=88 AND s.poster IS NOT NULL AND p.name='Test Cast' AND p.external_ref='person88' AND p.image IS NOT NULL`, id).Scan(&ok)
		if err != nil || !ok {
			t.Fatal("missing Eros metadata", err)
		}
	}
	checkEros()
	// Import the sidecar separately without re-contacting Whisparr.
	if e := os.Symlink("../PictURES", root+"/Library/pictures"); e != nil {
		t.Fatal(e)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if p := worker.PhotoStatus(); p.Processed != 1 || p.Failed != 0 || p.Running {
		t.Fatal(p)
	}
	var photos int
	if e := pool.QueryRow("SELECT picture_count FROM scenes WHERE instance_id=$1 AND whisparr_id=88", id).Scan(&photos); e != nil || photos != 2 {
		t.Fatal(e, photos)
	}
	// A broken link must not erase the existing pictures or change their IDs.
	snapshot := func() string {
		var ids string
		if err := pool.QueryRow(`SELECT coalesce(string_agg(p.id::text,',' ORDER BY p.id),'') FROM pictures p JOIN picture_sets ps ON ps.id=p.set_id JOIN scenes s ON s.id=ps.scene_id WHERE s.whisparr_id=88`).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	beforeOutage := snapshot()
	var linked int64
	if err := pool.QueryRow("SELECT id FROM scenes WHERE instance_id=$1 AND whisparr_id=88", id).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	var linkedScene struct{ Sets []photoSet }
	if err := json.Unmarshal([]byte(call("GET", fmt.Sprintf("/api/scenes/%d", linked), "", 200)), &linkedScene); err != nil {
		t.Fatal(err)
	}
	firstPicture := linkedScene.Sets[0].Pictures[0]
	linkedPath := root + "/PictURES/" + firstPicture.RelativePath
	call("GET", firstPicture.View, "", 200)
	if err := os.Rename(linkedPath, linkedPath+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("offline", linkedPath); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if worker.PhotoStatus().Failed != 1 || snapshot() != beforeOutage || !strings.Contains(call("GET", "/api/admin/issues", "", 200), firstPicture.RelativePath) {
		t.Fatal("nested link failure unreported")
	}
	if err := os.WriteFile(root+"/PictURES/offline", []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if worker.PhotoStatus().Failed != 1 || snapshot() != beforeOutage {
		t.Fatal("failed substitution removed picture")
	}
	call("GET", firstPicture.View, "", 404)
	call("GET", firstPicture.Original, "", 404)
	call("GET", firstPicture.Thumbnail, "", 200)
	if err := os.Remove(root + "/PictURES/offline"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(linkedPath+".old", linkedPath); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if worker.PhotoStatus().Failed != 0 || strings.Contains(call("GET", "/api/admin/issues", "", 200), firstPicture.RelativePath) {
		t.Fatal("nested link issue persisted")
	}
	call("GET", firstPicture.View, "", 200)
	if err := os.Rename(root+"/PictURES", root+"/offline"); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if worker.PhotoStatus().Failed != 1 || beforeOutage == "" || snapshot() != beforeOutage {
		t.Fatal("lost pictures during outage")
	}
	if err := os.Rename(root+"/offline", root+"/PictURES"); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if worker.PhotoStatus().Failed != 0 || snapshot() != beforeOutage {
		t.Fatal("photo recovery failed")
	}
	call("POST", "/api/admin/queue", `{"paused":true}`, 204)
	defer s.previews.Pause(context.Background(), false)
	if data := call("GET", "/api/admin/system", "", 200); !strings.Contains(data, `"paused":true`) {
		t.Fatal(data)
	}
	call("POST", "/api/admin/queue", `{"paused":false}`, 204)
	if e := os.Remove(root + "/Library/pictures"); e != nil {
		t.Fatal(e)
	}
	call("POST", "/api/admin/photos", "{}", 202)
	wait()
	if snapshot() != "" {
		t.Fatal("confirmed removal ignored")
	}
	offline.Store(true)
	call("POST", hook, `{"eventType":"Rename","movie":{"id":88}}`, 202)
	wait()
	checkEros()
	if issues := call("GET", "/api/admin/issues", "", 200); !strings.Contains(issues, "Credits") || !strings.Contains(issues, "Poster") {
		t.Fatal(issues)
	}
	offline.Store(false)
	call("POST", "/api/admin/retry", fmt.Sprintf(`{"instance_id":%d,"movie_id":88}`, id), 202)
	wait()
	checkEros()
	if issues := call("GET", "/api/admin/issues", "", 200); strings.Contains(issues, "link.mp4") {
		t.Fatal(issues)
	}
	call("POST", hook, `{"eventType":"MovieFileDelete","movie":{"id":88}}`, 202)
	wait()
	checkEros()
	call("GET", fmt.Sprintf("/api/scenes/%d", linked), "", 200)
	removed88.Store(true)
	call("POST", hook, `{"eventType":"MovieFileDelete","movie":{"id":88},"movieFile":{"id":0}}`, 202)
	wait()
	call("GET", fmt.Sprintf("/api/scenes/%d", linked), "", 404)
	call("POST", library, `{"path":"/media"}`, 204)
	call("POST", base+"/sync", body, 202)
	wait()
	if worker.Status().Processed != 1 {
		t.Fatal(worker.Status())
	}
	extra := root + "/unknown.mkv"
	if err := os.WriteFile(extra, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	call("POST", hook, "{}", 400)
	if !strings.Contains(call("GET", "/api/admin/issues", "", 200), "payload") {
		t.Fatal("missing webhook issue")
	}
	for _, movie := range []int{77, 78} {
		call("POST", hook, fmt.Sprintf(`{"eventType":"Rename","movie":{"id":%d}}`, movie), 202)
	}
	for deadline := time.Now().Add(10 * time.Second); worker.Status().Running && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	failures := call("GET", "/api/admin/issues", "", 200)
	if !strings.Contains(failures, "ffprobe") || !strings.Contains(failures, "http_404") || !strings.Contains(failures, "Rename") {
		t.Fatal(failures)
	}
	var failedDelivery int64
	if err := pool.QueryRow("SELECT id FROM webhook_inbox WHERE failed AND movie_id=78 AND instance_id=$1", id).Scan(&failedDelivery); err != nil {
		t.Fatal(err)
	}
	dismiss := fmt.Sprintf(`{"instance_id":%d,"movie_id":78,"delivery_id":%d,"dismiss":true}`, id, failedDelivery)
	call("POST", "/api/admin/retry", dismiss, 204)
	call("POST", "/api/admin/retry", dismiss, 404)
	// A missing instance must not prevent the remaining library from importing.
	if !worker.Scan([]int64{-1, id}) {
		t.Fatal("scan not accepted")
	}
	call("POST", base+"/scan", "{}", 409)
	call("POST", library, `{"path":"/media/PictURES"}`, 409)
	for deadline := time.Now().Add(20 * time.Second); worker.Status().Running && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	var partial whisparr.Status
	if json.Unmarshal([]byte(call("GET", base+"/status", "", 200)), &partial) != nil || partial.Scan.Running || partial.Scan.Completed != 2 || partial.Scan.Processed != 1 || partial.Scan.Failed != 1 || partial.Scan.Error == "" {
		t.Fatal(partial)
	}
	issues := call("GET", "/api/admin/issues", "", 200)
	if !strings.Contains(issues, "upstream") || !strings.Contains(issues, "unknown.mkv") {
		t.Fatal(issues)
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	call("POST", base+"/scan", "{}", 202)
	wait()
	if strings.Contains(call("GET", "/api/admin/issues", "", 200), "unassigned") {
		t.Fatal("stale inventory")
	}
	last := worker.Status().Scan
	if last.Finished == nil || last.Started == nil || last.Running || last.Completed != 1 || last.Processed != 1 || last.Failed != 0 {
		t.Fatal(last)
	}
	var sid int64
	if e = pool.QueryRow("SELECT id FROM scenes WHERE instance_id=$1 AND picture_count=2", id).Scan(&sid); e != nil {
		t.Fatal(e)
	}
	assertIndexed := func(want int) {
		if s.index == nil {
			return
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			res, e := s.index.Find(t.Context(), search.Filters{Page: 1}, []int64{sid}, false)
			if e == nil && res.TotalHits == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("worker did not synchronize movie %d", sid)
	}
	assertIndexed(1)
	var tag int64
	if e = pool.QueryRow("INSERT INTO tags(name,source,owner_id) SELECT $1,'custom',user_id FROM sessions WHERE digest=$2 RETURNING id", rand.Text(), digest(session)).Scan(&tag); e != nil {
		t.Fatal(e)
	}
	defer pool.Exec("DELETE FROM tags WHERE id=$1", tag)
	if _, e = pool.Exec("INSERT INTO scene_tags VALUES($1,$2)", sid, tag); e != nil {
		t.Fatal(e)
	}
	// Reimporting unchanged metadata must not rewrite either join table.
	linkVersions := func() string {
		var versions string
		if err := pool.QueryRow(`SELECT string_agg(version,',' ORDER BY version) FROM (
 SELECT 't'||tag_id||':'||xmin::text AS version FROM scene_tags WHERE scene_id=$1
 UNION ALL SELECT 'p'||performer_id||':'||xmin::text FROM scene_performers WHERE scene_id=$1) a`, sid).Scan(&versions); err != nil {
			t.Fatal(err)
		}
		return versions
	}
	beforeLinks := linkVersions()
	for _, event := range []string{"Download", "Rename"} {
		call("POST", hook, fmt.Sprintf(`{"eventType":%q,"movie":{"id":42}}`, event), 202)
		wait()
	}
	if linkVersions() != beforeLinks {
		t.Fatal("unchanged links were rewritten")
	}
	if worker.Status().Scan != last {
		t.Fatal("webhook replaced manual status")
	}
	scene := fmt.Sprintf("/api/scenes/%d", sid)
	var detail struct {
		Trickplay string
		Sets      []photoSet
		Poster    string
		Tags      []any
	}
	if json.Unmarshal([]byte(call("GET", scene, "", 200)), &detail) != nil || len(detail.Tags) != 3 || len(detail.Sets) != 1 || detail.Poster == "" {
		t.Fatal("bad detail")
	}
	call("POST", fmt.Sprintf("/api/admin/trickplay?id=%d", sid), "{}", 202)
	var vtt string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		r := httptest.NewRequest("GET", detail.Trickplay, nil)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: session})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code == 200 {
			vtt = w.Body.String()
			break
		}
		if w.Code != 202 {
			t.Fatal(w.Code)
		}
		time.Sleep(50 * time.Millisecond)
	}
	sprite := regexp.MustCompile(`/api/media/[^#]+\.webp[^#]+`).FindString(vtt)
	if sprite == "" || !strings.Contains(vtt, "#xywh=0,0,160,90") {
		t.Fatal(vtt)
	}
	if !strings.HasPrefix(call("GET", sprite, "", 200), "RIFF") {
		t.Fatal("WebP missing")
	}
	if s.index != nil {
		for _, kind := range []string{"thumbnail", "trickplay"} {
			var found struct{ Total int }
			if json.Unmarshal([]byte(call("GET", "/api/search?missing="+kind, "", 200)), &found) != nil || found.Total != 0 {
				t.Fatal("unexpected missing asset", kind, found)
			}
		}
	}
	type playback struct {
		Mode, URL string
		Offset    float64 `json:"offset_seconds"`
	}
	var direct, hls playback
	if status, err := s.previews.Status(t.Context()); err != nil || status.PlaybackHold {
		t.Fatal("unexpected preview hold before playback", status, err)
	}
	if json.Unmarshal([]byte(call("GET", scene+"/playback?quality=original", "", 200)), &direct) != nil || direct.Mode != "direct" {
		t.Fatal(direct)
	}
	if status, err := s.previews.Status(t.Context()); err != nil || !status.PlaybackHold || status.Paused || status.ETA != 0 {
		t.Fatal("expected temporary preview hold", status, err)
	}
	ranged := func(path string) {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: session})
		r.Header.Set("Range", "bytes=0-63")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 206 || w.Body.Len() != 64 || !strings.HasPrefix(w.Header().Get("Content-Range"), "bytes 0-63/") {
			t.Fatal(w.Code, w.Body.Len())
		}
	}
	ranged(direct.URL)
	limit := func(n int) {
		if _, err := pool.Exec("UPDATE users SET max_mbps=$1,max_transcodes=$1 WHERE id=(SELECT user_id FROM sessions WHERE digest=$2)", n, digest(session)); err != nil {
			t.Fatal(err)
		}
	}
	limit(1)
	defer limit(0)
	call("GET", direct.URL, "", 403)
	if json.Unmarshal([]byte(call("GET", scene+"/playback", "", 200)), &hls) != nil || hls.Mode != "transcode" {
		t.Fatal(hls)
	}
	call("GET", scene+"/playback?client=other", "", 429)
	limit(0)
	call("GET", direct.URL+"bad", "", 403)
	call("GET", scene+"/playback?quality=480&offset_seconds=NaN", "", 400)
	if json.Unmarshal([]byte(call("GET", scene+"/playback?quality=480&offset_seconds=0.25", "", 200)), &hls) != nil || hls.Mode != "transcode" || hls.Offset != 0.25 {
		t.Fatal(hls)
	}
	manifest := call("GET", hls.URL, "", 200)
	assets := regexp.MustCompile(`/api/media/[^"\s]+`).FindAllString(manifest, -1)
	if len(assets) < 2 {
		t.Fatal(manifest)
	}
	for _, asset := range assets {
		if !strings.Contains(asset, "&sig=") || len(call("GET", asset, "", 200)) == 0 {
			t.Fatal("unsigned or empty media")
		}
		call("GET", asset+"x", "", 403)
	}
	pic := detail.Sets[0].Pictures[0]
	ranged(pic.Original)
	var original string
	if e = pool.QueryRow("SELECT path FROM pictures WHERE id=$1", pic.ID).Scan(&original); e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec("UPDATE pictures SET path='/media/../escape.jpg',thumbnail_webp_path='../outside.webp' WHERE id=$1", pic.ID); e != nil {
		t.Fatal(e)
	}
	call("GET", pic.Original, "", 404)
	call("GET", pic.Thumbnail, "", 404)
	if _, e = pool.Exec("UPDATE pictures SET path=$1 WHERE id=$2", original, pic.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.repair(t.Context(), root, worker.Cache); e != nil {
		t.Fatal(e)
	}
	call("GET", pic.Thumbnail, "", 200)
	if os.Getenv("TEST_LIVE_PLAYER") == "1" {
		router.Get("/api/auth/me", s.me)
		router.Get("/api/health", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, obj{"postgres": true}) })
		live := httptest.NewServer(router)
		defer live.Close()
		cmd := exec.CommandContext(t.Context(), "node", "tests/live-player.mjs", strings.TrimPrefix(scene, "/api"))
		cmd.Dir = "../../../frontend"
		cmd.Env = append(os.Environ(), "API_ORIGIN="+live.URL, "TEST_SESSION="+session)
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("browser: %v %s", e, regexp.MustCompile(`sig=[a-f0-9]+`).ReplaceAllString(string(b), "sig=..."))
		}
	}
	call("GET", detail.Poster, "", 200)
	call("GET", pic.Thumbnail, "", 200)
	call("GET", pic.Original, "", 200)
	call("GET", pic.Original+"a", "", 403)
	// A valid session-bound signature cannot override a later deny rule.
	var denied int64
	if e = pool.QueryRow(`INSERT INTO user_tag_rules(user_id,tag_id,policy)
 SELECT se.user_id,t.id,'deny' FROM sessions se CROSS JOIN tags t JOIN scene_tags st ON st.tag_id=t.id
 WHERE se.digest=$1 AND st.scene_id=$2 AND t.source='stashdb' RETURNING tag_id`, digest(session), sid).Scan(&denied); e != nil {
		t.Fatal(e)
	}
	clearRule := func() {
		pool.Exec("DELETE FROM user_tag_rules WHERE tag_id=$1 AND user_id=(SELECT user_id FROM sessions WHERE digest=$2)", denied, digest(session))
	}
	defer clearRule()
	incomplete.Store(true)
	call("POST", base+"/sync", body, 202)
	wait()
	incomplete.Store(false)
	var upstream int
	if err := pool.QueryRow("SELECT count(*) FROM scene_tags st JOIN tags t ON st.tag_id=t.id WHERE st.scene_id=$1 AND source IN ('stashdb','whisparr')", sid).Scan(&upstream); err != nil || upstream != 2 {
		t.Fatal(upstream, err)
	}
	partialGenres.Store(true)
	call("POST", base+"/sync", body, 202)
	wait()
	partialGenres.Store(false)
	for _, path := range append(assets, hls.URL, direct.URL, detail.Trickplay, sprite, scene+"/playback") {
		call("GET", path, "", 404)
	}
	call("GET", pic.Original, "", 404)
	call("GET", pic.Thumbnail, "", 404)
	call("GET", detail.Poster, "", 404)
	call("GET", scene, "", 404)
	if raw := call("GET", "/api/photos", "", 200); strings.TrimSpace(raw) != "[]" {
		t.Fatal("hidden photo set")
	}
	clearRule()
	if s.index != nil {
		var home struct {
			Recent    []struct{ Poster string }
			Trickplay string
			Sets      []photoSet
		}
		if json.Unmarshal([]byte(call("GET", "/api/home", "", 200)), &home) != nil || len(home.Sets) != 1 || len(home.Recent) != 1 {
			t.Fatal("home")
		}
		call("GET", home.Recent[0].Poster, "", 200)
		call("GET", home.Sets[0].Cover, "", 200)
		if !strings.Contains(call("GET", "/api/search?pictures=1", "", 200), "poster") {
			t.Fatal("photos filter")
		}
	}
	call("POST", hook, `{"eventType":"MovieFileDelete","movie":{"id":42},"movieFile":{"id":21}}`, 202)
	wait()
	call("GET", scene, "", 404)
	assertIndexed(0)
	// The same video can be curated locally and later claimed by Whisparr in place.
	call("POST", "/api/admin/inventory", "{}", 202)
	wait()
	inventory := call("GET", "/api/admin/inventory?q=movie", "", 200)
	if !strings.Contains(inventory, "movie.mp4") {
		t.Fatal(inventory)
	}
	const curate = "/api/admin/curate"
	call("POST", curate, `{"title":"Rejected","paths":["/media/../escape.jpg"]}`, 409)
	var local struct{ ID int64 }
	readID := func(raw string) int64 {
		t.Helper()
		if json.Unmarshal([]byte(raw), &local) != nil || local.ID == 0 {
			t.Fatal(raw)
		}
		return local.ID
	}
	video := readID(call("POST", curate, `{"title":"Local video","description":"Nocturne","paths":["/media/movie.mp4"],"tags":["Curated"]}`, 200))
	defer pool.Exec("DELETE FROM scenes WHERE id=$1", video)
	defer pool.Exec("DELETE FROM tags WHERE source='local' AND name='Curated'")
	localScene := fmt.Sprintf("/api/scenes/%d", video)
	call("GET", localScene+"/playback", "", 200)
	call("POST", curate, `{"title":"Duplicate","paths":["/media/movie.mp4"]}`, 409)
	call("POST", base+"/sync", body, 202)
	wait()
	updated := call("GET", localScene, "", 200)
	for _, want := range []string{"Local video", "Nocturne", "Curated", "Blue", "System"} {
		if !strings.Contains(updated, want) {
			t.Fatalf("missing %s after import: %s", want, updated)
		}
	}
	call("POST", curate, fmt.Sprintf(`{"id":%d,"title":"Updated"}`, video), 200)
	if !strings.Contains(call("GET", localScene, "", 200), "Updated") {
		t.Fatal("virtual rename")
	}
	// Loose images also work without a video, outside the sidecar directories.
	img, e := os.ReadFile(root + "/PictURES/img_2.jpg")
	if e != nil {
		t.Fatal(e)
	}
	// A nested sidecar extends the existing set. Even identical input bytes have
	// independent IDs and thumbnail paths, while set tags and favorites survive.
	var before struct{ Sets []photoSet }
	if err := json.Unmarshal([]byte(updated), &before); err != nil || len(before.Sets) != 1 {
		t.Fatal(updated)
	}
	originalSet := before.Sets[0]
	call("POST", localScene+"/interaction", `{"favorite":true}`, 204)
	call("POST", "/api/labels", fmt.Sprintf(`{"action":"assign","scene":%d,"set":%d,"id":%d}`, video, originalSet.ID, tag), 200)
	for _, dir := range []string{"Set 10", "Set 2"} {
		folder := root + "/PictURES/Editors Picks/" + dir
		if e = os.MkdirAll(folder, 0755); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(folder+"/01.jpg", img, 0400); e != nil {
			t.Fatal(e)
		}
		defer os.Remove(folder + "/01.jpg")
	}
	var previous []photo
	for range 2 {
		call("POST", base+"/sync", body, 202)
		wait()
		var nested struct {
			Sets     []photoSet
			Favorite bool
			Title    string
			Count    int `json:"picture_count"`
		}
		raw := call("GET", localScene, "", 200)
		if json.Unmarshal([]byte(raw), &nested) != nil || len(nested.Sets) != 1 || nested.Count != 4 || !nested.Favorite || nested.Title != "Updated" {
			t.Fatal(raw)
		}
		current := nested.Sets[0]
		var attached []entity
		if current.ID != originalSet.ID || current.Count != 4 || len(current.Pictures) != 4 || json.Unmarshal(current.Tags, &attached) != nil || len(attached) != 1 || attached[0].ID != tag {
			t.Fatal(string(current.Tags))
		}
		pics := current.Pictures
		names := []string{"Editors Picks/Set 2/01.jpg", "Editors Picks/Set 10/01.jpg", "img_2.jpg", "img_10.jpg"}
		for i, p := range pics {
			if p.RelativePath != names[i] || previous != nil && p.ID != previous[i].ID {
				t.Fatal(i, p.RelativePath)
			}
		}
		if pics[0].ID == pics[1].ID || pics[0].Original == pics[1].Original || pics[0].Thumbnail == pics[1].Thumbnail || pics[2].ID != originalSet.Pictures[0].ID {
			t.Fatal("picture identity collision")
		}
		var keys int
		if e = pool.QueryRow("SELECT count(DISTINCT thumbnail_webp_path) FROM pictures WHERE set_id=$1", current.ID).Scan(&keys); e != nil || keys != 4 {
			t.Fatal(keys, e)
		}
		for _, p := range pics[:2] {
			if call("GET", p.Original, "", 200) != string(img) {
				t.Fatal("wrong original")
			}
			call("GET", p.Thumbnail, "", 200)
		}
		previous = pics
	}
	rescan := func() string {
		call("POST", base+"/sync", body, 202)
		wait()
		return call("GET", "/api/admin/issues", "", 200)
	}
	if e = os.Rename(root+"/PictURES", root+"/Gallery"); e != nil {
		t.Fatal(e)
	}
	rescan()
	checkSet := func(total int) {
		var n int
		if err := pool.QueryRow("SELECT count(*) FROM pictures p JOIN set_tags st USING(set_id) WHERE p.set_id=$1 AND st.tag_id=$2", originalSet.ID, tag).Scan(&n); err != nil || n != total {
			t.Fatal("tagged set", n, err)
		}
	}
	checkSet(4)
	// Cache exhaustion is a storage error, not four broken files. Preserve
	// the last complete snapshot until the next successful import.
	worker.Cache.Budget = &cache.Budget{Root: filepath.Dir(worker.Cache.Dir), Max: 1}
	call("POST", base+"/sync", body, 202)
	for deadline := time.Now().Add(20 * time.Second); worker.Status().Running && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if st := worker.Status(); st.Running || st.Scan.Failed != 1 || st.Scan.Processed != 0 {
		t.Fatal(st)
	}
	worker.Cache.Budget = nil
	if !strings.Contains(call("GET", "/api/admin/issues", "", 200), "cache_full") {
		t.Fatal("missing cache warning")
	}
	checkSet(4)
	bad := root + "/Gallery/empty.jpg"
	if e = os.WriteFile(bad, nil, 0600); e != nil {
		t.Fatal(e)
	}
	if report := rescan(); !strings.Contains(report, "ffprobe") || strings.Contains(report, "cache_full") {
		t.Fatal("expected current image warning only", report)
	}
	checkSet(4)
	if e = os.Remove(bad); e != nil {
		t.Fatal(e)
	}
	extraVideo := root + "/second.mkv"
	if e = os.WriteFile(extraVideo, nil, 0600); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(rescan(), "ambiguous") {
		t.Fatal("missing ambiguity report")
	}
	checkSet(0)
	call("GET", previous[0].Original, "", 404)
	if e = os.Remove(extraVideo); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(rescan(), "ambiguous") {
		t.Fatal("stale ambiguity")
	}
	checkSet(4)
	if e = os.Rename(root+"/Gallery", root+"/PictURES"); e != nil {
		t.Fatal(e)
	}
	rescan()
	checkSet(4)
	for _, name := range []string{"/loose2.jpg", "/loose10.jpg"} {
		if e = os.WriteFile(root+name, img, 0400); e != nil {
			t.Fatal(e)
		}
		defer os.Remove(root + name)
	}
	call("POST", "/api/admin/inventory", "{}", 202)
	wait()
	album := readID(call("POST", curate, `{"title":"Album","paths":["/media/loose10.jpg","/media/loose2.jpg"]}`, 200))
	defer pool.Exec("DELETE FROM scenes WHERE id=$1", album)
	albumPath := fmt.Sprintf("/api/scenes/%d", album)
	call("GET", albumPath+"/playback", "", 404)
	var gallery struct {
		Sets      []photoSet
		PhotoOnly bool `json:"photo_only"`
	}
	if json.Unmarshal([]byte(call("GET", albumPath, "", 200)), &gallery) != nil || !gallery.PhotoOnly || len(gallery.Sets) != 1 || gallery.Sets[0].Count != 2 {
		t.Fatal(gallery)
	}
	set := gallery.Sets[0]
	if call("GET", set.Pictures[0].Original, "", 200) != string(img) {
		t.Fatal("original changed")
	}
	// Existing manual albums did not store their verified fingerprint.
	if _, err := pool.Exec("UPDATE pictures SET fingerprint=NULL WHERE id=$1", set.Pictures[0].ID); err != nil {
		t.Fatal(err)
	}
	call("GET", set.Pictures[0].View, "", 200)
	var upgraded bool
	if err := pool.QueryRow("SELECT fingerprint IS NOT NULL FROM pictures WHERE id=$1", set.Pictures[0].ID).Scan(&upgraded); err != nil || !upgraded {
		t.Fatal("legacy album verification", err)
	}
	label := readID(call("POST", "/api/labels", `{"action":"create","name":"Travel","shared":true}`, 200))
	defer pool.Exec("DELETE FROM tags WHERE id=$1", label)
	labelAction := func(action string, status int) {
		t.Helper()
		call("POST", "/api/labels", fmt.Sprintf(`{"action":%q,"id":%d,"scene":%d,"set":%d,"name":"Island"}`, action, label, album, set.ID), status)
	}
	labelAction("assign", 200)
	labelAction("rename", 200)
	call("POST", "/api/admin/inventory", "{}", 202)
	wait()
	if !strings.Contains(call("GET", albumPath, "", 200), "Island") {
		t.Fatal("missing album tag")
	}
	if s.index != nil {
		for _, filter := range []string{"tag", "exclude"} {
			raw := call("GET", fmt.Sprintf("/api/search?manual=1&%s=%d", filter, label), "", 200)
			if strings.Contains(raw, "Album") != (filter == "tag") {
				t.Fatal(raw)
			}
		}
	}
	if _, e = pool.Exec("INSERT INTO user_tag_rules SELECT user_id,$1,'deny' FROM sessions WHERE digest=$2", label, digest(session)); e != nil {
		t.Fatal(e)
	}
	call("GET", albumPath, "", 404)
	call("GET", set.Pictures[0].Original, "", 404)
	labelAction("remove", 404)
	labelAction("delete", 409)
	if _, e = pool.Exec("DELETE FROM user_tag_rules WHERE tag_id=$1", label); e != nil {
		t.Fatal(e)
	}
	labelAction("remove", 200)
	labelAction("delete", 200)
	call("POST", hook, `{"eventType":"MovieFileDelete","movie":{"id":42},"movieFile":{"id":21}}`, 202)
	wait()
	call("GET", localScene, "", 200)
	call("POST", base+"/sync", body, 202)
	wait()
	call("DELETE", base, body, 204)
	if !strings.Contains(call("GET", localScene, "", 200), "Updated") {
		t.Fatal("lost curation after unlink")
	}
}
