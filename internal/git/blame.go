package git

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BlameCommit is the commit that last changed a line. It is empty for a line
// that isn't committed yet.
type BlameCommit struct {
	Hash   string
	Author string    // As .mailmap has it
	Email  string    // As .mailmap has it, never to show
	Time   time.Time // When the author made it, in their time zone

	// CutOff means that a shallow clone ends here. The line is at least this
	// old, but an earlier commit can be the one that changed it.
	CutOff bool
}

// BlamedLines are lines that one commit last changed.
type BlamedLines struct {
	LineRange
	Commit *BlameCommit
}

// Blamer finds the commits behind the lines of files in a repository. It can
// be used from several goroutines.
type Blamer struct {
	dir    string
	cutOff []string // See shallowCommits
}

// NewBlamer returns a Blamer for the files under dir. The errors are those of
// ReadHistory.
func NewBlamer(dir string) (*Blamer, error) {
	if _, err := repoPrefix(dir); err != nil {
		return nil, err
	}
	cutOff, err := shallowCommits(dir)
	return &Blamer{dir: dir, cutOff: cutOff}, err
}

// Shallow reports whether the history is cut off by a shallow clone.
func (b *Blamer) Shallow() bool { return len(b.cutOff) > 0 }

// blameArgs returns the git blame command. It reads the file from stdin, looks
// past changes of whitespace, and follows renamed files and lines that a commit
// moved from one file to another.
func blameArgs(name string, ranges []LineRange) []string {
	args := []string{"blame", "--incremental", "--root", "-w", "-C", "--encoding=UTF-8", "--contents", "-"}
	for _, r := range joinRanges(ranges) {
		args = append(args, fmt.Sprintf("-L%d,%d", r.Start, r.End))
	}
	return append(args, "--", name)
}

// joinRanges sorts the ranges and joins those that touch, since every one
// makes the command longer.
func joinRanges(ranges []LineRange) []LineRange {
	sorted := slices.SortedFunc(slices.Values(ranges), func(a, b LineRange) int { return cmp.Compare(a.Start, b.Start) })
	var joined []LineRange
	for _, r := range sorted {
		if last := len(joined) - 1; last >= 0 && r.Start <= joined[last].End+1 {
			joined[last].End = max(joined[last].End, r.End)
			continue
		}
		joined = append(joined, r)
	}
	return joined
}

// locate returns the directory to run git in, and the path of the file from
// there. That is the file's own directory, so that a file in a submodule has
// the submodule's history, unless it is gone from the disk.
func (b *Blamer) locate(path string) (dir, name string) {
	dir = filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		if name, err := filepath.Rel(b.dir, path); err == nil {
			return b.dir, name
		}
	}
	return dir, filepath.Base(path)
}

// Blame returns the commits behind the lines of a file, for the given content.
// Without ranges it covers the whole file. Ranges must be inside the content.
func (b *Blamer) Blame(path string, content []byte, ranges []LineRange) ([]BlamedLines, error) {
	dir, name := b.locate(path)
	env := append(gitEnv(os.Environ()), "LC_ALL=C") // The errors below are translated
	out, err := runGitInput(dir, env, bytes.NewReader(content), blameArgs(filepath.ToSlash(name), ranges)...)
	switch {
	case err != nil && isNotInHead(err):
		return uncommitted(content, ranges), nil
	case err != nil:
		return nil, fmt.Errorf("git blame: %w", err) // The command can be very long
	}
	blamed, err := readBlame(out)
	for _, lines := range blamed {
		lines.Commit.CutOff = slices.Contains(b.cutOff, lines.Commit.Hash)
	}
	return blamed, err
}

// isNotInHead reports whether git blame failed because no commit has the file.
func isNotInHead(err error) bool {
	return strings.Contains(err.Error(), "fatal: no such path") || strings.Contains(err.Error(), "fatal: no such ref: HEAD")
}

func uncommitted(content []byte, ranges []LineRange) []BlamedLines {
	if len(ranges) == 0 {
		ranges = []LineRange{{Start: 1, End: CountLines(content)}}
	}
	var blamed []BlamedLines
	for _, r := range joinRanges(ranges) {
		blamed = append(blamed, BlamedLines{LineRange: r, Commit: &BlameCommit{}})
	}
	return blamed
}

// CountLines returns the number of lines as git counts them: the last one
// doesn't need a line break.
func CountLines(content []byte) int {
	lines := bytes.Count(content, []byte("\n"))
	if len(content) > 0 && content[len(content)-1] != '\n' {
		lines++
	}
	return lines
}

// readBlame reads the output of git blame --incremental. Each entry starts with
// "hash original-line line count" and ends with the file name. The lines about
// the commit are only in its first entry.
func readBlame(out string) ([]BlamedLines, error) {
	var blamed []BlamedLines
	commits := map[string]*BlameCommit{}
	var current *BlameCommit // Of the entry being read; nil between two
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if current != nil {
			key, value, _ := strings.Cut(line, " ")
			if key == "filename" {
				current = nil
			} else if err := current.set(key, value); err != nil {
				return nil, fmt.Errorf("cannot parse git blame output: %w", err)
			}
			continue
		}
		var hash string
		var originalLine, start, count int
		if _, err := fmt.Sscanf(line, "%s %d %d %d", &hash, &originalLine, &start, &count); err != nil {
			return nil, fmt.Errorf("cannot parse git blame output: %q: %w", line, err)
		}
		if strings.Trim(hash, "0") == "" {
			hash = "" // Not committed
		}
		if commits[hash] == nil {
			commits[hash] = &BlameCommit{Hash: hash}
		}
		current = commits[hash]
		blamed = append(blamed, BlamedLines{LineRange: LineRange{Start: start, End: start + count - 1}, Commit: current})
	}
	return blamed, nil
}

// set takes a line about the commit. Git makes up the author and the date of
// lines that aren't committed, so those stay empty.
func (c *BlameCommit) set(key, value string) error {
	if c.Hash == "" {
		return nil
	}
	switch key {
	case "author":
		c.Author = value
	case "author-mail":
		c.Email = strings.Trim(value, "<>")
	case "author-time":
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return err
		}
		c.Time = time.Unix(int64(seconds), 0).UTC()
	case "author-tz":
		if zone, err := time.Parse("-0700", value); err == nil {
			c.Time = c.Time.In(zone.Location())
		}
	}
	return nil
}
