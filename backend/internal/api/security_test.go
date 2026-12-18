package api

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"
	"nocturne/internal/auth"
	"nocturne/internal/config"
	"nocturne/internal/crypto"
	"nocturne/internal/db"
	"nocturne/internal/streaming"
	"nocturne/internal/whisparr"
)

func TestClientIP(t *testing.T) {
	s := server{trusted: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}, peers: map[string]*rate.Limiter{}}
	for _, tc := range []struct{ peer, xff, real, want string }{
		{"192.0.2.1:42", "1.2.3.4", "1.1.1.1", "192.0.2.1"},
		{"10.0.0.2:42", "1.2.3.4, 192.0.2.2, 10.0.0.1", "", "192.0.2.2"},
		{"10.0.0.2:42", "", "::ffff:192.0.2.7", "192.0.2.7"},
		{"10.0.0.2:42", "1.2.3.4, garbage", "1.2.3.4", "10.0.0.2"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", tc.xff)
		r.Header.Set("X-Real-IP", tc.real)
		if got := s.clientIP(r); got != tc.want {
			t.Fatal(got)
		}
	}
	for i := range 6 {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = "10.0.0.2:99"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("1.2.3.%d, 192.0.2.3", i))
		if s.allow(s.clientIP(r)) != (i < 5) {
			t.Fatal("limiter", i)
		}
	}
	if !s.allow("192.0.2.4") {
		t.Fatal("shared limiter")
	}
}
func TestSecurity(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	pool, e := db.Open(config.Config{DSN: dsn, Admin: "admin", Password: rand.Text()})
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	vault, _ := crypto.New(strings.Repeat("cd", 32))
	s := server{db: pool, requireAdmins: true, vault: vault, slots: make(chan struct{}, 3), peers: map[string]*rate.Limiter{}}
	router := chi.NewRouter()
	router.Get("/api/auth/me", s.me)
	router.Post("/api/auth/login", s.login)
	s.securityRoutes(router)
	s.adminRoutes(router)
	name, password := rand.Text(), rand.Text()
	var id int64
	if e = pool.QueryRow("INSERT INTO users(username,password_hash,role) VALUES($1,$2,'admin') RETURNING id", name, auth.Hash(password)).Scan(&id); e != nil {
		t.Fatal(e)
	}
	defer pool.Exec("DELETE FROM users WHERE id=$1", id)
	var cookie *http.Cookie
	call := func(path string, data any, want int) string {
		t.Helper()
		verb := "GET"
		if data != nil {
			verb = "POST"
		}
		b, _ := json.Marshal(data)
		r := httptest.NewRequest(verb, "/api/"+path, strings.NewReader(string(b)))
		r.Header.Set("User-Agent", "security-test")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d expected %d", path, w.Code, want)
		}
		if cs := w.Result().Cookies(); len(cs) > 0 {
			cookie = cs[0]
		}
		return w.Body.String()
	}
	login := func(code string, status int) string {
		t.Helper()
		return call("auth/login", obj{"username": name, "password": password, "code": code}, status)
	}
	if !strings.Contains(login("", 200), `"enroll":true`) {
		t.Fatal("policy")
	}
	call("admin/users", nil, 401)
	first := cookie
	login("", 200)
	var setup struct{ Secret, QR string }
	if json.Unmarshal([]byte(call("auth/setup", obj{"password": password}, 200)), &setup) != nil || !strings.HasPrefix(setup.QR, "data:image/png;base64,") {
		t.Fatal("setup")
	}
	key, e := base32.StdEncoding.DecodeString(setup.Secret)
	if e != nil {
		t.Fatal(e)
	}
	code := auth.Code(key, time.Now().Unix()/30)
	call("auth/activate", obj{"code": "invalid"}, 403)
	var output struct{ Codes []string }
	if json.Unmarshal([]byte(call("auth/activate", obj{"code": code}, 200)), &output) != nil || len(output.Codes) != 10 {
		t.Fatal("codes")
	}
	current := cookie
	cookie = first
	call("auth/me", nil, 401)
	cookie = current
	login(code, 401)
	login(output.Codes[0], 200)
	login(output.Codes[0], 401)
	call("auth/language", obj{"language": "xx"}, 400)
	call("auth/language", obj{"language": "en"}, 204)
	if !strings.Contains(call("auth/me", nil, 200), `"language":"en"`) {
		t.Fatal("language preference")
	}
	var list []struct {
		ID      int64
		Current bool
		Agent   string
	}
	if json.Unmarshal([]byte(call("auth/sessions", nil, 200)), &list) != nil || len(list) != 2 {
		t.Fatal("sessions")
	}
	s.streams = streaming.New(t.Context(), t.TempDir(), t.TempDir(), false, time.Minute, nil)
	var oldStopped, activeStopped bool
	defer s.streams.Track(id, 1, fmt.Sprintf("%x:old", digest(current.Value)), true, func() { oldStopped = true })()
	defer s.streams.Track(id, 1, fmt.Sprintf("%x:active", digest(cookie.Value)), true, func() { activeStopped = true })()
	for _, a := range list {
		if !a.Current {
			call("auth/revoke", obj{"id": a.ID}, 204)
		}
	}
	if !oldStopped || activeStopped {
		t.Fatal("incorrect session stopped")
	}
	active := cookie
	cookie = current
	call("auth/me", nil, 401)
	cookie = active
	user := rand.Text()
	defer pool.Exec("DELETE FROM users WHERE username=$1", user)
	account := obj{"username": user, "password": password, "enabled": true, "role": "user", "whitelist": true, "allowed": []int{}, "blocked": []int{}}
	call("admin/users", account, 204)
	if !strings.Contains(call("admin/users", nil, 200), user) {
		t.Fatal("create")
	}
	var uid int64
	if e = pool.QueryRow("SELECT id FROM users WHERE username=$1", user).Scan(&uid); e != nil {
		t.Fatal(e)
	}
	var tag int64
	if e = pool.QueryRow("INSERT INTO tags(name,source,external_id) VALUES('Public','stashdb',$1) RETURNING id", rand.Text()).Scan(&tag); e != nil {
		t.Fatal(e)
	}
	defer pool.Exec("DELETE FROM tags WHERE id=$1", tag)
	account["id"] = uid
	account["password"] = ""
	account["allowed"] = []int64{tag}
	call("admin/users", account, 204)
	account["blocked"] = []int64{tag}
	call("admin/users", account, 400)
	var policy string
	if pool.QueryRow("SELECT policy FROM user_tag_rules WHERE user_id=$1 AND tag_id=$2", uid, tag).Scan(&policy) != nil || policy != "allow" {
		t.Fatal("tag transaction")
	}
	account["allowed"] = []int64{}
	userSession := rand.Text()
	if _, e = pool.Exec("INSERT INTO sessions(digest,user_id,expires_at) VALUES($1,$2,now()+interval '1 hour')", digest(userSession), uid); e != nil {
		t.Fatal(e)
	}
	cookie = &http.Cookie{Name: cookieName, Value: userSession}
	call("admin/users", nil, 403)
	cookie = active
	// Removing access to one scene must not stop another stream.
	var sceneID, otherID, sharedID int64
	for i, dest := range []*int64{&sceneID, &otherID} {
		if err := pool.QueryRow("INSERT INTO scenes(title,path,manual) VALUES('access',$1,true) RETURNING id", fmt.Sprintf("/media/rule-%d.mp4", i)).Scan(dest); err != nil {
			t.Fatal(err)
		}
		defer pool.Exec("DELETE FROM scenes WHERE id=$1", *dest)
	}
	if _, err := pool.Exec("INSERT INTO scene_tags VALUES($1,$3),($2,$3)", sceneID, otherID, tag); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow("INSERT INTO tags(name,source,external_id) VALUES($1,'local',$2) RETURNING id", rand.Text(), rand.Text()).Scan(&sharedID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("DELETE FROM tags WHERE id=$1", sharedID)
	var deniedStopped, allowedStopped bool
	defer s.streams.Track(uid, sceneID, "restricted", true, func() { deniedStopped = true })()
	defer s.streams.Track(uid, otherID, "other", false, func() { allowedStopped = true })()
	account["allowed"] = []int64{tag}
	account["blocked"] = []int64{sharedID}
	call("admin/users", account, 204)
	if deniedStopped || allowedStopped {
		t.Fatal("authorized streams stopped")
	}
	s.curationRoutes(router, nil)
	call("labels", obj{"action": "assign", "scene": sceneID, "id": sharedID}, 200)
	if !deniedStopped || allowedStopped {
		t.Fatal("shared tag did not selectively revoke access")
	}
	account["allowed"] = []int64{}
	call("admin/users", account, 204)
	if !allowedStopped || activeStopped {
		t.Fatal("whitelist change did not stop affected streams")
	}
	var userStopped bool
	defer s.streams.Track(uid, 1, fmt.Sprintf("%x:user", digest(userSession)), true, func() { userStopped = true })()
	account["enabled"] = false
	call("admin/users", account, 204)
	if !userStopped || activeStopped {
		t.Fatal("incorrect owner stopped")
	}
	cookie = &http.Cookie{Name: cookieName, Value: userSession}
	call("auth/me", nil, 401)
	cookie = active
	account["id"] = id
	call("admin/users", account, 409)
	// Emulate the following time window without sleeping for 30 seconds.
	if _, e = pool.Exec("UPDATE users SET totp_counter=-1 WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	s.peers = map[string]*rate.Limiter{}
	fresh := auth.Code(key, time.Now().Unix()/30)
	login(fresh, 200)
	login(fresh, 401)
	call("auth/revoke", obj{"others": true}, 204)
	if !activeStopped {
		t.Fatal("other session still playing")
	}
	cookie = active
	call("auth/me", nil, 401)

	if os.Getenv("TEST_LIVE_PLAYER") == "1" {
		s.streams = streaming.New(t.Context(), t.TempDir(), t.TempDir(), false, time.Minute, nil)
		router.Get("/api/health", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, obj{"postgres": true}) })
		s.importRoutes(router, &whisparr.Worker{DB: pool, Vault: vault})
		admin, target := rand.Text(), rand.Text()
		if _, e = pool.Exec("INSERT INTO users(username,password_hash,role) VALUES($1,$2,'admin')", admin, auth.Hash(password)); e != nil {
			t.Fatal(e)
		}
		defer pool.Exec("DELETE FROM users WHERE username IN ($1,$2)", admin, target)
		live := httptest.NewServer(router)
		defer live.Close()
		cmd := exec.CommandContext(t.Context(), "node", "tests/live-security.mjs")
		cmd.Dir = "../../../frontend"
		cmd.Env = append(os.Environ(), "API_ORIGIN="+live.URL, "TEST_ADMIN="+admin, "TEST_PASS="+password, "TEST_USER="+target)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("security browser: %v %s", err, out)
		}
	}
}

