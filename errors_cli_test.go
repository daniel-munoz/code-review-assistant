package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errorCase is a command that fails because of something the user can fix.
type errorCase struct {
	args []string
	code string
	want string // In the first line
	fix  string // In the line with the fix
}

// craCommand runs any command of the CLI, not only analyze.
func craCommand(t *testing.T, dir string, env []string, args ...string) cliResult {
	t.Helper()
	cmd := exec.Command(craBinary(t), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run() // The exit code says it
	return cliResult{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

// goInternals is what only someone who knows CRA's code or Go can use.
var goInternals = regexp.MustCompile(`strconv|exec:|orchestrator|reporter|failed to|unmarshal|\*fs\.|: open |: stat |\[\w+ \w+\] `)

func checkErrors(t *testing.T, dir string, env []string, cases map[string]errorCase) {
	t.Helper()
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			res := craCommand(t, dir, env, tt.args...)
			assert.Equal(t, 3, res.exitCode)
			assert.Empty(t, res.stdout)
			assert.NotContains(t, res.stderr, "Usage:")
			assert.NotRegexp(t, goInternals, res.stderr)

			first, rest, _ := strings.Cut(res.stderr, "\n")
			assert.True(t, strings.HasPrefix(first, "Error: "), res.stderr)
			assert.True(t, strings.HasSuffix(first, " [CRA-"+tt.code+"]"), res.stderr)
			assert.Contains(t, first, tt.want)
			_, fix, found := strings.Cut(rest, "  Fix: ")
			require.True(t, found, res.stderr)
			fix, more, _ := strings.Cut(fix, "\n")
			assert.Contains(t, fix, tt.fix)
			assert.Equal(t, "  More: https://github.com/daniel-munoz/code-review-assistant/blob/main/docs/errors.md#cra-"+strings.ToLower(tt.code)+"\n", more)
		})
	}
}

