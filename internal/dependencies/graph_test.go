package dependencies

import (
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func labels(g *Graph) map[string]string {
	out := make(map[string]string)
	for _, n := range g.Nodes {
		out[n.ID] = n.Label
	}
	return out
}

func TestGraphBuilder_SortsAndMergesEdges(t *testing.T) {
	b := NewGraphBuilder(nil)
	b.AddImport("b", "a", KindInternal)
	b.AddImport("a", "b", KindInternal)
	b.AddImport("a", "b", KindInternal)
	b.AddImport("a", "a", KindInternal)
	b.AddPackage("alone")
	g := b.Build()

	assert.Equal(t, []GraphEdge{{From: "a", To: "b"}, {From: "b", To: "a"}}, g.Edges)
	require.Len(t, g.Nodes, 3)
	assert.Equal(t, "a", g.Nodes[0].ID)
	assert.Equal(t, "alone", g.Nodes[1].ID)
}

func TestGraphBuilder_SameNameOfAnotherKindIsAnotherNode(t *testing.T) {
	b := NewGraphBuilder(nil)
	b.AddPackage("events") // a directory named like a Node.js module
	b.AddImport("src", "events", KindInternal)
	b.AddImport("src", "events", KindStdlib)
	g := b.Build()

	assert.Equal(t, []GraphEdge{{From: "src", To: "events"}, {From: "src", To: "stdlib:events"}}, g.Edges)
	assert.Len(t, g.Nodes, 3)
}

func TestGraphBuilder_LabelsAreShortAndUnique(t *testing.T) {
	b := NewGraphBuilder(nil)
	for _, name := range []string{"m/x/util", "m/y/util", "m/reporter", "shop.catalog"} {
		b.AddPackage(name)
	}
	for _, name := range []string{"github.com/spf13/cobra", "github.com/russross/blackfriday/v2", "@babel/core"} {
		b.AddImport("m/reporter", name, KindExternal)
	}
	b.AddImport("m/reporter", "net/http", KindStdlib)

	assert.Equal(t, map[string]string{
		"m/x/util":                        "x/util",
		"m/y/util":                        "y/util",
		"m/reporter":                      "reporter",
		"shop.catalog":                    "shop.catalog",
		"external:github.com/spf13/cobra": "cobra",
		"external:github.com/russross/blackfriday/v2": "blackfriday/v2",
		"external:@babel/core":                        "@babel/core",
		"stdlib:net/http":                             "net/http",
	}, labels(b.Build()))
}

func TestCyclicLinks(t *testing.T) {
	links := CyclicLinks(map[string][]string{
		"a": {"b", "c"}, "b": {"c"}, "c": {"a", "d"}, // two cycles that share c -> a
		"d": {"e"}, "e": nil,
		"self": {"self"},
	})
	assert.Equal(t, map[Link]bool{{"a", "b"}: true, {"a", "c"}: true, {"b", "c"}: true, {"c", "a"}: true}, links)
}

func TestGraph_Filter(t *testing.T) {
	b := NewGraphBuilder(nil)
	b.AddImport("a", "b", KindInternal)
	b.AddImport("a", "fmt", KindStdlib)
	b.AddImport("b", "x.com/y", KindExternal)

	g := b.Build().Filter([]string{KindInternal, KindStdlib})
	assert.Equal(t, []GraphEdge{{From: "a", To: "b"}, {From: "a", To: "stdlib:fmt"}}, g.Edges)
	assert.Len(t, g.Nodes, 3)
}

func TestAnalyzer_DependencyGraph(t *testing.T) {
	file := func(path, pkg string, imports ...string) *parser.FileMetrics {
		return &parser.FileMetrics{FilePath: path, PackageName: pkg, Imports: imports}
	}

	t.Run("module", func(t *testing.T) {
		a := &Analyzer{moduleName: "app", projectPath: "/p"}
		g, err := a.DependencyGraph([]*parser.FileMetrics{
			file("/p/main.go", "main", "app/x/util"),
			file("/p/x/util/u.go", "util", "app/y/util"),
			file("/p/y/util/u.go", "util", "app/x/util", "app/excluded"),
		})
		require.NoError(t, err)
		assert.Equal(t, []GraphEdge{
			{From: "app", To: "app/x/util"},
			{From: "app/x/util", To: "app/y/util", Cyclic: true},
			{From: "app/y/util", To: "app/excluded"},
			{From: "app/y/util", To: "app/x/util", Cyclic: true},
		}, g.Edges)
	})
	t.Run("no go.mod", func(t *testing.T) {
		a := &Analyzer{projectPath: "/p"}
		g, err := a.DependencyGraph([]*parser.FileMetrics{
			file("/p/main.go", "main", "fmt"), file("/p/x/util/u.go", "util", "fmt"),
		})
		require.NoError(t, err)
		assert.Equal(t, []GraphEdge{{From: "main", To: "stdlib:fmt"}, {From: "x/util", To: "stdlib:fmt"}}, g.Edges)
	})
}
