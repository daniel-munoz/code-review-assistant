package git

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// TopLevel returns the absolute, symlink-resolved root of the work tree
// containing dir. It returns an error wrapping ErrNotARepo when dir is not
// inside a git work tree, or ErrGitNotFound.
func TopLevel(dir string) (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", ErrGitNotFound
	}
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", notARepo(fmt.Sprintf("%v: %s", ErrNotARepo, dir), dir, err)
	}
	top := strings.TrimSpace(out)
	if resolved, err := filepath.EvalSymlinks(top); err == nil {
		top = resolved
	}
	return filepath.FromSlash(top), nil
}
