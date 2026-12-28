package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const twoRulesYAML = `custom_rules:
  regex:
    - name: todo_comment
      pattern: '\b(TODO|FIXME)\b:?\s*(.*)'
      severity: info
      message: "Found {1}: {2}"
      file_patterns:
        include: ["internal/**"]
        exclude: ["**/legacy/**", "old"]
    - name: console_log
      pattern: 'console\.log\('
      severity: error
      message: Remove it
      enabled: false
`

func TestLoad_CustomRules(t *testing.T) {
	loaded, errs, warnings := load(t, twoRulesYAML)
	require.Empty(t, errs)
	assert.Empty(t, warnings)

	off := false
	assert.Equal(t, []RegexRule{
		{
			Name: "todo_comment", Pattern: `\b(TODO|FIXME)\b:?\s*(.*)`, Severity: "info", Message: "Found {1}: {2}",
			FilePatterns: FilePatterns{Include: []string{"internal/**"}, Exclude: []string{"**/legacy/**", "old"}},
		},
		{Name: "console_log", Pattern: `console\.log\(`, Severity: "error", Message: "Remove it", Enabled: &off},
	}, loaded.Config.CustomRules.Regex)
	assert.True(t, loaded.Config.CustomRules.Regex[0].IsEnabled())
	assert.False(t, loaded.Config.CustomRules.Regex[1].IsEnabled())
}

func TestLoad_CustomRuleKeysIgnoreCase(t *testing.T) {
	loaded, errs, warnings := load(t, "Custom_Rules:\n  Regex:\n    - Name: a\n      Pattern: Foo\n      Severity: info\n      Message: M\n")
	require.Empty(t, errs)
	assert.Empty(t, warnings)
	assert.Equal(t, "Foo", loaded.Config.CustomRules.Regex[0].Pattern)
}

// ruleYAML is one valid rule, with the given lines after it.
func ruleYAML(extra string) string {
	return "custom_rules:\n  regex:\n    - name: a_rule\n      pattern: 'x(y)(?P<who>z)?'\n      severity: info\n      message: M\n" + extra
}

func TestLoad_InvalidCustomRules(t *testing.T) {
	rule := func(name, pattern, severity, message string) string {
		return "custom_rules:\n  regex:\n    - name: " + name + "\n      pattern: " + pattern + "\n      severity: " + severity + "\n      message: " + message + "\n"
	}
	tests := []struct {
		name, yaml string
		want       []string
	}{
		{"not a list", "custom_rules:\n  regex: 5\n", []string{`config.yaml:2: custom_rules.regex: expected a list of rules, got 5`}},
		{"section", "custom_rules:\n  regex:\n    name: a\n", []string{`config.yaml:2: custom_rules.regex: expected a list of rules, got a section`}},
		{"item is text", "custom_rules:\n  regex:\n    - TODO\n", []string{`config.yaml:3: custom_rules.regex[0]: expected a section, got "TODO"`}},
		{"nothing set", "custom_rules:\n  regex:\n    - enabled: true\n", []string{
			`config.yaml:3: custom_rules.regex[0].name: required`,
			`config.yaml:3: custom_rules.regex[0].pattern: required`,
			`config.yaml:3: custom_rules.regex[0].severity: required`,
			`config.yaml:3: custom_rules.regex[0].message: required`,
		}},
		{"empty message", rule("a", "x", "info", `""`), []string{`config.yaml:6: custom_rules.regex[0].message: required`}},
		{"name form", rule("No-Console", "x", "info", "M"), []string{`config.yaml:3: custom_rules.regex[0].name: "No-Console" must be snake_case, like no_console`}},
		{"built-in name", rule("magic_number", "x", "info", "M"), []string{`config.yaml:3: custom_rules.regex[0].name: "magic_number" is a built-in issue type`}},
		{"text expected", rule("a", "123", "info", "M"), []string{`config.yaml:4: custom_rules.regex[0].pattern: expected text, got 123`}},
		{"bad regex", rule("a", "'(x'", "info", "M"), []string{"config.yaml:4: custom_rules.regex[0].pattern: missing closing ): `(x`"}},
		{"matches nothing", rule("a", "'x*'", "info", "M"), []string{`config.yaml:4: custom_rules.regex[0].pattern: matches empty text, so it would match everywhere`}},
		{"severity", rule("a", "x", "critical", "M"), []string{`config.yaml:5: custom_rules.regex[0].severity: unknown value "critical" (valid: info, warning, error)`}},
		{"group number", rule("a", "(x)", "info", "'{0} {1} {2}'"), []string{`config.yaml:6: custom_rules.regex[0].message: {2} is not a group in the pattern`}},
		{"group name", rule("a", "'(?P<who>x)'", "info", "'{who} {what}'"), []string{`config.yaml:6: custom_rules.regex[0].message: {what} is not a group in the pattern`}},
		{"enabled", ruleYAML("      enabled: maybe\n"), []string{`config.yaml:7: custom_rules.regex[0].enabled: expected true or false, got "maybe"`}},
		{"file patterns", ruleYAML("      file_patterns: ['*.go']\n"), []string{`config.yaml:7: custom_rules.regex[0].file_patterns: expected a section, got a list`}},
		{"glob", ruleYAML("      file_patterns:\n        include: ['a/[b']\n"), []string{`config.yaml:8: custom_rules.regex[0].file_patterns.include: "a/[b" is not a valid glob pattern`}},
		{"glob list", ruleYAML("      file_patterns:\n        exclude: 5\n"), []string{`config.yaml:8: custom_rules.regex[0].file_patterns.exclude: expected a list of text, got 5`}},
		{"disabled rules are checked too", rule("a", "'(x'", "info", "M") + "      enabled: false\n", []string{"config.yaml:4: custom_rules.regex[0].pattern: missing closing ): `(x`"}},
		{"duplicate name", ruleYAML("    - name: a_rule\n      pattern: x\n      severity: info\n      message: M\n"), []string{`config.yaml:7: custom_rules.regex[1].name: "a_rule" is already the name of another rule`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs, warnings := load(t, tt.yaml)
			assert.Equal(t, tt.want, errs)
			assert.Empty(t, warnings)
		})
	}
}

