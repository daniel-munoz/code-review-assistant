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

// actionStepByID reads a step of action.yml.
func actionStepByID(t *testing.T, id string) (actionFile, actionStep) {
	t.Helper()
	data, err := os.ReadFile("action.yml")
	require.NoError(t, err)
	var action actionFile
	require.NoError(t, yaml.Unmarshal(data, &action))
	for _, s := range action.Runs.Steps {
		if s.ID == id {
			return action, s
		}
	}
	require.Fail(t, "action.yml has no step "+id)
	return action, actionStep{}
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
	action, step := actionStepByID(t, "analyze")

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

func TestAction_Project(t *testing.T) {
	run := runActionAnalyze(t, writeMonorepo(t), "", map[string]string{"project": "all", "args": "--enable-coverage=false"})
	assert.Contains(t, run.summary, "Files analyzed: 3\n")
	assert.Contains(t, run.sarif, "services/broken/b.go")
}

func TestAction_NamesPerLanguageAndProject(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	_, step := actionStepByID(t, "scope")
	names := func(language, project string) string {
		outputs := filepath.Join(t.TempDir(), "outputs")
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step.Run)
		cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+outputs, "GITHUB_BASE_REF=", "INPUT_FULL_SCAN=true",
			"INPUT_LANGUAGE="+language, "INPUT_PROJECT="+project)
		log, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", log)
		data, err := os.ReadFile(outputs)
		require.NoError(t, err)
		return string(data)
	}

	assert.Contains(t, names("auto", ""), "sarif-category=cra\nreport-artifact=cra-report\n")
	assert.Contains(t, names("go", ""), "sarif-category=cra-go\n")
	assert.Contains(t, names("auto", "services/api"), "report-artifact=cra-report-services-api\n")
	assert.Contains(t, names("go", "services/api"), "sarif-category=cra-go-services-api\n")
}