func TestErrorsCLI_CommandLine(t *testing.T) {
	checkErrors(t, fixtureRepo(t), nil, map[string]errorCase{
		"command":          {[]string{"anlyze"}, "E101", `unknown command "anlyze" (did you mean analyze?)`, "code-review-assistant --help"},
		"nothing like it":  {[]string{"frobnicate"}, "E101", `unknown command "frobnicate"`, "--help"},
		"flag":             {[]string{"analyze", "--formt", "json"}, "E101", "unknown flag --formt (did you mean --format?)", "code-review-assistant analyze --help"},
		"flag of all":      {[]string{"config", "validate", "--confg=x"}, "E101", "unknown flag --confg (did you mean --config?)", "config validate --help"},
		"short flag":       {[]string{"analyze", "-z"}, "E101", "unknown flag -z", "analyze --help"},
		"no value":         {[]string{"analyze", "--format"}, "E102", "--format needs a value", "--format"},
		"no value, short":  {[]string{"analyze", "-f"}, "E102", "-f needs a value", "-f"},
		"number":           {[]string{"analyze", "--workers=x"}, "E102", `invalid --workers value "x"`, "use a whole number"},
		"decimal":          {[]string{"analyze", "--min-coverage-threshold=x"}, "E102", `invalid --min-coverage-threshold value "x"`, "use a number"},
		"duration":         {[]string{"analyze", "--watch", "--debounce=soon"}, "E102", `invalid --debounce value "soon"`, "500ms"},
		"boolean":          {[]string{"analyze", "-q=maybe"}, "E102", `invalid --quiet value "maybe"`, "true or false"},
		"out of range":     {[]string{"analyze", "--churn-days=-1"}, "E102", "--churn-days can't be negative", "0 or more"},
		"format":           {[]string{"analyze", "--format=jsn"}, "E102", `invalid --format value "jsn" (did you mean json?)`, "console, markdown, json, html or sarif"},
		"upper case":       {[]string{"analyze", "--format=JSON"}, "E102", "(did you mean json?)", "json"},
		"language":         {[]string{"analyze", "--language=pyton"}, "E102", `invalid --language value "pyton" (did you mean python?)`, "auto, all, go"},
		"fail-on":          {[]string{"analyze", "--fail-on=eror"}, "E102", `invalid --fail-on value "eror" (did you mean error?)`, "none, warning or error"},
		"log level":        {[]string{"analyze", "--log-level=inf"}, "E102", `invalid --log-level value "inf" (did you mean info?)`, "error, warn, info, debug or trace"},
		"storage":          {[]string{"analyze", "--save-report", "--storage-backend=sqlit"}, "E102", "(did you mean sqlite?)", "file or sqlite"},
		"trends format":    {[]string{"trends", "--format=cvs"}, "E102", `invalid --format value "cvs" (did you mean csv?)`, "console, json, html or csv"},
		"hook":             {[]string{"install-hooks", "--hook=precommit"}, "E102", "(did you mean pre-commit?)", "pre-commit or pre-push"},
		"interval":         {[]string{"trends", "--commits=5", "--every=often"}, "E102", `invalid --every value "often"`, "10, 7d or 4w"},
		"exclusive":        {[]string{"analyze", "--quick", "--with-deps"}, "E103", "--quick and --with-deps can't be used together", "leave one of them out"},
		"exclusive, true":  {[]string{"analyze", "--quick=true", "--with-coverage=true"}, "E103", "--quick and --with-coverage can't be used together", "leave one of them out"},
		"exclusive diffs":  {[]string{"analyze", "--staged", "--since=HEAD", "--branch=main"}, "E103", "can't be used together", "leave"},
		"needs another":    {[]string{"analyze", "--notify"}, "E103", "--notify needs --watch", "add --watch, or leave --notify out"},
		"history":          {[]string{"analyze", "--quick", "--save-report"}, "E103", "--save-report cannot be combined with --quick", "leave"},
		"path":             {[]string{"analyze", "nope"}, "E104", "path does not exist: nope", "check the path"},
		"too many":         {[]string{"analyze", "a", "b"}, "E105", "analyze takes at most 1 argument, got 2", "analyze --help"},
		"too few":          {[]string{"show-preset"}, "E105", "show-preset takes 1 argument, got 0", "show-preset --help"},
		"none allowed":     {[]string{"config", "validate", "x"}, "E105", "config validate takes no arguments", "config validate --help"},
		"needs a file":     {[]string{"validate-rules", "--tree"}, "E105", "--tree needs a file", "validate-rules --tree"},
		"unsupported file": {[]string{"validate-rules", "--tree", "go.mod"}, "E305", "go.mod: not a file of a supported language", ".py"},
		"not a file":       {[]string{"validate-rules", "--tree", "nope.py"}, "E506", "can't read nope.py: no such file or directory", "check the path"},
		"graph of all":     {[]string{"analyze", "--language=all", "--dep-graph-format=dot"}, "E103", "--dep-graph-format needs a single language", "--language"},
		"no terminal":      {[]string{"review"}, "E504", "review needs a terminal", "use analyze"},
	})
}

// A flag that is off agrees with one that turns the same off.
func TestQuickFlag_WithFlagsThatAreOff(t *testing.T) {
	dir := fixtureRepo(t)
	for _, args := range [][]string{
		{"--quick", "--with-deps=false"},
		{"--quick", "--with-coverage=false", "--with-duplicates=false"},
		{"--staged", "--quick=false", "--with-deps"},
	} {
		res := craCommand(t, dir, nil, append([]string{"analyze"}, args...)...)
		assert.Zero(t, res.exitCode, "%v: %s", args, res.stderr)
	}
}

