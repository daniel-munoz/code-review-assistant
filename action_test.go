package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// actionInput is an input declared in action.yml.
type actionInput struct {
	Default string `yaml:"default"`
}

// actionStep is a step of the composite action.
type actionStep struct {
	ID  string            `yaml:"id"`
	Env map[string]string `yaml:"env"`
	Run string            `yaml:"run"`
}

// actionFile is the part of action.yml these tests use.
type actionFile struct {
	Inputs map[string]actionInput `yaml:"inputs"`
	Runs   struct {
		Steps []actionStep `yaml:"steps"`
	} `yaml:"runs"`
}

// actionRun is what the action's Analyze step produced.
type actionRun struct {
	outputs, summary, sarif string
}

// runActionAnalyze runs the Analyze step of action.yml in dir the way GitHub
// does, with the declared input defaults plus the given inputs. base is the
// ref to diff against; empty means a full scan.
func runActionAnalyze(t *testing.T, dir, base string, inputs map[string]string) actionRun {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	data, err := os.ReadFile("action.yml")
	require.NoError(t, err)
	var action actionFile
	require.NoError(t, yaml.Unmarshal(data, &action))
	var step actionStep
	for _, s := range action.Runs.Steps {
		if s.ID == "analyze" {
			step = s
		}
	}
	require.NotEmpty(t, step.Run, "action.yml has no analyze step")

	out := t.TempDir()
	require.NoError(t, os.Symlink(craBinary(t), filepath.Join(out, "cra")))
	outputs, summary := filepath.Join(out, "outputs"), filepath.Join(out, "summary")
	env := append(os.Environ(), "CRA_ACTION_DIR="+out, "GITHUB_OUTPUT="+outputs, "GITHUB_STEP_SUMMARY="+summary)
	for name, expr := range step.Env {
		value := base
		if name != "BASE" {
			input := strings.TrimSuffix(strings.TrimPrefix(expr, "${{ inputs."), " }}")
			declared, ok := action.Inputs[input]
			require.True(t, ok, "%s reads the undeclared input %q", name, input)
			value = declared.Default
			if v, ok := inputs[input]; ok {
				value = v
			}
		}
		env = append(env, name+"="+value)
	}

	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step.Run)
	cmd.Dir, cmd.Env = dir, env
	log, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", log)

	read := func(path string) string {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
	return actionRun{read(outputs), read(summary), read(filepath.Join(out, "cra.sarif"))}
}

func TestAction_ChangedLines(t *testing.T) {
	dir := linesRepo(t)

	// The issues output also counts the project-level low_comment_ratio.
	run := runActionAnalyze(t, dir, "HEAD", nil)
	assert.Contains(t, run.outputs, "issues=3\n", "whole changed files by default")
	assert.Equal(t, 2, strings.Count(run.sarif, `"startLine"`))
	assert.NotContains(t, run.summary, "changed code")

	run = runActionAnalyze(t, dir, "HEAD", map[string]string{"changed-lines": "true"})
	assert.Contains(t, run.outputs, "issues=2\n")
	assert.Equal(t, 1, strings.Count(run.sarif, `"startLine"`))
	assert.Contains(t, run.summary, "Issues in changed code: 1 (2 total in changed files)")
}

func TestAction_ChangedLinesIsIgnoredInFullScans(t *testing.T) {
	run := runActionAnalyze(t, linesRepo(t), "", map[string]string{"changed-lines": "true"})
	assert.Contains(t, run.outputs, "exit-code=0\n")
	assert.Contains(t, run.summary, "Files analyzed:")
}
