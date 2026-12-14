//go:build unit && unix

package record

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func zeroUmask(t *testing.T) {
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

func TestCreateFile(t *testing.T) {
	zeroUmask(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "a", "b", "r.yaml")
	f, err := CreateFile(p, false)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	info, err := os.Stat(p)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	di, err := os.Stat(filepath.Dir(p))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), di.Mode().Perm())

	_, err = CreateFile(p, false)
	assert.ErrorContains(t, err, "already exists")
}

func TestCreateFileForce(t *testing.T) {
	zeroUmask(t)
	p := filepath.Join(t.TempDir(), "r.yaml")
	require.NoError(t, os.WriteFile(p, []byte("old"), 0o644))
	_, err := CreateFile(p, false)
	require.Error(t, err)
	f, err := CreateFile(p, true)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	info, err := os.Stat(p)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Zero(t, info.Size())
}

func TestCreateFileSymlink(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.yaml")
	require.NoError(t, os.Symlink(filepath.Join(dir, "nowhere"), p))
	_, err := CreateFile(p, false)
	assert.Error(t, err)
}

func TestWriteFileAtomic(t *testing.T) {
	zeroUmask(t)
	p := filepath.Join(t.TempDir(), "r.yaml")
	require.NoError(t, WriteFileAtomic(p, []byte("one"), false))
	info, err := os.Stat(p)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Error(t, WriteFileAtomic(p, []byte("two"), false))
	got, _ := os.ReadFile(p)
	assert.Equal(t, "one", string(got))
	require.NoError(t, WriteFileAtomic(p, []byte("two"), true))
	got, _ = os.ReadFile(p)
	assert.Equal(t, "two", string(got))
	entries, _ := os.ReadDir(filepath.Dir(p))
	assert.Len(t, entries, 1)
}
