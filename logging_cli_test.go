package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// logLine is a line of a JSON log.
type logLine struct {
	Time      string   `json:"time"`
	Level     string   `json:"level"`
	Msg       string   `json:"msg"`
	Component string   `json:"component"`
	Run       string   `json:"run"`
	Commit    string   `json:"commit"`
	File      string   `json:"file"`
	Path      string   `json:"path"`
	Name      string   `json:"name"`
	Command   string   `json:"command"`
	Language  string   `json:"language"`
	Duration  *float64 `json:"duration_ms"`
	Calls     int      `json:"calls"`
	Issues    int      `json:"issues"`
	ExitCode  *int     `json:"exit_code"`
}

type logLines []logLine

func (l logLines) with(component, msg string) logLines {
	var found logLines
	for _, line := range l {
		if line.Component == component && line.Msg == msg {
			found = append(found, line)
		}
	}
	return found
}

func readLog(t *testing.T, text string) logLines {
	t.Helper()
	var lines logLines
	for _, raw := range strings.Split(strings.TrimSpace(text), "\n") {
		var line logLine
		require.NoError(t, json.Unmarshal([]byte(raw), &line), raw)
		assert.NotEmpty(t, line.Time, raw)
		assert.NotEmpty(t, line.Component, raw)
		assert.NotEmpty(t, line.Msg, raw)
		lines = append(lines, line)
	}
	return lines
}