func TestErrorsCLI_Configuration(t *testing.T) {
	dir := fixtureRepo(t)
	for name, text := range map[string]string{
		"syntax.yaml":  "analysis:\n  max_imports: 5\n thresholds: [\n",
		"open.yaml":    "exclude: [\n",
		"invalid.yaml": "output:\n  format: jsn\nanalysis:\n  max_imports: -1\n",
		"preset.yaml":  "analysis:\n  max_import: 3\n",
		"projects.yml": "projects:\n  - name: api\n    path: nope\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	checkErrors(t, dir, nil, map[string]errorCase{
		"no file":        {[]string{"analyze", "--config=none.yaml"}, "E201", "can't read the config file none.yaml: no such file or directory", "--config"},
		"unknown format": {[]string{"analyze", "--config=go.mod"}, "E201", "go.mod", ".yaml"},
		"syntax":         {[]string{"analyze", "--config=open.yaml"}, "E202", "open.yaml:", "bracket"},
		"invalid":        {[]string{"config", "validate", "--config=invalid.yaml"}, "E203", "2 settings can't be used", "config validate"},
		"no project":     {[]string{"analyze", "--config=projects.yml", "--project=api"}, "E203", `project "api": nope is not a directory`, "path"},
		"preset":         {[]string{"analyze", "--preset=strct"}, "E204", `unknown preset "strct" (did you mean strict?)`, "strict, standard or relaxed"},
		"preset file":    {[]string{"analyze", "--preset=./none.yaml"}, "E204", "can't read the preset ./none.yaml: no such file or directory", "show-preset"},
		"preset key":     {[]string{"show-preset", "./preset.yaml"}, "E204", "analysis.max_import", "show-preset"},
	})

	res := craCommand(t, dir, nil, "config", "validate", "--config=invalid.yaml")
	assert.Contains(t, res.stderr, "  invalid.yaml:2: output.format: unknown value \"jsn\" (did you mean json? valid: console, ")
	assert.Contains(t, res.stderr, "\n    2 |   format: jsn\n")
	assert.Contains(t, res.stderr, "  invalid.yaml:4: analysis.max_imports: must be 0 or more, got -1\n    4 |   max_imports: -1\n")

	res = craCommand(t, dir, nil, "config", "validate", "--config=open.yaml")
	assert.Contains(t, res.stderr, "\n    1 | exclude: [\n")

	res = craCommand(t, dir, []string{"CRA_OUTPUT_FORMAT=jsn"}, "config", "validate")
	assert.Contains(t, res.stderr, "  CRA_OUTPUT_FORMAT: unknown value \"jsn\" (did you mean json?")

	require.NoError(t, os.WriteFile(filepath.Join(dir, ".cra-ignore"), []byte("ignore:\n  - file: a.go\n"), 0o600))
	home := []string{"HOME=" + t.TempDir()}
	require.Zero(t, craCommand(t, dir, home, "init").exitCode)
	checkErrors(t, dir, home, map[string]errorCase{
		"ignore list": {[]string{"analyze"}, "E205", ".cra-ignore:2: an entry needs a type", "analyze --no-ignore"},
		"init again":  {[]string{"init"}, "E505", "config file already exists at", "--force"},
	})
}

func TestErrorsCLI_ProjectAndGit(t *testing.T) {
	empty := t.TempDir()
	checkErrors(t, empty, nil, map[string]errorCase{
		"language":    {[]string{"analyze"}, "E301", "could not detect language in .", "--language"},
		"files":       {[]string{"analyze", "--language=go"}, "E302", "no Go files found to analyze in .", "exclude"},
		"any files":   {[]string{"analyze", "--language=all"}, "E302", "no source files of any supported language", "exclude"},
		"projects":    {[]string{"analyze", "--project=all"}, "E304", "no projects found", "go.mod"},
		"repository":  {[]string{"analyze", "--language=go", "--staged"}, "E402", "--staged requires a git repository", "git init"},
		"hooks":       {[]string{"install-hooks"}, "E402", "not a git repository", "git init"},
		"old commits": {[]string{"trends", "--commits=3"}, "E402", "not a git repository", "git init"},
	})

	checkErrors(t, writeMonorepo(t), nil, map[string]errorCase{
		"project":  {[]string{"analyze", "--project=workr"}, "E303", `no project named "workr"`, "worker"},
		"below it": {[]string{"analyze"}, "E301", "it has 3 projects below it", "use analyze --project all"},
	})

	dir := fixtureRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.diff"), []byte("not a patch\n"), 0o600))
	gitCLI(t, dir, "checkout", "-q", "--orphan", "other")
	gitCLI(t, dir, "commit", "-q", "-m", "unrelated")
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\n"), 0o600))
	checkErrors(t, dir, nil, map[string]errorCase{
		"ref":          {[]string{"analyze", "--since=nope"}, "E403", `unknown ref "nope" for --since`, "git fetch"},
		"merge base":   {[]string{"analyze", "--branch=main"}, "E404", "no common ancestor", "fetch-depth: 0"},
		"no patch":     {[]string{"analyze", "--diff-file=none.diff"}, "E405", "can't read none.diff: no such file or directory", "--diff-file"},
		"not a patch":  {[]string{"analyze", "--diff-file=bad.diff"}, "E405", "no unified diff found", "git diff"},
		"another hook": {[]string{"install-hooks"}, "E505", "a different hook already exists", "--force"},
	})
	noTools := []string{"PATH=" + t.TempDir()}
	checkErrors(t, dir, noTools, map[string]errorCase{
		"no git":            {[]string{"analyze", "--staged"}, "E401", "git was not found", "https://git-scm.com/downloads"},
		"no git for hooks":  {[]string{"install-hooks"}, "E401", "git was not found", "https://git-scm.com/downloads"},
		"no git for trends": {[]string{"trends", "--commits=2"}, "E401", "git was not found", "https://git-scm.com/downloads"},
		"no graphviz":       {[]string{"analyze", "--dep-graph-format=svg"}, "E503", "dot command of Graphviz", "https://graphviz.org/download/"},
	})
}

