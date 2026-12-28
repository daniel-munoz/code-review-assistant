package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// runAST applies one Python rule to content, saved as name in a new project.
func runAST(t *testing.T, rule config.ASTRule, name, content string) []found {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))

	rule.Name, rule.Severity, rule.Language = "my_rule", "warning", "python"
	runner, err := NewRunner(nil, config.CustomRulesConfig{AST: []config.ASTRule{rule}}, "python", root)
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

func TestASTRule_Matches(t *testing.T) {
	const call = `(call function: (identifier) @fn arguments: (argument_list) @args)`
	tests := []struct {
		name, query, message, content string
		want                          []found
	}{
		{"each match, with captures", call, "{fn} gets {args}", "f(1)\n\ng(2)\n", []found{{1, 0, "f gets (1)"}, {3, 0, "g gets (2)"}}},
		{"comments and strings are not code", call, "M", "# f(1)\nx = 'f(1)'\n", nil},
		{"near miss", `(except_clause . (block)) @issue`, "M", "try:\n  x\nexcept E:\n  pass\n", nil},
		{"several lines", `(except_clause . (block)) @issue`, "M", "try:\n  x\nexcept:\n  pass\n", []found{{3, 4, "M"}}},
		{"capture text goes on one line", call, "{args}", "f(1,\n   2)\n", []found{{1, 2, "(1, 2)"}}},
		{"capture that took no part", `(function_definition return_type: (_)? @type) @fn`, "[{type}]", "def f(): pass\n", []found{{1, 0, "[]"}}},
		{"capture text is not expanded again", `(assignment left: (identifier) @fn right: (set) @set)`, "{set}", "x = {fn}\n", []found{{1, 0, "{fn}"}}},
		{"other braces stay", `(call) @c`, "map{} {...} {", "f()\n", []found{{1, 0, "map{} {...} {"}}},
		{"the same place is reported once", `(function_definition body: (block (expression_statement))) @fn`, "M", "def f():\n  a\n  b\n", []found{{1, 3, "M"}}},
		{"two matches on a line", `(call function: (identifier) @fn)`, "M", "f(); f()\n", []found{{1, 0, "M"}, {1, 0, "M"}}},
		{"CRLF", `(call) @c`, "{c}", "x\r\nf(1,\r\n2)\r\n", []found{{2, 3, "f(1, 2)"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, runAST(t, config.ASTRule{Query: tt.query, Message: tt.message}, "a.py", tt.content))
		})
	}
}

func TestASTRule_FilePatterns(t *testing.T) {
	rule := config.ASTRule{Query: "(call) @c", Message: "M", FilePatterns: config.FilePatterns{Include: []string{"src/**"}, Exclude: []string{"**/old/**"}}}
	assert.Len(t, runAST(t, rule, "src/a.py", "f()\n"), 1)
	assert.Empty(t, runAST(t, rule, "lib/a.py", "f()\n"))
	assert.Empty(t, runAST(t, rule, "src/old/a.py", "f()\n"))
}

func TestNewRunner_RunsDetectorsAndBothKindsOfRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	require.NoError(t, os.WriteFile(path, []byte("package a\n\nfunc f() { panic(1) }\n"), 0o644))
	call := `(call_expression function: (identifier) @fn)`
	off := false
	runner, err := NewRunner(fakeRunner{}, config.CustomRulesConfig{
		Regex: []config.RegexRule{{Name: "regex", Pattern: "panic"}},
		AST: []config.ASTRule{
			{Name: "ast", Language: "go", Query: call},
			{Name: "off", Language: "go", Query: call, Enabled: &off},
			{Name: "other_language", Language: "python", Query: "(call) @c"},
		},
	}, "go", "")
	require.NoError(t, err)

	var types []string
	for _, issue := range runner.RunDetectors(nil, &parser.FileMetrics{FilePath: path}) {
		types = append(types, issue.Type)
	}
	assert.Equal(t, []string{"built_in", "regex", "ast"}, types)
}

func TestNewRunner_WithoutASTRulesForTheLanguage(t *testing.T) {
	rules := config.CustomRulesConfig{AST: []config.ASTRule{{Name: "a", Language: "python", Query: "(call) @c"}}}
	runner, err := NewRunner(fakeRunner{}, rules, "go", "")
	require.NoError(t, err)
	assert.Equal(t, fakeRunner{}, runner, "files are not parsed for nothing")
}

func TestNewRunner_InvalidQuery(t *testing.T) {
	_, err := NewRunner(nil, config.CustomRulesConfig{AST: []config.ASTRule{{Name: "bad", Language: "go", Query: "("}}}, "go", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "custom rule bad: ")
}

func TestASTRule_ReadsStagedContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.py")
	require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o644))
	remove := source.Overlay(map[string]source.Loader{path: func() ([]byte, error) { return []byte("f()\n"), nil }})
	defer remove()

	runner, err := NewRunner(nil, config.CustomRulesConfig{AST: []config.ASTRule{{Name: "a", Language: "python", Query: "(call) @c"}}}, "python", "")
	require.NoError(t, err)
	assert.Len(t, runner.RunDetectors(nil, &parser.FileMetrics{FilePath: path}), 1)
}
