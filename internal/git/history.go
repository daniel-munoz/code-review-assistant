package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// HistoryOptions limits which commits ReadHistory looks at.
type HistoryOptions struct {
	Since      time.Time // Leaves out older commits; zero for no limit
	MaxCommits int       // Looks at the latest ones only; 0 for no limit
	ByCommit   bool      // Fills in History.ByCommit
}

// FileChanges adds up what commits did to one file.
type FileChanges struct {
	Commits        int
	Added, Removed int // Lines; none for binary files
}

// History is what the commits in a window changed.
type History struct {
	Commits int // Those that touch the directory, without merges
	// Files has the changes by path, relative to the directory passed to
	// ReadHistory. A renamed file has those under its earlier names too.
	Files map[string]FileChanges
	// ByCommit has the changes of each commit, newest first, if asked for.
	ByCommit []CommitChanges
	// Shallow means that the window reaches back further than a shallow clone,
	// so that commits are missing.
	Shallow bool
}

// CommitChanges is what one commit changed.
type CommitChanges struct {
	Signature
	Files map[string]FileChanges // Like History.Files
}

// ReadHistory adds up the changes to the files under dir in the commits that
// lead to HEAD. Merges don't count, since their changes are in other commits.
// The error is ErrNotARepo itself outside a repository, and wraps it with the
// reason when git refuses to use one.
func ReadHistory(dir string, opts HistoryOptions) (*History, error) {
	prefix, err := repoPrefix(dir)
	if err != nil {
		return nil, err
	}
	reader := &historyReader{
		prefix:   prefix,
		byCommit: opts.ByCommit,
		history:  &History{Files: map[string]FileChanges{}},
		names:    map[string]string{},
	}
	if !hasCommits(dir) {
		return reader.history, nil
	}
	reader.cutOff, err = shallowCommits(dir)
	if err == nil {
		err = reader.readLog(dir, opts)
	}
	return reader.history, err
}

func hasCommits(dir string) bool {
	_, err := runGit(dir, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// repoPrefix returns the path of dir from the root of its work tree, with a
// slash at the end. It is empty for the root.
func repoPrefix(dir string) (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", fmt.Errorf("git was not found in PATH: %w", err)
	}
	prefix, err := runGit(dir, "rev-parse", "--show-prefix")
	switch {
	case err != nil && strings.Contains(err.Error(), ErrNotARepo.Error()):
		err = ErrNotARepo
	case err != nil:
		err = fmt.Errorf("%w: %w", ErrNotARepo, err)
	}
	return strings.TrimSuffix(prefix, "\n"), err
}

// commitMark starts the line of each commit in the output of git log.
const commitMark = "commit "

// historyArgs returns the git log command. Its options override user config
// that alters the output. --full-diff shows where a file that moved into the
// directory comes from.
func historyArgs(opts HistoryOptions) []string {
	args := []string{"-c", "log.showSignature=false", "-c", "log.showRoot=true", "-c", "diff.relative=false",
		"log", "--no-merges", "--full-history", "--full-diff", "--numstat", "-M", "-z",
		"--no-color", "--no-ext-diff", "--no-textconv", "--encoding=UTF-8", "--format=tformat:" + commitMark + "%H%x1f" + signatureFormat}
	if !opts.Since.IsZero() {
		args = append(args, "--since="+opts.Since.Format(time.RFC3339))
	}
	if opts.MaxCommits > 0 {
		args = append(args, "--max-count="+strconv.Itoa(opts.MaxCommits))
	}
	return append(args, "HEAD", "--", ".")
}

// shallowCommits returns the commits where a shallow clone ends. Git shows them
// as if they had no parent and added every file.
func shallowCommits(dir string) ([]string, error) {
	path, err := runGit(dir, "rev-parse", "--git-path", "shallow")
	if err != nil {
		return nil, err
	}
	path = filepath.FromSlash(strings.TrimSuffix(path, "\n"))
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil // a full clone
	}
	return strings.Fields(string(data)), err
}

// historyReader adds up the output of git log, which has the newest commit first.
type historyReader struct {
	prefix   string   // Of the directory, from the root of the work tree
	cutOff   []string // See shallowCommits
	byCommit bool
	history  *History

	// names has the current name of a file by an earlier one, or "" for a name
	// that an unrelated file had before.
	names map[string]string
}

// fileChange is one file in one commit. from is empty unless it was renamed.
type fileChange struct {
	path, from     string
	added, removed int
}

func (r *historyReader) readLog(dir string, opts HistoryOptions) error {
	out, err := runGit(dir, historyArgs(opts)...)
	if err != nil {
		return err
	}
	return r.read(out)
}

func (r *historyReader) read(out string) error {
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for len(fields) > 0 && fields[0] != "" {
		commit, ok := strings.CutPrefix(fields[0], commitMark)
		if !ok {
			return fmt.Errorf("cannot parse git log output: %q", fields[0])
		}
		hash, signed, _ := strings.Cut(commit, "\x1f")
		signature, err := parseSignature(signed)
		if err != nil {
			return err
		}
		var changes []fileChange
		if changes, fields, err = readChanges(fields[1:]); err != nil {
			return err
		}
		if slices.Contains(r.cutOff, hash) {
			r.history.Shallow = true
			continue
		}
		files := r.add(changes)
		if r.byCommit {
			r.history.ByCommit = append(r.history.ByCommit, CommitChanges{Signature: signature, Files: files})
		}
	}
	return nil
}

// readChanges reads the files of one commit and returns the fields after them.
// A file is "added TAB removed TAB path", or if it was renamed "added TAB
// removed TAB" followed by a field for each name.
func readChanges(fields []string) ([]fileChange, []string, error) {
	const columns, namesAfter = 3, 2 // The path is the last column
	var changes []fileChange
	for len(fields) > 0 {
		parts := strings.SplitN(strings.TrimPrefix(fields[0], "\n"), "\t", columns)
		if len(parts) < columns {
			break // the next commit
		}
		change := fileChange{path: parts[columns-1], added: lineCount(parts[0]), removed: lineCount(parts[1])}
		fields = fields[1:]
		if change.path == "" {
			if len(fields) < namesAfter {
				return nil, nil, errors.New("cannot parse git log output: a rename without names")
			}
			change.from, change.path = fields[0], fields[1]
			fields = fields[namesAfter:]
		}
		changes = append(changes, change)
	}
	return changes, fields, nil
}

// lineCount reads a number of lines, which is "-" for a binary file.
func lineCount(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// add counts the changes of one commit, and returns them by file.
func (r *historyReader) add(changes []fileChange) map[string]FileChanges {
	r.history.Commits++
	files := map[string]FileChanges{}
	earlier := map[string]string{}
	for _, c := range changes {
		current, renamed := r.names[c.path]
		if !renamed {
			current = c.path
		}
		if c.from != "" {
			earlier[c.from] = current
			if _, taken := earlier[c.path]; !taken {
				earlier[c.path] = ""
			}
		}
		rel, inside := strings.CutPrefix(current, r.prefix)
		if current == "" || !inside {
			continue
		}
		rel = filepath.FromSlash(rel)
		change := FileChanges{Commits: 1, Added: c.added, Removed: c.removed}
		files[rel] = files[rel].plus(change)
		r.history.Files[rel] = r.history.Files[rel].plus(change)
	}
	for name, current := range earlier {
		r.names[name] = current
	}
	return files
}

func (f FileChanges) plus(other FileChanges) FileChanges {
	return FileChanges{Commits: f.Commits + other.Commits, Added: f.Added + other.Added, Removed: f.Removed + other.Removed}
}
