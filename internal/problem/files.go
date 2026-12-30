package problem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Reason returns why a file operation failed, without the operation and path
// that Go puts before it.
func Reason(err error) string {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	return err.Error()
}

// Unwritable is the problem of a file that can't be written. change says how to
// choose another one.
func Unwritable(path, change string, err error) *Error {
	return New(CantWrite, fmt.Sprintf("can't write to %s: %s", path, Reason(err)), orUnlock(change, path, err)).Because(err)
}

// ClosedStorage is the problem of a report history that can't be opened.
func ClosedStorage(path string, err error) *Error {
	fix := orUnlock("choose another directory with --storage-path", path, err)
	return New(NoHistory, fmt.Sprintf("can't open the report history in %s: %s", path, Reason(err)), fix).Because(err)
}

// orUnlock adds what to make writable, if that is what the error is about. It
// never names the root directory, which has good reasons to be locked.
func orUnlock(change, path string, err error) string {
	if !errors.Is(err, fs.ErrPermission) {
		return change
	}
	locked := lockedPath(path)
	if locked == filepath.Dir(locked) {
		return change
	}
	return fmt.Sprintf("%s, or make %s writable", change, locked)
}

// lockedPath returns what exists of path: the file, or else the nearest
// directory above it.
func lockedPath(path string) string {
	if below, found := strings.CutPrefix(path, "~/"); found {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, below)
		}
	}
	path = filepath.Clean(path)
	for parent := filepath.Dir(path); parent != path; path, parent = parent, filepath.Dir(parent) {
		if _, err := os.Lstat(path); err == nil {
			break
		}
	}
	return path
}

// Unreadable is the problem of a file that can't be read.
func Unreadable(code Code, name, path, change string, err error) *Error {
	fix := change
	if errors.Is(err, fs.ErrPermission) {
		fix = fmt.Sprintf("make %s readable, or %s", path, change)
	}
	return New(code, fmt.Sprintf("can't read %s: %s", name, Reason(err)), fix).Because(err)
}

// maxQuote is how much of a line is quoted.
const maxQuote = 120

// Quote returns a line of a file with its number, or nil if there is no such
// line.
func Quote(content []byte, line int) []string {
	lines := strings.Split(string(content), "\n")
	if line < 1 || line > len(lines) || strings.TrimSpace(lines[line-1]) == "" {
		return nil
	}
	text := []rune(strings.TrimRight(lines[line-1], "\r"))
	if len(text) > maxQuote {
		text = append(text[:maxQuote], '…')
	}
	return []string{fmt.Sprintf("  %d | %s", line, string(text))}
}
