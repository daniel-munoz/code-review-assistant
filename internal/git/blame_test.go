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

// commitAs commits everything in dir as the author, on the given day of the
// history, and returns the hash.
func commitAs(t *testing.T, dir, author string, day int) string {
	t.Helper()
	date := historyStart.AddDate(0, 0, day).Format(time.RFC3339)
	gitT(t, dir, "add", "-A")
	cmd := exec.Command("git", "-c", "user.name="+author, "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "commit")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	hash, err := runGit(dir, "rev-parse", "HEAD")
	require.NoError(t, err)
	return strings.TrimSpace(hash)
}

func longLines(from, to int) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		b.WriteString("a line of code with the number " + strings.Repeat("x", i) + "\n")
	}
	return b.String()
}

// blameFile returns the hash behind each line, "" if it isn't committed, for
// the file as it is on disk.
func blameFile(t *testing.T, dir, name string, ranges ...LineRange) map[int]string {
	t.Helper()
	blamer, err := NewBlamer(dir)
	require.NoError(t, err)
	path := filepath.Join(dir, filepath.FromSlash(name))
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	blamed, err := blamer.Blame(path, content, ranges)
	require.NoError(t, err)
	hashes := map[int]string{}
	for _, b := range blamed {
		for line := b.Start; line <= b.End; line++ {
			hashes[line] = b.Commit.Hash
		}
	}
	return hashes
}

func TestReadBlame_Parsing(t *testing.T) {
	first, second := strings.Repeat("a", 40), strings.Repeat("b", 40)
	blamed, err := readBlame(first + ` 7 5 2
author Ana Núñez
author-mail <ana@example.com>
author-time 1767268800
author-tz -0330
committer Someone Else
committer-time 1767300000
committer-tz +0000
summary ` + second + ` 1 1 1
previous ` + second + ` old name.go
filename old name.go
` + second + ` 1 1 1
author Luis
author-time 1767182400
author-tz +0000
summary x
boundary
filename a.go
` + first + ` 9 2 1
filename a.go
0000000000000000000000000000000000000000 3 3 2
author External file (--contents)
author-time 1767182400
author-tz +0000
filename a.go
`)
	require.NoError(t, err)
	require.Len(t, blamed, 4)
	assert.Equal(t, LineRange{Start: 5, End: 6}, blamed[0].LineRange)
	assert.Equal(t, first, blamed[0].Commit.Hash)
	assert.Equal(t, "Ana Núñez", blamed[0].Commit.Author)
	assert.Equal(t, "2026-01-01T08:30:00-03:30", blamed[0].Commit.Time.Format(time.RFC3339), "in the author's time zone")
	assert.Equal(t, "Luis", blamed[1].Commit.Author)
	assert.Same(t, blamed[0].Commit, blamed[2].Commit)
	assert.Equal(t, &BlameCommit{}, blamed[3].Commit, "not committed")

	for _, bad := range []string{"nonsense\n", first + " 1 x 1\nfilename a\n", first + " 1 1 1\nauthor A\nauthor-time x\nfilename a\n"} {
		_, err := readBlame(bad)
		assert.ErrorContains(t, err, "cannot parse git blame output", bad)
	}
}

func TestBlame_CommittedAndUncommittedLines(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "sub/é a.go", "one\ntwo\nthree\n")
	first := commitAs(t, dir, "Ana", 0)
	writeFile(t, dir, "sub/é a.go", "one\nTWO\nthree\n")
	second := commitAs(t, dir, "Luis", 1)
	writeFile(t, dir, "sub/é a.go", "zero\none\nTWO\n   three\n")

	assert.Equal(t, map[int]string{1: "", 2: first, 3: second, 4: first}, blameFile(t, dir, "sub/é a.go"), "indentation doesn't count")
	assert.Equal(t, map[int]string{1: "", 3: second}, blameFile(t, dir, "sub/é a.go", LineRange{Start: 3, End: 3}, LineRange{Start: 1, End: 1}))
}

