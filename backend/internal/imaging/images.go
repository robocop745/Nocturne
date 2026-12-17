package imaging

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"nocturne/internal/cache"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Cache struct {
	Dir    string
	Budget *cache.Budget
}

// Only pass a read-only descriptor to the decoder. No network protocols or playlists.
func (c Cache) Convert(ctx context.Context, f *os.File, width int) (string, error) {
	return c.convert(ctx, f, width, "", "")
}

// Thumbnail separates even byte-identical images stored at different media paths.
func (c Cache) Thumbnail(ctx context.Context, f *os.File, path string) (string, error) {
	return c.convert(ctx, f, 400, path, "")
}

func IsTIFF(f *os.File) bool {
	var h [4]byte
	_, err := f.ReadAt(h[:], 0)
	return err == nil && (string(h[:]) == "II*\x00" || string(h[:]) == "MM\x00*")
}

// Bound the number of large TIFF decoders started by lightbox preloads.
var viewers = make(chan struct{}, 2)

func (c Cache) TIFFView(ctx context.Context, f *os.File, fingerprint string) (string, error) {
	name := fmt.Sprintf("%x.webp", sha256.Sum256([]byte("tiff-view-v1\x00"+fingerprint)))
	select {
	case viewers <- struct{}{}:
		defer func() { <-viewers }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if st, err := os.Lstat(filepath.Join(c.Dir, name)); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		return name, nil
	}
	return c.convert(ctx, f, 4096, "", name)
}

func (c Cache) convert(ctx context.Context, f *os.File, width int, path, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := c.Budget.Check(false); err != nil {
		return "", err
	}
	dir := c.Dir
	if err := os.MkdirAll(dir, 0750); err != nil {
		return "", err
	}
	out, e := os.CreateTemp(dir, ".webp-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(out.Name())
	defer out.Close()
	filter := fmt.Sprintf("scale=min(%d\\,iw):-1", width)
	if name != "" {
		filter = fmt.Sprintf("scale=w=min(%d\\,iw):h=min(%d\\,ih):force_original_aspect_ratio=decrease", width, width)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file", "-format_whitelist", "jpeg_pipe,png_pipe,webp_pipe,tiff_pipe,mov,image2", "-threads", "2", "-i", "/proc/self/fd/3", "-frames:v", "1", "-vf", filter, "-c:v", "libwebp", "-quality", "82", "-f", "webp", "pipe:1")
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stdout = out
	if e = cmd.Run(); e != nil {
		return "", e
	}
	if name != "" {
		st, err := out.Stat()
		if err != nil || st.Size() == 0 {
			return "", errors.New("empty webp")
		}
		return name, c.Budget.Publish(out.Name(), filepath.Join(dir, name))
	}
	if _, e = out.Seek(0, 0); e != nil {
		return "", e
	}
	h := sha256.New()
	if path != "" {
		io.WriteString(h, path+"\x00")
	}
	n, e := io.Copy(h, out)
	if e != nil || n == 0 {
		return "", errors.New("empty webp")
	}
	name = fmt.Sprintf("%x.webp", h.Sum(nil))
	return name, c.Budget.Publish(out.Name(), filepath.Join(dir, name))
}
func (c Cache) Download(ctx context.Context, r io.Reader, width int) (string, error) {
	f, e := os.CreateTemp("", "nocturne-cover")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	const max = 20 << 20
	n, e := io.Copy(f, io.LimitReader(r, max+1))
	if e != nil || n > max {
		return "", errors.New("invalid cover")
	}
	var header [16]byte
	if _, e = f.ReadAt(header[:], 0); e != nil {
		return "", e
	}
	s := string(header[:])
	if !strings.HasPrefix(s, "\xff\xd8") && !strings.HasPrefix(s, "\x89PNG") && s[8:12] != "WEBP" && s[4:12] != "ftypavif" {
		return "", errors.New("unsupported cover")
	}
	return c.Convert(ctx, f, width)
}
