package reporter

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sourceFile is an analyzed file with one function per given complexity.
func sourceFile(path string, codeLines int, complexities ...int) *analyzer.FileAnalysis {
	metrics := &parser.FileMetrics{TotalLines: codeLines + 10, CodeLines: codeLines}
	for _, complexity := range complexities {
		metrics.Functions = append(metrics.Functions, &parser.FunctionMetrics{Complexity: complexity})
	}
	return &analyzer.FileAnalysis{Path: path, Metrics: metrics}
}

func treemapOf(projectPath string, files ...*analyzer.FileAnalysis) *TreemapData {
	return buildTreemapData(&analyzer.AnalysisResult{ProjectPath: projectPath, Files: files}, newComplexityScale(10))
}

func complexityOf(value float64) *float64 { return &value }

func TestBuildTreemapData_AggregatesDirectories(t *testing.T) {
	root := treemapOf("/src/app",
		sourceFile("/src/app/main.go", 10, 1),
		sourceFile("/src/app/internal/a/a.go", 100, 2, 4),
		sourceFile("/src/app/internal/a/b.go", 50, 9),
		sourceFile("/src/app/internal/a/deep/c.go", 40, 1),
	).Root

	assert.Equal(t, "app", root.Name)
	assert.Equal(t, "", root.Path)
	assert.Equal(t, 1, root.Own.Files)
	assert.Equal(t, 4, root.Total.Files)
	assert.Equal(t, 200, root.Total.LOC)
	assert.Equal(t, 5, root.Total.Functions)
	assert.Equal(t, complexityOf(3.4), root.Total.Complexity, "an average over functions, not over files or directories")

	require.Len(t, root.Dirs, 1)
	internal := root.Dirs[0]
	assert.Equal(t, 0, internal.Own.Files)
	assert.Equal(t, 3, internal.Total.Files)

	require.Len(t, internal.Dirs, 1)
	a := internal.Dirs[0]
	assert.Equal(t, "a", a.Name)
	assert.Equal(t, "internal/a", a.Path)
	assert.Equal(t, 150, a.Own.LOC)
	assert.Equal(t, complexityOf(5), a.Own.Complexity)
	assert.Equal(t, "#facc15", a.Own.Color)
	assert.Equal(t, 190, a.Total.LOC)
	require.Len(t, a.Files, 2)
	assert.Equal(t, "a.go", a.Files[0].Name)
	assert.Equal(t, complexityOf(3), a.Files[0].Complexity)
}

func TestBuildTreemapData_DirectoryWithoutFunctions(t *testing.T) {
	root := treemapOf(".", sourceFile("types/types.go", 30), sourceFile("types/empty.py", 0)).Root

	types := root.Dirs[0]
	assert.Equal(t, 2, types.Own.Files, "files without functions still count")
	assert.Nil(t, types.Own.Complexity)
	assert.Equal(t, noComplexityColor, types.Own.Color)
}

func TestBuildTreemapData_RelativeProjectPathHasAName(t *testing.T) {
	dir, err := filepath.Abs(".")
	require.NoError(t, err)
	assert.Equal(t, filepath.Base(dir), treemapOf(".", sourceFile("a.go", 1)).Root.Name)
}

func TestBuildTreemapData_FileOutsideTheProject(t *testing.T) {
	root := treemapOf("/src/app", sourceFile("/lib/x.go", 5, 1)).Root
	require.Len(t, root.Dirs, 1)
	assert.Equal(t, "lib", root.Dirs[0].Path)
}

func TestBuildTreemapData_RelativeProjectPathIsNotPartOfTheTree(t *testing.T) {
	for _, project := range []string{"internal/reporter", "./internal/reporter/", "../app/internal/reporter"} {
		root := treemapOf(project, sourceFile(filepath.Join(project, "assets/x.go"), 5, 1), sourceFile(filepath.Join(project, "y.go"), 5, 1)).Root
		assert.Equal(t, "reporter", root.Name, project)
		assert.Equal(t, 1, root.Own.Files, project)
		require.Len(t, root.Dirs, 1, project)
		assert.Equal(t, "assets", root.Dirs[0].Path, project)
	}
}

func TestBuildTreemapData_NoFiles(t *testing.T) {
	assert.Nil(t, treemapOf("."))
}

