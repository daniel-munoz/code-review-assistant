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

// hunk tracks the position inside a hunk body.
type hunk struct {
	oldLeft, newLeft int // Lines still to come on each side
	number           int // New-side number of the next line
}

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Submatches of hunkHeader.
const (
	hunkOldCount = iota + 1
	hunkNewStart
	hunkNewCount
)

// parsePatch reads a unified diff, as written by git diff or diff -u. Text
// around the diffs (such as a commit message) is ignored, but input that has
// text and no diff at all is an error.
func parsePatch(data string) ([]*patchFile, error) {
	p := &patchParser{input: strings.Split(data, "\n")}
	if err := p.parse(); err != nil {
		return nil, fmt.Errorf("line %d: %w", p.pos, err)
	}
	if len(p.files) == 0 && strings.TrimSpace(data) != "" {
		return nil, errors.New("no unified diff found")
	}
	return p.files, resolvePaths(p.files)
}

func (p *patchParser) parse() error {
	for p.pos < len(p.input) {
		if err := p.parseHeader(p.nextLine()); err != nil {
			return err
		}
	}
	return nil
}

// nextLine consumes a line. The caller checks that there is one.
func (p *patchParser) nextLine() string {
	line := strings.TrimSuffix(p.input[p.pos], "\r")
	p.pos++
	return line
}

// parseHeader handles one line outside a hunk.
func (p *patchParser) parseHeader(line string) error {
	var err error
	switch {
	case strings.HasPrefix(line, "diff --cc "), strings.HasPrefix(line, "diff --combined "):
		err = errors.New("combined diffs of merges are not supported; diff against one parent")
	case strings.HasPrefix(line, "diff --git "):
		p.startFile(strings.TrimPrefix(line, "diff --git "))
	case p.isFileNames(line):
		p.parseFileNames(line)
	case strings.HasPrefix(line, "@@ "):
		err = p.parseHunk(line)
	case p.cur != nil && p.cur.newName == "":
		p.cur.parseExtendedHeader(line)
	}
	return err
}

// isFileNames reports whether line is the "---" of a "---"/"+++" pair.
func (p *patchParser) isFileNames(line string) bool {
	return strings.HasPrefix(line, "--- ") && p.pos < len(p.input) && strings.HasPrefix(p.input[p.pos], "+++ ")
}

func (p *patchParser) parseFileNames(line string) {
	if p.cur == nil || p.cur.newName != "" {
		p.startFile("") // plain diff -u: no "diff --git" line
	}
	p.cur.oldName = fileName(strings.TrimPrefix(line, "--- "))
	p.cur.newName = fileName(strings.TrimPrefix(p.nextLine(), "+++ "))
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
	if p.cur == nil || p.cur.newName == "" {
		return errors.New("hunk without a file header")
	}
	h, err := newHunk(header)
	for err == nil && (h.oldLeft > 0 || h.newLeft > 0) {
		if p.pos >= len(p.input) {
			return errors.New("the patch ends in the middle of a hunk")
		}
		err = p.cur.parseHunkLine(&h, p.nextLine())
	}
	if err == nil && (h.oldLeft < 0 || h.newLeft < 0) {
		err = errors.New("hunk has more lines than its header says")
	}
	return err
}

func newHunk(header string) (hunk, error) {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return hunk{}, fmt.Errorf("malformed hunk header %q", header)
	}
	start, err := strconv.Atoi(m[hunkNewStart])
	return hunk{oldLeft: hunkCount(m[hunkOldCount]), newLeft: hunkCount(m[hunkNewCount]), number: start}, err
}

func (f *patchFile) parseHunkLine(h *hunk, line string) error {
	if line == "" {
		line = " " // some tools strip the space of an empty context line
	}
	switch kind, text := line[0], line[1:]; kind {
	case '\\': // "\ No newline at end of file"
	case '-':
		h.oldLeft--
	case '+':
		f.addLine(h.number)
		f.addNewSide(h, text)
	case ' ':
		h.oldLeft--
		f.addNewSide(h, text)
	default:
		return fmt.Errorf("unexpected line in a hunk: %q", line)
	}
	return nil
}

// addNewSide records a line that the patched file must contain.
func (f *patchFile) addNewSide(h *hunk, text string) {
	f.lines = append(f.lines, patchLine{h.number, text})
	h.newLeft--
	h.number++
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

func resolvePaths(files []*patchFile) error {
	for _, f := range files {
		if err := f.resolvePath(); err != nil {
			return err
		}
	}
	return nil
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

// prefixLen is the length of the prefix git puts before each name.
const prefixLen = len("b/")

// stripPrefix removes git's one-letter prefix (a/ b/, or the i/ w/ c/ o/ of
// diff.mnemonicPrefix) from newName. The two sides always have different
// prefixes; equal ones mean a --no-prefix diff of a one-letter directory.
func stripPrefix(oldName, newName string) string {
	if !hasPrefixLetter(newName) {
		return newName
	}
	if oldName == devNull || (hasPrefixLetter(oldName) && oldName[0] != newName[0]) {
		return newName[prefixLen:]
	}
	return newName
}

func hasPrefixLetter(name string) bool {
	return len(name) > prefixLen && name[1] == '/' && strings.IndexByte("abciow", name[0]) >= 0
}

// splitGitHeader splits "a/x b/x" into its two names. Unquoted names may
// contain spaces, so it relies on both being equally long, which holds unless
// the file was renamed (and then "rename to" has the name).
func splitGitHeader(header string) (oldName, newName string, ok bool) {
	for i, c := range header {
		before, after := header[:i], strings.TrimPrefix(header[i:], " ")
		if c == ' ' && len(before) == len(after) {
			return unquote(before), unquote(after), true
		}
	}
	return "", "", false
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
