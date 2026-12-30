package reporter

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleGraph has a cycle between a and b, and one package of each other kind.
func sampleGraph() *dependencies.Graph {
	b := dependencies.NewGraphBuilder(map[dependencies.Link]bool{{From: "m/a", To: "m/b"}: true, {From: "m/b", To: "m/a"}: true})
	b.AddImport("m/a", "m/b", dependencies.KindInternal)
	b.AddImport("m/b", "m/a", dependencies.KindInternal)
	b.AddImport("m/c", "m/a", dependencies.KindInternal)
	b.AddImport("m/a", "fmt", dependencies.KindStdlib)
	b.AddImport("m/a", "x.com/lib", dependencies.KindExternal)
	return b.Build()
}

func TestDependencyGraphDOT(t *testing.T) {
	assert.Equal(t, `digraph dependencies {
  rankdir=LR;
  node [shape=box, style="rounded,filled", fontname="Helvetica"];
  edge [color="#6b7280"];
  "m/a" [label="a", tooltip="m/a", color="#10b981", fillcolor="#d1fae5"];
  "m/b" [label="b", tooltip="m/b", color="#10b981", fillcolor="#d1fae5"];
  "m/c" [label="c", tooltip="m/c", color="#10b981", fillcolor="#d1fae5"];
  "m/a" -> "m/b" [color="#ef4444", penwidth=2];
  "m/b" -> "m/a" [color="#ef4444", penwidth=2];
  "m/c" -> "m/a";
}
`, dependencyGraphDOT(sampleGraph().Filter([]string{dependencies.KindInternal})))
}

func TestDependencyGraphDOT_EscapesNames(t *testing.T) {
	b := dependencies.NewGraphBuilder(nil)
	b.AddPackage("we\"ird\\N\nname")
	assert.Contains(t, dependencyGraphDOT(b.Build()), `"we\"ird\\N name" [label="we\"ird\\N name"`)
}

func TestDepGraphReporter_NoGraph(t *testing.T) {
	out := filepath.Join(t.TempDir(), "graph.dot")
	r, err := NewReporter(&config.OutputConfig{DepGraphFormat: "dot", OutputFile: out})
	require.NoError(t, err)
	err = r.Report(&analyzer.AnalysisResult{}, nil)
	require.ErrorContains(t, err, "dependency graph")
	assert.NoFileExists(t, out)
	assert.Equal(t, problem.NoGraph, problem.All(err)[0].Code)
	assert.Contains(t, problem.Line(err), "see the warnings above")
}

// fakeGraphviz puts a dot command with the given script on an empty PATH.
func fakeGraphviz(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dot"), []byte("#!/bin/sh\n"+script), 0o755))
	t.Setenv("PATH", dir)
}

func TestDepGraphReporter_SVGComesFromGraphviz(t *testing.T) {
	fakeGraphviz(t, `echo "args $*"; while read -r line; do echo "$line"; done`)
	r, err := newDepGraphReporter(&config.OutputConfig{DepGraphFormat: "svg", DepGraphTypes: []string{"internal"}})
	require.NoError(t, err)
	var buf bytes.Buffer
	r.output = &buf
	require.NoError(t, r.Report(&analyzer.AnalysisResult{Dependencies: &analyzer.DependencyReport{Graph: sampleGraph()}}, nil))
	assert.True(t, strings.HasPrefix(buf.String(), "args -Tsvg\ndigraph dependencies {"), buf.String())
}

func TestDepGraphReporter_GraphvizFailure(t *testing.T) {
	fakeGraphviz(t, "echo 'syntax error' >&2; exit 1")
	r, err := newDepGraphReporter(&config.OutputConfig{DepGraphFormat: "svg"})
	require.NoError(t, err)
	err = r.Report(&analyzer.AnalysisResult{Dependencies: &analyzer.DependencyReport{Graph: sampleGraph()}}, nil)
	assert.ErrorContains(t, err, "syntax error")
}

func TestHTMLReporter_GraphControls(t *testing.T) {
	result := dashboardResult()
	result.Dependencies.Graph = sampleGraph()
	html := renderDashboard(t, result, nil, false)

	assert.Contains(t, openingTag(t, html, `id="graph-controls"`), " hidden", "useless until the graph is drawn")
	assert.Contains(t, openingTag(t, html, `value="internal"`), " checked")
	for _, kind := range []string{"external", "stdlib"} {
		assert.NotContains(t, openingTag(t, html, `value="`+kind+`"`), "checked")
	}
	for _, label := range []string{"Internal (3)", "External (1)", "Standard library (1)"} {
		assert.Contains(t, html, label)
	}
}

func TestGraphLogic(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	graph, err := json.Marshal(buildDependencyGraph(sampleGraph()))
	require.NoError(t, err)

	cases := []struct{ name, expr, want string }{
		{"internal only", `visibleGraph(graph, ['internal']).nodes.map(n => n.id)`, `["m/a","m/b","m/c"]`},
		{"edges to hidden packages go too", `visibleGraph(graph, ['internal']).edges.length`, `3`},
		{"two kinds", `visibleGraph(graph, ['internal', 'stdlib']).edges.length`, `4`},
		{"nothing chosen", `visibleGraph(graph, [])`, `{"nodes":[],"edges":[]}`},
		{"connections", `connections(graph.edges, 'm/a')`,
			`{"near":["m/a","external:x.com/lib","m/b","stdlib:fmt","m/c"],"imports":3,"importedBy":2}`},
		{"no connections", `connections([], 'm/a')`, `{"near":["m/a"],"imports":0,"importedBy":0}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(node, "-")
			cmd.Stdin = strings.NewReader(htmlGraphJS + "\nconst graph = " + string(graph) +
				";\nconsole.log(JSON.stringify(" + c.expr + ", (k, v) => v instanceof Set ? [...v] : v));")
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			assert.Equal(t, c.want, strings.TrimSpace(string(out)))
		})
	}
}
