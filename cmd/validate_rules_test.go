package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/astquery"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
)

const validateRulesYAML = `custom_rules:
  regex:
    - name: todo_comment
      pattern: 'TODO (.*)'
      severity: info
      message: "Do {1}"
  ast:
    - name: bare_except
      language: python
      query: '(except_clause . (block)) @issue'
      severity: warning
      message: Catch a specific exception
    - name: no_panic
      language: go
      query: '((call_expression function: (identifier) @fn) (#eq? @fn "panic"))'
      severity: error
      message: "Don't call {fn}"
      enabled: false
`

func TestValidateRules_ListsTheRules(t *testing.T) {
	out, errOut, err := runCRA(t, validateRulesYAML, "validate-rules")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Regexp(t, `^.*config\.yaml: 3 custom rule\(s\) are valid\n`, out)
	assert.Contains(t, out, "  todo_comment  regex  info\n")
	assert.Contains(t, out, "  bare_except   ast    warning  python\n")
	assert.Contains(t, out, "  no_panic      ast    error    go  (disabled)\n")
}

func TestValidateRules_NoRules(t *testing.T) {
	out, _, err := runCRA(t, "language: go\n", "validate-rules")
	require.NoError(t, err)
	assert.Regexp(t, `config\.yaml has no custom rules\n$`, out)

	out, _, err = runCRA(t, "", "validate-rules")
	require.NoError(t, err)
	assert.Equal(t, "No config file found, so there are no custom rules\n", out)
}

func TestValidateRules_InvalidQuery(t *testing.T) {
	yaml := "custom_rules:\n  ast:\n    - name: a\n      language: python\n      query: (exept_clause) @e\n      severity: info\n      message: M\n"
	out, errOut, err := runCRA(t, yaml, "validate-rules")
	require.Error(t, err)
	assert.Equal(t, ExitToolError, ExitCode(err))
	assert.NotContains(t, out+errOut, "Usage:")
	assert.Contains(t, errOut, `config.yaml:5: custom_rules.ast[0].query: line 1: no node type "exept_clause" in this language (did you mean except_clause?)`)
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestValidateRules_RunsTheRulesOnFiles(t *testing.T) {
	py := writeFile(t, "a.py", "try:\n    x\nexcept:\n    pass  # TODO log\n")
	goFile := writeFile(t, "a.go", "package a\n\nfunc f() { panic(1) }\n")
	out, _, err := runCRA(t, validateRulesYAML, "validate-rules", py, goFile)
	require.NoError(t, err)
	assert.Contains(t, out, py+":4: info: Do log (todo_comment)\n")
	assert.Contains(t, out, py+":3: warning: Catch a specific exception (bare_except)\n")
	assert.NotContains(t, out, "no_panic: ", "disabled rules don't run")
	assert.Regexp(t, `\n2 match\(es\) in 2 file\(s\)\n$`, out)
}

func TestValidateRules_FileErrors(t *testing.T) {
	_, _, err := runCRA(t, validateRulesYAML, "validate-rules", "missing.py")
	assert.ErrorContains(t, err, "missing.py")
	_, _, err = runCRA(t, validateRulesYAML, "validate-rules", writeFile(t, "a.rb", "x\n"))
	assert.ErrorContains(t, err, "a.rb: not a file of a supported language")
}

func TestValidateRules_Tree(t *testing.T) {
	path := writeFile(t, "a.py", "f(1)\n")
	// The tree helps to fix a query, so a broken one must not hide it.
	out, _, err := runCRA(t, "custom_rules:\n  ast: 5\n", "validate-rules", "--tree", path)
	require.NoError(t, err)
	assert.Contains(t, out, "\n1:1        function: (identifier) \"f\"\n")

	_, _, err = runCRA(t, "", "validate-rules", "--tree")
	assert.ErrorContains(t, err, "--tree needs a file")
}

// Every language needs a grammar here for AST rules.
func TestASTRulesSupportEveryLanguage(t *testing.T) {
	assert.ElementsMatch(t, language.SupportedLanguages(), astquery.Languages())
}