func TestErrorsCLI_UnusualRepositories(t *testing.T) {
	fresh := t.TempDir()
	gitCLI(t, fresh, "init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(fresh, "a.go"), []byte("package a\n"), 0o600))
	checkErrors(t, fresh, nil, map[string]errorCase{
		"no commits": {[]string{"trends", "--commits=3"}, "E407", "the repository has no commits yet", "commit something"},
	})

	shared := fixtureRepo(t)
	gitCLI(t, shared, "config", "core.hooksPath", t.TempDir())
	checkErrors(t, shared, nil, map[string]errorCase{
		"shared hooks": {[]string{"install-hooks"}, "E406", "outside this repository", "--force"},
	})

	// Without the git config of the machine, which can trust every repository, as on GitHub's runners
	foreign := []string{"GIT_TEST_ASSUME_DIFFERENT_OWNER=1", "LC_ALL=de_DE.UTF-8", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	checkErrors(t, fixtureRepo(t), foreign, map[string]errorCase{
		"owner":          {[]string{"analyze", "--staged"}, "E402", "belongs to another user", "safe.directory"},
		"owner, hooks":   {[]string{"install-hooks"}, "E402", "belongs to another user", "safe.directory"},
		"owner, commits": {[]string{"trends", "--commits=3"}, "E402", "belongs to another user", "safe.directory"},
	})
}

// trends has fewer flags than analyze, so a fix has to say whose flag it means.
func TestErrorsCLI_FixesForOtherCommands(t *testing.T) {
	repo := func(dir string) string {
		gitCLI(t, dir, "init", "-q")
		gitCLI(t, dir, "add", "-A")
		gitCLI(t, dir, "commit", "-q", "-m", "initial", "--allow-empty")
		return dir
	}
	checkErrors(t, repo(t.TempDir()), nil, map[string]errorCase{
		"language": {[]string{"trends", "--commits=1"}, "E301", "could not detect language", "analyze --language, or language in the config file"},
	})
	checkErrors(t, repo(writeMonorepo(t)), nil, map[string]errorCase{
		"projects": {[]string{"trends", "--commits=1"}, "E301", "below it", "name the directory of one, or use analyze --project all"},
	})
}

func TestErrorsCLI_Files(t *testing.T) {
	dir := fixtureRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), nil, 0o600)) // Nothing can be created below it, even by root
	quick := func(args ...string) []string { return append([]string{"analyze", "--quick"}, args...) }
	full := []string{"analyze", "--enable-coverage=false", "--save-report"}
	cases := map[string]errorCase{
		"console":   {quick("-o", "file/r.txt"), "E501", "can't write to file/r.txt: not a directory", "--output-file"},
		"json":      {quick("-f", "json", "-o", "file/r.json"), "E501", "can't write to file/r.json: not a directory", "--output-file"},
		"markdown":  {quick("-f", "markdown", "-o", "file/r.md"), "E501", "can't write to file/r.md", "--output-file"},
		"html":      {quick("-f", "html", "-o", "file/r.html"), "E501", "can't write to file/r.html", "--output-file"},
		"sarif":     {quick("-f", "sarif", "-o", "file/r.sarif"), "E501", "can't write to file/r.sarif", "--output-file"},
		"directory": {quick("-f", "json", "-o", "."), "E501", "can't write to .: is a directory", "--output-file"},
		"graph":     {[]string{"analyze", "--dep-graph-format=dot", "-o", "file/g.dot"}, "E501", "can't write to file/g.dot", "--output-file"},
		"trends":    {[]string{"trends", "-o", "file/t.txt", "--storage-path=" + t.TempDir()}, "E501", "can't write to file/t.txt", "--output-file"},
		"log":       {quick("--log-file", "missing/cra.log"), "E501", "can't write to missing/cra.log: no such file or directory", "--log-file"},
		"history":   {append(full, "--storage-path=file/x"), "E502", "can't open the report history in file/x: not a directory", "--storage-path"},
		"sqlite":    {append(full, "--storage-backend=sqlite", "--storage-path=file/x"), "E502", "can't open the report history in file/x", "--storage-path"},
	}
	if os.Getuid() != 0 {
		require.NoError(t, os.Mkdir(filepath.Join(dir, "ro"), 0o500))
		cases["permission"] = errorCase{quick("-f", "json", "-o", "ro/r.json"), "E501", "can't write to ro/r.json: permission denied", "make ro writable"}
	}
	checkErrors(t, dir, nil, cases)
}

