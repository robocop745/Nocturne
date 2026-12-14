package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"nocturne/internal/config"
	"nocturne/internal/crypto"
	"nocturne/internal/db"
	"nocturne/internal/imaging"
	"nocturne/internal/whisparr"
	"os"
	"strings"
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
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			w.WriteHeader(401)
			return
		}
		m := `{"id":42,"movieFileId":21,"hasFile":true,"title":"Test","movieFile":{"path":"/data/movie.mp4"},"genres":["Blue"],"tags":[3],"studioForeignId":"a","credits":[{"performerForeignId":"b"}],"images":[{"coverType":"poster","url":"/cover"}]}`
		switch r.URL.Path {
		case "/api/v3/system/status":
			fmt.Fprint(w, `{"version":"3.0"}`)
		case "/api/v3/movie":
			fmt.Fprint(w, "["+m+",{\"id\":66,\"hasFile\":false}]")
		case "/api/v3/movie/42":
			fmt.Fprint(w, m)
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
	worker := &whisparr.Worker{DB: pool, Root: root, Cache: imaging.Cache(t.TempDir()), Vault: v}
	router := chi.NewRouter()
	s := &server{db: pool}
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
	call("PUT", base, body, 200)
	call("POST", base+"/test", body, 204)
	call("POST", base+"/sync", body, 202)
	wait()
	if worker.Status().Processed != 1 {
		t.Fatal(worker.Status())
	}
	var sid int64
	if e = pool.QueryRow("SELECT id FROM scenes WHERE instance_id=$1 AND picture_count=2", id).Scan(&sid); e != nil {
		t.Fatal(e)
	}
	var tag int64
	if e = pool.QueryRow("INSERT INTO tags(name,source,owner_id) SELECT $1,'custom',user_id FROM sessions WHERE digest=$2 RETURNING id", rand.Text(), digest(session)).Scan(&tag); e != nil {
		t.Fatal(e)
	}
	defer pool.Exec("DELETE FROM tags WHERE id=$1", tag)
	if _, e = pool.Exec("INSERT INTO scene_tags VALUES($1,$2)", sid, tag); e != nil {
		t.Fatal(e)
	}
	for _, event := range []string{"Download", "Rename"} {
		call("POST", hook, fmt.Sprintf(`{"eventType":%q,"movie":{"id":42}}`, event), 202)
		wait()
	}
	scene := fmt.Sprintf("/api/scenes/%d", sid)
	var detail struct {
		Sets   []photoSet
		Poster string
		Tags   []any
	}
	if json.Unmarshal([]byte(call("GET", scene, "", 200)), &detail) != nil || len(detail.Tags) != 3 || len(detail.Sets) != 1 || detail.Poster == "" {
		t.Fatal("bad detail")
	}
	pic := detail.Sets[0].Pictures[0]
	call("GET", detail.Poster, "", 200)
	call("GET", pic.Thumbnail, "", 200)
	call("GET", pic.Original, "", 200)
	call("GET", pic.Original+"a", "", 403)
	call("POST", hook, `{"eventType":"MovieFileDelete","movie":{"id":42},"movieFile":{"id":21}}`, 202)
	wait()
	call("GET", scene, "", 404)
	call("DELETE", base, body, 204)
}