type revokeOnWrite struct {
	*httptest.ResponseRecorder
	revoke func()
}

func (w *revokeOnWrite) Write(data []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(data)
	if w.revoke != nil {
		w.revoke()
		w.revoke = nil
	}
	return n, err
}

func TestDirectRevokeDuringResponse(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable database")
	}
	pool, err := db.Open(config.Config{DSN: dsn, Admin: "admin", Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	token := rand.Text()
	var uid int64
	if err = pool.QueryRow("INSERT INTO sessions(digest,user_id,expires_at) SELECT $1,id,now()+interval '1 hour' FROM users WHERE role='admin' LIMIT 1 RETURNING user_id", digest(token)).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("DELETE FROM sessions WHERE digest=$1", digest(token))
	s := server{db: pool, streams: streaming.New(t.Context(), t.TempDir(), t.TempDir(), false, time.Minute, nil)}
	var sid int64
	if err = pool.QueryRow("INSERT INTO scenes(title,path,duration_seconds,manual) VALUES('stream','/media/direct.mp4',12,true) RETURNING id").Scan(&sid); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec("DELETE FROM scenes WHERE id=$1", sid)
	for _, action := range []string{"whitelist", "logout"} {
		file, err := os.CreateTemp(t.TempDir(), "video")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		const size = 2 << 20
		if err = file.Truncate(size); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/api/media/video/1/source.mp4", nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		out := &revokeOnWrite{httptest.NewRecorder(), func() {
			reply := httptest.NewRecorder()
			if action == "whitelist" {
				update := httptest.NewRequest("POST", "/api/admin/users", strings.NewReader(fmt.Sprintf(`{"id":%d,"role":"admin","enabled":true,"whitelist":true,"allowed":[],"blocked":[]}`, uid)))
				update.AddCookie(&http.Cookie{Name: cookieName, Value: token})
				s.saveUser(reply, update)
			} else {
				s.logout(reply, req)
			}
			if reply.Code != 204 {
				t.Fatal(action, reply.Code)
			}
		}}
		s.serveStream(out, req, uid, sid, clientKey(req, ""), "source.mp4", file, true)
		if n := out.Body.Len(); n == 0 || n >= size {
			t.Fatal(action, "incorrect number of bytes after revoke", n)
		}
		if action == "whitelist" {
			if s.streamVisible(t.Context(), uid, sid) {
				t.Fatal("scene remains visible with empty whitelist")
			}
			if _, err := pool.Exec("UPDATE users SET whitelist_enabled=false WHERE id=$1", uid); err != nil {
				t.Fatal(err)
			}
		}
	}
}
