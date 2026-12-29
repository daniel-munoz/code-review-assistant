package java

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

func parseFixture(t *testing.T, name string) *parser.FileMetrics {
	t.Helper()
	metrics, err := NewParser(1).ParseFile(filepath.Join("..", "..", "..", "testdata", "java", name))
	require.NoError(t, err)
	return metrics
}

func parseSource(t *testing.T, source string) *parser.FileMetrics {
	t.Helper()
	path := filepath.Join(t.TempDir(), "A.java")
	require.NoError(t, os.WriteFile(path, []byte(source), 0o644))
	metrics, err := NewParser(1).ParseFile(path)
	require.NoError(t, err)
	return metrics
}

func names(metrics *parser.FileMetrics) []string {
	var all []string
	for _, fn := range metrics.Functions {
		all = append(all, fn.FullName())
	}
	return all
}

func TestParseFile_RejectsOtherFiles(t *testing.T) {
	_, err := NewParser(1).ParseFile("Main.kt")
	assert.ErrorContains(t, err, "not a Java file")
}

func TestParseFile_Sample(t *testing.T) {
	metrics := parseFixture(t, "Sample.java")

	assert.Equal(t, "com.example.sample", metrics.PackageName)
	assert.Equal(t, "java", metrics.Language)
	assert.Equal(t, []string{"java.util.*", "com.example.util.Strings.pad"}, metrics.Imports)
	assert.Equal(t, 4, metrics.CommentLines)
	assert.Equal(t, metrics.TotalLines, metrics.CodeLines+metrics.CommentLines+metrics.BlankLines)
	assert.Equal(t, []string{
		"Sample.Sample", "Sample.add", "Sample.log",
		"Store.save", "Store.isEmpty",
		"Level.weight", "Level.Level", "Level.weight",
		"Point.Point", "Point.length",
	}, names(metrics))

	constructor := metrics.Functions[0]
	assert.Equal(t, 1, constructor.Parameters)
	assert.Equal(t, 0, constructor.ReturnValues)

	add := metrics.Functions[1]
	assert.Equal(t, 18, add.StartLine)
	assert.Equal(t, 20, add.EndLine)
	assert.Equal(t, 3, add.Lines)
	assert.Equal(t, 2, add.Parameters)
	assert.Equal(t, 1, add.ReturnValues)
	assert.Equal(t, 1, add.Complexity)

	log := metrics.Functions[2]
	assert.Equal(t, 2, log.Parameters)
	assert.Equal(t, 0, log.ReturnValues, "void returns nothing")

	point := metrics.Functions[8]
	assert.Equal(t, 2, point.Parameters, "a compact constructor takes the components of the record")
	assert.Equal(t, 2, point.Complexity)
}

func TestParseFile_Complexity(t *testing.T) {
	metrics := parseFixture(t, "Complex.java")
	require.Len(t, metrics.Functions, 3)
	assert.Equal(t, 9, metrics.Functions[0].Complexity, "branches")
	assert.Equal(t, 3, metrics.Functions[1].Complexity, "oldSwitch")
	assert.Equal(t, 4, metrics.Functions[2].Complexity, "newSwitch")
}

func TestParseFile_TopLevelMethod(t *testing.T) {
	metrics := parseSource(t, "void main() {\n    IO.println(\"hi\");\n}\n")
	require.Len(t, metrics.Functions, 1)
	assert.Equal(t, "main", metrics.Functions[0].FullName())
	assert.Empty(t, metrics.PackageName)
}

// The grammar doesn't know this Java 25 syntax. Everything else in the file
// must still be reported.
func TestParseFile_SyntaxTheGrammarDoesNotKnow(t *testing.T) {
	metrics := parseFixture(t, "NewSyntax.java")

	assert.Equal(t, []string{"java.sql.*"}, metrics.Imports)
	require.Equal(t, []string{"NewSyntax.before", "NewSyntax.NewSyntax", "NewSyntax.log", "NewSyntax.after", "Neighbor.untouched"}, names(metrics))
	assert.Equal(t, 2, metrics.Functions[1].Complexity, "the constructor")
	assert.Equal(t, 2, metrics.Functions[2].Parameters, "annotated varargs")
	assert.Equal(t, 1, metrics.Functions[3].Parameters)
	assert.Equal(t, 2, metrics.Functions[3].Complexity)
}

func TestParseFile_MethodsInsideASyntaxError(t *testing.T) {
	metrics := parseSource(t, `package a;
class A {
    int first() { return 1; }
    int broken( { return ; 
    int second(int x) { return x; }
}
class B {
    int third() { return 1; }
}
`)
	assert.Subset(t, names(metrics), []string{"A.first", "B.third"})
}

func TestCountParameters_IgnoresNestedCommas(t *testing.T) {
	metrics := parseSource(t, "class A {\n void f(Map<String, List<Integer>> m, @A({1, 2}) int x, Object @B ... rest) {}\n void g(Object @B ... rest) {}\n}\n")
	require.Len(t, metrics.Functions, 2)
	assert.Equal(t, 3, metrics.Functions[0].Parameters)
	assert.Equal(t, 1, metrics.Functions[1].Parameters)
}

// Half-written code must never stop the analysis.
func TestParseFile_CodeCutOffAnywhere(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "java", "Sample.java"))
	require.NoError(t, err)
	p := NewParser(1)
	for end := range source {
		for _, part := range [][]byte{source[:end], source[end:]} {
			tree := parseTree(p.language, part)
			walkMethods(tree.RootNode(), part, "", func(node *sitter.Node, typeName string) {
				newFunction(node, part, typeName)
			})
			tree.Close()
		}
	}
}