func TestBlame_FollowsRenamesAndMovedCode(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", longLines(1, 30))
	first := commitAs(t, dir, "Ana", 0)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "pkg"), 0o755))
	require.NoError(t, os.Rename(filepath.Join(dir, "a.go"), filepath.Join(dir, "pkg", "b.go")))
	commitAs(t, dir, "Luis", 1)
	assert.Equal(t, first, blameFile(t, dir, "pkg/b.go")[30], "a renamed file")

	writeFile(t, dir, "pkg/b.go", longLines(1, 15))
	writeFile(t, dir, "c.go", longLines(16, 30))
	commitAs(t, dir, "Luis", 2)
	assert.Equal(t, first, blameFile(t, dir, "c.go")[5], "code moved to another file")
}

func TestBlame_NewFiles(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "one\ntwo\n")
	want := map[int]string{1: "", 2: ""}
	assert.Equal(t, want, blameFile(t, dir, "a.go"), "no commits yet")

	commitAs(t, dir, "Ana", 0)
	writeFile(t, dir, "new.go", "one\ntwo\n")
	assert.Equal(t, want, blameFile(t, dir, "new.go"), "untracked")
	assert.Equal(t, map[int]string{2: ""}, blameFile(t, dir, "new.go", LineRange{Start: 2, End: 2}))
	gitT(t, dir, "add", "new.go")
	assert.Equal(t, want, blameFile(t, dir, "new.go"), "staged")
}

// With --staged, a file can be analyzed whose directory is gone from the disk.
func TestBlame_MissingDirectory(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "pkg/a.go", "one\n")
	hash := commitAs(t, dir, "Ana", 0)
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "pkg")))
	blamer, err := NewBlamer(dir)
	require.NoError(t, err)
	blamed, err := blamer.Blame(filepath.Join(dir, "pkg", "a.go"), []byte("one\n"), nil)
	require.NoError(t, err)
	assert.Equal(t, hash, blamed[0].Commit.Hash)
}

func TestBlame_ShallowClone(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "one\ntwo\n")
	first := commitAs(t, dir, "Ana", 0)
	writeFile(t, dir, "a.go", "one\nTWO\n")
	second := commitAs(t, dir, "Luis", 1)
	writeFile(t, dir, "a.go", "one\nTWO\nthree\n")
	third := commitAs(t, dir, "Luis", 2)

	cutOff := func(dir string) map[string]bool {
		blamer, err := NewBlamer(dir)
		require.NoError(t, err)
		blamed, err := blamer.Blame(filepath.Join(dir, "a.go"), []byte("one\nTWO\nthree\n"), nil)
		require.NoError(t, err)
		found := map[string]bool{}
		for _, b := range blamed {
			found[b.Commit.Hash] = b.Commit.CutOff
		}
		return found
	}
	assert.Equal(t, map[string]bool{first: false, second: false, third: false}, cutOff(dir), "the first commit is not a cut-off")

	shallow := filepath.Join(t.TempDir(), "shallow")
	gitT(t, dir, "clone", "-q", "--depth=2", "file://"+filepath.ToSlash(dir), shallow)
	assert.Equal(t, map[string]bool{second: true, third: false}, cutOff(shallow))
}

func TestBlame_UserConfigAndMailmap(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, ".mailmap", "Ana Real <test@example.com>\n")
	writeFile(t, dir, "a.go", "one\n")
	hash := commitAs(t, dir, "ana", 0)
	gitT(t, dir, "config", "blame.blankBoundary", "true")
	gitT(t, dir, "config", "blame.date", "relative")
	blamer, err := NewBlamer(dir)
	require.NoError(t, err)
	blamed, err := blamer.Blame(filepath.Join(dir, "a.go"), []byte("one\n"), nil)
	require.NoError(t, err)
	assert.Equal(t, hash, blamed[0].Commit.Hash)
	assert.Equal(t, "Ana Real", blamed[0].Commit.Author)
}

func TestNewBlamer_OutsideRepository(t *testing.T) {
	_, err := NewBlamer(t.TempDir())
	assert.Equal(t, ErrNotARepo, err)
}
