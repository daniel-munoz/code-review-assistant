package ignore

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
)

const code = `package a

func Long(n int) int {
	x := n * 42
	y := n * 42
	return x + y + 43
}
`

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

func open(t *testing.T, target string) *List {
	t.Helper()
	list, err := Open(target)
	require.NoError(t, err)
	return list
}

func function(dir string) *detectors.Issue {
	return &detectors.Issue{Type: "long_function", File: filepath.Join(dir, "a.go"), Line: 3, EndLine: 7, Function: "Long", Message: "too long", Value: 53}
}

func number(dir string, line int) *detectors.Issue {
	return &detectors.Issue{Type: "magic_number", File: filepath.Join(dir, "a.go"), Line: line, Function: "Long", Message: "42"}
}

func TestEntryFor(t *testing.T) {
	dir := project(t, map[string]string{"a.go": code})
	list := open(t, dir)
	at := Origin{Target: dir}

	tests := map[string]struct {
		issue *detectors.Issue
		at    Origin
		want  Entry
	}{
		"function": {function(dir), at, Entry{Type: "long_function", File: "a.go", Function: "Long"}},
		"line":     {number(dir, 6), at, Entry{Type: "magic_number", File: "a.go", Function: "Long", Code: "return x + y + 43"}},
		"file":     {&detectors.Issue{Type: "large_file", File: filepath.Join(dir, "a.go"), Message: "x"}, at, Entry{Type: "large_file", File: "a.go"}},
		"package": {&detectors.Issue{Type: "too_many_imports", Message: "Package a has too many imports"}, at,
			Entry{Type: "too_many_imports", Message: "Package a has too many imports"}},
		"package, in a run over several": {
			&detectors.Issue{Type: "low_comment_ratio", Message: "low", Language: "go", Projects: []string{"api"}}, at,
			Entry{Type: "low_comment_ratio", Message: "low", Language: "go", Project: "api"}},
		"package, in a run over one project": {
			&detectors.Issue{Type: "low_comment_ratio", Message: "low"}, Origin{Target: dir, Project: "api"},
			Entry{Type: "low_comment_ratio", Message: "low", Project: "api"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, list.EntryFor(tt.issue, tt.at))
		})
	}
}

func TestFilter(t *testing.T) {
	dir := project(t, map[string]string{"a.go": code})
	list := open(t, dir)
	at := Origin{Target: dir}
	require.NoError(t, list.Add(list.EntryFor(function(dir), at), list.EntryFor(number(dir, 4), at)))

	// Lines were added above, the signature changed and the function grew
	moved := "package a\n\n// Long is long.\nfunc Long(n, m int) int {\n\tif true {\n\t\tx  :=  n * 42\n\t}\n\treturn 43\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(moved), 0o644))
	longer := function(dir)
	longer.Line, longer.Value = 4, 200
	otherFunction := function(dir)
	otherFunction.Function = "Other"
	otherFile := function(dir)
	otherFile.File = filepath.Join(dir, "b.go")
	otherType := function(dir)
	otherType.Type = "high_complexity"

	issues := []*detectors.Issue{longer, number(dir, 6), number(dir, 8), otherFunction, otherFile, otherType}
	kept, ignored := open(t, dir).Filter(issues, at)
	assert.Equal(t, issues[:2], ignored)
	assert.Equal(t, issues[2:], kept)
}

