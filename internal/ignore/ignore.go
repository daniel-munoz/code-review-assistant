// Package ignore reads and extends .cra-ignore, the list of issues that a
// project doesn't want to see.
//
// An entry names what an issue is about and never its line number, which every
// edit above it changes.
package ignore

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
	"gopkg.in/yaml.v3"
)

// FileName is the name of the list in the project.
const FileName = ".cra-ignore"

// header goes at the top of a new file.
const header = "# Issues that CRA leaves out of its reports. \"cra review\" adds to this list.\n" +
	"# To see an issue again, delete its entry.\n"

// maxCode limits the text of a line in an entry. Generated code can have lines
// of any length.
const maxCode = 200

const (
	newFileMode   = 0o644
	defaultIndent = 2 // Of the entries in a new list
)

// cyclePrefix is how the message of a circular dependency starts.
const cyclePrefix = "Circular dependency detected: "

// Entry covers the issues that match all the fields it has.
type Entry struct {
	Type     string `yaml:"type"`
	File     string `yaml:"file,omitempty"` // Relative to the directory of the list, with slashes
	Function string `yaml:"function,omitempty"`
	Code     string `yaml:"code,omitempty"`    // Text of the line, for issues about one
	Message  string `yaml:"message,omitempty"` // For issues without a file
	Language string `yaml:"language,omitempty"`
	Project  string `yaml:"project,omitempty"`
}

// UnmarshalYAML rejects an entry without a type, which would cover everything
// in a file.
func (e *Entry) UnmarshalYAML(node *yaml.Node) error {
	type plain Entry // Without this method
	if err := node.Decode((*plain)(e)); err != nil {
		return err
	}
	if e.Type == "" {
		return fmt.Errorf("line %d: an entry needs a type", node.Line)
	}
	return checkFields(node)
}

// checkFields does what KnownFields does, which custom unmarshalers turn off.
func checkFields(node *yaml.Node) error {
	fields := []string{"type", "file", "function", "code", "message", "language", "project"}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if key := node.Content[i]; !slices.Contains(fields, key.Value) {
			return fmt.Errorf("line %d: unknown field %q (valid: %s)", key.Line, key.Value, strings.Join(fields, ", "))
		}
	}
	return nil
}

// Origin is the run that issues come from.
type Origin struct {
	Target   string // Directory that the file paths of the issues start with
	Project  string // Of issues that aren't tagged with one
	Language string // Of issues that aren't tagged with one
}

// List is the content of a .cra-ignore file. A nil List ignores nothing.
type List struct {
	path    string
	prefix  string // From the directory of the file to the target
	entries []Entry
}

// Open reads the list for the target: the nearest file in the target and the
// directories above it, up to the root of the git repository. Without one, the
// list is empty, and Add creates it at that root, or in the target outside git.
func Open(target string) (*List, error) {
	dir, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	target = dir
	root, err := git.TopLevel(dir)
	if err != nil {
		root = dir
	}
	for !isFile(filepath.Join(dir, FileName)) && dir != root && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
	}

	prefix, err := filepath.Rel(dir, target)
	if err != nil {
		return nil, err
	}
	l := &List{path: filepath.Join(dir, FileName), prefix: prefix}
	content, err := l.read()
	if err != nil {
		return nil, err
	}
	l.entries, err = l.parse(content)
	return l, err
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Path returns where the list is, or would be created.
func (l *List) Path() string { return l.path }

// Len returns the number of entries.
func (l *List) Len() int { return len(l.entries) }

// read returns nil if there is no file.
func (l *List) read() ([]byte, error) {
	content, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		err = problem.Unreadable(problem.BadIgnoreList, l.path, l.path, "use analyze --no-ignore to run without it", err)
	}
	return content, err
}

