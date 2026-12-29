package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mainLineRepo has three commits on the main line, the last of them a merge.
func mainLineRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	writeFile(t, dir, "a.go", "package a\n")
	writeFile(t, dir, "sub/s.go", "package sub\n")
	writeFile(t, dir, "gen/g.go", "package gen\n")
	writeFile(t, dir, ".gitattributes", "gen export-ignore\n")
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-qm", "first")
	gitT(t, dir, "mv", "a.go", "z.go")
	gitT(t, dir, "commit", "-qm", "rename a.go")
	gitT(t, dir, "checkout", "-qb", "side")
	writeFile(t, dir, "side.go", "package a\n")
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-qm", "on the side")
	gitT(t, dir, "checkout", "-q", "main")
	gitT(t, dir, "merge", "-q", "--no-ff", "-m", "merge\x1b[31m side", "side")
	return dir
}

func subjects(commits []Commit) []string {
	var list []string
	for _, c := range commits {
		list = append(list, c.Subject)
	}
	return list
}

func TestMainLine(t *testing.T) {
	dir := mainLineRepo(t)

	commits, err := MainLine(filepath.Join(dir, "sub"), 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"merge [31m side", "rename a.go", "first"}, subjects(commits), "newest first, a merge counts once")
	assert.Equal(t, strings.TrimSpace(gitT(t, dir, "rev-parse", "HEAD")), commits[0].Hash)
	assert.Equal(t, "Test", commits[0].Author)
	assert.False(t, commits[0].Time.IsZero())

	commits, err = MainLine(dir, 2)
	require.NoError(t, err)
	assert.Equal(t, []string{"merge [31m side", "rename a.go"}, subjects(commits))
}

func TestMainLine_Errors(t *testing.T) {
	_, err := MainLine(t.TempDir(), 0)
	assert.ErrorIs(t, err, ErrNotARepo)

	empty := t.TempDir()
	gitT(t, empty, "init", "-q")
	_, err = MainLine(empty, 0)
	assert.ErrorIs(t, err, ErrNoCommits)
}

func TestIsShallow(t *testing.T) {
	dir := mainLineRepo(t)
	assert.False(t, IsShallow(dir))
	clone := filepath.Join(t.TempDir(), "clone")
	gitT(t, dir, "clone", "-q", "--depth=1", "file://"+filepath.ToSlash(dir), clone)
	assert.True(t, IsShallow(clone))
}

// files lists what is in dir, with slashes.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var list []string
	require.NoError(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			list = append(list, filepath.ToSlash(rel))
		}
		return err
	}))
	return list
}

func TestTree(t *testing.T) {
	dir := mainLineRepo(t)
	hookLog := filepath.Join(t.TempDir(), "hooks.log")
	for _, hook := range []string{"post-checkout", "post-index-change"} {
		writeFile(t, dir, ".git/hooks/"+hook, "#!/bin/sh\necho ran >> '"+filepath.ToSlash(hookLog)+"'\n")
		require.NoError(t, os.Chmod(filepath.Join(dir, ".git/hooks", hook), 0o755))
	}
	commits, err := MainLine(dir, 0)
	require.NoError(t, err)

	// Settings that would write to the repository or leave files out
	gitT(t, dir, "config", "core.splitIndex", "true")
	gitT(t, dir, "config", "core.sparseCheckout", "true")
	writeFile(t, dir, ".git/info/sparse-checkout", "/*\n!/sub\n")
	// Work in progress of every kind
	writeFile(t, dir, "z.go", "package a // edited\n")
	writeFile(t, dir, "staged.go", "package a\n")
	gitT(t, dir, "add", "staged.go")
	writeFile(t, dir, "untracked.go", "package a\n")
	require.NoError(t, os.RemoveAll(hookLog))
	before := snapshot(t, dir)

	tree, err := NewTree(filepath.Join(dir, "sub"))
	require.NoError(t, err)
	require.NoError(t, tree.CheckOut(commits[2].Hash))
	assert.Equal(t, []string{".gitattributes", "a.go", "gen/g.go", "sub/s.go"}, files(t, tree.root))
	assert.Equal(t, []string{"s.go"}, files(t, tree.Dir()), "Dir is the directory that the tree was made for")

	require.NoError(t, tree.CheckOut(commits[0].Hash))
	assert.Equal(t, []string{".gitattributes", "gen/g.go", "side.go", "sub/s.go", "z.go"}, files(t, tree.root), "renamed files are gone")

	require.NoError(t, tree.Close())
	assert.NoDirExists(t, tree.root)
	assert.NoFileExists(t, hookLog)
	assert.Equal(t, before, snapshot(t, dir))
}

// snapshot reads every file of the repository, .git included.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	content := map[string]string{}
	for _, file := range files(t, dir) {
		data, err := os.ReadFile(filepath.Join(dir, file))
		require.NoError(t, err)
		content[file] = string(data)
	}
	return content
}

// Git sets GIT_DIR and GIT_INDEX_FILE for the hooks it runs.
func TestTree_InsideAHook(t *testing.T) {
	dir := mainLineRepo(t)
	commits, err := MainLine(dir, 1)
	require.NoError(t, err)
	index := filepath.Join(dir, ".git", "index")
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_INDEX_FILE", index)
	before, err := os.ReadFile(index)
	require.NoError(t, err)

	tree, err := NewTree(dir)
	require.NoError(t, err)
	defer tree.Close()
	require.NoError(t, tree.CheckOut(commits[0].Hash))
	assert.FileExists(t, filepath.Join(tree.Dir(), "z.go"))
	after, err := os.ReadFile(index)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}
