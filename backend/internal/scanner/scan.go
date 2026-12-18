package scanner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	storage "nocturne/internal/cache"
	"nocturne/internal/imaging"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Info struct {
	Previous      map[string]Picture
	Unreadable    []string
	Fingerprint   string
	Duration, FPS float64
	Bitrate       int64
	Width, Height int
	Video, Audio  string
	Pictures      []Picture
	Issues        []Failure
}
type Picture struct {
	Fingerprint                string
	Directory, Path, Thumbnail string
	Width, Height, Order       int
}
type Mapping struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func Resolve(path string, ms []Mapping) (string, error) {
	best := -1
	var local string
	path = filepath.Clean(path)
	for _, m := range ms {
		from := filepath.Clean(m.From)
		if !filepath.IsAbs(from) || !filepath.IsAbs(m.To) {
			continue
		}
		rel, e := filepath.Rel(from, path)
		if e == nil && filepath.IsLocal(rel) && len(from) > best {
			best = len(from)
			local = filepath.Join(m.To, rel)
		}
	}
	if len(ms) == 0 {
		local = path
	}
	if !strings.HasPrefix(local, "/media/") {
		return "", errors.New("unmapped media path")
	}
	return local, nil
}
func probe(ctx context.Context, f *os.File) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var m Info
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,webm,avi,mpeg,mpegts,flv,asf,ogg,jpeg_pipe,png_pipe,webp_pipe,tiff_pipe,image2", "-show_streams", "-show_format", "-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	data, e := cmd.Output()
	if e != nil {
		return m, e
	}
	var v struct {
		Format struct {
			Duration string
			Rate     string `json:"bit_rate"`
		}
		Streams []struct {
			Width, Height int
			Kind          string `json:"codec_type"`
			Codec         string `json:"codec_name"`
			FPS           string `json:"avg_frame_rate"`
		}
	}
	if e = json.Unmarshal(data, &v); e != nil {
		return m, e
	}
	m.Duration, _ = strconv.ParseFloat(v.Format.Duration, 64)
	m.Bitrate, _ = strconv.ParseInt(v.Format.Rate, 10, 64)
	for _, s := range v.Streams {
		if s.Kind == "audio" && m.Audio == "" {
			m.Audio = s.Codec
		}
		if s.Kind == "video" && m.Video == "" {
			m.Width, m.Height, m.Video = s.Width, s.Height, s.Codec
			a, b, _ := strings.Cut(s.FPS, "/")
			x, _ := strconv.ParseFloat(a, 64)
			y, _ := strconv.ParseFloat(b, 64)
			if y > 0 {
				m.FPS = x / y
			}
		}
	}
	if m.Width <= 0 || m.Height <= 0 {
		return m, errors.New("no video stream")
	}
	return m, nil
}

var digits = regexp.MustCompile("[0-9]+|[^0-9]+")

func natural(a, b string) bool {
	x, y := digits.FindAllString(strings.ToLower(a), -1), digits.FindAllString(strings.ToLower(b), -1)
	for i := 0; i < min(len(x), len(y)); i++ {
		u, v := x[i], y[i]
		if u == v {
			continue
		}
		if u[0] >= '0' && u[0] <= '9' && v[0] >= '0' && v[0] <= '9' {
			u, v = strings.TrimLeft(u, "0"), strings.TrimLeft(v, "0")
			if len(u) != len(v) {
				return len(u) < len(v)
			}
			if u == v {
				continue
			}
		}
		return u < v
	}
	if len(x) == len(y) {
		return a < b
	}
	return len(x) < len(y)
}
func read(root *os.Root, path string) ([]os.DirEntry, error) {
	f, e := root.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return f.ReadDir(-1)
}

type Failure struct{ Path, Reason string }

func (f Failure) Error() string { return f.Reason }
func IsVideo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mkv", ".webm", ".ts", ".m2ts", ".mov", ".avi", ".wmv", ".flv", ".mpg", ".mpeg", ".ogv", ".mts", ".vob", ".mxf", ".asf", ".3gp", ".divx", ".m2v", ".rmvb":
		return true
	}
	return false
}

func Scan(ctx context.Context, base, path string, cache imaging.Cache) (Info, error) {
	return ScanCached(ctx, base, path, cache, Info{})
}

// Only reuse technical video metadata. External tags and photos can change independently.
func ScanCached(ctx context.Context, base, path string, cache imaging.Cache, previous Info) (Info, error) {
	root, e := os.OpenRoot(base)
	if e != nil {
		return Info{}, e
	}
	defer root.Close()
	rel, ok := strings.CutPrefix(path, "/media/")
	if !ok || !filepath.IsLocal(rel) || filepath.Clean(path) != path {
		return Info{}, os.ErrInvalid
	}
	f, e := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if e != nil {
		return Info{}, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		return Info{}, Failure{path, "read"}
	}
	key := Fingerprint(path, st)
	m := previous
	m.Pictures = nil
	m.Issues = nil
	m.Unreadable = nil
	if previous.Fingerprint != key || previous.Duration <= 0 {
		m, e = probe(ctx, f)
	}
	m.Fingerprint = key
	m.Previous = previous.Previous
	if e != nil {
		return m, Failure{path, "ffprobe"}
	}
	return sidecars(ctx, root, rel, cache, m)
}

