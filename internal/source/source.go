// Package source is how parsers, detectors and dependency analyzers read the
// project's files. An overlay can stand in for files whose content on disk is
// not what should be analyzed, such as staged files with unstaged edits.
package source

import (
	"os"
	"path/filepath"
	"sync"
)

// Loader returns the content of an overlaid file.
type Loader func() ([]byte, error)

var (
	mu      sync.RWMutex
	overlay = map[string]Loader{}
)

// Overlay makes ReadFile, Exists and IsFile use files (by path) instead of the
// disk, until the returned function is called. Content is loaded when it is
// read.
func Overlay(files map[string]Loader) (remove func()) {
	mu.Lock()
	defer mu.Unlock()
	for path, load := range files {
		overlay[key(path)] = load
	}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		for path := range files {
			delete(overlay, key(path))
		}
	}
}

// key makes the absolute and relative forms of a path the same entry.
func key(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

func loader(path string) (Loader, bool) {
	mu.RLock()
	defer mu.RUnlock()
	load, ok := overlay[key(path)]
	return load, ok
}

// ReadFile returns the content of path to analyze.
func ReadFile(path string) ([]byte, error) {
	if load, ok := loader(path); ok {
		return load()
	}
	return os.ReadFile(path)
}

// Exists reports whether path is an overlaid file, or anything on disk.
func Exists(path string) bool {
	if _, ok := loader(path); ok {
		return true
	}
	_, err := os.Stat(path)
	return err == nil
}

// IsFile is Exists, but false for a directory.
func IsFile(path string) bool {
	if _, ok := loader(path); ok {
		return true
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
