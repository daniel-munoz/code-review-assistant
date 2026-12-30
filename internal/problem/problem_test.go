package problem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func printed(err error) string {
	var b strings.Builder
	Print(&b, err)
	return b.String()
}

func TestPrint(t *testing.T) {
	cause := errors.New("open a.go: denied")
	err := &Error{Code: CantRead, Message: "can't read a.go", Lines: []string{"  1 | x"}, Fix: "try b.go", Cause: cause}
	want := "Error: can't read a.go [CRA-E506]\n    1 | x\n  Fix: try b.go\n  More: " + CantRead.URL() + "\n"

	assert.Equal(t, want, printed(err))
	assert.Equal(t, want, printed(fmt.Errorf("analysis failed: %w", err)), "what is around it is about CRA's code")
	assert.ErrorIs(t, err, cause)
	assert.Equal(t, "Error: interrupted\n", printed(&Error{Message: "interrupted"}))
	assert.Empty(t, printed(nil))
}

func TestPrint_Unexpected(t *testing.T) {
	text := printed(errors.New("boom\nbang"))
	assert.Contains(t, text, "[CRA-E900]\n  Details: boom\n    bang\n  Fix: ")
	assert.Contains(t, text, "--log-file cra.log")
	assert.Contains(t, text, "/issues")
}

type describesItself struct{ error }

func (describesItself) Problem() *Error { return New(ConfigSetting, "of its own", "") }

func TestAll(t *testing.T) {
	a, b := New(BadValue, "a", "fix a"), New(BadValue, "b", "fix b")
	assert.Equal(t, []*Error{a, b}, All(errors.Join(a, nil, fmt.Errorf("in: %w", b))))

	boom := errors.New("boom")
	mixed := All(fmt.Errorf("in: %w", errors.Join(boom, a)))
	require.Len(t, mixed, 2, "none is lost")
	assert.Equal(t, Unexpected, mixed[0].Code)
	assert.Equal(t, boom, mixed[0].Cause)
	assert.Equal(t, a, mixed[1])
	plain := fmt.Errorf("%w: %w", errors.New("outside"), boom)
	require.Len(t, All(plain), 1)
	assert.Contains(t, All(plain)[0].Lines[0], "outside: boom")
	assert.Equal(t, "of its own", All(fmt.Errorf("in: %w", describesItself{errors.New("x")}))[0].Message)
}

func TestWithin(t *testing.T) {
	inner := New(BadPatch, "no diff", "make one").Because(fs.ErrNotExist)
	outer := Within("p.diff", inner)
	assert.EqualError(t, outer, "p.diff: no diff")
	assert.EqualError(t, inner, "no diff", "it stays as it is")
	assert.ErrorIs(t, outer, fs.ErrNotExist)
	assert.Equal(t, "p.diff: no diff; make one", Line(outer))
	assert.Equal(t, "p.diff: boom", Line(Within("p.diff", errors.New("boom"))))
}

func TestClosest(t *testing.T) {
	for _, tt := range []struct {
		name       string
		candidates []string
		want       string
	}{
		{"formt", []string{"quiet", "format"}, "format"},
		{"cvs", []string{"console", "csv"}, "csv"},
		{"JSON", []string{"html", "json"}, "json"},
		{"js", []string{"go"}, ""}, // Two edits, but nothing in common
		{"xml", []string{"html"}, ""},
		{"ruby", []string{"go", "java"}, ""},
		{"", []string{"go"}, ""},
	} {
		assert.Equal(t, tt.want, Closest(tt.name, tt.candidates), tt.name)
	}
	assert.Equal(t, " (did you mean csv?)", DidYouMean("cvs", []string{"csv"}))
	assert.Empty(t, DidYouMean("ruby", []string{"csv"}))
}

func TestOr(t *testing.T) {
	assert.Equal(t, "a, b or c", Or([]string{"a", "b", "c"}))
	assert.Equal(t, "a or b", Or([]string{"a", "b"}))
	assert.Equal(t, "a", Or([]string{"a"}))
	assert.Empty(t, Or(nil))
}

