package whisparr

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrLibraryBusy = errors.New("scan in progress")
	ErrLibraryPath = errors.New("invalid or unreadable library directory")
)

func (w *Worker) LibraryPath(ctx context.Context) (string, error) {
	var path string
	err := w.DB.QueryRowContext(ctx, "SELECT path FROM library_settings WHERE singleton").Scan(&path)
	return path, err
}

// Keep the mount as the confinement boundary so a relative video link can
// point to a sibling source directory inside /media.
func libraryDir(root *os.Root, path string) (string, error) {
	rel, err := filepath.Rel("/media", path)
	if err != nil || !filepath.IsLocal(rel) || filepath.Clean(path) != path || len(path) > 1800 {
		return "", ErrLibraryPath
	}
	for part := rel; part != "."; part = filepath.Dir(part) {
		st, err := root.Lstat(part)
		if err != nil || !st.IsDir() {
			return "", ErrLibraryPath
		}
	}
	dir, err := root.Open(rel)
	if err != nil {
		return "", ErrLibraryPath
	}
	defer dir.Close()
	if _, err = dir.ReadDir(1); err != nil && !errors.Is(err, io.EOF) {
		return "", ErrLibraryPath
	}
	return rel, nil
}

func (w *Worker) SetLibraryPath(ctx context.Context, path string) error {
	root, err := os.OpenRoot(w.Root)
	if err != nil {
		return ErrLibraryPath
	}
	defer root.Close()
	path = strings.TrimRight(path, "/")
	if _, err = libraryDir(root, path); err != nil {
		return err
	}

	// Serialize changes with scan/webhook admission and invalidate old claims atomically.
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state.Running {
		return ErrLibraryBusy
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE library_settings SET path=$1 WHERE singleton AND path<>$1", path)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n > 0 {
		if _, err = tx.ExecContext(ctx, "DELETE FROM media_issues WHERE instance_id=0 AND event='Inventory'"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