func TestErrorsCLI_ListsEveryMistake(t *testing.T) {
	res := craCommand(t, fixtureRepo(t), nil, "analyze", "--churn-days=-1", "--hotspot-count=0")
	assert.Equal(t, 3, res.exitCode)
	assert.Equal(t, 2, strings.Count(res.stderr, "Error: "), res.stderr)
	assert.Equal(t, 2, strings.Count(res.stderr, "  Fix: "), res.stderr)
}

func TestErrorsCLI_IssuesAreNoProblem(t *testing.T) {
	res := craCommand(t, fixtureRepo(t), nil, "analyze", "--quick", "--fail-on=warning")
	assert.NotZero(t, res.exitCode)
	assert.Regexp(t, `(?m)^Error: found \d+ issue\(s\) at or above --fail-on=warning$`, res.stderr)
	assert.NotContains(t, res.stderr, "CRA-E")
}

// The log has what the message leaves out.
func TestErrorsCLI_LogHasTheCause(t *testing.T) {
	dir := fixtureRepo(t)
	file := filepath.Join(t.TempDir(), "cra.log")
	res := craCommand(t, dir, nil, "analyze", "--config=none.yaml", "--log-file", file)
	assert.NotContains(t, res.stderr, "open none.yaml")
	text, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Contains(t, string(text), "level=ERROR")
	assert.Contains(t, string(text), "code=CRA-E201")
	assert.Contains(t, string(text), "open none.yaml: no such file or directory")
}

func TestErrorsCLI_LogOnTheTerminal(t *testing.T) {
	res := craCommand(t, fixtureRepo(t), nil, "review", "--log-level=error")
	assert.Equal(t, 3, res.exitCode)
	assert.Contains(t, res.stderr, "Error: review draws on the terminal, so logging needs --log-file [CRA-E103]\n")
	assert.Contains(t, res.stderr, "level=ERROR")
}

func TestErrorsCLI_MissingToolsInWarnings(t *testing.T) {
	res := craCommand(t, fixtureRepo(t), []string{"PATH=" + t.TempDir()}, "analyze")
	assert.Zero(t, res.exitCode, res.stderr)
	assert.Contains(t, res.stderr, "Note: code churn skipped: git was not found in PATH; install it from https://git-scm.com/downloads")
	assert.Contains(t, res.stderr, "Coverage skipped: the go command was not found in PATH; install Go from https://go.dev/dl/")
	assert.NotContains(t, res.stderr, "exec:")

	js := writeProject(t, map[string]string{"package.json": `{"devDependencies": {"jest": "1"}}`, "a.js": "function f() {}\n"})
	res = craCommand(t, js, []string{"PATH=" + t.TempDir()}, "analyze")
	assert.Contains(t, res.stderr, "Coverage skipped: node was not found in PATH; install Node.js from https://nodejs.org/")
}
