package review

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

// script types keys, and interrupts at the end.
type script string

func (s *script) ReadKey() (byte, error) {
	if *s == "" {
		return 0, ErrInterrupted
	}
	key := (*s)[0]
	*s = (*s)[1:]
	return key, nil
}

func (s *script) Wait(work func()) error          { work(); return nil }
func (s *script) Lend(program func() error) error { return program() }

// fixture is a project whose issues are the lines with "bad" and those with
// "poor".
type fixture struct {
	dir, file   string
	edit        func(file string, line int) error
	parseErrors []error
}

func newFixture(t *testing.T, content string) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{dir: dir, file: filepath.Join(dir, "a.go")}
	f.write(t, content)
	return f
}

func (f *fixture) write(t *testing.T, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(f.file, []byte(content), 0o644))
}

func (f *fixture) analyze() (*Analysis, error) {
	content, err := os.ReadFile(f.file)
	if err != nil {
		return nil, err
	}
	list, err := ignore.Open(f.dir)
	if err != nil {
		return nil, err
	}
	at := ignore.Origin{Target: f.dir}
	result := &analyzer.AnalysisResult{Files: []*analyzer.FileAnalysis{{Path: f.file}}}
	if f.parseErrors != nil {
		result.Files = nil
		return &Analysis{Result: result, Ignore: list, Origin: at, ParseErrors: f.parseErrors}, nil
	}
	for i, line := range strings.Split(string(content), "\n") {
		for _, kind := range []string{"bad", "poor"} {
			if strings.Contains(line, kind) {
				result.Issues = append(result.Issues, &analyzer.Issue{
					Type: kind, Severity: "info", File: f.file, Line: i + 1, Function: "F", Message: "It is " + kind,
				})
			}
		}
	}
	result.Issues, result.Ignored = list.Filter(result.Issues, at)
	return &Analysis{Result: result, Ignore: list, Origin: at}, nil
}

func (f *fixture) review(t *testing.T, keys string) string {
	t.Helper()
	var out bytes.Buffer
	typed := script(keys)
	r := &Reviewer{Analyze: f.analyze, Edit: f.edit, Keys: &typed, Out: &out, Width: func() int { return 80 }}
	require.NoError(t, r.Run())
	return out.String()
}

// headers returns the lines that name an issue.
func headers(out string) []string {
	var found []string
	for line := range strings.Lines(out) {
		if strings.HasPrefix(line, "Issue ") {
			found = append(found, strings.Join(strings.Fields(line)[1:], " "))
		}
	}
	return found
}

func TestReview_SkipIgnoreAndQuit(t *testing.T) {
	f := newFixture(t, "bad 1\nbad 2\nbad 3\nbad 4\n")
	out := f.review(t, "sixiq")
	assert.Equal(t, []string{"1 of 4 info bad", "2 of 4 info bad", "3 of 4 info bad", "4 of 4 info bad"}, headers(out))
	assert.Contains(t, out, " > 1 | bad 1\n   2 | bad 2\n")
	assert.Contains(t, out, "Fixed 0, skipped 1, ignored 2, not reviewed 1.\n")
	assert.Contains(t, out, ignore.FileName)

	assert.Equal(t, []string{"1 of 2 info bad", "2 of 2 info bad"}, headers(f.review(t, "sq")), "ignored ones stay away, skipped ones don't")
}

func TestReview_EndsAfterTheLastOne(t *testing.T) {
	f := newFixture(t, "bad 1\nbad 2\n")
	out := f.review(t, "ssssss")
	assert.True(t, strings.HasSuffix(out, "Fixed 0, skipped 2, ignored 0.\n"), out)
	assert.NoFileExists(t, filepath.Join(f.dir, ignore.FileName))
}

func TestReview_InterruptKeepsWhatWasIgnored(t *testing.T) {
	f := newFixture(t, "bad 1\nbad 2\n")
	assert.Contains(t, f.review(t, "i"), "Fixed 0, skipped 0, ignored 1, not reviewed 1.")
	assert.Len(t, headers(f.review(t, "")), 1)
}

func TestReview_IgnoreType(t *testing.T) {
	f := newFixture(t, "bad 1\npoor\nbad 2\n")
	for _, no := range []string{"In", "I\r", "Iq"} {
		out := f.review(t, no)
		assert.Contains(t, out, "every bad issue")
		assert.Contains(t, out, "There are 2 in this review")
		assert.Contains(t, out, "ignored 0")
	}
	out := f.review(t, "Iy")
	assert.Contains(t, out, "Ignored 2 issues.")
	assert.Equal(t, []string{"1 of 3 info bad", "2 of 3 info poor"}, headers(out))
	f.write(t, "bad 1\npoor\nbad 2\nbad 5\n")
	assert.Equal(t, []string{"1 of 1 info poor"}, headers(f.review(t, "")))
}

