package watch

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goFiles watches the .go files under root, without the directories named skip.
type goFiles struct{ root string }

func (s goFiles) Dirs() []string           { return []string{s.root} }
func (s goFiles) HasDir(path string) bool  { return filepath.Base(path) != "skip" }
func (s goFiles) HasFile(path string) bool { return strings.HasSuffix(path, ".go") }

func write(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("package x\n"), 0o644))
}

func startWatcher(t *testing.T, root string) *Watcher {
	t.Helper()
	w, err := Start(goFiles{root})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, w.Close()) })
	return w
}

// waitFor reads changes until path is one of them.
func waitFor(t *testing.T, w *Watcher, path string) {
	t.Helper()
	timeout := time.After(patience)
	for {
		select {
		case changed := <-w.Changes():
			if changed == path {
				return
			}
		case <-timeout:
			require.Fail(t, "no change", path)
		}
	}
}

// settle drops the changes that are still on their way.
func settle(w *Watcher) {
	for {
		select {
		case <-w.Changes():
		case <-time.After(moment):
			return
		}
	}
}

func assertNoChange(t *testing.T, w *Watcher) {
	t.Helper()
	select {
	case path := <-w.Changes():
		assert.Fail(t, "unexpected change", path)
	case <-time.After(4 * moment):
	}
}

func TestWatcher_ReportsEditsInSubdirectories(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a", "b", "x.go")
	write(t, file)
	w := startWatcher(t, root)
	assert.Equal(t, 3, w.DirCount())

	write(t, file)
	waitFor(t, w, file)
	settle(w)
	require.NoError(t, os.Remove(file))
	waitFor(t, w, file)
}

func TestWatcher_IgnoresWhatIsOutOfScope(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "skip", "x.go"))
	write(t, filepath.Join(root, "x.go"))
	w := startWatcher(t, root)

	write(t, filepath.Join(root, "skip", "x.go"))
	write(t, filepath.Join(root, "notes.txt"))
	write(t, filepath.Join(root, ".#x.go")) // Emacs lock file
	require.NoError(t, os.Chmod(filepath.Join(root, "x.go"), 0o600))
	assertNoChange(t, w)
}

func TestWatcher_FollowsNewDirectories(t *testing.T) {
	root := t.TempDir()
	w := startWatcher(t, root)

	// The file can be there before the new directories are watched
	file := filepath.Join(root, "new", "deep", "x.go")
	write(t, file)
	waitFor(t, w, file)
	settle(w)

	write(t, file)
	waitFor(t, w, file)
}

func TestWatcher_ReportsMovedDirectories(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "pkg")
	write(t, filepath.Join(dir, "sub", "x.go"))
	w := startWatcher(t, root)

	moved := filepath.Join(elsewhere, "pkg")
	require.NoError(t, os.Rename(dir, moved))
	waitFor(t, w, dir)
	settle(w)
	assert.Equal(t, 1, w.DirCount(), "the moved directories are no longer watched")

	require.NoError(t, os.Rename(moved, dir))
	waitFor(t, w, filepath.Join(dir, "sub", "x.go"))
	assert.Equal(t, 3, w.DirCount())
}

func TestStart_FailsWithoutTheDirectory(t *testing.T) {
	_, err := Start(goFiles{filepath.Join(t.TempDir(), "missing")})
	assert.Error(t, err)
}

func TestCantWatchDir(t *testing.T) {
	limit := cantWatchDir("src", fmt.Errorf("add: %w", syscall.ENOSPC))
	assert.Contains(t, problem.Line(limit), "the system's limit is reached; raise it with sudo sysctl fs.inotify.max_user_watches=")
	other := cantWatchDir("src", &fs.PathError{Op: "add", Path: "src", Err: syscall.EMFILE})
	assert.Equal(t, "can't watch src: too many open files; check the directory, or exclude it", problem.Line(other))
	assert.Equal(t, problem.CantWatch, problem.All(other)[0].Code)
}
