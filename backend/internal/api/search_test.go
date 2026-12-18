package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"nocturne/internal/config"
	"nocturne/internal/db"
	"nocturne/internal/search"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSearchIntegration(t *testing.T) {
	ctx := t.Context()
	dsn, url := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_MEILI_URL")
	if dsn == "" || url == "" {
		t.Skip("requires isolated database and Meilisearch")
	}
	pool, e := db.Open(config.Config{DSN: dsn, Admin: "admin", Password: rand.Text()})
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	key := func(q string, args ...any) int64 {
		var id int64
		if e := pool.QueryRow(q+" RETURNING id", args...).Scan(&id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	exec := func(q string, args ...any) {
		if _, e := pool.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	instance := key("INSERT INTO whisparr_instances(url,api_key_encrypted) VALUES($1,$2)", rand.Text(), make([]byte, 40))
	defer pool.Exec("DELETE FROM whisparr_instances WHERE id=$1", instance)
	user := key("INSERT INTO users(username,password_hash,whitelist_enabled) VALUES($1,'!',true)", rand.Text())
	defer pool.Exec("DELETE FROM users WHERE id=$1", user)
	cookie, admin := rand.Text(), rand.Text()
	exec("INSERT INTO sessions VALUES($1,$2,now()+interval '1 hour')", digest(cookie), user)
	exec("INSERT INTO sessions SELECT $1,id,now()+interval '1 hour' FROM users WHERE role='admin' LIMIT 1", digest(admin))
	defer pool.Exec("DELETE FROM sessions WHERE digest=$1", digest(admin))
	tag := func(name string) int64 {
		return key("INSERT INTO tags(name,source,external_id) VALUES($1,'stashdb',$2)", name, rand.Text())
	}
	a, b := tag("Ball Gag"), tag("Forbidden")
	defer pool.Exec("DELETE FROM tags WHERE id IN ($1,$2)", a, b)
	exec("INSERT INTO user_tag_rules VALUES($1,$2,'allow'),($1,$3,'deny')", user, a, b)
	parent := key("INSERT INTO studios(name) VALUES('Parent')")
	child := key("INSERT INTO studios(name,parent_id) VALUES('Child',$1)", parent)
	defer pool.Exec("DELETE FROM studios WHERE id IN ($1,$2)", parent, child)
	makeScene := func(n int, name string) (int64, int64) {
		id := key(`INSERT INTO scenes(title,instance_id,whisparr_id,path,height,studio_id,release_date,duration_seconds,poster) VALUES($1,$2,$3,$1,2160,$4,'2024-01-01',120,'test.webp')`, name, instance, n, child)
		p := key("INSERT INTO performers(name) VALUES($1)", name)
		exec("INSERT INTO scene_performers VALUES($1,$2)", id, p)
		exec("INSERT INTO scene_tags VALUES($1,$2)", id, a)
		return id, p
	}
	sid, p := makeScene(1, "Aurora")
	hidden, hp := makeScene(2, "Forbidden")
	defer pool.Exec("DELETE FROM performers WHERE id IN ($1,$2)", p, hp)
	exec("INSERT INTO scene_tags VALUES($1,$2)", hidden, b)
	idx := search.New(pool, url, os.Getenv("TEST_MEILI_KEY"))
	if e := idx.Sync(ctx, true); e != nil {
		t.Fatal(e)
	}
	s := &server{ctx: ctx, db: pool, index: idx}
	router := chi.NewRouter()
	s.photoRoutes(router, nil)
	call := func(path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if cookie != admin && strings.Contains(w.Body.String(), "Forbidden") {
			t.Fatal("RBAC leak", path)
		}
		return w.Body.String()
	}
	check := func(query string, n int) {
		t.Helper()
		raw := call("search?"+query, "", 200)
		var data struct {
			Total  int
			Scenes []obj
			Facets map[string][]entity
		}
		if json.Unmarshal([]byte(raw), &data) != nil || data.Total != n || len(data.Scenes) != n {
			t.Fatal(raw)
		}
		if n == 1 && (data.Facets["tags"][0].Count != 1 || data.Facets["resolutions"][0].Count != 1 || !strings.Contains(raw, "/api/media/poster/")) {
			t.Fatal(raw)
		}
	}
	// A warm revision alone is not proof of connectivity.
	// Simulate a service which goes down after a successful index swap.
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/search"):
			w.WriteHeader(503)
		case strings.HasPrefix(r.URL.Path, "/tasks/"):
			fmt.Fprint(w, `{"status":"succeeded"}`)
		default:
			fmt.Fprint(w, `{"taskUid":1}`)
		}
	}))
	defer endpoint.Close()
	s.index = search.New(pool, endpoint.URL, "")
	// Use an already synchronized catalog without changes. This second
	// manager exercises the same warm-index code path in isolation.
	if err := s.index.Sync(ctx, true); err != nil {
		t.Fatal(err)
	}
	check("", 1)
	check("unseen=1", 1)
	check("missing=trickplay", 1)
	check("favorite=1", 0)
	call("search?q=Aurora", "", 503)
	// A cold or rebuilding index must not block unfiltered browsing. The SQL
	// path must keep the same allow/deny rules, counts and signed covers.
	s.index = search.New(pool, "http://127.0.0.1:1", "")
	check("", 1)
	check("page=1", 1)
	check("missing=trickplay", 1)
	check("favorite=1", 0)
	check("unseen=1", 1)
	// A temporary denial on a photo set must also invalidate cached entities.
	setID := key("INSERT INTO picture_sets(scene_id,directory) VALUES($1,'Pictures')", sid)
	exec("INSERT INTO set_tags VALUES($1,$2)", setID, b)
	check("", 0)
	exec("DELETE FROM picture_sets WHERE id=$1", setID)
	check("", 1)
	s.index = idx
	if err := idx.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	rev, err := idx.Revision(ctx)
	if err != nil {
		t.Fatal(err)
	}
	exec("UPDATE scenes SET picture_count=1,has_pictures=true WHERE id=$1", sid)
	exec("UPDATE scenes SET picture_count=2 WHERE id=$1", sid)
	if after, err := idx.Revision(ctx); err != nil || rev != after {
		t.Fatal("photos invalidated catalogue", after, err)
	}
	check("pictures=1", 1)
	check("has_pictures=true&q=ballgag", 1)
	var pending int
	if err := pool.QueryRow("SELECT count(*) FROM photo_index_queue WHERE scene_id=$1", sid).Scan(&pending); err != nil || pending != 1 {
		t.Fatal("read waited for photo indexing", pending, err)
	}
	for _, want := range []int{1, 0} {
		if want == 0 {
			exec("UPDATE scenes SET picture_count=0,has_pictures=false WHERE id=$1", sid)
			check("pictures=1", 0)
		}
		if err := idx.Sync(ctx, false); err != nil {
			t.Fatal(err)
		}
		res, err := idx.Find(ctx, search.Filters{Page: 1, Pictures: true}, []int64{sid}, false)
		if err != nil || res.TotalHits != want {
			t.Fatal("photo index", res.TotalHits, err)
		}
	}
	check("q=Aurrora", 1)
	check("q=ballgag", 1)
	check("q=ballgags", 1)
	if !strings.Contains(call("suggest?q=ballgags", "", 200), "Ball Gag") {
		t.Fatal("missing compact tag suggestion")
	}
	check("missing=thumbnail&height=2160&unseen=1", 1)
	check("missing=performers", 0)
	check("missing=tags", 0)
	check("missing=trickplay", 1)
	call("search?missing=unknown", "", 400)
	call("mixes", `{"name":"Bad","query":"user_id=1"}`, 400)
	call("mixes", `{"name":"Bad","query":"tag=bad"}`, 400)
	payload := fmt.Sprintf(`{"name":"Aurora mix","query":"tag=%d&performer=%d&height=2160&page=3"}`, a, p)
	var saved mix
	if json.Unmarshal([]byte(call("mixes", payload, 201)), &saved) != nil || saved.ID == 0 || strings.Contains(saved.Query, "page") {
		t.Fatal(saved)
	}
	call("mixes", payload, 409)
	check(saved.Query, 1)
	if !strings.Contains(call("mixes", "", 200), saved.Name) {
		t.Fatal("mix missing")
	}
	check(fmt.Sprintf("tag=%d&performer=%d&studio=%d&height=2160&year=2024&min_duration=2&max_duration=2", a, p, parent), 1)
	check(fmt.Sprintf("exclude_tags=%d", a), 0)
	check(fmt.Sprintf("include_tags=%d,%d&tag_mode=OR&performers=%d,%d&performer_mode=OR", a, b, p, hp), 1)
	check(fmt.Sprintf("tag=%d&tag=%d", a, b), 0)
	check("favorite=1", 0)
	check("has_pictures=true", 0)
	check("resolution=720p", 0)
	check("min_year=2025", 0)
	check("max_duration=1", 0)
	check(fmt.Sprintf("performer=%d&performer=%d", p, hp), 0)
	if !strings.Contains(call("suggest?q=Aurrora", "", 200), "Aurora") {
		t.Fatal("typo-tolerant autocomplete")
	}
	if !strings.Contains(call(fmt.Sprintf("studios/%d", parent), "", 200), "Child") {
		t.Fatal("missing sub-studio")
	}
	for _, path := range []string{"home", "suggest?q=Forbid", "performers", "tags", "studios", "photos", fmt.Sprintf("studios/%d", parent), fmt.Sprintf("performers/%d", p)} {
		call(path, "", 200)
	}
	call(fmt.Sprintf("scenes/%d", hidden), "", 404)
	call(fmt.Sprintf("performers/%d", hp), "", 404)
	call("admin/search/reindex", "{}", 403)
	call("admin/search/status", "", 403)
	call("search?tag=1%20OR%202", "", 400)
	scene := fmt.Sprintf("scenes/%d", sid)
	// Exercise SQL paging independently of the scenes on the first page.
	exec(`WITH sets AS (INSERT INTO picture_sets(scene_id,directory) SELECT $1,'album'||n FROM generate_series(1,37)n RETURNING id)
 INSERT INTO pictures(set_id,path,width,height) SELECT id,'cover',1,1 FROM sets`, sid)
	var paged struct {
		Sets     []photoSet
		Total    int
		SetCount int `json:"set_count"`
	}
	if json.Unmarshal([]byte(call("photos?page=2", "", 200)), &paged) != nil || paged.Total != 37 || len(paged.Sets) != 1 {
		t.Fatal("photo page", paged.Total, len(paged.Sets))
	}
	if json.Unmarshal([]byte(call(fmt.Sprintf("performers/%d?set_page=2", p), "", 200)), &paged) != nil || paged.SetCount != 37 || len(paged.Sets) != 1 {
		t.Fatal("profile page")
	}
	if json.Unmarshal([]byte(call("photos?page=3", "", 200)), &paged) != nil || paged.Total != 37 || len(paged.Sets) != 0 {
		t.Fatal("missing total beyond last page", paged)
	}
	if json.Unmarshal([]byte(call(fmt.Sprintf("performers/%d?set_page=3", p), "", 200)), &paged) != nil || paged.SetCount != 37 || len(paged.Sets) != 0 {
		t.Fatal("missing profile total beyond last page", paged)
	}
	if json.Unmarshal([]byte(call("home", "", 200)), &paged) != nil || len(paged.Sets) != 20 {
		t.Fatal("home limit")
	}
	call("photos?page=-1", "", 400)
	exec("DELETE FROM picture_sets WHERE scene_id=$1", sid)
	call(scene+"/interaction", `{"favorite":true,"rating":4}`, 204)
	call(scene+"/interaction", `{"progress_seconds":30}`, 204)
	check("favorites_only=true&unseen=1", 1)
	call(scene+"/interaction", `{"progress_seconds":120,"ended":true}`, 204)
	check("unwatched_only=1", 0)
	for range 2 {
		call(scene+"/interaction", `{"progress_seconds":120,"ended":true,"playback_id":"0123456789abcdef0123456789abcdef"}`, 204)
	}
	var watches int
	if err := pool.QueryRow("SELECT watch_count FROM user_scene_interactions WHERE scene_id=$1 AND user_id=$2", sid, user).Scan(&watches); err != nil || watches != 2 {
		t.Fatal("completion counted incorrectly", watches, err)
	}
	call(scene+"/interaction", `{"progress_seconds":120,"ended":true,"playback_id":"invalid"}`, 400)
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); idx.Run(run) }()
	defer func() { stop(); <-done }()
	// A committed tag must be acknowledged independently of Meilisearch.
	s.index = search.New(pool, "http://127.0.0.1:1", "")
	var private entity
	if json.Unmarshal([]byte(call(scene+"/tags", `{"name":"Private"}`, 201)), &private) != nil {
		t.Fatal("tag")
	}
	s.index = idx
	check(fmt.Sprintf("tag=%d", private.ID), 1)
	call("labels", `{"action":"create","name":"Unsafe","shared":true}`, 403)
	call("labels", fmt.Sprintf(`{"action":"assign","scene":%d,"id":%d}`, hidden, private.ID), 404)
	call("labels", fmt.Sprintf(`{"action":"delete","id":%d}`, a), 404)
	call("labels", fmt.Sprintf(`{"action":"rename","name":"New","id":%d}`, private.ID), 200)
	call("labels", fmt.Sprintf(`{"action":"remove","scene":%d,"id":%d}`, sid, private.ID), 200)
	check(fmt.Sprintf("tag=%d", private.ID), 0)
	call("labels", fmt.Sprintf(`{"action":"assign","scene":%d,"id":%d}`, sid, private.ID), 200)
	check(fmt.Sprintf("tag=%d&tag=%d", private.ID, a), 1)
	call("labels", fmt.Sprintf(`{"action":"rename","name":"Private","id":%d}`, private.ID), 200)
	restricted := cookie
	cookie = admin
	call("labels", fmt.Sprintf(`{"action":"delete","id":%d}`, private.ID), 404)
	if strings.Contains(call("labels", "", 200), "Private") {
		t.Fatal("private tag exposed")
	}
	remove := fmt.Sprintf(`{"id":%d}`, saved.ID)
	if strings.Contains(call("mixes", "", 200), saved.Name) {
		t.Fatal("mix leaked")
	}
	call("mixes/delete", remove, 404)
	call("admin/search/reindex", "{}", 202)
	call("admin/search/reindex", "{}", 409)
	var status search.ReindexStatus
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		if json.Unmarshal([]byte(call("admin/search/status", "", 200)), &status) != nil {
			t.Fatal("invalid reindex status")
		}
		if !status.Running {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if status.Running || status.Stage != "done" || status.Processed < 4 || status.Started == nil || status.Finished == nil || status.Error != "" {
		t.Fatal(status)
	}
	broken := search.New(pool, url, "invalid-key")
	s.index = broken
	call("admin/search/reindex", "{}", 202)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && broken.Status().Running; {
		time.Sleep(20 * time.Millisecond)
	}
	if broken.Status().Error == "" || broken.Status().Finished == nil {
		t.Fatal("failure not reported")
	}
	s.index = idx
	if strings.Contains(call("search", "", 200), "Private") {
		t.Fatal("private tag leaked")
	}
	exec("DELETE FROM scene_performers WHERE scene_id=$1", sid)
	exec("DELETE FROM scene_tags WHERE scene_id=$1 AND tag_id=$2", sid, a)
	// A personal tag must not mask missing source metadata.
	for _, missing := range []string{"tags", "performers"} {
		var found struct{ Total int }
		if json.Unmarshal([]byte(call("search?missing="+missing, "", 200)), &found) != nil || found.Total != 1 {
			t.Fatal(missing, found)
		}
	}
	exec("INSERT INTO scene_tags VALUES ($1,$2)", sid, a)
	exec("INSERT INTO scene_performers VALUES ($1,$2)", sid, p)
	cookie = restricted
	exec("DELETE FROM user_tag_rules WHERE user_id=$1 AND policy='allow'", user)
	check("", 0)
	check(saved.Query, 0)
	call("mixes/delete", remove, 204)
	call("mixes/delete", remove, 404)
	call(scene, "", 404)
	exec("DELETE FROM scenes WHERE id=$1", hidden)
	if e := idx.Sync(ctx, false); e != nil {
		t.Fatal(e)
	}
	result, e := idx.Find(ctx, search.Filters{Page: 1}, []int64{hidden}, false)
	if e != nil || result.TotalHits != 0 {
		t.Fatal("index delete failed", e)
	}
}