func (l *List) parse(content []byte) ([]Entry, error) {
	var file struct {
		Ignore []Entry `yaml:"ignore"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		mistake := problem.YAMLMistakes(content, err)[0]
		return nil, &problem.Error{
			Code: problem.BadIgnoreList, Message: fmt.Sprintf("%s:%d: %s", l.path, mistake.Line, mistake.Text), Lines: problem.Quote(content, mistake.Line), Cause: err,
			Fix: cmp.Or(mistake.Fix, "correct the entry") + ", or use analyze --no-ignore to run without the file",
		}
	}
	return file.Ignore, nil
}

// Filter splits the issues of a run into those to report and those that the
// list covers.
func (l *List) Filter(issues []*detectors.Issue, at Origin) (kept, ignored []*detectors.Issue) {
	if l == nil || len(l.entries) == 0 {
		return issues, nil
	}
	byType := map[string][]Entry{}
	for _, e := range l.entries {
		byType[e.Type] = append(byType[e.Type], e)
	}
	text := lines{}
	kept = make([]*detectors.Issue, 0, len(issues))
	for _, issue := range issues {
		if slices.ContainsFunc(byType[issue.Type], func(e Entry) bool { return l.coversAny(e, places(issue), at, text) }) {
			ignored = append(ignored, issue)
		} else {
			kept = append(kept, issue)
		}
	}
	return kept, ignored
}

// places returns the issue as it would be at each of the places that it is about.
// Which one of them it is reported at depends on the files in the run.
func places(issue *detectors.Issue) []*detectors.Issue {
	all := []*detectors.Issue{issue}
	for _, place := range issue.Related {
		other := *issue
		other.File, other.Line, other.EndLine, other.Function = place.File, place.Line, place.EndLine, place.Function
		all = append(all, &other)
	}
	return all
}

func (l *List) coversAny(e Entry, issues []*detectors.Issue, at Origin, text lines) bool {
	return slices.ContainsFunc(issues, func(issue *detectors.Issue) bool { return l.covers(e, issue, at, text) })
}

func (l *List) covers(e Entry, issue *detectors.Issue, at Origin, text lines) bool {
	matches := func(want, got string) bool { return want == "" || want == got }
	language, project := tagsOf(issue, at)
	return matches(e.File, l.fileOf(issue, at)) &&
		matches(e.Function, issue.Function) &&
		matches(sameCycle(e.Message), sameCycle(issue.Message)) &&
		matches(e.Language, language) &&
		(matches(e.Project, project) || slices.Contains(issue.Projects, e.Project)) &&
		(e.Code == "" || shorten(e.Code) == text.at(issue)) // Last, since it reads the file
}

// EntryFor returns the entry that covers the issue, and others only if they
// can't be told apart.
func (l *List) EntryFor(issue *detectors.Issue, at Origin) Entry { return l.Entries(at)(issue) }

// Entries returns EntryFor for many issues, which reads each file only once.
func (l *List) Entries(at Origin) func(*detectors.Issue) Entry {
	text := lines{}
	return func(issue *detectors.Issue) Entry { return l.entryFor(issue, at, text) }
}

func (l *List) entryFor(issue *detectors.Issue, at Origin, text lines) Entry {
	e := Entry{Type: issue.Type, File: l.fileOf(issue, at), Function: issue.Function}
	switch {
	case issue.File == "":
		_, e.Project = tagsOf(issue, at)
		e.Message, e.Language = sameCycle(issue.Message), issue.Language
	case issue.Function != "" && issue.EndLine > 0 && issue.Related == nil:
		// About the whole function
	case issue.Line > 0:
		e.Code = text.at(issue)
	}
	return e
}

func tagsOf(issue *detectors.Issue, at Origin) (language, project string) {
	language, project = issue.Language, at.Project
	if language == "" {
		language = at.Language
	}
	if len(issue.Projects) > 0 {
		project = issue.Projects[0] // An issue without a file has only one
	}
	return language, project
}

// fileOf returns the file of the issue relative to the directory of the list.
func (l *List) fileOf(issue *detectors.Issue, at Origin) string {
	if issue.File == "" {
		return ""
	}
	rel, err := filepath.Rel(at.Target, issue.File)
	if err != nil {
		return filepath.ToSlash(issue.File)
	}
	return filepath.ToSlash(filepath.Join(l.prefix, rel))
}

// sameCycle makes the message of a circular dependency start at the same package
// in every run. Other messages stay as they are.
func sameCycle(message string) string {
	chain, ok := strings.CutPrefix(message, cyclePrefix)
	if !ok {
		return message
	}
	const arrow = " -> "
	packages := strings.Split(chain, arrow)
	packages = packages[:len(packages)-1] // The first one again
	if len(packages) == 0 {
		return message
	}
	first := slices.Index(packages, slices.Min(packages))
	packages = slices.Concat(packages[first:], packages[:first+1])
	return cyclePrefix + strings.Join(packages, arrow)
}

// lines holds the lines of the files read so far.
type lines map[string][]string

// at returns the text of the line that the issue is on, as entries have it.
func (t lines) at(issue *detectors.Issue) string {
	text, ok := t[issue.File]
	if !ok {
		if content, err := source.ReadFile(issue.File); err == nil {
			text = strings.Split(string(content), "\n")
		}
		t[issue.File] = text
	}
	if issue.Line < 1 || issue.Line > len(text) {
		return ""
	}
	return shorten(text[issue.Line-1])
}

// shorten removes what formatting changes: indentation and alignment.
func shorten(line string) string {
	line = strings.ToValidUTF8(strings.Join(strings.Fields(line), " "), "?")
	if runes := []rune(line); len(runes) > maxCode {
		line = string(runes[:maxCode])
	}
	return line
}

// Add appends entries to the file, which it creates if needed. What is in the
// file stays as it is, with comments and formatting.
func (l *List) Add(entries ...Entry) error {
	content, err := l.read() // It can have changed since
	if err != nil {
		return err
	}
	current, err := l.parse(content)
	if err != nil {
		return err
	}
	text, err := continuation(content, entries)
	if err != nil {
		return err
	}

	// Never write a file that says something else
	all := slices.Concat(current, entries)
	if result, err := l.parse(slices.Concat(content, text)); err != nil || !slices.Equal(result, all) {
		return fmt.Errorf("can't add to %s: write its list with one entry per line, starting with \"- type:\"", l.path)
	}
	file, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, newFileMode)
	if err != nil {
		return err
	}
	_, err = file.Write(text)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	l.entries = all
	return nil
}

// continuation returns the text that adds entries to the end of the content.
func continuation(content []byte, entries []Entry) ([]byte, error) {
	var text bytes.Buffer
	if len(content) == 0 {
		text.WriteString(header)
	} else if !bytes.HasSuffix(content, []byte("\n")) {
		text.WriteString("\n")
	}
	indent := defaultIndent
	var document yaml.Node
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 || len(document.Content[0].Content) == 0 {
		text.WriteString("ignore:\n")
	} else if list := document.Content[0].Content[1]; len(list.Content) > 0 {
		indent = list.Column - 1
	}

	items, err := yaml.Marshal(entries)
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(items)) {
		text.WriteString(strings.Repeat(" ", indent) + line)
	}
	return text.Bytes(), nil
}
