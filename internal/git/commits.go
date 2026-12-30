package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// ErrNoCommits means that the repository has no commits yet.
var ErrNoCommits = problem.New(problem.NoCommits, "the repository has no commits yet", "commit something first")

// Commit describes one commit.
type Commit struct {
	Hash    string
	Time    time.Time // When it was committed
	Author  string
	Subject string
}

const (
	decimal   = 10
	int64Bits = 64
	ownerOnly = 0o700 // Permissions of the temporary files
)

// MainLine lists the commits of the current branch from HEAD back, following
// only the first parent of a merge, so that a merged branch counts once. limit
// is how many to list at most, 0 for all.
func MainLine(dir string, limit int) ([]Commit, error) {
	if _, err := TopLevel(dir); err != nil {
		return nil, err
	}
	if _, err := runGit(dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return nil, ErrNoCommits
	}
	args := []string{"log", "--first-parent", "--no-show-signature", "--no-color", "-z", "--format=%H%x1f%ct%x1f%an%x1f%s"}
	if limit > 0 {
		args = append(args, "--max-count="+strconv.Itoa(limit))
	}
	out, err := runGit(dir, append(args, "HEAD", "--")...)
	if err != nil {
		return nil, err
	}

	var commits []Commit
	for _, entry := range strings.Split(strings.TrimRight(out, "\x00"), "\x00") {
		commit, err := parseCommit(entry)
		if err != nil {
			return nil, err
		}
		commits = append(commits, commit)
	}
	return commits, nil
}

// parseCommit reads one entry of the git log in MainLine.
func parseCommit(entry string) (Commit, error) {
	hash, rest, _ := strings.Cut(entry, "\x1f")
	date, rest, _ := strings.Cut(rest, "\x1f")
	author, subject, _ := strings.Cut(rest, "\x1f")
	seconds, err := strconv.ParseInt(date, decimal, int64Bits)
	if err != nil {
		return Commit{}, fmt.Errorf("unexpected output of git log: %q", entry)
	}
	return Commit{Hash: hash, Time: time.Unix(seconds, 0), Author: printable(author), Subject: printable(subject)}, nil
}

// printable replaces control characters, which could move the cursor or change
// colors in a terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// IsShallow reports whether the repository of dir lacks its older commits.
func IsShallow(dir string) bool {
	out, err := runGit(dir, "rev-parse", "--is-shallow-repository")
	return err == nil && strings.TrimSpace(out) == "true"
}

// treeSettings keep git from writing to the repository or running its hooks
// while it fills a Tree, and from leaving files out of it.
var treeSettings = []string{
	"-c", "core.hooksPath=" + os.DevNull,
	"-c", "core.sparseCheckout=false",
	"-c", "core.splitIndex=false", // Would write a shared index into .git
	"-c", "core.fsmonitor=false",
	"-c", "submodule.recurse=false",
}

// Tree is a temporary directory that holds the files of one commit at a time.
// It has an index of its own, so the repository's work tree, index, HEAD and
// list of worktrees are never touched.
type Tree struct {
	root   string // Where the files are
	index  string
	prefix string // From the root of the repository to the analyzed directory
	env    []string
}

// NewTree creates an empty Tree for the repository that dir is in.
func NewTree(dir string) (*Tree, error) {
	gitDir, err := runGit(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, notARepo(fmt.Sprintf("%v: %s", ErrNotARepo, dir), dir, err)
	}
	prefix, err := runGit(dir, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	temp, err := os.MkdirTemp("", "cra-commits-")
	if err != nil {
		return nil, fmt.Errorf("failed to create a temporary directory: %w", err)
	}
	t := &Tree{
		root:   filepath.Join(temp, "files"),
		index:  filepath.Join(temp, "index"),
		prefix: filepath.FromSlash(strings.TrimRight(prefix, "\r\n")),
	}
	if err := os.Mkdir(t.root, ownerOnly); err != nil {
		return nil, errors.Join(err, t.Close())
	}
	t.env = append(withoutGitPaths(os.Environ()),
		"GIT_DIR="+strings.TrimRight(gitDir, "\r\n"),
		"GIT_WORK_TREE="+t.root,
		"GIT_INDEX_FILE="+t.index,
		"GIT_LFS_SKIP_SMUDGE=1", // Large files are never source code
	)
	return t, nil
}

// withoutGitPaths drops the variables that say where the repository is. Git
// sets them for the hooks it runs.
func withoutGitPaths(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_PREFIX":
		default:
			out = append(out, kv)
		}
	}
	return out
}

// CheckOut makes the tree hold the files of a commit. Files that are the same
// as in the commit before are left as they are.
func (t *Tree) CheckOut(hash string) error {
	args := append(append([]string{}, treeSettings...), "read-tree", "--reset", "-u", hash)
	_, err := runGitEnv(t.root, t.env, args...)
	return err
}

// Dir returns the directory in the tree that stands for the one passed to
// NewTree. It doesn't exist if the commit lacks it.
func (t *Tree) Dir() string { return filepath.Join(t.root, t.prefix) }

// Close removes the tree.
func (t *Tree) Close() error { return os.RemoveAll(filepath.Dir(t.root)) }