// logOf runs analyze and returns its log, which it writes to a file as JSON.
func logOf(t *testing.T, dir string, args ...string) logLines {
	t.Helper()
	file := filepath.Join(t.TempDir(), "cra.log")
	res := runCRA(t, dir, append([]string{"--log-file", file, "--log-format=json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	text, err := os.ReadFile(file)
	require.NoError(t, err)
	return readLog(t, string(text))
}

func TestLogCLI_OffByDefault(t *testing.T) {
	for _, flag := range []string{"-v", "-vv", "-vvv", "--verbose=true"} {
		res := runCRA(t, fixtureRepo(t), "--enable-coverage=false", flag)
		require.Zero(t, res.exitCode)
		assert.NotContains(t, res.stderr, "level=", flag)
		assert.Contains(t, res.stdout, "FILE DETAILS", "%s still adds the details of each file", flag)
	}
}

func TestLogCLI_Levels(t *testing.T) {
	dir := fixtureRepo(t)
	counts := map[string]int{}
	for level, levels := range map[string][]string{
		"error": nil, "warn": nil, "info": {"INFO"}, "debug": {"INFO", "DEBUG"}, "trace": {"INFO", "DEBUG", "TRACE"},
	} {
		plain := runCRA(t, dir, "--enable-coverage=false", "--format=json", "--quiet")
		res := runCRA(t, dir, "--enable-coverage=false", "--format=json", "--quiet", "--log-level", level)
		require.Zero(t, res.exitCode, res.stderr)
		assert.True(t, json.Valid([]byte(res.stdout)), "the report must have no log lines in it")
		for _, name := range []string{"INFO", "DEBUG", "TRACE"} {
			if assert.Equal(t, strings.Contains(strings.Join(levels, " "), name), strings.Contains(res.stderr, "level="+name+" "), "%s in %s", name, level) {
				counts[level]++
			}
		}
		if levels == nil {
			assert.Equal(t, plain.stderr, res.stderr, "errors and warnings are on stderr already")
		}
	}
	assert.Len(t, counts, 5)
}

func TestLogCLI_Phases(t *testing.T) {
	log := logOf(t, commitsRepo(t), "--log-level=info", "--suggestions", "--include-blame", "--include-authors",
		"--save-report", "--compare", "--storage-path", t.TempDir())

	for _, phase := range []string{
		"config", "setup", "load", "history", "parse", "analyze", "coverage", "dependencies",
		"duplicates", "suggestions", "authors", "blame", "report", "save",
	} {
		assert.Len(t, log.with(phase, "start"), 1, phase)
		if ends := log.with(phase, "end"); assert.Len(t, ends, 1, phase) {
			assert.NotNil(t, ends[0].Duration, phase)
		}
	}
	assert.Empty(t, log.with("metrics", "start"), "the configuration has no custom metrics")
	last := log[len(log)-1]
	assert.Equal(t, "finished", last.Msg)
	require.NotNil(t, last.ExitCode)
	assert.Zero(t, *last.ExitCode)
}

func TestLogCLI_FilesDetectorsAndCommands(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"go.mod":        "module example.com/logged\n\ngo 1.22\n",
		"main.go":       "package main\n\n// TODO: more\nfunc main() { println(4711) }\n",
		"a/a.go":        "package a\n\nfunc F() {}\n\nfunc G() {}\n",
		"a/broken.go":   "package a\n\nfunc {\n",
		"a/a_test.go":   "package a\n",
		"vendor/v/v.go": "package v\n",
		"config.yaml": `custom_rules:
  regex:
    - {name: todo, pattern: TODO, severity: info, message: Leftover}
  ast:
    - {name: any_call, language: go, query: "(call_expression) @issue", severity: info, message: Call}
`,
	})
	// A log file on its own logs at debug
	log := logOf(t, dir, "--enable-coverage=false")

	files := map[string]bool{}
	for _, line := range log.with("parse", "parsed") {
		assert.Equal(t, "DEBUG", line.Level)
		assert.NotNil(t, line.Duration)
		files[filepath.ToSlash(line.File)] = true
	}
	assert.Equal(t, map[string]bool{"main.go": true, "a/a.go": true}, files)
	if failed := log.with("parse", "not parsed"); assert.Len(t, failed, 1) {
		assert.Equal(t, "a/broken.go", filepath.ToSlash(failed[0].File))
	}

	times := map[string]logLine{}
	for _, line := range log.with("detectors", "detector") {
		assert.NotNil(t, line.Duration)
		times[line.Name] = line
	}
	assert.Equal(t, 3, times["parameter_count"].Calls, "once for each function")
	assert.Equal(t, 1, times["magic_numbers"].Issues)
	assert.Equal(t, 1, times["todo"].Issues)
	assert.Equal(t, 1, times["ast rules"].Issues)

	assert.NotEmpty(t, log.with("git", "ran"))
	assert.True(t, strings.HasPrefix(log.with("git", "ran")[0].Command, "git "))
	assert.Equal(t, "go", log.with("setup", "language")[0].Language)
	assert.Equal(t, "config.yaml", filepath.Base(log.with("config", "loaded")[0].File))
	assert.Empty(t, log.with("parse", "excluded"))
	assert.Empty(t, log.with("detectors", "checked"))

	log = logOf(t, dir, "--enable-coverage=false", "--log-level=trace")
	excluded := map[string]bool{}
	for _, line := range log.with("parse", "excluded") {
		assert.Equal(t, "TRACE", line.Level)
		excluded[filepath.ToSlash(line.Path)] = true
	}
	assert.True(t, excluded["vendor"], excluded)
	assert.True(t, excluded["a/a_test.go"], excluded)
	assert.False(t, excluded["config.yaml"], "it isn't a source file")
	assert.Len(t, log.with("detectors", "checked"), 2)
}

func TestLogCLI_DetectorsOfEachLanguage(t *testing.T) {
	dir := copyPolyglot(t)
	write(t, dir, "jvm/A.java", "class A { int f(int a) { return a; } }\n")
	write(t, dir, "jvm/b.kt", "fun f(a: Int): Int { return a }\n")
	log := logOf(t, dir, "--language=all", "--enable-coverage=false")

	parsed, timed := map[string]bool{}, map[string]bool{}
	for _, line := range log.with("parse", "parsed") {
		parsed[line.Run] = true
	}
	for _, line := range log.with("detectors", "detector") {
		assert.NotEmpty(t, line.Run)
		if line.Name == "nesting_depth" {
			timed[line.Run] = true
		}
	}
	assert.Len(t, parsed, 5)
	assert.Equal(t, parsed, timed)
	for _, line := range log.with("analyze", "end") {
		assert.NotEmpty(t, line.Run)
	}
}

func TestLogCLI_NamesTheProject(t *testing.T) {
	log := logOf(t, writeMonorepo(t), "--project=all", "--enable-coverage=false")

	runs := map[string]bool{}
	for _, line := range log.with("parse", "end") {
		runs[line.Run] = true
	}
	assert.True(t, runs["services/api"], runs)
	assert.Greater(t, len(runs), 1)
}

func TestLogCLI_CopiesWarningsToTheFile(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"go.mod":    "module example.com/logged\n\ngo 1.22\n",
		"main.go":   "package main\n\nfunc main() {}\n",
		"broken.go": "package main\n\nfunc {\n",
	})
	file := filepath.Join(t.TempDir(), "cra.log")
	res := runCRA(t, dir, "--enable-coverage=false", "--log-file", file, "--log-level=warn", "--log-format=json")
	require.Zero(t, res.exitCode)
	assert.Contains(t, res.stderr, "Warning: 1 files failed to parse:\n  - ")
	assert.NotContains(t, res.stderr, `"level"`)
	text, err := os.ReadFile(file)
	require.NoError(t, err)
	log := readLog(t, string(text))
	require.Len(t, log, 1)
	assert.Equal(t, "WARN", log[0].Level)
	assert.Contains(t, log[0].Msg, "1 files failed to parse:\n  - ")

	res = runCRA(t, dir, "--since=nope", "--log-file", file, "--log-level=error")
	require.Equal(t, 3, res.exitCode)
	text, err = os.ReadFile(file)
	require.NoError(t, err)
	assert.Contains(t, string(text), "level=ERROR")
	assert.NotContains(t, string(text), "failed to parse", "the file is replaced")
	assert.Contains(t, string(text), "not a git repository")
}