func TestLoad_UnknownRuleKeysAreWarnings(t *testing.T) {
	_, errs, warnings := load(t, ruleYAML("      enable: false\n      banana: 1\n      file_patterns:\n        includes: [a]\n"))
	assert.Empty(t, errs)
	assert.Equal(t, []string{
		"config.yaml:7: custom_rules.regex[0].enable: unknown setting, ignored (did you mean enabled?)",
		"config.yaml:8: custom_rules.regex[0].banana: unknown setting, ignored",
		"config.yaml:10: custom_rules.regex[0].file_patterns.includes: unknown setting, ignored (did you mean include?)",
	}, warnings)
}

func TestLoad_AcceptsCustomRuleVariants(t *testing.T) {
	for name, yaml := range map[string]string{
		"no value":       "custom_rules:\n  regex:\n",
		"empty":          "custom_rules:\n  regex: []\n",
		"empty optional": ruleYAML("      enabled:\n      file_patterns:\n"),
		"comma globs":    ruleYAML("      file_patterns:\n        include: 'a/**,b/**'\n"),
		"multiline":      "custom_rules:\n  regex:\n    - name: a\n      pattern: '(?s)a.*b'\n      severity: info\n      message: 'keeps {} and { x }'\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, errs, warnings := load(t, yaml)
			assert.Empty(t, errs)
			assert.Empty(t, warnings)
		})
	}
}

func TestLoad_CustomRulesCannotComeFromEnv(t *testing.T) {
	t.Setenv("CRA_CUSTOM_RULES_REGEX", "TODO")
	_, errs, _ := load(t, "")
	assert.Equal(t, []string{`CRA_CUSTOM_RULES_REGEX: expected a list of rules, got "TODO"`}, errs)
}

func TestConfigYAML_KeepsCustomRules(t *testing.T) {
	loaded, _, _ := load(t, twoRulesYAML)
	out, err := loaded.Config.YAML()
	require.NoError(t, err)

	again, errs, warnings := load(t, string(out))
	assert.Empty(t, errs)
	assert.Empty(t, warnings)
	assert.Equal(t, loaded.Config, again.Config)
}

// yamlBlocks returns the YAML examples in a document.
func yamlBlocks(document string) []string {
	var blocks []string
	for _, part := range strings.Split(document, "```yaml\n")[1:] {
		block, _, _ := strings.Cut(part, "```")
		blocks = append(blocks, block)
	}
	return blocks
}

func TestDocs_CustomRuleExamplesAreValid(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	require.NoError(t, err)
	_, section, ok := strings.Cut(string(readme), "\n## Custom Rules\n")
	require.True(t, ok)
	section, _, _ = strings.Cut(section, "\n## ")
	tutorial, err := os.ReadFile(filepath.Join("..", "..", "docs", "ast-rules.md"))
	require.NoError(t, err)

	regex, ast := 0, 0
	for _, example := range append(yamlBlocks(section), yamlBlocks(string(tutorial))...) {
		loaded, errs, warnings := load(t, example)
		assert.Empty(t, errs)
		assert.Empty(t, warnings)
		regex += len(loaded.Config.CustomRules.Regex)
		ast += len(loaded.Config.CustomRules.AST)
	}
	assert.Equal(t, 3, regex)
	assert.Equal(t, 4, ast)
}

// The table of query syntax has a query in the first cell of each row.
func TestDocs_QuerySyntaxTableIsValid(t *testing.T) {
	tutorial, err := os.ReadFile(filepath.Join("..", "..", "docs", "ast-rules.md"))
	require.NoError(t, err)
	_, table, ok := strings.Cut(string(tutorial), "| Query | Matches |\n|---|---|\n")
	require.True(t, ok)
	table, _, _ = strings.Cut(table, "\n\n")
	for _, row := range strings.Split(table, "\n") {
		query := strings.Split(row, "`")[1]
		_, err := ASTRule{Language: "python", Query: query}.Compile()
		assert.NoError(t, err, query)
	}
}
