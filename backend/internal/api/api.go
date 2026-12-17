package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"
	"io"
	"log"
	"net/http"
	"net/netip"
	"nocturne/internal/auth"
	"nocturne/internal/cache"
	"nocturne/internal/config"
	"nocturne/internal/crypto"
	"nocturne/internal/search"
	"nocturne/internal/streaming"
	"nocturne/internal/trickplay"
	"nocturne/internal/whisparr"
	"os"
	"sync"
	"time"
)

type server struct {
	directories               map[directoryKey][]entity
	importer                  *whisparr.Worker
	timings                   map[string]int64
	budget                    *cache.Budget
	trusted                   []netip.Prefix
	vault                     *crypto.Vault
	requireAll, requireAdmins bool
	ctx                       context.Context
	maintenance               bool

	streams       *streaming.Manager
	previews      *trickplay.Worker
	index         *search.Manager
	db            *sql.DB
	secure        bool
	search, dummy string
	slots         chan struct{}
	mu            sync.Mutex
	peers         map[string]*rate.Limiter
}
type user struct {
	Language string `json:"language"`
	MFA      bool   `json:"mfa"`
	Enroll   bool   `json:"enroll"`

	ID   int64  `json:"id"`
	Name string `json:"username"`
	Role string `json:"role"`
}

func New(ctx context.Context, db *sql.DB, c config.Config) http.Handler {
	s := &server{ctx: ctx, trusted: c.Trusted, vault: c.Vault, requireAll: c.RequireAll, requireAdmins: c.RequireAdmins, index: search.New(db, c.Search, c.SearchKey), db: db, secure: c.Secure, search: c.Search, dummy: auth.Hash(rand.Text()), slots: make(chan struct{}, 3), peers: make(map[string]*rate.Limiter)}
	go s.index.Run(ctx)
	gpu := streaming.Probe(ctx, c.Hardware)
	log.Printf("transcoder mode=%s NVENC available=%t", c.Hardware, gpu)
	s.budget = &cache.Budget{Root: "/appdata/cache", Max: c.CacheMax, Reserve: c.CacheReserve}
	if gpu && c.CUDAWarmup && os.Getenv("CUDA_CACHE_DISABLE") != "1" {
		go func() {
			if err := streaming.WarmCUDA(ctx); err != nil {
				log.Printf("CUDA scale warmup failed: %v", err)
			} else {
				log.Print("CUDA scale warmup completed")
			}
		}()
	}
	s.streams = streaming.New(ctx, "/media", "/appdata/cache/transcode", gpu, 3*time.Minute, s.budget)
	s.previews = trickplay.Start(ctx, db, "/media", "/appdata/cache/trickplay", s.budget, c.PreviewWorkers, c.PreviewCUDA)
	r := chi.NewRouter()
	r.Use(s.observe)
	origin := c.Origin
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
			if r.URL.Path == "/robots.txt" {
				w.Header().Set("Content-Type", "text/plain")
				io.WriteString(w, "User-agent: *\nDisallow: /\n")
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" {
				log.Printf("audit method=%s path=%q client=%s", r.Method, r.URL.Path, s.clientIP(r))
			}

			if r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/webhooks/whisparr" && r.Header.Get("Origin") != origin {
				w.WriteHeader(403)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	s.registerImport(r, c.Vault)
	s.securityRoutes(r)
	s.adminRoutes(r)
	r.Get("/api/health", s.health)
	r.Post("/api/auth/login", s.login)
	r.Post("/api/auth/logout", s.logout)
	r.Get("/api/auth/me", s.me)
	return r
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	pg := s.db.PingContext(ctx) == nil
	req, err := http.NewRequestWithContext(ctx, "GET", s.search+"/health", nil)
	search := false
	if err == nil {
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			defer res.Body.Close()
			var h struct{ Status string }
			search = res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&h) == nil && h.Status == "available"
		}
	}
	status := 200
	if !pg || !search {
		status = 503
	}
	respond(w, status, map[string]bool{"postgres": pg, "meilisearch": search})
}
func (s *server) allow(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peers[ip] == nil {
		if len(s.peers) >= 4096 {
			for k, v := range s.peers {
				if v.Tokens() >= 5 {
					delete(s.peers, k)
				}
			}
			if len(s.peers) >= 4096 {
				return false
			}
		}
		s.peers[ip] = rate.NewLimiter(rate.Every(10*time.Second), 5)
	}
	return s.peers[ip].Allow()
}

const cookieName = "nocturne_session"

func (s *server) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func digest(token string) []byte { sum := sha256.Sum256([]byte(token)); return sum[:] }
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !s.allow(s.clientIP(r)) {
		w.WriteHeader(429)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	var input struct{ Username, Password, Code string }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || len(input.Username) > 64 || len(input.Password) > 256 {
		w.WriteHeader(400)
		return
	}
	var u user
	var hash string
	var secret []byte
	ctx := r.Context()
	err := s.db.QueryRowContext(ctx, "SELECT id,username,role,password_hash FROM users WHERE enabled AND lower(username)=lower($1)", input.Username).Scan(&u.ID, &u.Name, &u.Role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		hash = s.dummy
	} else if err != nil {
		w.WriteHeader(503)
		return
	}
	if !auth.Verify(hash, input.Password) || err != nil {
		w.WriteHeader(401)
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback()
	// Serialize login with activation, password reset and account suspension.
	err = tx.QueryRowContext(ctx, "SELECT role,totp_secret,language FROM users WHERE id=$1 AND enabled AND password_hash=$2 FOR UPDATE", u.ID, hash).Scan(&u.Role, &secret, &u.Language)
	if err != nil {
		w.WriteHeader(401)
		return
	}
	u.MFA = secret != nil
	u.Enroll = s.required(u)
	if u.MFA && !s.verifyFactor(r, tx, u.ID, secret, input.Code) {
		w.WriteHeader(401)
		return
	}
	b := make([]byte, 32)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	_, err = tx.ExecContext(ctx, "WITH expired AS (DELETE FROM sessions WHERE expires_at<=now()) INSERT INTO sessions(digest,user_id,expires_at,agent) VALUES ($1,$2,now()+interval '24 hours',left($3,512))", digest(token), u.ID, r.UserAgent())
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	s.cookie(w, token, 86400)
	respond(w, 200, u)
}
func (s *server) me(w http.ResponseWriter, r *http.Request) {
	u, err := s.current(r)
	if errors.Is(err, http.ErrNoCookie) {
		w.WriteHeader(401)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(401)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	respond(w, 200, u)
}
func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if _, err = s.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE digest=$1", digest(c.Value)); err != nil {
			w.WriteHeader(503)
			return
		}
		if s.streams != nil {
			s.streams.StopSession(clientKey(r, ""))
		}
	}
	s.cookie(w, "", -1)
	w.WriteHeader(204)
}