func TestBuildTreemapData_DeepAndWide(t *testing.T) {
	deep := ""
	for i := range 60 {
		deep += fmt.Sprintf("d%d/", i)
	}
	files := []*analyzer.FileAnalysis{sourceFile(deep+"x.go", 7, 1)}
	for i := range 150 {
		files = append(files, sourceFile(fmt.Sprintf("pkg/p%d/x.go", i), 10, 1))
	}

	root := treemapOf(".", files...).Root

	assert.Equal(t, 151, root.Total.Files)
	assert.Equal(t, 1507, root.Total.LOC)
	dir, depth := root.Dirs[0], 1
	for len(dir.Dirs) > 0 {
		dir, depth = dir.Dirs[0], depth+1
	}
	assert.Equal(t, 60, depth)
	assert.Equal(t, 1, dir.Own.Files)
}

func TestComplexityScale(t *testing.T) {
	scale := newComplexityScale(10)
	for complexity, want := range map[float64]string{0: "#10b981", 2.5: "#85c34b", 5: "#facc15", 10: "#ef4444", 40: "#ef4444"} {
		assert.Equal(t, want, scale.Color(complexity), "%g", complexity)
	}
	assert.Equal(t, "#facc15", newComplexityScale(20).Color(10), "the scale follows the limit")
	assert.Equal(t, newComplexityScale(10), newComplexityScale(0), "no limit means the default one")
}

func TestHTMLReporter_Treemap(t *testing.T) {
	html := renderDashboard(t, dashboardResult(), nil, false)

	assert.Contains(t, openingTag(t, html, `id="treemap"`), " hidden", "the treemap needs JavaScript")
	assert.Contains(t, html, `"treemap":{"root":{`)
	for _, id := range []string{"treemap-path", "treemap-canvas", "treemap-svg", "treemap-png"} {
		openingTag(t, html, `id="`+id+`"`)
	}
}

func TestHTMLReporter_ComplexityLimitSetsTheHeatmapColors(t *testing.T) {
	result := dashboardResult() // Its file has an average complexity of 12
	reporter := NewHTMLReporter(&config.OutputConfig{})
	assert.Equal(t, "#ef4444", reporter.buildTemplateData(result, nil).ChartData.Heatmap[0].Color)

	data := reporter.WithComplexityLimit(24).buildTemplateData(result, nil).ChartData
	assert.Equal(t, "#facc15", data.Heatmap[0].Color)
	assert.InDelta(t, 24, data.Treemap.Scale.Limit, 0)
}

