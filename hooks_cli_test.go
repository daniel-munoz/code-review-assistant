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

// hookRepo returns a committed Go repository and puts the CRA binary in PATH
// under its real name, so that hooks find it.
func hookRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	bin, err := filepath.Abs(craBinary(t))
	require.NoError(t, err)
	binDir := t.TempDir()
	require.NoError(t, os.Symlink(bin, filepath.Join(binDir, "code-review-assistant")))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))

	dir := fixtureRepo(t)
	write(t, dir, "a/a.go", "package a\n")
	write(t, dir, "b/b.go", "package b\n\nimport _ \"example.com/sample/a\"\n")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "packages")
	return dir
}

const (
	closesCycle = "package a\n\nimport _ \"example.com/sample/b\"\n"
	hasWarning  = "package a\n\nfunc F(a, b, c, d, e, f, g int) int { return a + b + c + d + e + f + g + 4711 }\n"
)

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func run(t *testing.T, dir, name string, args ...string) (output string, ok bool) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if _, isExit := err.(*exec.ExitError); !isExit {
		require.NoError(t, err)
	}
	return string(out), err == nil
}

func commit(t *testing.T, dir string, args ...string) (output string, ok bool) {
	t.Helper()
	return run(t, dir, "git", append([]string{
		"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "x"}, args...)...)
}

func install(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, ok := run(t, dir, "code-review-assistant", append([]string{"install-hooks"}, args...)...)
	require.True(t, ok, out)
}

func TestPreCommitHook(t *testing.T) {
	dir := hookRepo(t)
	install(t, dir, "--hook=pre-commit")
	assert.NoFileExists(t, filepath.Join(dir, ".git", "hooks", "pre-push"))

	write(t, dir, "notes.txt", "x\n")
	gitCLI(t, dir, "add", "notes.txt")
	out, ok := commit(t, dir)
	require.True(t, ok, out)
	assert.Empty(t, out, "a clean commit prints nothing")

	write(t, dir, "a/a.go", hasWarning)
	gitCLI(t, dir, "add", "-A")
	out, ok = commit(t, dir)
	require.True(t, ok, "warnings must not block: %s", out)
	assert.Contains(t, out, "too many parameters")
	assert.NotContains(t, out, "[INFO]")
	assert.NotContains(t, out, "AGGREGATE METRICS")

	write(t, dir, "a/a.go", closesCycle)
	gitCLI(t, dir, "add", "-A")
	write(t, dir, "a/a.go", "package a\n") // fixed on disk, but not staged
	out, ok = commit(t, dir)
	require.False(t, ok, out)
	assert.Contains(t, out, "Circular dependency detected")
	assert.Contains(t, out, "--no-verify")

	out, ok = commit(t, dir, "--no-verify")
	assert.True(t, ok, out)
}

// "commit -a" runs the hook against a temporary index.
func TestPreCommitHook_WarningsAreOnlyAboutChangedPackages(t *testing.T) {
	dir := hookRepo(t)
	write(t, dir, "big/big.go", "package big\n\nimport (\n\t_ \"bufio\"\n\t_ \"bytes\"\n\t_ \"context\"\n\t_ \"errors\"\n\t_ \"fmt\"\n\t_ \"io\"\n"+
		"\t_ \"os\"\n\t_ \"sort\"\n\t_ \"strconv\"\n\t_ \"strings\"\n\t_ \"time\"\n)\n")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "big")
	install(t, dir, "--hook=pre-commit", "--fail-on=warning")

	write(t, dir, "a/a.go", "package a\n\n// A is new.\nconst A = 1\n")
	out, ok := commit(t, dir, "-a")
	assert.True(t, ok, out)

	appendTo(t, filepath.Join(dir, "big", "big.go"), "\n// changed\n")
	out, ok = commit(t, dir, "-a")
	assert.False(t, ok, out)
	assert.Contains(t, out, "Package big has too many imports")
}

func TestPreCommitHook_CommitAllInSubdirectoryTarget(t *testing.T) {
	dir := hookRepo(t)
	write(t, dir, "svc one/go.mod", "module example.com/svc\n\ngo 1.22\n")
	write(t, dir, "svc one/a/a.go", "package a\n")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "service")
	install(t, dir, "svc one", "--hook=pre-commit", "--fail-on=warning")

	write(t, dir, "a/a.go", hasWarning)
	out, ok := commit(t, dir, "-a")
	require.True(t, ok, "a/a.go is outside the target: %s", out)

	write(t, dir, "svc one/a/a.go", hasWarning)
	out, ok = commit(t, dir, "-a")
	assert.False(t, ok)
	assert.Contains(t, out, "too many parameters")
}

// The project's config must not redirect the report the hook reads.
func TestPreCommitHook_IgnoresConfiguredOutput(t *testing.T) {
	dir := hookRepo(t)
	write(t, dir, "config.yaml", "output:\n  format: json\n  output_file: report.json\n")
	install(t, dir)
	write(t, dir, "a/a.go", hasWarning)
	gitCLI(t, dir, "add", "-A")
	out, ok := commit(t, dir)
	require.True(t, ok, out)
	assert.Contains(t, out, "too many parameters")
	assert.NoFileExists(t, filepath.Join(dir, "report.json"))
}

func TestHooks_BlockWhenCRACannotRun(t *testing.T) {
	dir := hookRepo(t)
	install(t, dir, "--hook=pre-commit")
	write(t, dir, "config.yaml", "analysis: [\n")
	write(t, dir, "a/a.go", hasWarning)
	gitCLI(t, dir, "add", "-A")
	out, ok := commit(t, dir)
	assert.False(t, ok)
	assert.Contains(t, out, "could not check")
	assert.NotContains(t, out, "Usage:")

	gitPath, err := exec.LookPath("git")
	require.NoError(t, err)
	t.Setenv("PATH", filepath.Dir(gitPath)+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	out, ok = commit(t, dir)
	assert.False(t, ok)
	assert.Contains(t, out, "code-review-assistant was not found")
}

func TestPrePushHook(t *testing.T) {
	dir := hookRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitCLI(t, dir, "init", "-q", "--bare", remote)
	gitCLI(t, dir, "remote", "add", "origin", remote)
	install(t, dir, "--hook=pre-push", "--fail-on=warning")
	push := func(args ...string) (string, bool) {
		return run(t, dir, "git", append([]string{"push", "-q", "origin"}, args...)...)
	}

	// Nothing to compare with yet: the whole project is checked.
	out, ok := push("HEAD:refs/heads/main")
	require.False(t, ok, out)
	assert.Contains(t, out, "complex.go")
	out, ok = push("--no-verify", "HEAD:refs/heads/main")
	require.True(t, ok, out)

	// A new branch is compared with the remote's default branch.
	gitCLI(t, dir, "checkout", "-q", "-b", "feature")
	write(t, dir, "a/a.go", hasWarning)
	gitCLI(t, dir, "commit", "-q", "-am", "warning")
	out, ok = push("feature")
	require.False(t, ok, out)
	assert.Contains(t, out, "too many parameters")
	assert.NotContains(t, out, "complex.go", "unchanged since main")
	out, ok = push("--no-verify", "feature")
	require.True(t, ok, out)

	// A known branch is compared with what the remote has.
	write(t, dir, "b/b.go", "package b\n")
	gitCLI(t, dir, "commit", "-q", "-am", "clean")
	out, ok = push("feature")
	assert.True(t, ok, out)
	assert.NotContains(t, out, "too many parameters", "already pushed")

	// Another branch's files are not on disk, so it can't be checked.
	gitCLI(t, dir, "checkout", "-q", "-b", "elsewhere", "main")
	out, ok = push("feature:refs/heads/copy")
	assert.True(t, ok, out)
	assert.Contains(t, out, "feature is not checked out")

	for _, args := range [][]string{{"--delete", "feature"}, {"HEAD:refs/tags/v1"}} {
		out, ok = push(args...)
		assert.True(t, ok, out)
		assert.Empty(t, out)
	}
}

func TestInstallHooks_FlagErrors(t *testing.T) {
	dir := hookRepo(t)
	for want, args := range map[string][]string{
		"invalid --fail-on value": {"--fail-on=bad"},
		"invalid --hook value":    {"--hook=post-commit"},
		"path does not exist":     {"nowhere"},
	} {
		out, ok := run(t, dir, "code-review-assistant", append([]string{"install-hooks"}, args...)...)
		assert.False(t, ok)
		assert.Contains(t, out, want)
	}
}

// Runs the .pre-commit-hooks.yaml entries the way the framework does: the
// entry split into words, followed by args.
func TestPreCommitFramework(t *testing.T) {
	data, err := os.ReadFile(".pre-commit-hooks.yaml")
	require.NoError(t, err)
	var defs []struct {
		ID, Entry string
		Args      []string
		Stages    []string
	}
	require.NoError(t, yaml.Unmarshal(data, &defs))
	require.Len(t, defs, 2)

	dir := hookRepo(t)
	base, _ := run(t, dir, "git", "rev-parse", "HEAD")
	write(t, dir, "a/a.go", closesCycle)
	gitCLI(t, dir, "add", "-A")
	runEntry := func(i int, args ...string) (string, bool) {
		return run(t, dir, "bash", append([]string{"-c", defs[i].Entry + ` "$@"`, "bash"}, args...)...)
	}

	assert.Equal(t, []string{"pre-commit"}, defs[0].Stages)
	out, ok := runEntry(0, defs[0].Args...)
	assert.False(t, ok)
	assert.Contains(t, out, "Circular dependency detected")

	write(t, dir, "a/a.go", hasWarning)
	gitCLI(t, dir, "commit", "-q", "-am", "warning")
	assert.Equal(t, []string{"pre-push"}, defs[1].Stages)
	t.Setenv("PRE_COMMIT_FROM_REF", strings.TrimSpace(base))
	out, ok = runEntry(1, defs[1].Args...)
	assert.True(t, ok, out)
	assert.Contains(t, out, "too many parameters")
	assert.NotContains(t, out, "complex.go")
	_, ok = runEntry(1, "--fail-on=warning")
	assert.False(t, ok)

	t.Setenv("PRE_COMMIT_FROM_REF", "") // first push to an empty remote
	out, ok = runEntry(1, defs[1].Args...)
	assert.True(t, ok, out)
	assert.Contains(t, out, "complex.go")
}

func TestQuick(t *testing.T) {
	dir := hookRepo(t)
	write(t, dir, "a/a.go", closesCycle)
	write(t, dir, "config.yaml", "storage:\n  enabled: true\n  auto_save: true\n  path: ./history\n")

	res := runCRA(t, dir, "--quick", "--fail-on=error", "--quiet", "--format", "json")
	assert.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "too_many_parameters", "per-file checks still run")
	assert.NotContains(t, res.stdout, "circular_dependency")
	assert.NotContains(t, res.stdout, `"coverage"`)
	assert.Contains(t, res.stderr, "quick runs are not saved or compared")
	assert.NoDirExists(t, filepath.Join(dir, "history"))

	res = runCRA(t, dir, "--fail-on=error", "--quiet", "--enable-coverage=false")
	assert.Equal(t, 2, res.exitCode, "without --quick the cycle is found")

	for _, args := range [][]string{{"--quick", "--save-report"}, {"--quick", "--compare"}, {"--quick", "--staged", "--with-deps"}, {"--quick", "--staged", "--with-coverage"}} {
		assert.Equal(t, 3, runCRA(t, dir, args...).exitCode, args)
	}
}