func TestReview_IgnoreCoversEqualLines(t *testing.T) {
	f := newFixture(t, "bad\nbad\npoor\n")
	out := f.review(t, "i")
	assert.Contains(t, out, "Ignored 2 issues.")
	assert.Equal(t, []string{"1 of 3 info bad", "3 of 3 info poor"}, headers(out))
}

func TestReview_GoTo(t *testing.T) {
	f := newFixture(t, strings.Repeat("bad\n", 1)+"poor\n"+strings.Repeat("x bad\n", 0)+"bad 3\nbad 4\n")
	out := f.review(t, "g3\rsg9\rg\rgx\x7f4\x7f1\r")
	assert.Equal(t, []string{"1 of 4 info bad", "3 of 4 info bad", "4 of 4 info bad", "1 of 4 info bad"}, headers(out))
	assert.Contains(t, out, "There is no issue 9: the last one is 4.")

	out = f.review(t, "ig1\ri")
	assert.Contains(t, out, "1 of 4   info   bad (ignored)")
	assert.Contains(t, out, "This issue is already ignored.")
}

func TestReview_FixAndMoveOn(t *testing.T) {
	f := newFixture(t, "bad 1\nbad 2\npoor\n")
	var opened []int
	f.edit = func(file string, line int) error {
		assert.Equal(t, f.file, file)
		opened = append(opened, line)
		f.write(t, "added\nadded\nadded\nbad 2\npoor\npoor too\n")
		return nil
	}
	out := f.review(t, "ff")
	assert.Equal(t, []int{1, 4}, opened, "the second one moved")
	assert.Equal(t, []string{"1 of 3 info bad", "2 of 4 info bad", "2 of 4 info bad"}, headers(out))
	assert.Contains(t, out, "Fixed.\n")
	assert.Contains(t, out, "New since the edit: 1")
	assert.Contains(t, out, "The issue is still there.")
	assert.Contains(t, out, "Fixed 1, skipped 0, ignored 0, not reviewed 3.")
}

func TestReview_FixProblems(t *testing.T) {
	f := newFixture(t, "bad 1\n")
	f.edit = func(string, int) error { return errors.New("no editor") }
	out := f.review(t, "f")
	assert.Contains(t, out, "no editor")
	assert.Contains(t, out, "Fixed 0")

	f.edit = func(string, int) error { f.parseErrors = []error{errors.New("a.go: syntax error")}; return nil }
	out = f.review(t, "f")
	assert.Contains(t, out, "The file can't be analyzed now: a.go: syntax error")
	assert.Contains(t, out, "Fixed 0")
	f.parseErrors = nil

	f.edit = func(string, int) error { return os.Remove(f.file) }
	out = f.review(t, "f")
	assert.Contains(t, out, "the analysis failed")
	assert.Contains(t, out, "Fixed 0")
}

func TestReview_NothingToReview(t *testing.T) {
	f := newFixture(t, "good\n")
	assert.Equal(t, "No issues to review.\n", f.review(t, "s"))
}

func TestReview_IssueWithoutFile(t *testing.T) {
	f := newFixture(t, "")
	var out bytes.Buffer
	keys := script("f")
	r := &Reviewer{Keys: &keys, Out: &out, Analyze: func() (*Analysis, error) {
		a, err := f.analyze()
		a.Result.Issues = []*analyzer.Issue{{Type: "low_comment_ratio", Severity: "info", Message: "Low", Value: 3, Threshold: 5, Language: "go", Projects: []string{"api"}}}
		return a, err
	}}
	require.NoError(t, r.Run())
	assert.Contains(t, out.String(), "api   go\nLow · Current: 3% (recommended: >5%)")
	assert.Contains(t, out.String(), "there is none to open")
}

// The commits are there when the config file turns blame on.
func TestReview_ShowsBlame(t *testing.T) {
	f := newFixture(t, "bad 1\n")
	assert.NotContains(t, f.review(t, "s"), "Introduced")

	day := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	keys := script("s")
	r := &Reviewer{Keys: &keys, Out: &out, Width: func() int { return 80 }, Analyze: func() (*Analysis, error) {
		a, err := f.analyze()
		a.Result.Issues[0].Blame = &analyzer.IssueBlame{
			Introduced:  &analyzer.LineChange{Commit: "3f9c2ab0", Author: "Ana\x1b[2J", Date: day},
			LastChanged: &analyzer.LineChange{Uncommitted: true},
		}
		return a, err
	}}
	require.NoError(t, r.Run())
	assert.Contains(t, out.String(), "It is bad\nIntroduced: 3f9c2ab by Ana")
	assert.Contains(t, out.String(), "on 2026-03-01\nLast changed: not committed yet\n\n")
	assert.NotContains(t, out.String(), "\x1b", "names can't control the terminal")
}

