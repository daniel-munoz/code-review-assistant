package git

import (
	"path/filepath"
	"slices"
)

// IndexFiles lists the files in the index under dir, relative to dir, sorted.
// Files added with --intent-to-add are left out: a commit would not have them.
func IndexFiles(dir string) ([]string, error) {
	files, err := listFiles(dir, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	notStaged, err := listFiles(dir, "diff", "--name-only", "--relative", "-z", "--diff-filter=A", "--no-ext-diff")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, func(f string) bool {
		_, found := slices.BinarySearch(notStaged, f)
		return found
	}), nil
}

// IndexContent returns the staged content of path, which is relative to dir,
// as git would write it to disk (line endings and other filters applied).
func IndexContent(dir, path string) ([]byte, error) {
	out, err := runGit(dir, "cat-file", "--filters", ":./"+filepath.ToSlash(path))
	return []byte(out), err
}
