package api

import (
	"context"
	"fmt"
	"github.com/go-chi/chi/v5"
	"io"
	"math"
	"net/http"
	"nocturne/internal/cache"
	"nocturne/internal/streaming"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var clientID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
var fragment = regexp.MustCompile(`^seg[0-9]+\.m4s$`)

func clientKey(r *http.Request, tab string) string {
	c, _ := r.Cookie(cookieName)
	return fmt.Sprintf("%x:%s", digest(c.Value), tab)
}
func (s *server) source(w http.ResponseWriter, r *http.Request, k signingKey, signed bool) (streaming.Source, bool) {
	var src streaming.Source
	u, e := s.current(r)
	if e != nil {
		w.WriteHeader(401)
		return src, false
	}
	if signed && !k.valid(r) {
		w.WriteHeader(403)
		return src, false
	}
	id, e := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if e != nil || s.db.QueryRowContext(r.Context(), `SELECT s.id,path,coalesce(video_codec,''),coalesce(audio_codec,''),coalesce(duration_seconds,0),
 coalesce(height,0),u.id,max_height,max_mbps,mobile_mbps,max_transcodes,output_codec
 FROM scenes s JOIN users u ON u.id=$2 WHERE s.id=$1 AND NOT s.photo_only AND visible_scene($2,s.id)`, id, u.ID).Scan(&src.ID, &src.Path, &src.Video, &src.Audio, &src.Duration, &src.Height, &src.Owner, &src.MaxHeight, &src.Mbps, &src.MobileMbps, &src.MaxTranscodes, &src.Codec) != nil {
		w.WriteHeader(404)
		return src, false
	}
	if r.URL.Query().Get("hevc") != "1" {
		src.Codec = "h264"
	}
	if src.MobileMbps > 0 && (src.Mbps == 0 || src.MobileMbps < src.Mbps) && (r.URL.Query().Get("mobile") == "1" || strings.Contains(r.UserAgent(), "Mobile")) {
		src.Mbps = src.MobileMbps
	}
	return src, true
}
func (s *server) videoRoutes(router chi.Router, k signingKey, root string) {
	router.Post("/api/admin/trickplay", func(w http.ResponseWriter, r *http.Request) {
		u, e := s.current(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		if u.Role != "admin" {
			w.WriteHeader(403)
			return
		}
		id, e := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if e != nil || id <= 0 {
			w.WriteHeader(400)
			return
		}
		var exists bool
		if s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT FROM scenes WHERE id=$1 AND NOT photo_only AND visible_scene($2,id))", id, u.ID).Scan(&exists) != nil || !exists {
			w.WriteHeader(404)
			return
		}
		s.previews.Queue(id, true)
		w.WriteHeader(202)
	})
	router.Post("/api/scenes/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.current(r); err != nil {
			w.WriteHeader(401)
			return
		}
		var input struct{ Client string }
		if !decode(w, r, &input) {
			return
		}
		if !clientID.MatchString(input.Client) {
			w.WriteHeader(400)
			return
		}
		s.streams.Stop(clientKey(r, input.Client))
		w.WriteHeader(204)
	})
	router.Get("/api/scenes/{id}/playback", func(w http.ResponseWriter, r *http.Request) {
		src, ok := s.source(w, r, k, false)
		if !ok {
			return
		}
		p := r.URL.Query()
		tab := p.Get("client")
		if tab == "" {
			tab = "default"
		}
		quality, e := streaming.Quality(p.Get("quality"))
		if e != nil || !clientID.MatchString(tab) {
			w.WriteHeader(400)
			return
		}
		var offset float64
		if p.Has("offset_seconds") {
			offset, e = strconv.ParseFloat(p.Get("offset_seconds"), 64)
		}
		if e != nil || math.IsNaN(offset) || math.IsInf(offset, 0) || offset < 0 || offset > 1e8 || (src.Duration > 0 && offset > src.Duration) {
			w.WriteHeader(400)
			return
		}
		client := clientKey(r, tab)
		s.streams.Stop(client)
		quality = src.Limit(quality)
		mode := src.Mode(quality)
		if mode == "direct" {
			offset = 0
		} else if mode == "remux" {
			offset = streaming.Keyframe(r.Context(), root, src.Path, offset)
		}
		if src.Duration > 0 && offset >= src.Duration {
			offset = max(0, src.Duration-0.1)
		}
		if r.Context().Err() != nil {
			return
		}
		id, e := s.streams.Start(client, src, quality, offset)
		if e == cache.ErrFull {
			w.WriteHeader(507)
			return
		}
		if e == streaming.ErrLimit {
			w.WriteHeader(429)
			return
		}
		if e != nil {
			w.WriteHeader(503)
			return
		}
		// Revocation may have raced the storage check in Start.
		if mode != "direct" {
			if _, err := s.current(r); err != nil {
				s.streams.Stop(client)
				w.WriteHeader(401)
				return
			}
		}
		if mode != "direct" && !s.streamVisible(r.Context(), src.Owner, src.ID) {
			s.streams.Stop(client)
			w.WriteHeader(404)
			return
		}
		if s.previews != nil {
			s.previews.Playback()
			s.previews.Prefer(src.ID)
		}
		path := fmt.Sprintf("/api/media/video/%d/", src.ID)
		if mode == "direct" {
			path += "source.mp4"
		} else {
			path += tab + "/" + id + "/index.m3u8"
		}
		result := obj{"mode": mode, "offset_seconds": offset, "url": k.sign(r, path, 12*time.Hour)}
		if mode == "transcode" {
			http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
			encoder, e := s.streams.Encoder(r.Context(), client, id, src.ID)
			if e != nil {
				w.WriteHeader(503)
				return
			}
			result["encoder"] = encoder
			result["codec"] = s.streams.Codec(r.Context(), client, id, src.ID)
			result["quality"] = quality
		}
		respond(w, 200, result)
	})
	router.Get("/api/media/video/{id}/{file}", func(w http.ResponseWriter, r *http.Request) {
		src, ok := s.source(w, r, k, true)
		if !ok {
			return
		}
		name := chi.URLParam(r, "file")
		base := fmt.Sprintf("/api/media/video/%d/", src.ID)
		switch name {
		case "source.mp4":
			if src.Mode("original") != "direct" {
				w.WriteHeader(403)
				return
			}
			f, e := streaming.Open(root, src.Path)
			if e != nil {
				w.WriteHeader(404)
				return
			}
			defer f.Close()
			http.NewResponseController(w).SetWriteDeadline(time.Time{})
			s.previews.Playback()
			w.Header().Set("Content-Type", "video/mp4")
			s.serveStream(w, r, src.Owner, src.ID, clientKey(r, ""), name, f, true)
		case "preview.vtt", "sheet.webp":
			ext := ".vtt"
			if name == "sheet.webp" {
				ext = ".webp"
			}
			f, e := s.previews.Open(src.ID, src.Path, ext)
			if e != nil {
				w.Header().Set("Retry-After", "3")
				w.WriteHeader(202)
				return
			}
			defer f.Close()
			if ext == ".webp" {
				w.Header().Set("Content-Type", "image/webp")
				http.ServeContent(w, r, name, time.Time{}, f)
				return
			}
			data, e := io.ReadAll(f)
			if e != nil {
				w.WriteHeader(500)
				return
			}
			w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
			io.WriteString(w, strings.ReplaceAll(string(data), "sheet.webp#", k.sign(r, base+"sheet.webp", 12*time.Hour)+"#"))
		default:
			w.WriteHeader(404)
		}
	})
	router.Get("/api/media/video/{id}/{tab}/{job}/{file}", func(w http.ResponseWriter, r *http.Request) {
		src, ok := s.source(w, r, k, true)
		if !ok {
			return
		}
		tab, job, name := chi.URLParam(r, "tab"), chi.URLParam(r, "job"), chi.URLParam(r, "file")
		if name != "index.m3u8" && name != "init.mp4" && !fragment.MatchString(name) {
			w.WriteHeader(404)
			return
		}
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		client := clientKey(r, tab)
		if !s.streams.Allowed(client, job, src) {
			w.WriteHeader(410)
			return
		}
		f, e := s.streams.Asset(r.Context(), client, job, src.ID, name)
		if e != nil {
			if os.IsNotExist(e) {
				w.WriteHeader(410)
			} else {
				w.WriteHeader(503)
			}
			return
		}
		defer f.Close()
		if name != "index.m3u8" {
			s.previews.Playback()
			w.Header().Set("Content-Type", "video/mp4")
			s.serveStream(w, r, src.Owner, src.ID, client, name, f, false)
			return
		}
		data, e := io.ReadAll(f)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		base := strings.TrimSuffix(r.URL.Path, name)
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			switch {
			case strings.HasPrefix(line, "#EXT-X-MAP:"):
				lines[i] = `#EXT-X-MAP:URI="` + k.sign(r, base+"init.mp4", 12*time.Hour) + `"`
			case fragment.MatchString(line):
				lines[i] = k.sign(r, base+line, 12*time.Hour)
			case line != "" && !strings.HasPrefix(line, "#"):
				w.WriteHeader(500)
				return
			}
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		io.WriteString(w, strings.Join(lines, "\n"))
	})
}

// Hide sendfile so closing the file also interrupts long range responses
// between bounded reads. Recheck after registration to close the revoke race.
func (s *server) serveStream(w http.ResponseWriter, r *http.Request, owner, scene int64, client, name string, f *os.File, direct bool) {
	defer s.streams.Track(owner, scene, client, direct, func() { _ = f.Close() })()
	if _, err := s.current(r); err != nil {
		w.WriteHeader(401)
		return
	}
	if !s.streamVisible(r.Context(), owner, scene) {
		w.WriteHeader(404)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, struct{ io.ReadSeeker }{f})
}

func (s *server) streamVisible(ctx context.Context, owner, scene int64) bool {
	var visible bool
	return s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM scenes WHERE id=$2 AND NOT photo_only AND visible_scene($1,id))`, owner, scene).Scan(&visible) == nil && visible
}

// Committed rule changes must take effect even if the editing client disconnects.
func (s *server) recheckStreams(owner, scene int64) {
	if s.streams == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.streams.Recheck(owner, scene, func(uid, sid int64) bool { return s.streamVisible(ctx, uid, sid) })
}
