package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
// the same dir and spec. Line numbers are those of the working-tree files.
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

	// CRA reads the working tree, where unstaged edits shift the staged lines.
	// Number these files' lines by comparing the working tree with HEAD.
	if len(cs.PartiallyStaged) > 0 {
		var fromHead map[string]FileLines
		hasHead := true
		if _, err := runGit(dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
			hasHead = false // before the first commit, every line is new
		} else if fromHead, err = diffLines(dir, "HEAD"); err != nil {
			return err
		}
		for _, f := range cs.PartiallyStaged {
			cs.Lines[f] = fromHead[f]
			if !hasHead {
				cs.Lines[f] = FileLines{All: true}
			}
		}
	}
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
	data, err := os.ReadFile(patchPath)
	if err != nil {
		return nil, fmt.Errorf("cannot read the patch for --diff-file: %w", err)
	}
	files, err := parsePatch(string(data))
	if err != nil {
		return nil, fmt.Errorf("cannot parse --diff-file %s: %w", patchPath, err)
	}

	target, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	base, err := patchBase(target, files)
	if err != nil {
		return nil, fmt.Errorf("--diff-file %s: %w", patchPath, err)
	}

	cs := &ChangeSet{Lines: map[string]FileLines{}}
	for _, f := range files {
		path := filepath.Join(base, filepath.FromSlash(f.path))
		rel, err := filepath.Rel(target, path)
		if f.deleted || err != nil || !filepath.IsLocal(rel) {
			continue
		}
		if err := f.checkApplied(path); err != nil {
			return nil, fmt.Errorf("--diff-file %s: %w", patchPath, err)
		}
		prev, seen := cs.Lines[rel]
		if !seen {
			cs.Files = append(cs.Files, rel)
		}
		cs.Lines[rel] = FileLines{All: prev.All || f.binary, Ranges: append(prev.Ranges, f.added...)}
	}
	sort.Strings(cs.Files)
	return cs, nil
}

// patchBase returns the directory the patch's paths are relative to: the first
// of the work tree root and target that has all of its files.
func patchBase(target string, files []*patchFile) (string, error) {
	bases := []string{target}
	if root, err := TopLevel(target); err == nil && root != target {
		bases = []string{root, target}
	}
	missing := ""
	for _, base := range bases {
		m := firstMissing(base, files)
		if m == "" {
			return base, nil
		}
		if missing == "" {
			missing = m
		}
	}
	return "", fmt.Errorf("%s not found under %s; apply the patch before analyzing", missing, strings.Join(bases, " or "))
}

// firstMissing returns the first file of the patch that isn't under base.
func firstMissing(base string, files []*patchFile) string {
	for _, f := range files {
		if f.deleted {
			continue
		}
		if _, err := os.Lstat(filepath.Join(base, filepath.FromSlash(f.path))); err != nil {
			return f.path
		}
	}
	return ""
}

// checkApplied verifies that the file at path has the patch's new-side lines.
func (f *patchFile) checkApplied(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil // symlink or submodule: never analyzed
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	onDisk := strings.Split(string(data), "\n")
	for _, l := range f.lines {
		if l.number < 1 || l.number > len(onDisk) || strings.TrimSuffix(onDisk[l.number-1], "\r") != l.text {
			return fmt.Errorf("%w at %s:%d; apply the patch before analyzing", ErrPatchMismatch, f.path, l.number)
		}
	}
	return nil
}

// ErrPatchMismatch means a --diff-file patch doesn't match the files on disk.
var ErrPatchMismatch = errors.New("the patch doesn't match the file on disk")