// The suggestions are there when the config file turns them on.
func TestReview_ShowsSuggestions(t *testing.T) {
	f := newFixture(t, "bad 1\n")
	assert.NotContains(t, f.review(t, "s"), "Suggestion:")

	var out bytes.Buffer
	keys := script("s")
	r := &Reviewer{Keys: &keys, Out: &out, Width: func() int { return 80 }, Analyze: func() (*Analysis, error) {
		a, err := f.analyze()
		a.Result.Issues[0].Suggestions = []*analyzer.Suggestion{{
			Name: "Extract Method", Message: "The new function takes a\x1b[2J.", Reason: "It leaves F with 9 lines.",
			Regions: []detectors.Region{{Line: 3, EndLine: 8}},
		}}
		return a, err
	}}
	require.NoError(t, r.Run())
	assert.Contains(t, out.String(), "It is bad\nSuggestion: Extract Method, lines 3-8\n  The new function takes a")
	assert.Contains(t, out.String(), "\n  Why: it leaves F with 9 lines.\n")
	assert.NotContains(t, out.String(), "\x1b", "names can't control the terminal")
}

func TestCodeAt(t *testing.T) {
	f := newFixture(t, "package a\n\n// F is \x1b[31mred\nfunc F() string {\n\treturn \"0123456789\"\n}\n")
	issue := &analyzer.Issue{File: f.file, Line: 5}
	assert.Equal(t, "   2 |\n   3 | // F is \uFFFD[31mred\n   4 | func F() string {\n > 5 |     return \"0123456789\"\n   6 | }\n", codeAt(issue, 80, false))
	assert.Contains(t, codeAt(issue, 20, false), " > 5 |     return \"\n")

	colored := codeAt(issue, 80, true)
	assert.Contains(t, colored, "\x1b[35mreturn\x1b[0m")
	assert.Contains(t, colored, "\x1b[32m\"0123456789\"\x1b[0m")
	assert.NotContains(t, colored, "\x1b[31m")

	long := newFixture(t, strings.Repeat("x\n", 30))
	assert.Equal(t, 12, strings.Count(codeAt(&analyzer.Issue{File: long.file, Line: 10, EndLine: 25, Function: "F"}, 80, false), "\n"))
	assert.Equal(t, 3, strings.Count(codeAt(&analyzer.Issue{File: long.file}, 80, false), "\n"))
	assert.Contains(t, codeAt(&analyzer.Issue{File: "missing.go", Line: 1}, 80, false), "can't show the code")
}

func TestCodeAt_HighlightsEveryLanguage(t *testing.T) {
	for name, code := range map[string]string{
		"a.go": "return 1", "a.py": "return 1", "a.js": "return 1", "a.jsx": "return 1", "a.ts": "return 1",
		"a.tsx": "return 1", "a.kt": "return 1", "a.java": "return 1",
	} {
		file := filepath.Join(t.TempDir(), name)
		require.NoError(t, os.WriteFile(file, []byte(code+"\n"), 0o644))
		assert.Contains(t, codeAt(&analyzer.Issue{File: file, Line: 1}, 80, true), "\x1b[35mreturn", name)
	}
}

func TestEditorArgs(t *testing.T) {
	for editor, want := range map[string][]string{
		"vim":                   {"+7", "/p/a.go"},
		"/usr/bin/nvim -u NONE": {"+7", "/p/a.go"},
		"code":                  {"--wait", "--goto", "/p/a.go:7"},
		"code --wait":           {"--goto", "/p/a.go:7"},
		`"C:\Program Files\Code\bin\code.exe" -w`: {"--goto", "/p/a.go:7"},
		"subl -n": {"--wait", "/p/a.go:7"},
		"hx":      {"/p/a.go:7"},
		"my-edit": {"/p/a.go"},
	} {
		assert.Equal(t, want, editorArgs(editor, "/p/a.go", 7), editor)
	}
}

func TestOpenEditor(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	edit := filepath.Join(dir, "my edit")
	require.NoError(t, os.WriteFile(edit, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+log+"'\n"), 0o755))
	t.Setenv("GIT_EDITOR", "'"+edit+"' --own")
	file := filepath.Join(dir, "a b.go")
	require.NoError(t, os.WriteFile(file, nil, 0o644))
	require.NoError(t, OpenEditor(file, 3))
	args, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Equal(t, []string{"--own", file}, slices.Collect(strings.FieldsFuncSeq(string(args), func(r rune) bool { return r == '\n' })))

	t.Setenv("GIT_EDITOR", "false")
	assert.ErrorContains(t, OpenEditor(file, 3), "the editor (false) failed")
}