// TestTreemapLogic runs html_treemap.js in Node. Its tree is
//
//	app: main.go (100 lines)
//	└ src (no files of its own)
//	  ├ a: a1.go (150), a2.go (50), and in a/deep d.go (100)
//	  └ b: b.go (600)
func TestTreemapLogic(t *testing.T) {
	const tree = `
const stats = (loc, files, complexity) => ({ loc, files, functions: files, complexity, color: '#facc15' });
const file = (name, loc) => Object.assign({ name }, stats(loc, 1, 5));
const dir = (name, path, own, total, dirs, files) => ({ name, path, own, total, dirs, files });
const deep = dir('deep', 'src/a/deep', stats(100, 1, 5), stats(100, 1, 5), [], [file('d.go', 100)]);
const a = dir('a', 'src/a', stats(200, 2, 5), stats(300, 3, 5), [deep], [file('a1.go', 150), file('a2.go', 50)]);
const b = dir('b', 'src/b', stats(600, 1, null), stats(600, 1, null), [], [file('b.go', 600)]);
const src = dir('src', 'src', stats(0, 0, null), stats(900, 4, 5), [a, b], []);
const root = dir('app', '', stats(100, 1, 5), stats(1000, 5, 5), [src], [file('main.go', 100)]);
const scale = { limit: 10, stops: [{ value: 0, color: '#10b981' }, { value: 5, color: '#facc15' }, { value: 10, color: '#ef4444' }] };
const labels = tiles => tiles.map(tile => tile.label).sort();
const area = tile => Math.round(tile.w * tile.h);
const box = { x: 0, y: 0, w: 1000, h: 500 };
const inside = (inner, outer) => inner.x >= outer.x - 1e-6 && inner.y >= outer.y - 1e-6 &&
    inner.x + inner.w <= outer.x + outer.w + 1e-6 && inner.y + inner.h <= outer.y + outer.h + 1e-6;
const overlap = (p, q) => p.x + p.w > q.x + 1e-6 && q.x + q.w > p.x + 1e-6 && p.y + p.h > q.y + 1e-6 && q.y + q.h > p.y + 1e-6;
const tile = (name, view) => treemapTiles(view, box).find(t => t.label === name);
const wide = dir('w', '', stats(0, 0, null), stats(0, 200, 5), Array.from({ length: 200 }, (_, i) =>
    dir('p' + i, 'p' + i, stats(i, 1, 5), stats(i, 1, 5), [], [file('x.go', i)])), []);
`
	checkJS(t, htmlTreemapJS+tree, []jsCase{
		{"shows every directory with files, and the files of the open one", `labels(treemapTiles(root, box))`,
			`["main.go","src/a","src/a/deep","src/b"]`},
		{"labels are relative to the open directory", `labels(treemapTiles(src, box))`, `["a","a/deep","b"]`},
		{"an open directory shows its files", `labels(treemapTiles(a, box))`, `["a1.go","a2.go","deep"]`},
		{"areas are proportional to lines", `Object.fromEntries(treemapTiles(root, box).map(t => [t.label, area(t)]))`,
			`{"src/b":300000,"src/a":100000,"src/a/deep":50000,"main.go":50000}`},
		{"tiles stay inside", `treemapTiles(root, box).every(t => inside(t, box))`, `true`},
		{"tiles don't overlap", `(tiles => tiles.some((p, i) => tiles.some((q, j) => i < j && overlap(p, q))))(treemapTiles(wide, box))`, `false`},
		{"200 directories, also an empty one, all have a size", `(tiles => [tiles.length, tiles.every(t => t.w > 0 && t.h > 0)])(treemapTiles(wide, box))`, `[200,true]`},
		{"tiles aren't slivers", `treemapTiles(wide, box).filter(t => t.stats.loc > 20).every(t => Math.max(t.w / t.h, t.h / t.w) < 4)`, `true`},
		{"files don't open", `treemapTiles(a, box).filter(t => t.dir).map(t => t.dir.path)`, `["src/a/deep"]`},

		{"path to a directory", `directoriesTo(root, 'src/a/deep').map(d => d.name)`, `["app","src","a","deep"]`},
		{"path to the root", `directoriesTo(root, '').map(d => d.name)`, `["app"]`},

		{"details of a directory with subdirectories", `tileDetails(tile('src/a', root))`,
			`["src/a","Lines of code: 200","Average complexity: 5.0","Files: 2","With subdirectories: 300 lines, 5.0 average, 3 files"]`},
		{"details of a directory without functions", `tileDetails(tile('src/b', root))`,
			`["src/b","Lines of code: 600","Average complexity: none (no functions)","Files: 1"]`},
		{"details of a file", `tileDetails(tile('main.go', root))`,
			`["main.go","Lines of code: 100","Average complexity: 5.0","Functions: 1"]`},

		{"a label fits whole", `fitLabel('src/a', 100)`, `"src/a"`},
		{"a long label keeps the name", `fitLabel('internal/language/kotlin', 60)`, `"kotlin"`},
		{"a long name is cut", `fitLabel('configuration', 60)`, `"configu…"`},
		{"a tiny tile has no label", `fitLabel('configuration', 20)`, `""`},

		{"the picture escapes names", `(svg => [svg.includes('<b>'), svg.includes('&lt;b&gt;&amp;&quot;')])(treemapSVG(dir('r', '', stats(1, 1, 5), stats(1, 1, 5), [], [file('<b>&"', 1)]), scale, { width: 800, height: 400 }))`, `[false,true]`},
		{"the picture has the scale with its limit", `(svg => [svg.includes('linearGradient'), svg.includes('Limit for one function: 10')])(treemapSVG(root, scale, { width: 800, height: 400 }))`, `[true,true]`},
		{"only an exported picture has a title", `[undefined, 'app / src'].map(title => treemapSVG(root, scale, { width: 800, height: 400, title }).includes('app / src'))`, `[false,true]`},
		{"file name of an export", `['', 'src/a b'].map(path => exportName(path, 'svg'))`, `["heatmap.svg","heatmap-src-a-b.svg"]`},
	})
}

func TestTreemapLogic_ReadsTheGoTree(t *testing.T) {
	data, err := json.Marshal(treemapOf(".", sourceFile("a/x.go", 10, 1), sourceFile("b/c/y.go", 10)))
	require.NoError(t, err)
	checkJS(t, htmlTreemapJS+"const data = "+string(data)+";", []jsCase{
		{"tiles", `treemapTiles(data.root, { x: 0, y: 0, w: 10, h: 10 }).map(t => t.label).sort()`, `["a","b/c"]`},
	})
}