func TestUnwritable_Permission(t *testing.T) {
	dir := t.TempDir()
	denied := &fs.PathError{Op: "open", Path: "x", Err: fs.ErrPermission}

	missing := filepath.Join(dir, "a", "b.json")
	err := Unwritable(missing, "choose another", denied)
	assert.EqualError(t, err, "can't write to "+missing+": permission denied")
	assert.Equal(t, "choose another, or make "+dir+" writable", err.Fix, "the nearest directory that exists")
	assert.Equal(t, "choose another, or make "+dir+" writable", Unwritable(dir, "choose another", denied).Fix)
	assert.Equal(t, "choose another", Unwritable(missing, "choose another", fs.ErrNotExist).Fix)
	assert.Equal(t, "make x readable, or skip it", Unreadable(CantRead, "x", "x", "skip it", denied).Fix)
	assert.Equal(t, "choose another", Unwritable("/not-there/b", "choose another", denied).Fix, "the root directory stays locked")
	t.Setenv("HOME", dir)
	assert.Contains(t, ClosedStorage("~/.cra", denied).Fix, "or make "+dir+" writable")
	assert.Contains(t, ClosedStorage(dir, denied).Fix, "--storage-path, or make "+dir)
}

func TestQuote(t *testing.T) {
	content := []byte("a: 1\r\n\n" + strings.Repeat("é", 200))
	assert.Equal(t, []string{"  1 | a: 1"}, Quote(content, 1))
	assert.Nil(t, Quote(content, 2), "it is empty")
	assert.Equal(t, []string{"  3 | " + strings.Repeat("é", maxQuote) + "…"}, Quote(content, 3))
	assert.Nil(t, Quote(content, 4))
	assert.Nil(t, Quote(nil, 0))
}

func TestYAMLMistakes_Syntax(t *testing.T) {
	for _, tt := range []struct {
		content string
		line    int
		fix     string
	}{
		{"exclude: [\n", 1, "bracket"},
		{"a: 1\nb: [1,\nc: 2\n", 2, "bracket"},
		{"a: 1\n b: 2\n", 2, "indentation"},
		{"a:\n  b: 1\n c: 2\n", 3, "line up"},
		{"a:\n\tb: 1\n", 2, "tabs"},
		{"a: \"x\nb: 2\n", 2, "quote"},
		{"a: b: c\n", 1, "colon in quotes"},
		{"z: 1\na: @x\n", 2, "special character"},
		{"a: 1\nfoo\nb: 1\n", 2, "name: value"},
	} {
		var v any
		err := yaml.Unmarshal([]byte(tt.content), &v)
		require.Error(t, err, tt.content)
		mistakes := YAMLMistakes([]byte(tt.content), err)
		require.Len(t, mistakes, 1, tt.content)
		assert.Equal(t, tt.line, mistakes[0].Line, tt.content)
		assert.Contains(t, mistakes[0].Fix, tt.fix, tt.content)
		assert.Equal(t, "this is not valid YAML", mistakes[0].Text)
	}
}

func TestYAMLMistakes_Types(t *testing.T) {
	var target struct {
		Count int
		Ratio float64
		On    bool
		Names []string
		Part  struct{ X int }
	}
	content := []byte("count: high\nratio: x\non: 3\nnames: a\npart: [1]\nother: 1\ncount: 2\n")
	decode := func(text []byte) []Mistake {
		decoder := yaml.NewDecoder(strings.NewReader(string(text)))
		decoder.KnownFields(true)
		return YAMLMistakes(text, decoder.Decode(&target))
	}
	var got []string
	for _, m := range decode(content[:len(content)-len("count: 2\n")]) {
		got = append(got, fmt.Sprintf("%d: %s", m.Line, m.Text))
	}
	assert.ElementsMatch(t, []string{
		`1: expected a whole number, got "high"`, `2: expected a number, got "x"`, `3: expected true or false, got "3"`,
		`4: expected a list, got "a"`, `5: expected a section, got a list`, `6: unknown field "other"`,
	}, got)
	assert.Contains(t, decode(content)[0].Text+decode(content)[len(decode(content))-1].Text, `"count" is already on line 1`)
}

// Every code has a section in docs/errors.md, where its link leads, and the page
// has no others.
func TestCodes_AreDocumented(t *testing.T) {
	page, err := os.ReadFile("../../docs/errors.md")
	require.NoError(t, err)
	var want, got []string
	for _, code := range Codes {
		want = append(want, string(code))
	}
	for _, match := range regexp.MustCompile(`(?m)^### (.*)$`).FindAllStringSubmatch(string(page), -1) {
		got = append(got, match[1])
	}
	assert.Equal(t, want, got)
	for _, section := range strings.Split(string(page), "\n### ")[1:] {
		assert.Contains(t, section, "\n**Fix:** ", section)
	}
}

// Codes has all the constants.
func TestCodes_AreComplete(t *testing.T) {
	source, err := os.ReadFile("codes.go")
	require.NoError(t, err)
	assert.Len(t, regexp.MustCompile(`= "CRA-E\d+"`).FindAll(source, -1), len(Codes))
}