func TestLogCLI_FailOnIsNoError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cra.log")
	res := runCRA(t, fixtureRepo(t), "--enable-coverage=false", "--fail-on=warning", "--log-file", file, "--log-format=json")
	require.Equal(t, 1, res.exitCode)
	text, err := os.ReadFile(file)
	require.NoError(t, err)
	log := readLog(t, string(text))
	require.NotNil(t, log[len(log)-1].ExitCode)
	assert.Equal(t, 1, *log[len(log)-1].ExitCode)
	for _, line := range log {
		assert.NotEqual(t, "ERROR", line.Level, line.Msg)
	}
}

func TestLogCLI_BadFlags(t *testing.T) {
	dir := fixtureRepo(t)
	missing := filepath.Join(t.TempDir(), "missing", "cra.log")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--log-level=loud"}, `invalid --log-level value "loud" (want error, warn, info, debug or trace)`},
		{[]string{"--log-level="}, `invalid --log-level value ""`},
		{[]string{"--log-file=x.log", "--log-format=xml"}, `invalid --log-format value "xml" (want text or json)`},
		{[]string{"--log-format=json"}, "--log-format needs --log-level or --log-file"},
		{[]string{"--log-file="}, "--log-file needs a path"},
		{[]string{"--log-file=out.json", "--output-file=./out.json"}, "--log-file and --output-file are the same file"},
		{[]string{"--log-file", missing}, "failed to open the log file"},
	} {
		res := runCRA(t, dir, append(tt.args, "--enable-coverage=false")...)
		assert.Equal(t, tt.args[0] != "--log-file", strings.Contains(res.stderr, "Usage:"), "help is for wrong flags")
		assert.Equal(t, 3, res.exitCode, tt.args)
		assert.Contains(t, res.stderr, tt.want)
	}
	assert.NoFileExists(t, filepath.Join(dir, "x.log"))
	assert.NoFileExists(t, filepath.Join(dir, "out.json"))
}

func TestLogCLI_StatusLine(t *testing.T) {
	dir := fixtureRepo(t)
	const line = "[PARSE] Discovering files..."
	args := []string{"--enable-coverage=false", "--show-status"}

	res := runCRA(t, dir, append(args, "--log-level=info")...)
	assert.NotContains(t, res.stderr, line, "it would overwrite the log")
	res = runCRA(t, dir, append(args, "--log-file", filepath.Join(t.TempDir(), "cra.log"))...)
	assert.Contains(t, res.stderr, line)
}

func TestLogCLI_OtherCommands(t *testing.T) {
	dir := commitsRepo(t)
	run := func(args ...string) (string, string) {
		cmd := exec.Command(craBinary(t), args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
		var stderr strings.Builder
		cmd.Stderr = &stderr
		stdout, _ := cmd.Output()
		return string(stdout), stderr.String()
	}

	stdout, stderr := run("config", "show", "--log-level=debug")
	assert.Contains(t, stderr, "component=config")
	assert.NotContains(t, stdout, "component=config")

	_, stderr = run("trends", "--commits=2", "--log-level=debug", "--log-format=json")
	commits := map[string]bool{}
	for _, line := range readLog(t, stderr).with("parse", "end") {
		commits[line.Commit] = true
	}
	assert.Len(t, commits, 2)
	assert.NotContains(t, commits, "")

	_, stderr = run("review", "--log-level=debug")
	assert.Contains(t, stderr, "review draws on the terminal, so logging needs --log-file")
}

func TestLogCLI_HoldsNoSourceCode(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"go.mod":  "module example.com/logged\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() { hush := 4711; println(hush, \"s3cret\") }\n",
	})
	t.Setenv("SOME_TOKEN", "t0ken")
	file := filepath.Join(t.TempDir(), "cra.log")
	res := runCRA(t, dir, "--log-file", file, "--log-level=trace")
	require.Zero(t, res.exitCode, res.stderr)
	text, err := os.ReadFile(file)
	require.NoError(t, err)
	for _, secret := range []string{"hush", "4711", "s3cret", "t0ken"} {
		assert.NotContains(t, string(text), secret)
	}
}