func TestFilter_WholeTypeAndPackages(t *testing.T) {
	dir := project(t, map[string]string{FileName: `ignore:
  - type: magic_number
  - type: circular_dependency
    message: "Circular dependency detected: a -> b -> c -> a"
  - type: low_comment_ratio
    message: low
    project: api
    language: go
`})
	issues := []*detectors.Issue{
		number(dir, 4),
		{Type: "circular_dependency", Message: "Circular dependency detected: c -> a -> b -> c"}, // Same one, found from c
		{Type: "low_comment_ratio", Message: "low", Language: "go", Projects: []string{"api"}},
		{Type: "circular_dependency", Message: "Circular dependency detected: a -> c -> b -> a"},
		{Type: "low_comment_ratio", Message: "low", Language: "go", Projects: []string{"web"}},
		{Type: "low_comment_ratio", Message: "low", Language: "java", Projects: []string{"api"}},
	}
	kept, ignored := open(t, dir).Filter(issues, Origin{Target: dir})
	assert.Equal(t, issues[:3], ignored)
	assert.Equal(t, issues[3:], kept)

	untagged := []*detectors.Issue{{Type: "low_comment_ratio", Message: "low"}}
	kept, _ = open(t, dir).Filter(untagged, Origin{Target: dir, Project: "api", Language: "go"})
	assert.Empty(t, kept, "a run over one project doesn't tag its issues")
	kept, _ = open(t, dir).Filter(untagged, Origin{Target: dir, Project: "web", Language: "go"})
	assert.Equal(t, untagged, kept)
}

func TestFilter_OtherDirectoryInPlaceOfTheTarget(t *testing.T) {
	dir := project(t, map[string]string{FileName: "ignore:\n  - type: long_function\n    file: a.go\n    function: Long\n"})
	old := project(t, map[string]string{"a.go": code})
	_, ignored := open(t, dir).Filter([]*detectors.Issue{function(old)}, Origin{Target: old})
	assert.Len(t, ignored, 1)
}

func TestOpen_LooksInParentsUpToTheRepository(t *testing.T) {
	dir := project(t, map[string]string{
		FileName:        "ignore: [{type: outside}]",
		"repo/svc/a.go": code,
	})
	repo, svc := filepath.Join(dir, "repo"), filepath.Join(dir, "repo", "svc")

	assert.Equal(t, filepath.Join(resolved(t, svc), FileName), open(t, svc).Path(), "outside git, only the target counts")

	require.NoError(t, exec.Command("git", "init", "-q", repo).Run())
	list := open(t, svc)
	assert.Equal(t, filepath.Join(resolved(t, repo), FileName), list.Path())
	assert.Equal(t, 0, list.Len(), "a file above the repository doesn't count")

	at := Origin{Target: svc}
	assert.Equal(t, "svc/a.go", list.EntryFor(function(svc), at).File)
	require.NoError(t, list.Add(list.EntryFor(function(svc), at)))
	_, ignored := open(t, svc).Filter([]*detectors.Issue{function(svc)}, at)
	assert.Len(t, ignored, 1)
	_, ignored = open(t, repo).Filter([]*detectors.Issue{function(svc)}, Origin{Target: repo})
	assert.Len(t, ignored, 1, "the same file from another target")

	require.NoError(t, os.WriteFile(filepath.Join(svc, FileName), nil, 0o644))
	assert.Equal(t, filepath.Join(resolved(t, svc), FileName), open(t, svc).Path(), "the nearest one counts")
}

func resolved(t *testing.T, dir string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return dir
}

