package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// FileLines is the changed part of one file.
type FileLines struct {
	// All means every line counts as changed, because git has no line
	// information (e.g. the file is marked -diff in .gitattributes).
	All bool
	// Ranges are the added or modified lines, in order. Empty when the change
	// only deletes lines, renames the file or changes its mode.
	Ranges []LineRange
}

// AddChangedLines sets cs.Lines for a change set returned by ChangedFiles with
// the same dir and spec. Line numbers are those of the index for ModeStaged, and
// of the working-tree files otherwise.
func AddChangedLines(dir string, spec Spec, cs *ChangeSet) error {
	rev := cs.Base
	if spec.Mode == ModeStaged {
		rev = "--cached"
	}
	lines, err := diffLines(dir, rev)
	if err != nil {
		return err
	}
	cs.Lines = lines
	return nil
}

// diffLines runs git diff against rev and returns the changed lines by path,
// relative to dir. The options override user config that alters the format.
func diffLines(dir, rev string) (map[string]FileLines, error) {
	out, err := runGit(dir, "-c", "core.quotePath=false", "diff", "-U0", "-M", "--relative",
		"--diff-filter=ACMR", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short",
		"--src-prefix=a/", "--dst-prefix=b/", rev, "--")
	if err != nil {
		return nil, err
	}
	files, err := parsePatch(out)
	if err != nil {
		return nil, fmt.Errorf("cannot parse git diff output: %w", err)
	}
	lines := make(map[string]FileLines, len(files))
	for _, f := range files {
		lines[filepath.FromSlash(f.path)] = FileLines{All: f.binary, Ranges: f.added}
	}
	return lines, nil
}

// PatchChanges returns the change set of a patch file, limited to files under
// dir. Paths in the patch may be relative to the work tree root or to dir. The
// patch must already be applied: an error is returned if the files on disk
// don't have the patch's lines, since its line numbers would then be wrong.
func PatchChanges(dir, patchPath string) (*ChangeSet, error) {
	files, err := readPatch(patchPath)
	if err != nil {
		return nil, err
	}
	target := resolveDir(dir)
	base, err := patchBase(target, files)
	if err != nil {
		return nil, problem.Within("--diff-file "+patchPath, err)
	}
	return patchChangeSet(base, target, files), nil
}

func readPatch(path string) ([]*patchFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, problem.Unreadable(problem.BadPatch, path, path, "check the path given with --diff-file", err)
	}
	files, err := parsePatch(string(data))
	if err != nil {
		return nil, problem.New(problem.BadPatch, fmt.Sprintf("--diff-file %s: %v", path, err), "create the patch with git diff > "+path).Because(err)
	}
	return files, nil
}

// resolveDir makes dir absolute and resolves symlinks, as TopLevel does, so
// that the two can be compared. What can't be resolved is left as is.
func resolveDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir
}

// patchChangeSet converts the files under target to a change set. The paths in
// files are relative to base.
func patchChangeSet(base, target string, files []*patchFile) *ChangeSet {
	cs := &ChangeSet{Lines: map[string]FileLines{}}
	for _, f := range files {
		rel, err := filepath.Rel(target, filepath.Join(base, filepath.FromSlash(f.path)))
		if f.deleted || err != nil || !filepath.IsLocal(rel) {
			continue
		}
		prev, seen := cs.Lines[rel]
		if !seen {
			cs.Files = append(cs.Files, rel)
		}
		cs.Lines[rel] = FileLines{All: prev.All || f.binary, Ranges: append(prev.Ranges, f.added...)}
	}
	sort.Strings(cs.Files)
	return cs
}

// patchBase returns the directory the patch's paths are relative to: the work
// tree root or target, whichever has the patch applied. If both do, it returns
// an error, since a wrong guess could silently analyze nothing.
func patchBase(target string, files []*patchFile) (string, error) {
	base, err := target, checkAllApplied(target, files)
	root, rootErr := TopLevel(target)
	if rootErr != nil || root == target {
		return base, err
	}

	rootErr = checkAllApplied(root, files)
	switch {
	case rootErr == nil && err == nil && hasLiveFile(files):
		err = problem.New(problem.BadPatch, fmt.Sprintf("ambiguous paths: the patch matches files under both %s and %s", root, target), "analyze the repository root instead")
	case rootErr == nil:
		base, err = root, nil
	case err != nil && !errors.Is(err, ErrPatchMismatch):
		err = rootErr // target doesn't have the files, so root's error says more
	}
	return base, err
}

// hasLiveFile reports whether the patch leaves any file to analyze.
func hasLiveFile(files []*patchFile) bool {
	for _, f := range files {
		if !f.deleted {
			return true
		}
	}
	return false
}

// checkAllApplied verifies that base has every file of the patch, as patched.
func checkAllApplied(base string, files []*patchFile) error {
	for _, f := range files {
		if f.deleted {
			continue
		}
		if err := f.checkApplied(filepath.Join(base, filepath.FromSlash(f.path))); err != nil {
			return err
		}
	}
	return nil
}

// checkApplied verifies that the file at path has the patch's new-side lines.
func (f *patchFile) checkApplied(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return problem.New(problem.BadPatch, fmt.Sprintf("can't read %s: %s", f.path, problem.Reason(err)), applyPatch).Because(err)
	}
	if !info.Mode().IsRegular() {
		return nil // symlink or submodule: never analyzed
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = f.matchLines(strings.Split(string(data), "\n"))
	}
	return err
}

func (f *patchFile) matchLines(onDisk []string) error {
	for _, l := range f.lines {
		if l.number < 1 || l.number > len(onDisk) || strings.TrimSuffix(onDisk[l.number-1], "\r") != l.text {
			return problem.New(problem.BadPatch, fmt.Sprintf("%v at %s:%d", ErrPatchMismatch, f.path, l.number), applyPatch).Because(ErrPatchMismatch)
		}
	}
	return nil
}

const applyPatch = "apply the patch before analyzing, or create it again if the files have changed since"

// ErrPatchMismatch means a --diff-file patch doesn't match the files on disk.
var ErrPatchMismatch = errors.New("the patch doesn't match the file on disk")
