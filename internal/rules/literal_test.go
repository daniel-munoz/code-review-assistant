package rules

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRequiredLiterals(t *testing.T) {
	tests := []struct {
		pattern string
		want    []literal
	}{
		{`console\.log\(`, []literal{{text: "console.log("}}},
		{`\b(TODO|FIXME)\b:?\s*(.*)$`, []literal{{text: "TODO"}, {text: "FIXME"}}},
		{`(?m)^\s*//\s*nolint`, []literal{{text: "nolint"}}},
		{`(?i)password\s*=`, []literal{{text: "password", fold: true}}},
		{`(abc)+x?`, []literal{{text: "abc"}}},
		{`(abc){2,}`, []literal{{text: "abc"}}},
		{`(abc)*`, nil},
		{`(abc){0,2}`, nil},
		{`abc|\d+`, nil},
		{`\d+`, nil},
		{`(?i)señor`, nil},
		{`\x{FFFD}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			assert.Equal(t, tt.want, requiredLiterals(regexp.MustCompile(tt.pattern)))
		})
	}
}

// Skipping a file must never lose a match.
func TestCouldMatch_NeverHidesAMatch(t *testing.T) {
	patterns := []string{
		`TODO|FIXME`, `TODO|TOFU`, `(?i)task`, `(?i)k`, `[Kk]elvin`, `(?i:s)afe`, `a(b|c)?d`, `(ab|cd)+e`, `x{3}`,
		`(?i)(foo|bar)baz`, `señor`, `\x{FFFD}`, `^$|end`, `(a|)b`, `[^a]bc`,
	}
	texts := []string{
		"", "TODO", "TOFU", "FIXME", "TASK", "task", "TA\u017FK", "tas\u212A", "\u212Aelvin", "Kelvin", "SAFE", "safe", "\u017Fafe",
		"ad", "abd", "acd", "ababe", "cde", "xxx", "xx", "FooBAZ", "barbaz", "señor", "\xff", "end", "b", "xbc", "abc",
	}
	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		literals := requiredLiterals(re)
		for _, text := range texts {
			if re.MatchString(text) {
				assert.True(t, newContent([]byte(text)).couldMatch(literals), "%q in %q", pattern, text)
			}
		}
	}
	assert.False(t, newContent([]byte("todo")).couldMatch(requiredLiterals(regexp.MustCompile("TODO"))))
}
