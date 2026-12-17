package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/skip2/go-qrcode"
	"nocturne/internal/auth"
)

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeLimited(w, r, target, 65536)
}

func decodeLimited(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		w.WriteHeader(400)
		return false
	}
	return true
}

func (s *server) trusts(addr netip.Addr) bool {
	for _, p := range s.trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
func (s *server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	peer = peer.Unmap()
	if !s.trusts(peer) {
		return peer.String()
	}
	chain := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if chain == "" {
		chain = r.Header.Get("X-Real-IP")
	}
	hops := strings.Split(chain, ",")
	for i := len(hops) - 1; i >= 0 && s.trusts(peer); i-- {
		addr, e := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if e != nil || addr.Zone() != "" {
			break
		}
		peer = addr.Unmap()
	}
	return peer.String()
}

func (s *server) required(u user) bool {
	return !u.MFA && (s.requireAll || s.requireAdmins && u.Role == "admin")
}
func (s *server) verifyFactor(r *http.Request, tx *sql.Tx, id int64, enc []byte, code string) bool {
	ctx := r.Context()
	var result sql.Result
	var err error
	if len(code) == 6 {
		if s.vault == nil {
			return false
		}
		secret, e := s.vault.OpenTOTP(id, enc)
		if e != nil {
			return false
		}
		n := auth.Counter(secret, code, time.Now())
		if n < 0 {
			return false
		}
		result, err = tx.ExecContext(ctx, "UPDATE users SET totp_counter=$1 WHERE id=$2 AND totp_counter<$1", n, id)
	} else {
		result, err = tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id=$1 AND digest=$2", id, digest(code))
	}
	if err != nil {
		return false
	}
	count, err := result.RowsAffected()
	return err == nil && count == 1
}
func (s *server) securityRoutes(router chi.Router) {
	router.Post("/api/auth/setup", s.setup)
	router.Post("/api/auth/language", func(w http.ResponseWriter, r *http.Request) {
		u, e := s.current(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		var input struct{ Language *string }
		if !decode(w, r, &input) {
			return
		}
		if input.Language == nil || (*input.Language != "" && *input.Language != "de" && *input.Language != "en") {
			w.WriteHeader(400)
			return
		}
		if _, err := s.db.ExecContext(r.Context(), "UPDATE users SET language=$2 WHERE id=$1", u.ID, *input.Language); err != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	router.Post("/api/auth/activate", s.activate)
	router.Get("/api/auth/sessions", s.sessions)
	router.Post("/api/auth/revoke", s.sessions)
}
func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	u, e := s.current(r)
	if e != nil {
		w.WriteHeader(401)
		return
	}
	if u.MFA {
		w.WriteHeader(409)
		return
	}
	if s.vault == nil {
		w.WriteHeader(503)
		return
	}
	if !s.allow("setup:" + s.clientIP(r)) {
		w.WriteHeader(429)
		return
	}
	var input struct{ Password string }
	if !decode(w, r, &input) {
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	var hash string
	if s.db.QueryRowContext(r.Context(), "SELECT password_hash FROM users WHERE id=$1", u.ID).Scan(&hash) != nil || !auth.Verify(hash, input.Password) {
		w.WriteHeader(403)
		return
	}
	key := make([]byte, 20)
	rand.Read(key)
	secret := base32.StdEncoding.EncodeToString(key)
	uri := "otpauth://totp/Nocturne:" + url.PathEscape(u.Name) + "?issuer=Nocturne&secret=" + secret + "&digits=6&period=30&algorithm=SHA1"
	png, e := qrcode.Encode(uri, qrcode.Medium, 320)
	if e != nil {
		w.WriteHeader(500)
		return
	}
	c, _ := r.Cookie(cookieName)
	res, e := s.db.ExecContext(r.Context(), "UPDATE sessions SET pending_secret=$1,pending_until=now()+interval '10 minutes' WHERE digest=$2", s.vault.SealTOTP(u.ID, secret), digest(c.Value))
	if e != nil {
		w.WriteHeader(503)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		w.WriteHeader(401)
		return
	}
	respond(w, 200, obj{"secret": secret, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}
func (s *server) activate(w http.ResponseWriter, r *http.Request) {
	u, e := s.current(r)
	if e != nil {
		w.WriteHeader(401)
		return
	}
	if u.MFA {
		w.WriteHeader(409)
		return
	}
	if s.vault == nil {
		w.WriteHeader(503)
		return
	}
	if !s.allow("activate:" + s.clientIP(r)) {
		w.WriteHeader(429)
		return
	}
	var in struct{ Code string }
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	c, _ := r.Cookie(cookieName)
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback()
	var enc []byte
	e = tx.QueryRowContext(ctx, `SELECT pending_secret FROM users u JOIN sessions s ON u.id=s.user_id WHERE u.id=$1 AND digest=$2 AND pending_until>now() AND totp_secret IS NULL AND enabled FOR UPDATE OF u,s`, u.ID, digest(c.Value)).Scan(&enc)
	if e != nil {
		w.WriteHeader(409)
		return
	}
	secret, e := s.vault.OpenTOTP(u.ID, enc)
	step := auth.Counter(secret, in.Code, time.Now())
	if e != nil || step < 0 {
		w.WriteHeader(403)
		return
	}
	_, e = tx.ExecContext(ctx, "UPDATE users SET totp_secret=$1,totp_counter=$2 WHERE id=$3", enc, step, u.ID)
	codes := make([]string, 10)
	for i := range codes {
		if e != nil {
			w.WriteHeader(503)
			return
		}
		codes[i] = rand.Text()
		_, e = tx.ExecContext(ctx, "INSERT INTO recovery_codes VALUES($1,$2)", u.ID, digest(codes[i]))
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=$1 AND digest<>$2", u.ID, digest(c.Value))
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "UPDATE sessions SET pending_secret=NULL,pending_until=NULL WHERE digest=$1", digest(c.Value))
	}
	if e != nil || tx.Commit() != nil {
		w.WriteHeader(503)
		return
	}
	if s.streams != nil {
		s.streams.StopOthers(u.ID, clientKey(r, ""))
	}
	respond(w, 200, obj{"codes": codes})
}
func (s *server) sessions(w http.ResponseWriter, r *http.Request) {
	u, e := s.current(r)
	if e != nil {
		w.WriteHeader(401)
		return
	}
	c, _ := r.Cookie(cookieName)
	if r.Method == "POST" {
		var in struct {
			ID     int64
			Others bool
		}
		if !decode(w, r, &in) {
			return
		}
		if (in.Others && in.ID != 0) || (!in.Others && in.ID <= 0) {
			w.WriteHeader(400)
			return
		}
		var removed []byte
		if in.Others {
			_, e = s.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE user_id=$1 AND digest<>$2", u.ID, digest(c.Value))
		} else {
			e = s.db.QueryRowContext(r.Context(), "DELETE FROM sessions WHERE user_id=$1 AND session_id=$2 RETURNING digest", u.ID, in.ID).Scan(&removed)
		}
		if e == sql.ErrNoRows {
			w.WriteHeader(404)
			return
		}
		if e != nil {
			w.WriteHeader(503)
			return
		}
		if s.streams != nil {
			if in.Others {
				s.streams.StopOthers(u.ID, clientKey(r, ""))
			} else {
				s.streams.StopSession(hex.EncodeToString(removed) + ":")
			}
		}
		w.WriteHeader(204)
		return
	}
	jsonRow(w, r, s.db, `SELECT coalesce(json_agg(a),'[]') FROM (SELECT session_id AS id,agent,last_seen,digest=$2 AS current FROM sessions WHERE user_id=$1 AND expires_at>now() ORDER BY last_seen DESC) a`, u.ID, digest(c.Value))
}
func jsonRow(w http.ResponseWriter, r *http.Request, db *sql.DB, query string, args ...any) {
	var raw json.RawMessage
	if db.QueryRowContext(r.Context(), query, args...).Scan(&raw) != nil {
		w.WriteHeader(503)
		return
	}
	respond(w, 200, raw)
}
