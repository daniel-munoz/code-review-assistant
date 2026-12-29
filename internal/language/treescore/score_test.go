package treescore_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/language"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/golang"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/java"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/javascript"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/kotlin"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/python"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

func parse(t *testing.T, lang, file, code string) *parser.FunctionMetrics {
	t.Helper()
	path := filepath.Join(t.TempDir(), file)
	require.NoError(t, os.WriteFile(path, []byte(code), 0o644))
	provider, ok := language.Get(lang)
	require.True(t, ok, lang)
	metrics, err := provider.Parser(1).ParseFile(path)
	require.NoError(t, err)
	require.NotEmpty(t, metrics.Functions)
	require.NotNil(t, metrics.Functions[0].Maintainability)
	return metrics.Functions[0]
}

func volume(t *testing.T, lang, file, code string) float64 {
	t.Helper()
	return parse(t, lang, file, code).HalsteadVolume
}

// The volume is tokens * log2(different tokens), counted by hand.
func TestVolume(t *testing.T) {
	tests := []struct {
		name, lang, file, code string
		want                   float64
	}{
		// def add ( a , b : return a + b: 11, of which 9 differ
		{"python", "python", "a.py", "def add(a, b):\n    return a + b\n", 34.9},
		// function add ( a , b { return a + b: 11, of which 9 differ
		{"javascript", "javascript", "a.js", "function add(a, b) {\n  return a + b\n}\n", 34.9},
		// fun add ( a : Int , b : Int ) : Int { return a + b: 17, of which 11 differ
		{"kotlin", "kotlin", "a.kt", "fun add(a: Int, b: Int): Int {\n    return a + b\n}\n", 58.8},
		// int add ( int a , int b { return a + b ;: 14, of which 10 differ
		{"java", "java", "A.java", "class A {\n  int add(int a, int b) {\n    return a + b;\n  }\n}\n", 46.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, volume(t, tt.lang, tt.file, tt.code), 1e-9)
		})
	}
}

func TestVolume_StringIsOneToken(t *testing.T) {
	tests := []struct{ name, lang, file, string, number string }{
		{"python", "python", "a.py", "def f():\n    return 'a\\n b'\n", "def f():\n    return 1\n"},
		{"javascript", "javascript", "a.js", "function f() { return 'a\\n b' }", "function f() { return 1 }"},
		{"template", "javascript", "a.js", "function f() { return `a b` }", "function f() { return 1 }"},
		{"regex", "javascript", "a.js", "function f() { return /a b/g }", "function f() { return 1 }"},
		{"kotlin", "kotlin", "a.kt", "fun f() { return \"a b\" }", "fun f() { return 1 }"},
		{"kotlin character", "kotlin", "a.kt", "fun f() { return 'a' }", "fun f() { return 1 }"},
		{"java", "java", "A.java", "class A { Object f() { return \"a\\n b\"; } }", "class A { Object f() { return 1; } }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, volume(t, tt.lang, tt.file, tt.number), volume(t, tt.lang, tt.file, tt.string), 1e-9)
		})
	}
}

func TestVolume_CodeInStringsCounts(t *testing.T) {
	tests := []struct{ name, lang, file, plain, code string }{
		{"python", "python", "a.py", "def f(a):\n    return 'x'\n", "def f(a):\n    return f'x {a + 1}'\n"},
		{"javascript", "javascript", "a.js", "function f(a) { return `x` }", "function f(a) { return `x ${a + 1}` }"},
		{"kotlin", "kotlin", "a.kt", "fun f(a: Int) { return \"x\" }", "fun f(a: Int) { return \"x ${a + 1}\" }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Greater(t, volume(t, tt.lang, tt.file, tt.code), volume(t, tt.lang, tt.file, tt.plain))
		})
	}
}

// The same long function gets about the same score in every language, and
// comments inside raise it, but documentation doesn't change it.
func TestMaintainability_Languages(t *testing.T) {
	line := func(text string) string { return strings.Repeat(text, 60) }
	tests := []struct{ lang, file, start, body, end, comment, documentation string }{
		{"go", "a.go", "func f(a int) int {\n", line("\ta = g(a, 1)\n"), "\treturn a\n}\n", "\t// Why\n\t/* it\n\tdoes */\n", ""},
		{"python", "a.py", "def f(a):\n", line("    a = g(a, 1)\n"), "    return a\n", "    # Why\n    # it\n    # does\n",
			"    \"\"\"It has\n\n    documentation.\n    \"\"\"\n"},
		{"javascript", "a.ts", "function f(a) {\n", line("  a = g(a, 1)\n"), "  return a\n}\n", "  // Why\n  /* it\n  does */\n", ""},
		{"kotlin", "a.kt", "fun f(a: Int): Int {\n", line("    a = g(a, 1)\n"), "    return a\n}\n", "    // Why\n    /* it\n    does */\n", ""},
		{"java", "A.java", "class A {\nint f(int a) {\n", line("    a = g(a, 1);\n"), "    return a;\n}\n}\n", "    // Why\n    /* it\n    does */\n", ""},
	}
	scores := map[string]float64{}
	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			score := func(inside string) float64 {
				head := ""
				if tt.lang == "go" {
					head = "package a\n\n"
				}
				return *parse(t, tt.lang, tt.file, head+tt.start+inside+tt.body+tt.end).Maintainability
			}
			plain := score("")
			scores[tt.lang] = plain
			assert.Less(t, plain, 85.0, "far enough below 100 to compare")
			assert.Greater(t, score(tt.comment), plain+10)
			assert.InDelta(t, plain, score(tt.documentation), 1e-9)
		})
	}
	for lang, score := range scores {
		assert.InDelta(t, scores["go"], score, 3, lang)
	}
}

func TestMaintainability_AbstractMethod(t *testing.T) {
	assert.InDelta(t, 100, *parse(t, "java", "A.java", "interface A { int f(int a); }").Maintainability, 1e-9)
}
