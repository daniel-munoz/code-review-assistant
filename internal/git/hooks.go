package git

import (
	"path/filepath"
	"strings"
)

// HooksInfo says where a repository's hooks are.
type HooksInfo struct {
	Dir    string // Hooks directory; follows core.hooksPath
	Shared bool   // Dir is outside the repository, so others may use it too
	Target string // The directory passed to Hooks, relative to the work tree root
}

// Hooks locates the hooks of the repository containing dir.
func Hooks(dir string) (HooksInfo, error) {
	top, err := TopLevel(dir)
	if err != nil {
		return HooksInfo{}, err
	}
	out, err := runGit(top, "rev-parse", "--git-common-dir", "--git-path", "hooks")
	if err != nil {
		return HooksInfo{}, err
	}
	common, hooks, _ := strings.Cut(strings.TrimSpace(out), "\n")
	common, hooks = resolveFrom(top, common), resolveFrom(top, hooks)

	target, err := filepath.Rel(top, resolveDir(dir))
	return HooksInfo{
		Dir:    hooks,
		Shared: !isInside(top, hooks) && !isInside(common, hooks),
		Target: target,
	}, err
}

// resolveFrom resolves a path printed by git, which is relative to dir unless
// it is absolute.
func resolveFrom(dir, path string) string {
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return resolveDir(path)
}

func isInside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}
