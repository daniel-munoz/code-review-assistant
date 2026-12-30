// Package watch reports the source files that change on disk, for
// analyze --watch.
package watch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/fsnotify/fsnotify"
)

// Scope says which files matter.
type Scope interface {
	// Dirs returns the directories to watch, along with those below them.
	Dirs() []string
	// HasDir reports whether to watch a directory in one of Dirs.
	HasDir(path string) bool
	// HasFile reports whether a change to the file matters.
	HasFile(path string) bool
}

// emacsLock starts the name of the links that Emacs creates next to a file
// with unsaved edits. They end like the file itself.
const emacsLock = ".#"

// Watcher reports changes to the files in a Scope. fsnotify watches single
// directories, so it follows the ones that come and go.
type Watcher struct {
	scope   Scope
	fs      *fsnotify.Watcher
	changes chan string
	done    chan struct{}
	stopped chan struct{} // Closed when the goroutine has ended

	mu   sync.Mutex // Guards dirs
	dirs map[string]bool
}

// Start watches the directories of the scope until Close.
func Start(scope Scope) (*Watcher, error) {
	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, problem.New(problem.CantWatch, "can't watch files: "+problem.Reason(err), "close other programs that watch files, or run analyze without --watch").Because(err)
	}
	w := &Watcher{
		scope:   scope,
		fs:      notifier,
		changes: make(chan string),
		done:    make(chan struct{}),
		stopped: make(chan struct{}),
		dirs:    map[string]bool{},
	}
	for _, dir := range scope.Dirs() {
		if _, err := w.addTree(dir); err != nil {
			return nil, errors.Join(err, notifier.Close())
		}
	}
	go w.run()
	return w, nil
}

// Changes sends the path of each changed file. A directory that was moved or
// deleted is sent as one path.
func (w *Watcher) Changes() <-chan string { return w.changes }

// DirCount returns how many directories are watched.
func (w *Watcher) DirCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.dirs)
}

// Close stops watching.
func (w *Watcher) Close() error {
	close(w.done)
	err := w.fs.Close()
	<-w.stopped
	return err
}

func (w *Watcher) run() {
	defer close(w.stopped)
	for {
		select {
		case event, open := <-w.fs.Events:
			if !open {
				return
			}
			w.handle(event)
		case _, open := <-w.fs.Errors:
			if !open {
				return
			}
			w.rescan()
		}
	}
}

func (w *Watcher) handle(event fsnotify.Event) {
	path := filepath.Clean(event.Name)
	switch {
	case event.Op == fsnotify.Chmod:
		return
	case event.Has(fsnotify.Create) && isDir(path):
		// What is in it can be older than the watch. A directory that is gone
		// again has nothing to report.
		files, _ := w.addTree(path)
		w.send(files...)
	case event.Has(fsnotify.Remove|fsnotify.Rename) && w.removeTree(path):
		w.send(path)
	case w.hasFile(path):
		w.send(path)
	}
}

// rescan recovers from an error such as more events than the system could
// queue: what they were is lost, so anything can have changed.
func (w *Watcher) rescan() {
	for _, dir := range w.scope.Dirs() {
		_, _ = w.addTree(dir)
		w.send(dir)
	}
}

func (w *Watcher) send(paths ...string) {
	for _, path := range paths {
		select {
		case w.changes <- path:
		case <-w.done:
			return
		}
	}
}

func (w *Watcher) hasFile(path string) bool {
	return !strings.HasPrefix(filepath.Base(path), emacsLock) && w.scope.HasFile(path)
}

// addTree watches root and the directories below it. It returns the files of
// the scope in them.
func (w *Watcher) addTree(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil && path == root:
			return problem.New(problem.CantWatch, fmt.Sprintf("can't watch %s: %s", path, problem.Reason(err)), "check the path and its permissions").Because(err)
		case err != nil:
			return nil // The analysis warns of what it can't read
		case !entry.IsDir():
			if w.hasFile(path) {
				files = append(files, path)
			}
			return nil
		case !w.scope.HasDir(path):
			return filepath.SkipDir
		}
		return w.add(path)
	})
	return files, err
}

func (w *Watcher) add(dir string) error {
	err := w.fs.Add(dir)
	switch {
	case err == nil:
		w.mu.Lock()
		w.dirs[dir] = true
		w.mu.Unlock()
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		err = nil // Nothing to watch there
	default:
		err = cantWatchDir(dir, err)
	}
	return err
}

func cantWatchDir(dir string, err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return problem.New(problem.CantWatch, "can't watch every directory: the system's limit is reached", "raise it with sudo sysctl fs.inotify.max_user_watches=524288, or exclude directories").Because(err)
	}
	return problem.New(problem.CantWatch, fmt.Sprintf("can't watch %s: %s", dir, problem.Reason(err)), "check the directory, or exclude it").Because(err)
}

// removeTree stops watching a directory and those below it. It returns false
// if path is not a watched directory.
func (w *Watcher) removeTree(path string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.dirs[path] {
		return false
	}
	for dir := range w.dirs {
		if dir == path || strings.HasPrefix(dir, path+string(filepath.Separator)) {
			_ = w.fs.Remove(dir) // Gone already if the directory was deleted
			delete(w.dirs, dir)
		}
	}
	return true
}

func isDir(path string) bool {
	info, err := os.Lstat(path) // Like the analysis, don't follow links
	return err == nil && info.IsDir()
}
