package git

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// Mode selects which change set diff-based analysis looks at.
type Mode string

const (
	// ModeStaged compares the index with HEAD (pre-commit).
	ModeStaged Mode = "staged"
	// ModeSince compares a ref with the working tree.
	ModeSince Mode = "since"
	// ModeBranch compares merge-base(ref, HEAD) with the working tree (PR / CI).
	ModeBranch Mode = "branch"
	// ModePatch reads the change set from a patch file; see PatchChanges.
	ModePatch Mode = "diff-file"
)

// Spec describes the requested change set.
type Spec struct {
	Mode Mode
	Ref  string // Unused for ModeStaged
}

// Flag returns the CLI flag that selects this mode, for error messages.
func (s Spec) Flag() string { return "--" + string(s.Mode) }

// ChangeSet is the result of ChangedFiles.
type ChangeSet struct {
	// Files changed (added, copied, modified, renamed), relative to the
	// directory passed to ChangedFiles, sorted. Deleted files are omitted.
	Files []string
	// Base is the resolved commit the working tree is compared against
	// (ModeSince: the ref; ModeBranch: the merge-base; ModeStaged: empty).
	Base string
	// Unstaged lists files that the index has with other content than the disk,
	// or that are missing on disk (ModeStaged only). Read them with IndexContent.
	Unstaged []string
	// Lines has the changed lines of each file, by the paths used in Files.
	// Set by AddChangedLines and PatchChanges; nil otherwise.
	Lines map[string]FileLines
}

// Sentinel errors for diff-mode failures; match with errors.Is.
var (
	ErrGitNotFound = problem.New(problem.NoGit, "git was not found in PATH", "install it from https://git-scm.com/downloads")
	ErrNotARepo    = errors.New("not a git repository")
	ErrUnknownRef  = errors.New("unknown ref")
	ErrNoMergeBase = errors.New("no merge-base")
)

// notARepo is the problem of a directory outside git. err is what git said.
func notARepo(message, dir string, err error) *problem.Error {
	if err != nil && strings.Contains(err.Error(), "dubious ownership") {
		return problem.New(problem.NoRepository, "git doesn't read the repository of "+dir+", because it belongs to another user",
			"if you trust it, run git config --global --add safe.directory with the path of the repository").Because(errors.Join(ErrNotARepo, err))
	}
	return problem.New(problem.NoRepository, message, "run it inside a git repository, or create one with git init").Because(ErrNotARepo)
}

// ChangedFiles lists the files changed according to spec, relative to dir.
//
// All git commands run inside dir with --relative, so when dir is a
// subdirectory of the repository, only changes under it are returned.
// Untracked files never appear (git diff does not list them).
func ChangedFiles(dir string, spec Spec) (*ChangeSet, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, ErrGitNotFound
	}
	if out, err := runGit(dir, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(out) != "true" {
		return nil, notARepo(spec.Flag()+" requires a git repository, and "+dir+" is not in one", dir, err)
	}

	switch spec.Mode {
	case ModeStaged:
		return stagedChanges(dir)

	case ModeSince:
		base, err := resolveCommit(dir, spec)
		if err != nil {
			return nil, err
		}
		files, err := diffNames(dir, base)
		if err != nil {
			return nil, err
		}
		return &ChangeSet{Files: files, Base: base}, nil

	case ModeBranch:
		ref, err := resolveCommit(dir, spec)
		if err != nil {
			return nil, err
		}
		out, err := runGit(dir, "merge-base", ref, "HEAD")
		if err != nil {
			return nil, problem.New(problem.NoMergeBase, "no common ancestor between HEAD and "+spec.Ref,
				"check the name of the base branch; in CI, fetch the full history (with actions/checkout, fetch-depth: 0)").Because(ErrNoMergeBase)
		}
		base := strings.TrimSpace(out)
		files, err := diffNames(dir, base)
		if err != nil {
			return nil, err
		}
		return &ChangeSet{Files: files, Base: base}, nil

	default:
		return nil, fmt.Errorf("unknown diff mode %q", spec.Mode)
	}
}

func stagedChanges(dir string) (*ChangeSet, error) {
	staged, err := diffNames(dir, "--cached")
	if err != nil {
		return nil, err
	}
	unstaged, err := listFiles(dir, "diff", "--name-only", "--relative", "-z", "--diff-filter=a", "--no-ext-diff")
	return &ChangeSet{Files: staged, Unstaged: unstaged}, err
}

// resolveCommit resolves spec.Ref to a full commit SHA.
func resolveCommit(dir string, spec Spec) (string, error) {
	out, err := runGit(dir, "rev-parse", "--verify", "--quiet", spec.Ref+"^{commit}")
	if err != nil {
		return "", problem.New(problem.UnknownRef, fmt.Sprintf("%v %q for %s", ErrUnknownRef, spec.Ref, spec.Flag()),
			"check the name with git branch --all; if only the remote has it, run git fetch first").Because(ErrUnknownRef)
	}
	return strings.TrimSpace(out), nil
}

// diffNames runs `git diff --name-only` with the standard diff-mode flags plus
// args.
func diffNames(dir string, args ...string) ([]string, error) {
	full := append([]string{"diff", "--name-only", "--relative", "-z", "--diff-filter=ACMR", "--no-color", "--no-ext-diff"}, args...)
	return listFiles(dir, append(full, "--")...)
}

// listFiles runs git and returns the NUL-separated paths it prints in OS form,
// sorted.
func listFiles(dir string, args ...string) ([]string, error) {
	out, err := runGit(dir, args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			files = append(files, filepath.FromSlash(p))
		}
	}
	sort.Strings(files)
	return files, nil
}

// gitEnv returns env for git subprocesses. Git runs hooks with GIT_DIR set
// (in a linked worktree: <repo>/.git/worktrees/<name>) and GIT_WORK_TREE
// unset; git then treats the command's directory as the work tree root, so
// --relative paths from a subdirectory target come back wrong. When GIT_DIR
// is set without GIT_WORK_TREE, drop it (and GIT_PREFIX) so git discovers
// the repository from dir. GIT_INDEX_FILE is kept, so `git commit -a` hooks
// still see their temporary index. An explicit GIT_DIR + GIT_WORK_TREE pair
// is kept as is.
func gitEnv(env []string) []string {
	hasDir, hasWorkTree := false, false
	for _, kv := range env {
		hasDir = hasDir || strings.HasPrefix(kv, "GIT_DIR=")
		hasWorkTree = hasWorkTree || strings.HasPrefix(kv, "GIT_WORK_TREE=")
	}
	if !hasDir || hasWorkTree {
		return env
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_DIR=") || strings.HasPrefix(kv, "GIT_PREFIX=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// runGit runs git with args in dir and returns stdout.
func runGit(dir string, args ...string) (string, error) {
	return runGitEnv(dir, append(gitEnv(os.Environ()), "LC_ALL=C"), args...) // Errors are in English, for notARepo
}

// runGitEnv is runGit with an environment of its own.
func runGitEnv(dir string, env []string, args ...string) (string, error) {
	out, err := runGitInput(dir, env, nil, args...)
	if err != nil {
		err = fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, err
}

// runGitInput is runGitEnv for a command that reads from stdin. Its errors
// don't name the command.
func runGitInput(dir string, env []string, stdin io.Reader, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	done := logging.Command("git", cmd)
	out, err := cmd.Output()
	done(err)
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}
