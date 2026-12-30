package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeProject creates a project from file contents by relative path.
func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

// goCycleProject has a cycle between a and b, and two packages named util.
func goCycleProject(t *testing.T) string {
	return writeProject(t, map[string]string{
		"go.mod":         "module example.com/m\n",
		"a/a.go":         "package a\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/m/b\"\n)\n\nfunc A() { b.B(); fmt.Println() }\n",
		"b/b.go":         "package b\n\nimport \"example.com/m/a\"\n\nfunc B() { a.A() }\n",
		"x/util/util.go": "package util\n\nimport \"example.com/m/a\"\n\nfunc X() { a.A() }\n",
		"y/util/util.go": "package util\n\nimport \"github.com/spf13/cobra\"\n\nvar Y cobra.Command\n",
	})
}

type htmlGraph struct {
	Nodes []struct{ ID, Label, Group string }
	Edges []struct{ From, To, Color string }
}

// readHTMLGraph returns the ids of the internal nodes, and the internal edges
// as "from -> to", with " !" after those drawn as part of a cycle.
func readHTMLGraph(t *testing.T, dir string, args ...string) (nodes, edges []string) {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "-f", "html"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	m := regexp.MustCompile(`const chartData = (.*);\n`).FindStringSubmatch(res.stdout)
	require.NotNil(t, m)
	var data struct{ DependencyGraph htmlGraph }
	require.NoError(t, json.Unmarshal([]byte(m[1]), &data))

	internal := map[string]bool{}
	for _, n := range data.DependencyGraph.Nodes {
		if n.Group == "internal" {
			nodes = append(nodes, n.ID)
			internal[n.ID] = true
		}
	}
	for _, e := range data.DependencyGraph.Edges {
		if !internal[e.To] {
			continue
		}
		edge := e.From + " -> " + e.To
		if e.Color != "" {
			edge += " !"
		}
		edges = append(edges, edge)
	}
	return nodes, edges
}

func TestDepGraphCLI_GoPackagesAppearOnce(t *testing.T) {
	nodes, edges := readHTMLGraph(t, goCycleProject(t))
	assert.Equal(t, []string{"example.com/m/a", "example.com/m/b", "example.com/m/x/util", "example.com/m/y/util"}, nodes)
	assert.Equal(t, []string{
		"example.com/m/a -> example.com/m/b !",
		"example.com/m/b -> example.com/m/a !",
		"example.com/m/x/util -> example.com/m/a",
	}, edges)
}

func TestDepGraphCLI_JavaScriptDirectoriesAppearOnce(t *testing.T) {
	nodes, edges := readHTMLGraph(t, writeProject(t, map[string]string{
		"package.json": `{"name": "shop"}`,
		"index.js":     "import {a} from './src/a/a';\na();\n",
		"src/a/a.js":   "import {b} from '../b/b';\nexport function a() { return b(); }\n",
		"src/b/b.js":   "import {a} from '../a/a';\nexport function b() { return a(); }\n",
		"src/b/c.js":   "import {b} from './b';\nexport function c() { return b(); }\n",
	}))
	assert.Equal(t, []string{"(root)", "src/a", "src/b"}, nodes)
	assert.Equal(t, []string{"(root) -> src/a", "src/a -> src/b !", "src/b -> src/a !"}, edges)
}

func TestDepGraphCLI_CycleDetectionOffDrawsNoCycle(t *testing.T) {
	_, edges := readHTMLGraph(t, goCycleProject(t), "--detect-circular-deps=false")
	assert.Contains(t, edges, "example.com/m/a -> example.com/m/b")
}

