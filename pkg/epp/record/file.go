package record

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func existsError(path string) error {
	return fmt.Errorf("record: %s already exists (remove it or use --force)", path)
}

// CreateFile creates path with mode 0600 (parents 0700), refusing an existing path unless force.
func CreateFile(path string, force bool) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("record: create directory: %w", err)
	}
	if force {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("record: remove %s: %w", path, err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // operator-supplied recording path
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, existsError(path)
		}
		return nil, fmt.Errorf("record: create %s: %w", path, err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close() //nolint:errcheck // already failing
		return nil, fmt.Errorf("record: chmod %s: %w", path, err)
	}
	return f, nil
}

// WriteFileAtomic writes data to path through a temp file and rename, with mode 0600.
func WriteFileAtomic(path string, data []byte, force bool) error {
	if !force {
		if _, err := os.Lstat(path); err == nil {
			return existsError(path)
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("record: create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".rec-*")
	if err != nil {
		return fmt.Errorf("record: temp file: %w", err)
	}
	if err := finishTemp(tmp, data); err != nil {
		_ = os.Remove(tmp.Name()) //nolint:errcheck // best-effort cleanup
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name()) //nolint:errcheck // best-effort cleanup
		return fmt.Errorf("record: rename to %s: %w", path, err)
	}
	return nil
}

func finishTemp(tmp *os.File, data []byte) error {
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() //nolint:errcheck // already failing
		return fmt.Errorf("record: write temp: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close() //nolint:errcheck // already failing
		return fmt.Errorf("record: chmod temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() //nolint:errcheck // already failing
		return fmt.Errorf("record: sync temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("record: close temp: %w", err)
	}
	return nil
}
