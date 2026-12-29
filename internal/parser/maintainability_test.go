package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseGo(t *testing.T, code string) []*FunctionMetrics {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.go")
	require.NoError(t, os.WriteFile(path, []byte("package a\n\n"+code), 0o644))
	file, err := parseGoFile(path)
	require.NoError(t, err)
	return file.Functions
}

func TestParseGoFile_Maintainability(t *testing.T) {
	fn := parseGo(t, "// Add adds.\nfunc Add(a, b int) int {\n\treturn a + b // both\n}\n")[0]
	// Tokens: func Add ( a , b int int { return a + b. That is 13, of which
	// 10 differ: func ( , { return + and Add a b int.
	assert.InDelta(t, 43.2, fn.HalsteadVolume, 1e-9) // 13 * log2(10)
	require.NotNil(t, fn.Maintainability)
	assert.InDelta(t, 100, *fn.Maintainability, 1e-9)
}

func TestParseGoFile_MaintainabilityIgnoresLayout(t *testing.T) {
	fns := parseGo(t, "func A(s []int) string {\n\treturn f(s[0], `x\ny`)\n}\n\nfunc A2(s []int) string { return f(s[0], `x\ny`); }\n")
	// The second one has a semicolon more, which counts since it is written out.
	assert.Less(t, fns[0].HalsteadVolume, fns[1].HalsteadVolume)
	fns = parseGo(t, "func A(x int) {\n\tf(\n\t\tx,\n\t\t1)\n\tg(x)\n}\n\nfunc A(x int) {\n\tf(x, 1)\n\n\tg(x) // same\n}\n")
	assert.InDelta(t, fns[1].HalsteadVolume, fns[0].HalsteadVolume, 1e-9)
}

func TestParseGoFile_MaintainabilityCountsCommentsInside(t *testing.T) {
	body := "\tx := 1\n\tx++\n\tx++\n\tx++\n\tx++\n\tx++\n\tx++\n\tx++\n\tx++\n\tx++\n"
	for range 3 {
		body += body
	}
	score := func(code string) float64 { return *parseGo(t, code)[0].Maintainability }
	plain := score("func A() {\n" + body + "}\n")
	assert.Less(t, plain, 85.0)
	assert.InDelta(t, plain, score("// A is\n// long.\nfunc A() {\n"+body+"}\n"), 1e-9, "a comment above the function")
	assert.Greater(t, score("func A() {\n\t// It\n\t/* is\n\tlong */\n"+body+"}\n"), plain)
}
