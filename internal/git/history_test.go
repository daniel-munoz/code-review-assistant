package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var historyStart = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// commitAt commits everything in dir as if it were the given day of the history.
func commitAt(t *testing.T, dir string, day int) {
	t.Helper()
	date := historyStart.AddDate(0, 0, day).Format(time.RFC3339)
	gitT(t, dir, "add", "-A")
	cmd := exec.Command("git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
		"commit", "-q", "--allow-empty", "-m", "commit")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func historyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	return dir
}

func TestReadHistory_CountsCommitsAndLines(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "1\n2\n3\n")
	writeFile(t, dir, "sub/with space é.go", "1\n")
	commitAt(t, dir, 0)
	writeFile(t, dir, "a.go", "1\nx\n3\n4\n")
	writeFile(t, dir, "logo.bin", "\x00\x01")
	commitAt(t, dir, 1)
	writeFile(t, dir, "a.go", "uncommitted\n")

	h, err := ReadHistory(dir, HistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, h.Commits)
	assert.False(t, h.Shallow)
	assert.Equal(t, map[string]FileChanges{
		"a.go":                                  {Commits: 2, Added: 5, Removed: 1},
		filepath.Join("sub", "with space é.go"): {Commits: 1, Added: 1},
		"logo.bin":                              {Commits: 1},
	}, h.Files)
}

func TestReadHistory_Window(t *testing.T) {
	dir := historyRepo(t)
	for day := range 4 {
		writeFile(t, dir, "a.go", strings.Repeat("x\n", day+1))
		commitAt(t, dir, day*10)
	}

	for name, tc := range map[string]struct {
		opts HistoryOptions
		want int
	}{
		"since a date":      {HistoryOptions{Since: historyStart.AddDate(0, 0, 15)}, 2},
		"last commits":      {HistoryOptions{MaxCommits: 3}, 3},
		"both":              {HistoryOptions{Since: historyStart.AddDate(0, 0, 15), MaxCommits: 1}, 1},
		"nothing in window": {HistoryOptions{Since: historyStart.AddDate(1, 0, 0)}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h, err := ReadHistory(dir, tc.opts)
			require.NoError(t, err)
			assert.Equal(t, tc.want, h.Commits)
			assert.Equal(t, tc.want, h.Files["a.go"].Commits)
		})
	}
}

func TestReadHistory_FollowsRenames(t *testing.T) {
	dir := historyRepo(t)
	body := strings.Repeat("line of code\n", 20)
	writeFile(t, dir, "a.go", body)
	commitAt(t, dir, 0)
	require.NoError(t, os.Rename(filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")))
	commitAt(t, dir, 1)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "pkg"), 0o755))
	require.NoError(t, os.Rename(filepath.Join(dir, "b.go"), filepath.Join(dir, "pkg", "c.go")))
	writeFile(t, dir, "a.go", "a new file with the old name\n")
	commitAt(t, dir, 2)

	h, err := ReadHistory(dir, HistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, FileChanges{Commits: 3, Added: 20}, h.Files[filepath.Join("pkg", "c.go")])
	assert.Equal(t, FileChanges{Commits: 1, Added: 1}, h.Files["a.go"], "the new file doesn't get the old one's history")
	assert.NotContains(t, h.Files, "b.go")
}

func TestReadHistory_SwappedNames(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", strings.Repeat("alpha\n", 10))
	writeFile(t, dir, "b.go", strings.Repeat("beta\n", 30))
	commitAt(t, dir, 0)
	writeFile(t, dir, "a.go", strings.Repeat("beta\n", 30))
	writeFile(t, dir, "b.go", strings.Repeat("alpha\n", 10))
	commitAt(t, dir, 1)

	h, err := ReadHistory(dir, HistoryOptions{})
	require.NoError(t, err)
	// Git reports a swap as changes to both files, not as renames.
	assert.Equal(t, 2, h.Files["a.go"].Commits)
	assert.Equal(t, 2, h.Files["b.go"].Commits)
}

// In a subdirectory, only the commits that touch it count, and paths are
// relative to it.
func TestReadHistory_Subdirectory(t *testing.T) {
	dir := historyRepo(t)
	body := strings.Repeat("line of code\n", 20)
	writeFile(t, dir, "svc/a.go", "1\n")
	commitAt(t, dir, 0)
	writeFile(t, dir, "old/m.go", body)
	writeFile(t, dir, "other.go", "1\n")
	commitAt(t, dir, 1)
	require.NoError(t, os.Rename(filepath.Join(dir, "old", "m.go"), filepath.Join(dir, "svc", "m.go")))
	commitAt(t, dir, 2)

	h, err := ReadHistory(filepath.Join(dir, "svc"), HistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, h.Commits)
	assert.Equal(t, 1, h.Files["a.go"].Commits)
	assert.Zero(t, h.Files["m.go"].Added, "moving a file into the directory adds no lines")
	assert.NotContains(t, h.Files, "other.go")
}

func TestReadHistory_LeavesOutMerges(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "1\n")
	commitAt(t, dir, 0)
	gitT(t, dir, "checkout", "-q", "-b", "side")
	writeFile(t, dir, "a.go", "1\n2\n")
	commitAt(t, dir, 1)
	gitT(t, dir, "checkout", "-q", "-")
	writeFile(t, dir, "b.go", "1\n")
	commitAt(t, dir, 2)
	gitT(t, dir, "merge", "-q", "--no-edit", "side")

	h, err := ReadHistory(dir, HistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, 3, h.Commits)
	assert.Equal(t, FileChanges{Commits: 2, Added: 2}, h.Files["a.go"])
}

// The oldest commit of a shallow clone looks as if it added every file.
func TestReadHistory_ShallowClone(t *testing.T) {
	origin := historyRepo(t)
	for day := range 4 {
		writeFile(t, origin, "a.go", strings.Repeat("x\n", 100+day))
		commitAt(t, origin, day*10)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	gitT(t, origin, "clone", "-q", "--depth=3", "file://"+filepath.ToSlash(origin), clone)

	h, err := ReadHistory(clone, HistoryOptions{})
	require.NoError(t, err)
	assert.True(t, h.Shallow)
	assert.Equal(t, 2, h.Commits)
	assert.Equal(t, FileChanges{Commits: 2, Added: 2}, h.Files["a.go"])

	h, err = ReadHistory(clone, HistoryOptions{Since: historyStart.AddDate(0, 0, 15)})
	require.NoError(t, err)
	assert.False(t, h.Shallow, "the clone has all of the window")
	assert.Equal(t, 2, h.Commits)
}

// Settings that change what git log prints must not break the parsing.
func TestReadHistory_IgnoresUserConfig(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "svc/a.go", "1\n")
	commitAt(t, dir, 0)
	for key, value := range map[string]string{
		"log.showSignature": "true", "diff.relative": "true", "diff.renames": "false", "color.ui": "always", "log.decorate": "full", "log.showRoot": "false",
	} {
		gitT(t, dir, "config", key, value)
	}
	h, err := ReadHistory(filepath.Join(dir, "svc"), HistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]FileChanges{"a.go": {Commits: 1, Added: 1}}, h.Files)
}

func TestReadHistory_WithoutHistory(t *testing.T) {
	_, err := ReadHistory(t.TempDir(), HistoryOptions{})
	assert.ErrorIs(t, err, ErrNotARepo)

	h, err := ReadHistory(historyRepo(t), HistoryOptions{})
	require.NoError(t, err, "a repository without commits")
	assert.Zero(t, h.Commits)
}
