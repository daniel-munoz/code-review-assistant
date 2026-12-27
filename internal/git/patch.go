package git

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const devNull = "/dev/null"

// LineRange is an inclusive range of 1-based line numbers.
type LineRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// patchLine is a line the patched file must contain: an added or context line.
type patchLine struct {
	number int
	text   string
}

// patchFile is one file's entry in a unified diff.
type patchFile struct {
	path    string // New path, slash-separated, without the a/ b/ prefix
	deleted bool
	binary  bool        // The diff has no line information for this file
	added   []LineRange // Added or modified lines, on the new side
	lines   []patchLine // Added and context lines, for checking against disk

	gitHeader        string // What follows "diff --git "
	oldName, newName string // From the ---/+++ lines, prefix included
	renamedTo        string // From "rename to" / "copy to" (never prefixed)
}

// patchParser walks a unified diff line by line.
type patchParser struct {
	input []string
	pos   int
	files []*patchFile
	cur   *patchFile
}

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parsePatch reads a unified diff, as written by git diff or diff -u. Text
// around the diffs (such as a commit message) is ignored, but input that has
// text and no diff at all is an error.
func parsePatch(data string) ([]*patchFile, error) {
	p := &patchParser{input: strings.Split(data, "\n")}
	for p.pos < len(p.input) {
		line := strings.TrimSuffix(p.input[p.pos], "\r")
		p.pos++
		if err := p.parseHeader(line); err != nil {
			return nil, fmt.Errorf("line %d: %w", p.pos, err)
		}
	}
	if len(p.files) == 0 && strings.TrimSpace(data) != "" {
		return nil, errors.New("no unified diff found")
	}
	for _, f := range p.files {
		if err := f.resolvePath(); err != nil {
			return nil, err
		}
	}
	return p.files, nil
}

// parseHeader handles one line outside a hunk.
func (p *patchParser) parseHeader(line string) error {
	switch {
	case strings.HasPrefix(line, "diff --cc "), strings.HasPrefix(line, "diff --combined "):
		return errors.New("combined diffs of merges are not supported; diff against one parent")
	case strings.HasPrefix(line, "diff --git "):
		p.startFile(strings.TrimPrefix(line, "diff --git "))
	case strings.HasPrefix(line, "--- ") && p.pos < len(p.input) && strings.HasPrefix(p.input[p.pos], "+++ "):
		if p.cur == nil || p.cur.newName != "" {
			p.startFile("") // plain diff -u: no "diff --git" line
		}
		p.cur.oldName = fileName(line[len("--- "):])
		p.cur.newName = fileName(strings.TrimSuffix(p.input[p.pos], "\r")[len("+++ "):])
		p.pos++
	case strings.HasPrefix(line, "@@ "):
		if p.cur == nil || p.cur.newName == "" {
			return errors.New("hunk without a file header")
		}
		return p.parseHunk(line)
	case p.cur != nil && p.cur.newName == "":
		p.cur.parseExtendedHeader(line)
	}
	return nil
}

func (p *patchParser) startFile(gitHeader string) {
	p.cur = &patchFile{gitHeader: gitHeader}
	p.files = append(p.files, p.cur)
}

// parseExtendedHeader handles git's lines between "diff --git" and "---".
func (f *patchFile) parseExtendedHeader(line string) {
	switch {
	case strings.HasPrefix(line, "rename to "):
		f.renamedTo = unquote(strings.TrimPrefix(line, "rename to "))
	case strings.HasPrefix(line, "copy to "):
		f.renamedTo = unquote(strings.TrimPrefix(line, "copy to "))
	case strings.HasPrefix(line, "deleted file mode "):
		f.deleted = true
	case strings.HasPrefix(line, "Binary files "), line == "GIT binary patch":
		f.binary = true
	}
}

// parseHunk reads a hunk body. It goes by the line counts in the header, so
// content that looks like a header ("+++ x") is read as content.
func (p *patchParser) parseHunk(header string) error {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return fmt.Errorf("malformed hunk header %q", header)
	}
	oldLeft, newLeft := hunkCount(m[1]), hunkCount(m[3])
	number, _ := strconv.Atoi(m[2])

	for oldLeft > 0 || newLeft > 0 {
		if p.pos >= len(p.input) {
			return errors.New("the patch ends in the middle of a hunk")
		}
		line := strings.TrimSuffix(p.input[p.pos], "\r")
		p.pos++
		kind, text := byte(' '), "" // some tools strip the space of an empty context line
		if line != "" {
			kind, text = line[0], line[1:]
		}
		switch kind {
		case '\\': // "\ No newline at end of file"
			continue
		case '-':
			oldLeft--
			continue
		case '+':
			p.cur.addLine(number)
		case ' ':
			oldLeft--
		default:
			return fmt.Errorf("unexpected line in a hunk: %q", line)
		}
		p.cur.lines = append(p.cur.lines, patchLine{number, text})
		newLeft--
		number++
	}
	if oldLeft < 0 || newLeft < 0 {
		return errors.New("hunk has more lines than its header says")
	}
	return nil
}

// hunkCount parses an optional line count, which defaults to 1.
func hunkCount(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

// addLine records n as changed, extending the last range when it is adjacent.
func (f *patchFile) addLine(n int) {
	if last := len(f.added) - 1; last >= 0 && f.added[last].End == n-1 {
		f.added[last].End = n
		return
	}
	f.added = append(f.added, LineRange{n, n})
}

// resolvePath sets path and deleted from the names seen in the headers.
func (f *patchFile) resolvePath() error {
	oldName, newName := f.oldName, f.newName
	headerOld, headerNew, ok := splitGitHeader(f.gitHeader)
	if newName == "" { // no hunks: pure rename, mode change, empty or binary file
		oldName, newName = headerOld, headerNew
	} else if oldName == devNull && ok {
		oldName = headerOld // tells apart prefixed and --no-prefix names
	}

	switch {
	case newName == devNull:
		f.deleted = true
	case f.renamedTo != "":
		f.path = f.renamedTo
	case newName == "":
		return fmt.Errorf("cannot read the file name in %q", "diff --git "+f.gitHeader)
	default:
		f.path = stripPrefix(oldName, newName)
	}
	return nil
}

// stripPrefix removes git's one-letter prefix (a/ b/, or the i/ w/ c/ o/ of
// diff.mnemonicPrefix) from newName. The two sides always have different
// prefixes; equal ones mean a --no-prefix diff of a one-letter directory.
func stripPrefix(oldName, newName string) string {
	if !hasPrefixLetter(newName) {
		return newName
	}
	if oldName == devNull || (hasPrefixLetter(oldName) && oldName[0] != newName[0]) {
		return newName[2:]
	}
	return newName
}

func hasPrefixLetter(name string) bool {
	return len(name) > 2 && name[1] == '/' && strings.IndexByte("abciow", name[0]) >= 0
}

// splitGitHeader splits "a/x b/x" into its two names. Unquoted names may
// contain spaces, so it relies on both being equally long, which holds unless
// the file was renamed (and then "rename to" has the name).
func splitGitHeader(header string) (oldName, newName string, ok bool) {
	mid := len(header) / 2
	if len(header)%2 == 0 || header[mid] != ' ' {
		return "", "", false
	}
	return unquote(header[:mid]), unquote(header[mid+1:]), true
}

// fileName reads the name on a ---/+++ line: a tab ends it (diff -u puts a
// timestamp there, git a bare tab after names with spaces).
func fileName(s string) string {
	name, _, _ := strings.Cut(s, "\t")
	return unquote(name)
}

// unquote decodes git's C-style quoting ("\303\251.go"), which Go shares.
func unquote(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}
