// Package cache coordinates storage shared by HLS, thumbnails and trickplay.
package cache

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

var ErrFull = errors.New("media cache limit or disk reserve reached")

type Budget struct {
	Root                  string
	Max, Reserve          int64
	mu                    sync.Mutex
	initialized           bool
	persistent, hls, cuda int64
}

func usage(root string) (int64, error) {
	var n int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		n += info.Size()
		return nil
	})
	return n, err
}

// HLS is written directly by FFmpeg. Sample all sessions together, including
// temporary files and directories still being cleaned up.
func (b *Budget) Check(refreshHLS bool) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Driver writes bypass Publish. An inaccessible optional CUDA cache
	// must not prevent CPU transcoding or thumbnail generation.
	if !b.initialized || refreshHLS {
		b.refreshCUDA()
	}
	if !b.initialized {
		var total int64
		for _, dir := range []string{"images", "trickplay"} {
			n, err := usage(filepath.Join(b.Root, dir))
			if err != nil {
				return err
			}
			total += n
		}
		b.persistent = total
		b.initialized = true
	}
	if refreshHLS {
		n, err := usage(filepath.Join(b.Root, "transcode"))
		if err != nil {
			return err
		}
		b.hls = n
	}
	return b.check(0)
}

func (b *Budget) check(delta int64) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(b.Root, &st); err != nil {
		return err
	}
	if int64(st.Bavail)*st.Bsize <= b.Reserve || b.persistent+b.hls+b.cuda+delta >= b.Max {
		return ErrFull
	}
	return nil
}

// Publish accounts for replacements only once. Writers prepare their temporary
// file after Check and keep sole ownership of the cache root.
func (b *Budget) Publish(tmp, target string) error {
	if b == nil {
		return os.Rename(tmp, target)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	info, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	delta := info.Size()
	if old, err := os.Lstat(target); err == nil {
		delta -= old.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err = b.check(delta); err != nil {
		return err
	}
	if err = os.Rename(tmp, target); err != nil {
		return err
	}
	b.persistent += delta
	return nil
}

func (b *Budget) refreshCUDA() {
	if n, err := usage(filepath.Join(b.Root, "cuda")); err == nil {
		b.cuda = n
	}
}

func (b *Budget) Stats() map[string]int64 {
	if b == nil {
		return nil
	}
	if err := b.Check(false); err != nil && !errors.Is(err, ErrFull) {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshCUDA()
	return map[string]int64{"used": b.persistent + b.hls + b.cuda, "cuda": b.cuda, "hls": b.hls, "max": b.Max}
}
