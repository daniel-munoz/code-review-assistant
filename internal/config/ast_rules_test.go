package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const astRulesYAML = `custom_rules:
  ast:
    - name: bare_except
      language: python
      query: |
        ((except_clause . (block)) @issue)
      severity: warning
      message: Catch a specific exception
      file_patterns:
        include: ["src/**"]
    - name: no_eval
      language: javascript
      query: '((call_expression function: (identifier) @fn.name) (#eq? @fn.name "eval"))'
      severity: error
      message: "Don't call {fn.name}"
      enabled: false
`

func TestLoad_ASTRules(t *testing.T) {
	loaded, errs, warnings := load(t, astRulesYAML)
	require.Empty(t, errs)
	assert.Empty(t, warnings)

	off := false
	assert.Equal(t, []ASTRule{
		{
			Name: "bare_except", Language: "python", Query: "((except_clause . (block)) @issue)\n", Severity: "warning",
			Message: "Catch a specific exception", FilePatterns: FilePatterns{Include: []string{"src/**"}},
		},
		{
			Name: "no_eval", Language: "javascript", Severity: "error", Message: "Don't call {fn.name}", Enabled: &off,
			Query: `((call_expression function: (identifier) @fn.name) (#eq? @fn.name "eval"))`,
		},
	}, loaded.Config.CustomRules.AST)
	assert.True(t, loaded.Config.CustomRules.AST[0].IsEnabled())
	assert.False(t, loaded.Config.CustomRules.AST[1].IsEnabled())
	assert.Empty(t, loaded.Config.CustomRules.Regex)
}

func TestLoad_InvalidASTRules(t *testing.T) {
	rule := func(language, query, message string) string {
		return "custom_rules:\n  ast:\n    - name: a_rule\n      language: " + language + "\n      query: " + query + "\n      severity: info\n      message: " + message + "\n"
	}
	tests := []struct {
		name, yaml string
		want       []string
	}{
		{"nothing set", "custom_rules:\n  ast:\n    - enabled: true\n", []string{
			`config.yaml:3: custom_rules.ast[0].name: required`,
			`config.yaml:3: custom_rules.ast[0].language: required`,
			`config.yaml:3: custom_rules.ast[0].query: required`,
			`config.yaml:3: custom_rules.ast[0].severity: required`,
			`config.yaml:3: custom_rules.ast[0].message: required`,
		}},
		{"language", rule("ruby", "(call) @c", "M"), []string{`config.yaml:4: custom_rules.ast[0].language: unknown value "ruby" (valid: go, python, javascript, kotlin, java)`}},
		{"node type", rule("python", "(function_definitoin) @f", "M"), []string{
			`config.yaml:5: custom_rules.ast[0].query: line 1: no node type "function_definitoin" in this language (did you mean function_definition?)`}},
		{"node type of another language", rule("go", "(function_definition) @f", "M"), []string{
			`config.yaml:5: custom_rules.ast[0].query: line 1: no node type "function_definition" in this language`}},
		{"field", rule("python", "'(call functoin: (_) @f)'", "M"), []string{
			`config.yaml:5: custom_rules.ast[0].query: line 1: no field "functoin" in this language (did you mean function?)`}},
		{"line in the query", rule("python", "|\n        (call)\n        (foo_bar_baz) @f", "M"), []string{
			`config.yaml:5: custom_rules.ast[0].query: line 2: no node type "foo_bar_baz" in this language`}},
		{"no capture", rule("python", "(call)", "M"), []string{
			`config.yaml:5: custom_rules.ast[0].query: the pattern on line 1 needs a capture, such as @issue, to say where the issue is`}},
		{"capture in message", rule("python", "(call) @c", `"{c} {fn} {fn.name}"`), []string{
			`config.yaml:7: custom_rules.ast[0].message: {fn} is not a capture in the query`,
			`config.yaml:7: custom_rules.ast[0].message: {fn.name} is not a capture in the query`}},
		{"groups are for regex rules", rule("python", "(call) @c", `"{0}"`), []string{
			`config.yaml:7: custom_rules.ast[0].message: {0} is not a capture in the query`}},
		{"name of a regex rule", ruleYAML(strings.TrimPrefix(rule("python", "(call) @c", "M"), "custom_rules:\n")), []string{
			`config.yaml:8: custom_rules.ast[0].name: "a_rule" is already the name of another rule`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs, warnings := load(t, tt.yaml)
			assert.Equal(t, tt.want, errs)
			assert.Empty(t, warnings)
		})
	}
}

func TestLoad_ASTRuleMessageKeepsOtherBraces(t *testing.T) {
	_, errs, _ := load(t, "custom_rules:\n  ast:\n    - name: a\n      language: go\n      query: (call_expression) @c\n      severity: info\n      message: 'keeps {} and {...} and { x }'\n")
	assert.Empty(t, errs)
}

func TestLoad_ASTRulePatternIsUnknown(t *testing.T) {
	_, _, warnings := load(t, "custom_rules:\n  ast:\n    - name: a\n      language: go\n      query: (call_expression) @c\n      pattern: x\n      severity: info\n      message: M\n")
	assert.Equal(t, []string{"config.yaml:6: custom_rules.ast[0].pattern: unknown setting, ignored"}, warnings)
}

func TestConfigYAML_KeepsASTRules(t *testing.T) {
	loaded, _, _ := load(t, astRulesYAML)
	out, err := loaded.Config.YAML()
	require.NoError(t, err)

	again, errs, warnings := load(t, string(out))
	assert.Empty(t, errs)
	assert.Empty(t, warnings)
	assert.Equal(t, loaded.Config, again.Config)
}
