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
	for _, a := range list {
		if !a.Current {
			call("auth/revoke", obj{"id": a.ID}, 204)
		}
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
	account["enabled"] = false
	call("admin/users", account, 204)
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