func TestDepGraphCLI_DOT(t *testing.T) {
	dir := goCycleProject(t)

	first := runCRA(t, dir, "--dep-graph-format", "dot")
	require.Zero(t, first.exitCode, first.stderr)
	assert.True(t, strings.HasPrefix(first.stdout, "digraph "), "stdout must be pure DOT:\n%s", first.stdout)
	assert.Contains(t, first.stdout, `"example.com/m/a" -> "example.com/m/b" [color=`)
	assert.Contains(t, first.stdout, `"example.com/m/x/util" -> "example.com/m/a";`)
	assert.NotContains(t, first.stdout, "cobra", "only internal packages by default")

	for range 3 {
		assert.Equal(t, first.stdout, runCRA(t, dir, "--dep-graph-format", "dot").stdout, "same input, same output")
	}

	all := runCRA(t, dir, "--dep-graph-format", "dot", "--dep-graph-types", "internal,external,stdlib")
	assert.Contains(t, all.stdout, `"example.com/m/y/util" -> "external:github.com/spf13/cobra";`)
	assert.Contains(t, all.stdout, `"example.com/m/a" -> "stdlib:fmt";`)
}

func TestDepGraphCLI_OutputFileAndFailOn(t *testing.T) {
	dir := goCycleProject(t)
	out := filepath.Join(t.TempDir(), "docs", "graph.dot")
	res := runCRA(t, dir, "--dep-graph-format", "dot", "-o", out, "--fail-on=error")
	assert.Equal(t, 2, res.exitCode, "the cycle is still an error: %s", res.stderr)
	assert.Empty(t, res.stdout)
	content, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Contains(t, string(content), "digraph ")
}

func TestDepGraphCLI_DiffRunDrawsTheWholeProject(t *testing.T) {
	dir := goCycleProject(t)
	gitCLI(t, dir, "init", "-q")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "initial")
	appendTo(t, filepath.Join(dir, "y", "util", "util.go"), "\n// changed\n")
	gitCLI(t, dir, "add", "-A")

	res := runCRA(t, dir, "--staged", "--with-deps", "--dep-graph-format", "dot")
	require.Zero(t, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, `"example.com/m/a" -> "example.com/m/b"`)
}

func TestDepGraphCLI_SVGWithoutGraphviz(t *testing.T) {
	bin := craBinary(t)
	out := filepath.Join(t.TempDir(), "graph.svg")
	cmd := exec.Command(bin, "analyze", ".", "--dep-graph-format", "svg", "-o", out)
	cmd.Dir = goCycleProject(t)
	cmd.Env = append(os.Environ(), "PATH="+t.TempDir())
	output, err := cmd.CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(output), "Graphviz")
	assert.Contains(t, string(output), "--dep-graph-format dot")
	assert.NoFileExists(t, out)
}

func TestDepGraphCLI_SVG(t *testing.T) {
	if _, err := exec.LookPath("dot"); err != nil {
		t.Skip("Graphviz is not installed")
	}
	dir := goCycleProject(t)
	res := runCRA(t, dir, "--dep-graph-format", "svg")
	require.Zero(t, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "<svg")
	assert.Equal(t, res.stdout, runCRA(t, dir, "--dep-graph-format", "svg").stdout, "same input, same output")
}

func TestDepGraphCLI_BadFlags(t *testing.T) {
	dir := goCycleProject(t)
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"unknown format":       {[]string{"--dep-graph-format", "png"}, "dot or svg"},
		"unknown type":         {[]string{"--dep-graph-format", "dot", "--dep-graph-types", "vendor"}, "internal, external or stdlib"},
		"types without format": {[]string{"--dep-graph-types", "external"}, "--dep-graph-format"},
		"with a report format": {[]string{"--dep-graph-format", "dot", "-f", "json"}, "format"},
		"quick":                {[]string{"--dep-graph-format", "dot", "--quick"}, "quick"},
		"diff without deps":    {[]string{"--dep-graph-format", "dot", "--since", "HEAD"}, "--with-deps"},
		"saved":                {[]string{"--dep-graph-format", "dot", "--save-report"}, "save-report"},
	} {
		t.Run(name, func(t *testing.T) {
			res := runCRA(t, dir, tt.args...)
			assert.Equal(t, 3, res.exitCode)
			assert.Contains(t, res.stderr, tt.want)
			assert.Empty(t, res.stdout)
		})
	}
}
