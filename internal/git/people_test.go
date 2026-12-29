package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func signed(name, email string, day int) Signature {
	return Signature{Name: name, Email: email, Time: historyStart.AddDate(0, 0, day)}
}

func TestPeople_JoinsTheIdentitiesOfOnePerson(t *testing.T) {
	for name, tc := range map[string]struct {
		a, b Signature
		same bool
	}{
		"the same address in another case": {signed("Ana", "ana@example.com", 0), signed("ana n", "Ana@Example.com", 1), true},
		"the same full name":               {signed("Ana Núñez", "a@home", 0), signed("ana  núñez", "a@work", 1), true},
		"both private GitHub addresses":    {signed("ana", "ana@users.noreply.github.com", 0), signed("Ana N", "123+Ana@users.noreply.github.com", 1), true},
		"a single word as the name":        {signed("root", "a@home", 0), signed("root", "b@home", 1), false},
		"nothing in common":                {signed("Ana Núñez", "a@home", 0), signed("Luis Vega", "l@home", 1), false},
		"no address":                       {signed("Ana", "", 0), signed("Luis", "", 1), false},
		"the same word without addresses":  {signed("Ana", "", 0), signed("Ana", "", 1), true},
	} {
		t.Run(name, func(t *testing.T) {
			people := NewPeople([]Signature{tc.a, tc.b}, false)
			a, b := people.Of(tc.a.Name, tc.a.Email), people.Of(tc.b.Name, tc.b.Email)
			assert.Equal(t, tc.same, a == b)
		})
	}
}

// Two identities can be the same person only because of a third one.
func TestPeople_JoinsThroughAThirdIdentity(t *testing.T) {
	people := NewPeople([]Signature{
		signed("ana", "ana@home", 0), signed("Ana Núñez", "ana@work", 1), signed("Ana Núñez", "ana@home", 2),
	}, false)
	assert.Same(t, people.Of("ana", "ana@home"), people.Of("Ana Núñez", "ana@work"))
}

func TestPeople_Names(t *testing.T) {
	signatures := []Signature{
		signed("Ana Núñez", "ana@home", 9), signed("Luis", "luis@home", 3), signed("ana", "ana@home", 0), signed("Luis", "other@home", 5),
	}
	people := NewPeople(signatures, false)
	assert.Equal(t, "Ana Núñez", people.Of("ana", "ana@home").Name, "the latest name")
	assert.Equal(t, "Luis", people.Of("Luis", "luis@home").Name)
	assert.Equal(t, "Luis (2)", people.Of("Luis", "other@home").Name, "two people with one name stay apart")

	people = NewPeople(signatures, true)
	assert.Equal(t, "Author 1", people.Of("Ana Núñez", "ana@home").Name, "by first commit")
	assert.Equal(t, "Author 2", people.Of("Luis", "luis@home").Name)
	assert.Equal(t, "Author 3", people.Of("Luis", "other@home").Name)
	assert.Equal(t, "Author 4", people.Of("Eva", "eva@submodule").Name, "nobody shows up with a real name")
	assert.Equal(t, "Author 4", people.Of("Eva", "eva@submodule").Name)

	later := NewPeople(append([]Signature{signed("Mei", "mei@home", 20)}, signatures...), true)
	assert.Equal(t, "Author 2", later.Of("Luis", "luis@home").Name, "new people don't change the numbers")
}

// commitSigned commits everything in dir as the given person.
func commitSigned(t *testing.T, dir, name, email string, day int) {
	t.Helper()
	date := historyStart.AddDate(0, 0, day).Format(time.RFC3339)
	gitT(t, dir, "add", "-A")
	cmd := exec.Command("git", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "commit")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+name, "GIT_AUTHOR_EMAIL="+email, "GIT_COMMITTER_NAME=C", "GIT_COMMITTER_EMAIL=c@example.com",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestReadSignatures(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "1\n")
	commitSigned(t, dir, "Ana", "ana@home", 0)
	writeFile(t, dir, "sub/b.go", "1\n")
	commitSigned(t, dir, "Luis | Vega", "luis@home", 1)
	writeFile(t, dir, ".mailmap", "Ana Núñez <ana@work> <ana@home>\n")

	signatures, err := ReadSignatures(filepath.Join(dir, "sub"))
	require.NoError(t, err)
	require.Len(t, signatures, 2, "of the whole repository")
	assert.Equal(t, "Luis | Vega", signatures[0].Name)
	assert.Equal(t, "Ana Núñez", signatures[1].Name)
	assert.Equal(t, "ana@work", signatures[1].Email)
	assert.True(t, historyStart.Equal(signatures[1].Time))

	signatures, err = ReadSignatures(historyRepo(t))
	require.NoError(t, err, "a repository without commits")
	assert.Empty(t, signatures)
	_, err = ReadSignatures(t.TempDir())
	assert.ErrorIs(t, err, ErrNotARepo)
}

func TestReadHistory_ByCommit(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "1\n2\n3\n4\n5\n6\n")
	commitSigned(t, dir, "Ana", "ana@home", 0)
	require.NoError(t, os.Rename(filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")))
	commitSigned(t, dir, "Eva", "eva@home", 1)
	writeFile(t, dir, "b.go", "x\n2\n3\n4\n5\n6\n7\n")
	commitSigned(t, dir, "Luis", "luis@home", 2)

	h, err := ReadHistory(dir, HistoryOptions{ByCommit: true})
	require.NoError(t, err)
	require.Len(t, h.ByCommit, 3)
	assert.Equal(t, "Luis", h.ByCommit[0].Name)
	assert.Equal(t, "luis@home", h.ByCommit[0].Email)
	assert.True(t, historyStart.AddDate(0, 0, 2).Equal(h.ByCommit[0].Time))
	assert.Equal(t, map[string]FileChanges{"b.go": {Commits: 1, Added: 2, Removed: 1}}, h.ByCommit[0].Files)
	assert.Equal(t, map[string]FileChanges{"b.go": {Commits: 1, Added: 6}}, h.ByCommit[2].Files, "under the name of today")

	h, err = ReadHistory(dir, HistoryOptions{})
	require.NoError(t, err)
	assert.Nil(t, h.ByCommit)
}

func TestBlame_HasTheAddress(t *testing.T) {
	dir := historyRepo(t)
	writeFile(t, dir, "a.go", "1\n")
	commitSigned(t, dir, "Ana", "ana@home", 0)
	blamer, err := NewBlamer(dir)
	require.NoError(t, err)
	lines, err := blamer.Blame(filepath.Join(dir, "a.go"), []byte("1\n2\n"), nil)
	require.NoError(t, err)
	byLine := map[int]string{}
	for _, l := range lines {
		byLine[l.Start] = l.Commit.Email
	}
	assert.Equal(t, map[int]string{1: "ana@home", 2: ""}, byLine)
}
