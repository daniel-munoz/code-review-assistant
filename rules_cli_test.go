package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cliRulesYAML = `custom_rules:
  regex:
    - name: todo_comment
      pattern: 'TODO\((\w+)\): (.*)'
      severity: %SEVERITY%
      message: "{1} still has to {2}"
      file_patterns:
        exclude: ["legacy/**"]
    - name: switched_off
      pattern: package
      severity: error
      message: "Off"
      enabled: false
`

// rulesProject is a project with a TODO in main.py and another in legacy/, and
// a config file with a rule for them.
func rulesProject(t *testing.T, severity string) (dir, configFile string) {
	t.Helper()
	dir = t.TempDir()
	for name, content := range map[string]string{
		"requirements.txt": "",
		"main.py":          "import os\n\n# TODO(ana): clean up <b>this</b>\nprint(os.name)\n",
		"legacy/old.py":    "# TODO(bob): remove\n",
	} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	configFile = filepath.Join(t.TempDir(), "rules.yaml")
	content := []byte(strings.Replace(cliRulesYAML, "%SEVERITY%", severity, 1))
	require.NoError(t, os.WriteFile(configFile, content, 0o644))
	return dir, configFile
}

func TestCustomRulesCLI_JSON(t *testing.T) {
	dir, cfg := rulesProject(t, "error")
	res := runCRA(t, dir, "--quick", "--quiet", "--format=json", "--fail-on=error", "--config", cfg)
	assert.Equal(t, 2, res.exitCode, res.stderr)

	var doc struct {
		Result struct {
			Issues []struct {
				Type, Severity, File, Message string
				Line                          int
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	require.Len(t, doc.Result.Issues, 1)
	issue := doc.Result.Issues[0]
	assert.Equal(t, "todo_comment", issue.Type)
	assert.Equal(t, "error", issue.Severity)
	assert.Equal(t, "main.py", filepath.Base(issue.File))
	assert.Equal(t, 3, issue.Line)
	assert.Equal(t, "ana still has to clean up <b>this</b>", issue.Message)
}

func TestCustomRulesCLI_OtherFormats(t *testing.T) {
	dir, cfg := rulesProject(t, "info")
	for format, want := range map[string][]string{
		"console":  {"ana still has to clean up <b>this</b>", "main.py:3"},
		"markdown": {"ana still has to", "main.py:3"},
		"html":     {"ana still has to clean up &lt;b&gt;this&lt;/b&gt;", `<option value="todo_comment">todo_comment (1)</option>`},
		"sarif":    {`"ruleId": "todo-comment"`, `"level": "note"`, `"startLine": 3`},
	} {
		t.Run(format, func(t *testing.T) {
			res := runCRA(t, dir, "--quick", "--quiet", "--format="+format, "--config", cfg)
			require.Equal(t, 0, res.exitCode, res.stderr)
			for _, text := range want {
				assert.Contains(t, res.stdout, text)
			}
			assert.NotContains(t, res.stdout, "(threshold: 0)", "a rule has no value or threshold")
		})
	}
}

func TestCustomRulesCLI_InvalidRuleStopsTheRun(t *testing.T) {
	dir, cfg := rulesProject(t, "fatal")
	res := runCRA(t, dir, "--quick", "--config", cfg)
	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, `rules.yaml:5: custom_rules.regex[0].severity: unknown value "fatal"`)
}
