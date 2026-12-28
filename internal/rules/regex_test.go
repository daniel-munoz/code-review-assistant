package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// found is what the tests check of an issue.
type found struct {
	line, endLine int
	message       string
}

// run applies one rule to content, saved as name in a new project.
func run(t *testing.T, rule config.RegexRule, name, content string) []found {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))

	rule.Name, rule.Severity = "my_rule", "warning"
	runner, err := NewRegexRunner(nil, []config.RegexRule{rule}, root)
	require.NoError(t, err)

	var out []found
	for _, issue := range runner.RunDetectors(nil, &parser.FileMetrics{FilePath: path}) {
		assert.Equal(t, "my_rule", issue.Type)
		assert.Equal(t, "warning", issue.Severity)
		assert.Equal(t, path, issue.File)
		out = append(out, found{issue.Line, issue.EndLine, issue.Message})
	}
	return out
}

func TestRegexRule_Matches(t *testing.T) {
	tests := []struct {
		name, pattern, message, content string
		want                            []found
	}{
		{"each match, with groups", `\b(TODO|FIXME)\b:?\s*(.*)`, "Found {1}: {2}", "a\n// TODO: one\nb\n// FIXME two\n",
			[]found{{2, 0, "Found TODO: one"}, {4, 0, "Found FIXME: two"}}},
		{"near miss", `\bTODO\b`, "M", "// TODOS and todo\n", nil},
		{"whole match and named group", `log\.(?P<level>\w+)`, "{0} at {level}", "log.debug", []found{{1, 0, "log.debug at debug"}}},
		{"group that took no part", `a(b)?`, "[{1}]", "a", []found{{1, 0, "[]"}}},
		{"group text is not expanded again", `(\S+) (\S+)`, "{1}", "{2} x", []found{{1, 0, "{2}"}}},
		{"other braces stay", `x`, "map{} {", "x", []found{{1, 0, "map{} {"}}},
		{"anchors work per line", `^import (\w+)$`, "{1}", "x\nimport os\nimport sys x\n", []found{{2, 0, "os"}}},
		{"anchors apply to every alternative", `^a$|^b$`, "M", "x\nb\n", []found{{2, 0, "M"}}},
		{"dot stops at the line end", `begin.*end`, "M", "begin\nend\n", nil},
		{"(?s) crosses lines", `(?s)begin(.*?)end`, "Block:{1}", "x\nbegin\n  a\n\n  b end\n", []found{{2, 5, "Block: a b "}}},
		{"blank lines around a match don't move it", `\s*foo\s*`, "M", "x\n\n\nfoo\n\n", []found{{4, 0, "M"}}},
		{"a block over two lines", `except[^\n]*:\s*pass\b`, "M", "try:\n  x\nexcept E:\n  pass\nexcept F:\n  y\n", []found{{3, 4, "M"}}},
		{"CRLF", `^a(.*)$`, "[{1}]", "x\r\nab\r\nc\r\n", []found{{2, 0, "[b]"}}},
		{"empty matches are skipped", `\b`, "M", "word", nil},
		{"ignoring case", `(?i)password`, "{0}", "x = PassWord", []found{{1, 0, "PassWord"}}},
		{"not only ASCII", `señor (\S+)`, "{1}", "// señor Ñu", []found{{1, 0, "Ñu"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, run(t, config.RegexRule{Pattern: tt.pattern, Message: tt.message}, "a.go", tt.content))
		})
	}
}

func TestRegexRule_ShortensLongGroups(t *testing.T) {
	long := ""
	for i := 0; i < 300; i++ {
		long += "é"
	}
	got := run(t, config.RegexRule{Pattern: `é+`, Message: "{0}"}, "a.go", long)
	require.Len(t, got, 1)
	assert.Len(t, []rune(got[0].message), maxGroupLength+1)
	assert.Contains(t, got[0].message, "…")
}

func TestRegexRule_FilePatterns(t *testing.T) {
	tests := []struct {
		name             string
		include, exclude []string
		file             string
		want             bool
	}{
		{"no patterns", nil, nil, "a/b.go", true},
		{"included", []string{"a/**"}, nil, "a/b.go", true},
		{"second include", []string{"x/**", "*.go"}, nil, "a/b.go", true},
		{"included directory", []string{"a"}, nil, "a/c/b.go", true},
		{"not included", []string{"a/**"}, nil, "c/a/b.go", false},
		{"excluded", nil, []string{"**/legacy/**"}, "a/legacy/b.go", false},
		{"exclude wins", []string{"a/**"}, []string{"b.go"}, "a/b.go", false},
		{"exclude near miss", nil, []string{"legacy"}, "a/legacy2/b.go", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rule := config.RegexRule{Pattern: "x", Message: "M", FilePatterns: config.FilePatterns{Include: tt.include, Exclude: tt.exclude}}
			assert.Equal(t, tt.want, len(run(t, rule, tt.file, "x")) == 1)
		})
	}
}

type fakeRunner struct{}

func (fakeRunner) RunDetectors(_ *config.AnalysisConfig, _ *parser.FileMetrics) []*detectors.Issue {
	return []*detectors.Issue{{Type: "built_in"}}
}

func TestNewRegexRunner_KeepsTheLanguageDetectors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	off := false
	runner, err := NewRegexRunner(fakeRunner{}, []config.RegexRule{
		{Name: "off", Pattern: "x", Enabled: &off},
		{Name: "second", Pattern: "x"},
		{Name: "third", Pattern: "x"},
	}, filepath.Dir(path))
	require.NoError(t, err)

	var types []string
	for _, issue := range runner.RunDetectors(nil, &parser.FileMetrics{FilePath: path}) {
		types = append(types, issue.Type)
	}
	assert.Equal(t, []string{"built_in", "second", "third"}, types)

	runner, err = NewRegexRunner(fakeRunner{}, []config.RegexRule{{Name: "off", Pattern: "x", Enabled: &off}}, "")
	require.NoError(t, err)
	assert.Equal(t, fakeRunner{}, runner, "no wrapper when no rule is on")

	_, err = NewRegexRunner(nil, []config.RegexRule{{Name: "bad", Pattern: "("}}, "")
	assert.ErrorContains(t, err, "bad")
}

func TestRegexRule_ReadsStagedContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	require.NoError(t, os.WriteFile(path, []byte("nothing"), 0o644))
	defer source.Overlay(map[string]source.Loader{path: func() ([]byte, error) { return []byte("x"), nil }})()

	runner, err := NewRegexRunner(nil, []config.RegexRule{{Name: "a", Pattern: "x"}}, filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, runner.RunDetectors(nil, &parser.FileMetrics{FilePath: path}), 1)
}