func Photos(ctx context.Context, base, path string, cache imaging.Cache, previous map[string]Picture) (Info, error) {
	root, e := os.OpenRoot(base)
	if e != nil {
		return Info{}, e
	}
	defer root.Close()
	rel, ok := strings.CutPrefix(path, "/media/")
	if !ok || !filepath.IsLocal(rel) || filepath.Clean(path) != path {
		return Info{}, os.ErrInvalid
	}
	st, e := root.Stat(rel)
	if e != nil || !st.Mode().IsRegular() {
		return Info{}, Failure{path, "missing"}
	}
	return sidecars(ctx, root, rel, cache, Info{Previous: previous})
}
func sidecars(ctx context.Context, root *os.Root, rel string, cache imaging.Cache, m Info) (Info, error) {
	parent := filepath.Dir(rel)
	dirs, e := read(root, parent)
	if e != nil {
		return m, e
	}
	shared := false
	for _, d := range dirs {
		if d.Name() != filepath.Base(rel) && !d.IsDir() && IsVideo(d.Name()) {
			shared = true
			break
		}
	}
	for _, d := range dirs {
		if !d.IsDir() && d.Type()&os.ModeSymlink == 0 {
			continue
		}
		switch strings.ToLower(d.Name()) {
		case "pictures", "photos", "images", "gallery":
		default:
			continue
		}
		folder := filepath.Join(parent, d.Name())
		if shared {
			m.Issues = append(m.Issues, Failure{"/media/" + folder, "ambiguous"})
			continue
		}
		if st, err := root.Stat(folder); err != nil || !st.IsDir() {
			m.Issues = append(m.Issues, Failure{"/media/" + folder, "read"})
			continue
		}
		// Do not let a link back to a library ancestor attach unrelated scenes.
		var ancestors []os.FileInfo
		for part := parent; ; part = filepath.Dir(part) {
			st, err := root.Stat(part)
			if err != nil {
				return m, Failure{"/media/" + part, "read"}
			}
			ancestors = append(ancestors, st)
			if part == "." {
				break
			}
		}
		if e := scanFolder(ctx, root, folder, folder, cache, &m, ancestors...); e != nil {
			return m, e
		}
	}
	return m, nil
}

// Keep one ordinal sequence per sidecar, sorting each path component naturally.
func scanFolder(ctx context.Context, root *os.Root, sidecar, folder string, cache imaging.Cache, m *Info, ancestors ...os.FileInfo) error {
	st, e := root.Stat(folder)
	if e != nil {
		return Failure{"/media/" + folder, "read"}
	}
	for _, ancestor := range ancestors {
		if os.SameFile(ancestor, st) {
			m.Issues = append(m.Issues, Failure{"/media/" + folder, "read"})
			return nil
		}
	}
	ancestors = append(ancestors, st)
	entries, err := read(root, folder)
	if err != nil {
		return Failure{"/media/" + folder, "read"}
	}
	sort.Slice(entries, func(i, j int) bool { return natural(entries[i].Name(), entries[j].Name()) })
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.Join(folder, entry.Name())
		mode := entry.Type()
		if mode&os.ModeSymlink != 0 {
			target, e := root.Stat(name)
			if e != nil {
				// A skipped link may previously have pointed to a readable subtree.
				path := "/media/" + name
				m.Unreadable = append(m.Unreadable, path)
				// Report links that previously supplied photos, including
				// a directory with many children. Ignore unrelated links.
				for old := range m.Previous {
					if old == path || strings.HasPrefix(old, path+"/") {
						m.Issues = append(m.Issues, Failure{path, "read"})
						break
					}
				}
				continue
			}
			mode = target.Mode()
		}
		if mode.IsDir() {
			if err := scanFolder(ctx, root, sidecar, name, cache, m, ancestors...); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() || !IsImage(name) {
			continue
		}
		path := "/media/" + name
		if len(m.Pictures) == 0 {
			if err := cache.Budget.Check(false); err != nil {
				if errors.Is(err, storage.ErrFull) {
					return Failure{path, "cache_full"}
				}
				return Failure{path, "read"}
			}
		}
		file, err := openImage(root, path)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			m.Issues = append(m.Issues, Failure{path, "read"})
			continue
		}
		st, err := file.Stat()
		if err != nil {
			file.Close()
			m.Issues = append(m.Issues, Failure{path, "read"})
			continue
		}
		key := Fingerprint(path, st)
		if old, ok := m.Previous[path]; ok && old.Fingerprint == key && cachedThumbnail(cache.Dir, old.Thumbnail) {
			file.Close()
			old.Directory = "/media/" + sidecar
			old.Order = len(m.Pictures)
			m.Pictures = append(m.Pictures, old)
			continue
		}
		info, err := probe(ctx, file)
		if err != nil {
			file.Close()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			m.Issues = append(m.Issues, Failure{path, "ffprobe"})
			continue
		}
		thumb, err := cache.Thumbnail(ctx, file, path)
		file.Close()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, storage.ErrFull) {
				return Failure{path, "cache_full"}
			}
			m.Issues = append(m.Issues, Failure{path, "thumbnail"})
			continue
		}
		m.Pictures = append(m.Pictures, Picture{Fingerprint: key, Directory: "/media/" + sidecar, Path: path, Thumbnail: thumb, Width: info.Width, Height: info.Height, Order: len(m.Pictures)})
	}
	return nil
}

func IsImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpeg", ".jpg", ".png", ".webp", ".avif", ".tif", ".tiff":
		return true
	}
	return false
}

// OpenImage applies the same mount and symlink checks to downloads and cache repairs.
func OpenImage(base, path string) (*os.File, error) {
	if !IsImage(path) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return openImage(root, path)
}

// Check the opened descriptor, never a second lookup of a symlink.
func VerifiedImage(base, path, expected string) (*os.File, error) {
	if expected == "" {
		return nil, os.ErrInvalid
	}
	f, err := OpenImage(base, path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || Fingerprint(path, st) != expected {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

// Manual sets created before fingerprints were stored are not rescanned.
// Revalidate their content against the originally generated thumbnail.
func LegacyFingerprint(ctx context.Context, base, path, thumb string, cache imaging.Cache) (string, error) {
	if !thumbnailName.MatchString(thumb) {
		return "", os.ErrInvalid
	}
	f, err := OpenImage(base, path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if _, err = probe(ctx, f); err != nil {
		return "", err
	}
	name, err := cache.Thumbnail(ctx, f, path)
	if err != nil || name != thumb {
		return "", os.ErrInvalid
	}
	return Fingerprint(path, st), nil
}

// os.Root resolves relative links atomically within the read-only mount.
func openImage(root *os.Root, path string) (*os.File, error) {
	name, ok := strings.CutPrefix(path, "/media/")
	if !ok || !filepath.IsLocal(name) || filepath.Clean(path) != path {
		return nil, os.ErrInvalid
	}
	f, e := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	if st, e := f.Stat(); e != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

func openRegular(root *os.Root, path string) (*os.File, error) {
	name, ok := strings.CutPrefix(path, "/media/")
	if !ok || !filepath.IsLocal(name) || filepath.Clean(path) != path {
		return nil, os.ErrInvalid
	}
	for part := name; part != "."; part = filepath.Dir(part) {
		st, err := root.Lstat(part)
		if err != nil || st.Mode()&os.ModeSymlink != 0 || part == name && !st.Mode().IsRegular() {
			return nil, os.ErrPermission
		}
	}
	return root.Open(name)
}

// Inspect only explicitly selected inventory entries. Never attach adjacent files implicitly.
func Inspect(ctx context.Context, base string, paths []string, cache imaging.Cache) (Info, string, error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return Info{}, "", err
	}
	defer root.Close()
	sort.Slice(paths, func(i, j int) bool { return natural(paths[i], paths[j]) })
	var result Info
	var video string
	for _, path := range paths {
		f, e := openRegular(root, path)
		if e != nil {
			return Info{}, "", Failure{path, "read"}
		}
		st, e := f.Stat()
		if e != nil {
			f.Close()
			return Info{}, "", Failure{path, "read"}
		}
		info, e := probe(ctx, f)
		if e != nil {
			f.Close()
			return Info{}, "", Failure{path, "ffprobe"}
		}
		if IsImage(path) {
			thumb, e := cache.Thumbnail(ctx, f, path)
			f.Close()
			if e != nil {
				return Info{}, "", Failure{path, "thumbnail"}
			}
			result.Pictures = append(result.Pictures, Picture{Fingerprint: Fingerprint(path, st), Path: path, Thumbnail: thumb, Width: info.Width, Height: info.Height, Order: len(result.Pictures)})
		} else {
			f.Close()
			if video != "" || info.Duration <= 0 {
				return Info{}, "", Failure{path, "metadata"}
			}
			video = path
			info.Pictures = result.Pictures
			result = info
		}
	}
	return result, video, nil
}

func Fingerprint(path string, st os.FileInfo) string {
	fingerprint := fmt.Sprintf("%s:%d:%d", path, st.Size(), st.ModTime().UnixNano())
	if stat, ok := st.Sys().(*syscall.Stat_t); ok {
		fingerprint += fmt.Sprintf(":%d:%d", stat.Dev, stat.Ino)
	}
	return fingerprint
}

var thumbnailName = regexp.MustCompile("^[a-f0-9]{64}\\.webp$")

func cachedThumbnail(dir, name string) bool {
	if !thumbnailName.MatchString(name) {
		return false
	}
	st, e := os.Lstat(filepath.Join(dir, name))
	return e == nil && st.Mode().IsRegular() && st.Size() > 0
}
