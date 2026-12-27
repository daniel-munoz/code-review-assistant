package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// numbered returns lines "l1".."ln", with the given lines replaced.
func numbered(n int, replace map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if r, ok := replace[i]; ok {
			b.WriteString(r + "\n")
			continue
		}
		b.WriteString("l" + string(rune('a'+i-1)) + "\n")
	}
	return b.String()
}

func changedLines(t *testing.T, dir string, spec Spec) *ChangeSet {
	t.Helper()
	cs, err := ChangedFiles(dir, spec)
	require.NoError(t, err)
	require.NoError(t, AddChangedLines(dir, spec, cs))
	return cs
}

func TestParsePatch(t *testing.T) {
	tests := []struct {
		name  string
		patch string
		want  map[string][]LineRange // by path; deleted files are left out
	}{
		{
			"multi-hunk with context",
			"diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n" +
				"@@ -1,3 +1,4 @@ package a\n l1\n+new\n l2\n l3\n@@ -10,2 +11,2 @@\n-old\n+new\n l11\n",
			map[string][]LineRange{"a.go": {{2, 2}, {11, 11}}},
		},
		{
			"deleted lines only",
			"diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -5,2 +4,0 @@\n-x\n-y\n",
			map[string][]LineRange{"a.go": nil},
		},
		{
			"new and deleted files",
			"diff --git a/n.go b/n.go\nnew file mode 100644\n--- /dev/null\n+++ b/n.go\n@@ -0,0 +1,2 @@\n+a\n+b\n" +
				"diff --git a/d.go b/d.go\ndeleted file mode 100644\n--- a/d.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-a\n",
			map[string][]LineRange{"n.go": {{1, 2}}},
		},
		{
			"rename with edit, then pure rename",
			"diff --git a/o.go b/n.go\nsimilarity index 90%\nrename from o.go\nrename to n.go\n--- a/o.go\n+++ b/n.go\n@@ -3 +3 @@\n-a\n+b\n" +
				"diff --git a/p.go b/q.go\nsimilarity index 100%\nrename from p.go\nrename to q.go\n",
			map[string][]LineRange{"n.go": {{3, 3}}, "q.go": nil},
		},
		{
			"content that looks like headers",
			"diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n--- a/x.go\n-b\n+++ b/x.go\n+@@ -1 +1 @@\n",
			map[string][]LineRange{"a.go": {{1, 2}}},
		},
		{
			"quoted name, no newline marker, CRLF headers",
			"diff --git \"a/\\303\\251.go\" \"b/\\303\\251.go\"\r\n--- \"a/\\303\\251.go\"\r\n+++ \"b/\\303\\251.go\"\r\n@@ -1 +1 @@\r\n-a\r\n\\ No newline at end of file\r\n+b\r\n\\ No newline at end of file\r\n",
			map[string][]LineRange{"é.go": {{1, 1}}},
		},
		{
			"no prefix, in a directory called b",
			"diff --git b/a.go b/a.go\nnew file mode 100644\n--- /dev/null\n+++ b/a.go\n@@ -0,0 +1 @@\n+a\n" +
				"diff --git b/c.go b/c.go\n--- b/c.go\n+++ b/c.go\n@@ -1 +1 @@\n-a\n+b\n",
			map[string][]LineRange{"b/a.go": {{1, 1}}, "b/c.go": {{1, 1}}},
		},
		{
			"plain diff -u with timestamps",
			"--- a/a.go\t2026-01-01 00:00:00\n+++ b/a.go\t2026-01-02 00:00:00\n@@ -1 +1 @@\n-a\n+b\n" +
				"--- a/b.go\t2026-01-01 00:00:00\n+++ b/b.go\t2026-01-02 00:00:00\n@@ -2 +2 @@\n-a\n+b\n",
			map[string][]LineRange{"a.go": {{1, 1}}, "b.go": {{2, 2}}},
		},
		{
			"mode change only",
			"diff --git a/run me.py b/run me.py\nold mode 100644\nnew mode 100755\n",
			map[string][]LineRange{"run me.py": nil},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := parsePatch(tt.patch)
			require.NoError(t, err)
			got := map[string][]LineRange{}
			for _, f := range files {
				if !f.deleted {
					got[f.path] = f.added
				}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParsePatch_Errors(t *testing.T) {
	for name, patch := range map[string]string{
		"truncated hunk":       "--- a/a.go\n+++ b/a.go\n@@ -1,3 +1,3 @@\n l1\n",
		"garbage in hunk":      "--- a/a.go\n+++ b/a.go\n@@ -1,3 +1,3 @@\n l1\nwhat\n",
		"hunk without a file":  "@@ -1 +1 @@\n-a\n+b\n",
		"combined merge diff":  "diff --cc a.go\nindex 1,2..3\n--- a/a.go\n+++ b/a.go\n@@@ -1,1 -1,1 +1,1 @@@\n",
		"text without a patch": "hello\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parsePatch(patch)
			assert.Error(t, err)
		})
	}
	files, err := parsePatch("")
	require.NoError(t, err, "an empty diff means nothing changed")
	assert.Empty(t, files)
}

func TestAddChangedLines_Since(t *testing.T) {
	dir := newRepo(t, map[string]string{"a.go": numbered(20, nil), "d.go": numbered(9, nil), "sub/o.go": numbered(20, nil)})
	// The user's git config must not change how the diff is read.
	gitT(t, dir, "config", "diff.noprefix", "true")
	gitT(t, dir, "config", "diff.renames", "false")
	writeFile(t, dir, "a.go", numbered(20, map[int]string{3: "x\ny", 15: "z"}))
	writeFile(t, dir, "d.go", strings.TrimPrefix(numbered(9, nil), "la\n"))
	gitT(t, dir, "mv", "sub/o.go", "sub/n.go")
	writeFile(t, dir, "sub/n.go", numbered(20, map[int]string{7: "x"}))
	writeFile(t, dir, "new.go", "a\nb\n")
	gitT(t, dir, "add", "new.go")

	cs := changedLines(t, dir, Spec{Mode: ModeSince, Ref: "HEAD"})
	assert.Equal(t, map[string]FileLines{
		"a.go":                       {Ranges: []LineRange{{3, 4}, {16, 16}}},
		"d.go":                       {},
		filepath.Join("sub", "n.go"): {Ranges: []LineRange{{7, 7}}},
		"new.go":                     {Ranges: []LineRange{{1, 2}}},
	}, cs.Lines)

	sub := changedLines(t, filepath.Join(dir, "sub"), Spec{Mode: ModeSince, Ref: "HEAD"})
	assert.Equal(t, map[string]FileLines{"n.go": {Ranges: []LineRange{{7, 7}}}}, sub.Lines, "paths are relative to dir")
}

func TestAddChangedLines_StagedUsesWorkingTreeLinesWhenPartiallyStaged(t *testing.T) {
	dir := newRepo(t, map[string]string{"a.go": numbered(20, nil), "b.go": numbered(20, nil)})
	writeFile(t, dir, "a.go", numbered(20, map[int]string{15: "staged"}))
	writeFile(t, dir, "b.go", numbered(20, map[int]string{5: "staged"}))
	gitT(t, dir, "add", "-A")
	writeFile(t, dir, "a.go", "top\n"+numbered(20, map[int]string{15: "staged"}))

	cs := changedLines(t, dir, Spec{Mode: ModeStaged})
	assert.Equal(t, []LineRange{{1, 1}, {16, 16}}, cs.Lines["a.go"].Ranges)
	assert.Equal(t, []LineRange{{5, 5}}, cs.Lines["b.go"].Ranges)
}

func TestAddChangedLines_StagedBeforeFirstCommit(t *testing.T) {
	dir := newRepo(t, map[string]string{"x": "x"})
	gitT(t, dir, "checkout", "-q", "--orphan", "fresh")
	writeFile(t, dir, "a.go", "a\n")
	gitT(t, dir, "add", "a.go")
	writeFile(t, dir, "a.go", "a\nb\n")

	cs := changedLines(t, dir, Spec{Mode: ModeStaged})
	assert.True(t, cs.Lines["a.go"].All, "without a HEAD every line is new")
}

func TestAddChangedLines_FileMarkedBinaryCountsAsWhollyChanged(t *testing.T) {
	dir := newRepo(t, map[string]string{"a.go": "a\n", ".gitattributes": "*.go -diff\n"})
	writeFile(t, dir, "a.go", "b\n")
	cs := changedLines(t, dir, Spec{Mode: ModeSince, Ref: "HEAD"})
	assert.True(t, cs.Lines["a.go"].All, "git shows no lines, so none can be ruled out")
}

func writePatch(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "p.diff")
	require.NoError(t, os.WriteFile(p, []byte(content+"\n"), 0o644))
	return p
}

func TestPatchChanges(t *testing.T) {
	dir := newRepo(t, map[string]string{"a.go": numbered(20, nil), "sub/b.go": numbered(20, nil), "gone.go": "x\n"})
	writeFile(t, dir, "a.go", numbered(20, map[int]string{3: "x"}))
	writeFile(t, dir, "sub/b.go", numbered(20, map[int]string{9: "x"}))
	require.NoError(t, os.Remove(filepath.Join(dir, "gone.go")))
	patch := writePatch(t, gitT(t, dir, "diff"))
	subPatch := writePatch(t, gitT(t, filepath.Join(dir, "sub"), "diff", "--relative"))
	inSub := map[string]FileLines{"b.go": {Ranges: []LineRange{{9, 9}}}}

	cs, err := PatchChanges(dir, patch)
	require.NoError(t, err)
	assert.Equal(t, paths("a.go", "sub/b.go"), cs.Files)
	assert.Equal(t, []LineRange{{3, 3}}, cs.Lines["a.go"].Ranges)

	cs, err = PatchChanges(filepath.Join(dir, "sub"), patch)
	require.NoError(t, err)
	assert.Equal(t, inSub, cs.Lines, "only files under the target")

	cs, err = PatchChanges(filepath.Join(dir, "sub"), subPatch)
	require.NoError(t, err)
	assert.Equal(t, inSub, cs.Lines, "paths may also be relative to the target")
}

// A file name can exist both at the root and in the analyzed subdirectory.
func TestPatchChanges_SameNameAtRootAndTarget(t *testing.T) {
	dir := newRepo(t, map[string]string{"main.go": numbered(9, nil), "sub/main.go": numbered(20, nil)})
	sub := filepath.Join(dir, "sub")
	writeFile(t, dir, "sub/main.go", numbered(20, map[int]string{15: "x"}))
	patch := writePatch(t, gitT(t, sub, "diff", "--relative"))

	cs, err := PatchChanges(sub, patch)
	require.NoError(t, err)
	assert.Equal(t, map[string]FileLines{"main.go": {Ranges: []LineRange{{15, 15}}}}, cs.Lines,
		"the patch only matches the subdirectory's file")

	writeFile(t, dir, "main.go", numbered(20, map[int]string{15: "x"}))
	_, err = PatchChanges(sub, patch)
	assert.ErrorContains(t, err, "ambiguous", "it matches both files, so don't guess")
}

func TestPatchChanges_OutsideGit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "a\r\nb\r\n")
	cs, err := PatchChanges(dir, writePatch(t, "--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n a\n+b"))
	require.NoError(t, err)
	assert.Equal(t, []LineRange{{2, 2}}, cs.Lines["a.go"].Ranges)
}

func TestPatchChanges_Errors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "a\nb\n")

	_, err := PatchChanges(dir, filepath.Join(dir, "missing.diff"))
	assert.ErrorContains(t, err, "--diff-file")

	_, err = PatchChanges(dir, writePatch(t, "--- a/a.go\n+++ b/a.go\n@@ -2 +2 @@\n-b\n+c"))
	assert.ErrorContains(t, err, "a.go:2")
	assert.ErrorContains(t, err, "apply the patch")

	_, err = PatchChanges(dir, writePatch(t, "--- a/a.go\n+++ b/a.go\n@@ -9 +9 @@\n-b\n+c"))
	assert.ErrorContains(t, err, "a.go:9")

	_, err = PatchChanges(dir, writePatch(t, "--- a/z.go\n+++ b/z.go\n@@ -1 +1 @@\n-b\n+c"))
	assert.ErrorContains(t, err, "z.go")
}