func TestOpen_Invalid(t *testing.T) {
	for name, tt := range map[string]struct{ content, want string }{
		"no type":       {"ignore:\n  - type: a\n  - file: a.go\n", ".cra-ignore:3: an entry needs a type"},
		"unknown field": {"ignore:\n  - type: a\n    line: 3\n", "line"},
		"unknown key":   {"ignored:\n  - type: a\n", "ignored"},
		"not YAML":      {"ignore: [", FileName},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Open(project(t, map[string]string{FileName: tt.content}))
			require.Error(t, err)
			assert.Contains(t, err.Error(), FileName)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestAdd_KeepsWhatIsThere(t *testing.T) {
	added := Entry{Type: "magic_number", File: "a.go", Code: `x := "a: b" # 'c'`}
	for name, content := range map[string]string{
		"empty":            "",
		"only a comment":   "# Ours\n",
		"no entries":       "ignore:\n",
		"entry":            "# Ours\nignore:\n  - type: a # reason\n\n  # Legacy\n  - type: b\n",
		"not indented":     "ignore:\n- type: a\n",
		"no newline":       "ignore:\n    - type: a",
		"Windows newlines": "ignore:\r\n  - type: a\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, map[string]string{FileName: content})
			list := open(t, dir)
			before := list.Len()
			require.NoError(t, list.Add(added))
			require.NoError(t, list.Add(Entry{Type: "last"}))

			data, err := os.ReadFile(filepath.Join(dir, FileName))
			require.NoError(t, err)
			assert.Equal(t, content, string(data[:len(content)]))
			reopened := open(t, dir)
			require.Equal(t, before+2, reopened.Len(), "%s", data)
			assert.Equal(t, added, reopened.entries[before])
			assert.Equal(t, reopened.entries, list.entries)
		})
	}

	t.Run("a list that can't be continued", func(t *testing.T) {
		content := "ignore: [{type: a}]\n"
		dir := project(t, map[string]string{FileName: content})
		list := open(t, dir)
		require.ErrorContains(t, list.Add(added), "one entry per line")
		data, err := os.ReadFile(filepath.Join(dir, FileName))
		require.NoError(t, err)
		assert.Equal(t, content, string(data))
		assert.Equal(t, 1, list.Len())
	})
}

func TestAdd_NewFileAndEditsInBetween(t *testing.T) {
	dir := t.TempDir()
	list := open(t, dir)
	assert.NoFileExists(t, list.Path())
	require.NoError(t, list.Add(Entry{Type: "a"}))
	data, err := os.ReadFile(list.Path())
	require.NoError(t, err)
	assert.Equal(t, header+"ignore:\n  - type: a\n", string(data))

	require.NoError(t, os.WriteFile(list.Path(), []byte("ignore:\n  - type: mine\n"), 0o644))
	require.NoError(t, list.Add(Entry{Type: "b"}))
	assert.Equal(t, []Entry{{Type: "mine"}, {Type: "b"}}, list.entries)
}

func TestNilListIgnoresNothing(t *testing.T) {
	var list *List
	issues := []*detectors.Issue{{Type: "a"}}
	kept, ignored := list.Filter(issues, Origin{})
	assert.Equal(t, issues, kept)
	assert.Empty(t, ignored)
}

// A duplicate is in several places, and which one it is reported at depends on
// the files in the run.
func TestFilter_Duplicates(t *testing.T) {
	dir := project(t, map[string]string{"a.go": code, "b.go": code, "c.go": code})
	at := Origin{Target: dir}
	place := func(name string, line int) detectors.Place {
		return detectors.Place{File: filepath.Join(dir, name), Line: line, EndLine: 7, Function: "Long"}
	}
	duplicate := func(first detectors.Place, others ...detectors.Place) *detectors.Issue {
		return &detectors.Issue{Type: "duplicate_code", File: first.File, Line: first.Line, EndLine: first.EndLine, Function: first.Function, Related: others}
	}
	list := open(t, dir)
	entry := list.EntryFor(duplicate(place("a.go", 4), place("b.go", 4)), at)
	assert.Equal(t, Entry{Type: "duplicate_code", File: "a.go", Function: "Long", Code: "x := n * 42"}, entry)
	require.NoError(t, list.Add(entry))

	covered := []*detectors.Issue{
		duplicate(place("a.go", 4), place("b.go", 4)),
		duplicate(place("b.go", 4), place("a.go", 4)),
		duplicate(place("c.go", 4), place("b.go", 4), place("a.go", 4)),
	}
	others := []*detectors.Issue{
		duplicate(place("b.go", 4), place("c.go", 4)),
		duplicate(place("a.go", 5), place("b.go", 5)),
	}
	kept, ignored := open(t, dir).Filter(append(covered, others...), at)
	assert.Equal(t, covered, ignored)
	assert.Equal(t, others, kept)
}
