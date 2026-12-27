package source

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOverlay(t *testing.T) {
	dir := t.TempDir()
	edited, gone, plain := filepath.Join(dir, "edited.go"), filepath.Join(dir, "gone.go"), filepath.Join(dir, "plain.go")
	require.NoError(t, os.WriteFile(edited, []byte("disk"), 0o644))
	require.NoError(t, os.WriteFile(plain, []byte("plain"), 0o644))
	failure := errors.New("cannot load")

	remove := Overlay(map[string]Loader{
		edited:                       func() ([]byte, error) { return []byte("overlay"), nil },
		gone:                         func() ([]byte, error) { return []byte("restored"), nil },
		filepath.Join(dir, "bad.go"): func() ([]byte, error) { return nil, failure },
	})

	read := func(path string) string {
		data, err := ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
	assert.Equal(t, "overlay", read(edited))
	assert.Equal(t, "overlay", read(dir+"/./edited.go"), "paths are compared cleaned")
	assert.Equal(t, "restored", read(gone))
	t.Chdir(dir)
	assert.Equal(t, "restored", read("gone.go"), "relative and absolute paths are the same file")
	assert.True(t, IsFile(gone))
	assert.Equal(t, "plain", read(plain))
	assert.True(t, IsFile(plain))
	assert.False(t, IsFile(dir), "a directory is not a file")
	assert.True(t, Exists(dir))
	assert.True(t, Exists(gone))
	_, err := ReadFile(filepath.Join(dir, "bad.go"))
	assert.ErrorIs(t, err, failure)

	remove()
	assert.Equal(t, "disk", read(edited))
	assert.False(t, IsFile(gone))
	assert.False(t, Exists(gone))
}
