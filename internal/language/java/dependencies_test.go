package java

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

func depsFixtures(t *testing.T) []*parser.FileMetrics {
	t.Helper()
	return []*parser.FileMetrics{
		parseFixture(t, "deps/Alpha.java"), parseFixture(t, "deps/Beta.java"), parseFixture(t, "deps/Gamma.java"),
	}
}

func TestDependencies_Imports(t *testing.T) {
	deps, err := (&JavaLanguage{}).DependencyAnalyzer(".")
	require.NoError(t, err)
	packages, err := deps.Analyze(depsFixtures(t))
	require.NoError(t, err)

	require.Len(t, packages, 3)
	alpha, beta, gamma := packages[0], packages[1], packages[2]
	assert.Equal(t, []string{"java.util.*", "org.w3c.dom.Node"}, alpha.StdlibImports)
	assert.Equal(t, []string{"com.example.beta.Beta"}, alpha.InternalImports)
	assert.Equal(t, []string{"com.thirdparty.http.Client"}, alpha.ExternalImports)
	assert.Equal(t, []string{"com.example.alpha.Alpha.Color.RED"}, beta.InternalImports)
	assert.Equal(t, []string{"org.junit.Assert.assertEquals"}, beta.ExternalImports)
	assert.Equal(t, []string{"com.example.alpha.*"}, gamma.InternalImports)
}

func TestDependencies_CyclesAndGraph(t *testing.T) {
	deps, err := (&JavaLanguage{}).DependencyAnalyzer(".")
	require.NoError(t, err)
	files := depsFixtures(t)

	cycles, err := deps.DetectCircularDependencies(files)
	require.NoError(t, err)
	require.Len(t, cycles, 1, "gamma only points into the cycle")
	assert.ElementsMatch(t, []string{"com.example.alpha", "com.example.beta"}, cycles[0].Cycle[:2])

	graph, err := deps.DependencyGraph(files)
	require.NoError(t, err)
	assert.Equal(t, []dependencies.GraphEdge{
		{From: "com.example.alpha", To: "com.example.beta", Cyclic: true},
		{From: "com.example.alpha", To: "external:com.thirdparty.http"},
		{From: "com.example.alpha", To: "stdlib:java.util"},
		{From: "com.example.alpha", To: "stdlib:org.w3c.dom"},
		{From: "com.example.beta", To: "com.example.alpha", Cyclic: true},
		{From: "com.example.beta", To: "external:org.junit"},
		{From: "com.example.gamma", To: "com.example.alpha"},
	}, graph.Edges)
}
