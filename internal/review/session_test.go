package review

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

func issue(kind, file, function string, line int) *analyzer.Issue {
	return &analyzer.Issue{Type: kind, File: file, Function: function, Line: line, Severity: "info"}
}

// entryOf identifies issues without reading files: Message stands for the code.
func entryOf(i *analyzer.Issue) ignore.Entry {
	return ignore.Entry{Type: i.Type, File: i.File, Function: i.Function, Code: i.Message}
}

func four() *session {
	return newSession([]*analyzer.Issue{
		issue("a", "x.go", "F", 1), issue("a", "x.go", "G", 10), issue("b", "y.go", "H", 5), issue("c", "", "", 0),
	}, entryOf)
}

func TestSession_Navigation(t *testing.T) {
	s := four()
	assert.Equal(t, 1, s.number())
	assert.Equal(t, 4, s.total())

	s.mark(skipped)
	require.True(t, s.next())
	assert.Equal(t, 2, s.number())

	require.NoError(t, s.goTo(4))
	s.mark(skipped)
	require.True(t, s.next(), "goes back to what a jump left out")
	assert.Equal(t, 2, s.number())
	s.mark(ignored)
	require.True(t, s.next())
	assert.Equal(t, 3, s.number())
	s.mark(fixed)
	assert.False(t, s.next())
	assert.Equal(t, counts{fixed: 1, skipped: 2, ignored: 1}, s.counts())

	require.NoError(t, s.goTo(1), "handled issues can be seen again")
	assert.Equal(t, skipped, s.current().state)
	for _, n := range []int{0, 5, -1} {
		assert.Error(t, s.goTo(n))
	}
	assert.Equal(t, 1, s.number(), "a wrong number doesn't move")
}

func TestSession_Update(t *testing.T) {
	seen := func(files ...string) func(string) bool {
		return func(file string) bool {
			for _, f := range files {
				if f == file {
					return true
				}
			}
			return false
		}
	}
	all := seen("x.go", "y.go")
	tests := map[string]struct {
		now       []*analyzer.Issue
		analyzed  func(string) bool
		gone      bool
		added     int
		wantCount counts
		wantLine  int // Of issue 2
	}{
		"fixed, and the next one moved": {
			now:  []*analyzer.Issue{issue("a", "x.go", "G", 7), issue("b", "y.go", "H", 5), issue("c", "", "", 0)},
			gone: true, analyzed: all, wantCount: counts{fixed: 1, pending: 3}, wantLine: 7,
		},
		"still there, in a renamed function": {
			now:  []*analyzer.Issue{issue("a", "x.go", "F2", 1), issue("a", "x.go", "G", 10), issue("b", "y.go", "H", 5), issue("c", "", "", 0)},
			gone: false, analyzed: all, wantCount: counts{pending: 4}, wantLine: 10,
		},
		"fixed several, and added one": {
			now:  []*analyzer.Issue{issue("new", "x.go", "F", 1), issue("b", "y.go", "H", 5)},
			gone: true, analyzed: all, added: 1, wantCount: counts{fixed: 3, pending: 2}, wantLine: 10,
		},
		"another package's issue is not the same one": {
			now: []*analyzer.Issue{issue("a", "x.go", "F", 1), issue("a", "x.go", "G", 10), issue("b", "y.go", "H", 5),
				{Type: "c", Message: "other"}},
			analyzed: all, added: 1, wantCount: counts{fixed: 1, pending: 4}, wantLine: 10,
		},
		"a file that doesn't parse any more": {
			now:      []*analyzer.Issue{issue("b", "y.go", "H", 5), issue("c", "", "", 0)},
			analyzed: seen("y.go"), wantCount: counts{pending: 4}, wantLine: 10,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := four()
			added := s.update(tt.now, entryOf, tt.analyzed)
			assert.Equal(t, tt.gone, s.current().state == fixed)
			assert.Equal(t, tt.added, added)
			assert.Equal(t, tt.wantCount, s.counts())
			assert.Equal(t, 1, s.number(), "numbers don't change")
			assert.Equal(t, tt.wantLine, s.items[1].issue.Line)
		})
	}
}

// Changing one of two numbers in a function doesn't make either look fixed.
func TestSession_UpdateChangedLine(t *testing.T) {
	number := func(code string, line int) *analyzer.Issue {
		return &analyzer.Issue{Type: "magic_number", File: "x.go", Function: "F", Line: line, Message: code}
	}
	always := func(string) bool { return true }
	s := newSession([]*analyzer.Issue{number("42", 1), number("43", 2)}, entryOf)
	s.update([]*analyzer.Issue{number("44", 1), number("43", 2)}, entryOf, always)
	assert.Equal(t, counts{pending: 2}, s.counts())
	assert.Equal(t, "44", s.current().issue.Message)

	s.update([]*analyzer.Issue{number("43", 1)}, entryOf, always)
	assert.Equal(t, fixed, s.current().state)
	assert.Equal(t, counts{fixed: 1, pending: 1}, s.counts())
}
