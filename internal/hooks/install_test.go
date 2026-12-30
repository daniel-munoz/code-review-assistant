package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	full := append([]string{
		"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
	}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
}

// newRepo isolates the test from the developer's core.hooksPath.
func newRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	gitT(t, dir, "init", "-q")
	return dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestInstall_WritesExecutableHooksWithSettings(t *testing.T) {
	dir := newRepo(t)
	target := filepath.Join(dir, "it's a dir")
	require.NoError(t, os.Mkdir(target, 0o755))

	got, err := Install(Options{Path: target, Hooks: Names, FailOn: "warning"})
	require.NoError(t, err)
	require.Len(t, got, 2)
	for i, name := range Names {
		path := filepath.Join(dir, ".git", "hooks", name)
		assert.Equal(t, path, got[i])
		script := read(t, path)
		assert.Contains(t, script, "\ntarget='it'\\''s a dir'\n")
		assert.Contains(t, script, "\nfail_on=warning\n")
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.NotZero(t, info.Mode()&0o100, "must be executable")
	}
}

func TestInstall_KeepsExistingHooksUnlessForced(t *testing.T) {
	dir := newRepo(t)
	hooksDir := filepath.Join(dir, ".git", "hooks")
	existing := filepath.Join(hooksDir, PrePush)
	require.NoError(t, os.MkdirAll(hooksDir, 0o755))
	require.NoError(t, os.WriteFile(existing, []byte("mine"), 0o644))
	opts := Options{Path: dir, Hooks: Names, FailOn: "error"}

	_, err := Install(opts)
	require.Error(t, err)
	assert.Contains(t, err.Error(), existing)
	assert.Contains(t, problem.Line(err), "--force")
	assert.Equal(t, "mine", read(t, existing))
	assert.NoFileExists(t, filepath.Join(hooksDir, PreCommit), "nothing is written when one hook can't be")

	opts.Force = true
	_, err = Install(opts)
	require.NoError(t, err)
	assert.NotEqual(t, "mine", read(t, existing))

	opts.Force = false
	_, err = Install(opts)
	assert.NoError(t, err, "installing the same hooks again changes nothing")
	opts.FailOn = "warning"
	_, err = Install(opts)
	assert.Error(t, err, "changed settings overwrite the hook")
}

func TestInstall_HooksPath(t *testing.T) {
	dir := newRepo(t)
	sub := filepath.Join(dir, "sub")
	require.NoError(t, os.Mkdir(sub, 0o755))

	gitT(t, dir, "config", "core.hooksPath", ".githooks")
	got, err := Install(Options{Path: sub, Hooks: []string{PreCommit}, FailOn: "error"})
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(dir, ".githooks", PreCommit)}, got)
	assert.FileExists(t, got[0])

	shared := filepath.Join(t.TempDir(), "shared")
	gitT(t, dir, "config", "core.hooksPath", shared)
	opts := Options{Path: dir, Hooks: []string{PreCommit}, FailOn: "error"}
	_, err = Install(opts)
	require.Error(t, err, "it would run in every repository that uses the directory")
	assert.Contains(t, err.Error(), "core.hooksPath")
	assert.NoDirExists(t, shared)
	opts.Force = true
	_, err = Install(opts)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(shared, PreCommit))
}

func TestInstall_LinkedWorktreeUsesTheSharedHooks(t *testing.T) {
	dir := newRepo(t)
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "initial")
	worktree := filepath.Join(t.TempDir(), "wt")
	gitT(t, dir, "worktree", "add", "-q", worktree)

	got, err := Install(Options{Path: worktree, Hooks: []string{PreCommit}, FailOn: "error"})
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(dir, ".git", "hooks", PreCommit)}, got)
}

func TestInstall_Errors(t *testing.T) {
	repo := newRepo(t)
	_, err := Install(Options{Path: repo, Hooks: []string{"post-commit"}, FailOn: "error"})
	assert.ErrorContains(t, err, `invalid --hook value "post-commit"`)
	_, err = Install(Options{Path: t.TempDir(), Hooks: Names, FailOn: "error"})
	assert.ErrorContains(t, err, "not a git repository")
}
