package javascript

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

func TestNewDependencyAnalyzer(t *testing.T) {
	// Test with a directory that doesn't have package.json
	analyzer, err := NewDependencyAnalyzer("/nonexistent")
	require.NoError(t, err, "should not error even without package.json")
	assert.NotNil(t, analyzer, "analyzer should not be nil")
	assert.Empty(t, analyzer.projectName, "project name should be empty without package.json")
}

func TestCategorizeImport(t *testing.T) {
	analyzer := &DependencyAnalyzer{
		projectName: "my-app",
		projectPath: "/project",
	}

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		// Relative imports are internal
		{"relative current dir", "./utils", "internal"},
		{"relative parent dir", "../components", "internal"},
		{"deep relative", "../../lib/helpers", "internal"},
		{"this directory", ".", "internal"},
		{"parent directory", "..", "internal"},

		// Node.js built-ins are stdlib
		{"fs", "fs", "stdlib"},
		{"path", "path", "stdlib"},
		{"http", "http", "stdlib"},
		{"node:fs", "node:fs", "stdlib"},
		{"node:path", "node:path", "stdlib"},
		{"fs/promises", "fs/promises", "stdlib"},
		{"stream", "stream", "stdlib"},
		{"crypto", "crypto", "stdlib"},
		{"util", "util", "stdlib"},
		{"events", "events", "stdlib"},
		{"child_process", "child_process", "stdlib"},

		// npm packages are external
		{"react", "react", "external"},
		{"lodash", "lodash", "external"},
		{"express", "express", "external"},
		{"@types/node", "@types/node", "external"},
		{"@babel/core", "@babel/core", "external"},
		{"lodash/debounce", "lodash/debounce", "external"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := analyzer.categorizeImport(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestIsNodeBuiltin(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{"fs", "fs", true},
		{"path", "path", true},
		{"http", "http", true},
		{"https", "https", true},
		{"crypto", "crypto", true},
		{"node:fs", "node:fs", true},
		{"node:path", "node:path", true},
		{"fs/promises", "fs/promises", true},
		{"stream/web", "stream/web", true},
		{"react", "react", false},
		{"lodash", "lodash", false},
		{"express", "express", false},
		{"@types/node", "@types/node", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isNodeBuiltin(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestAnalyze(t *testing.T) {
	analyzer := &DependencyAnalyzer{
		projectName: "test-project",
		projectPath: "/project",
	}

	files := []*parser.FileMetrics{
		{
			FilePath:    "/project/src/index.ts",
			PackageName: "index",
			Imports:     []string{"fs", "path", "./utils", "../lib", "react", "lodash"},
		},
		{
			FilePath:    "/project/src/utils.ts",
			PackageName: "utils",
			Imports:     []string{"crypto", "./helpers", "express"},
		},
	}

	results, err := analyzer.Analyze(files)
	require.NoError(t, err)
	require.Len(t, results, 1, "files in same directory should be grouped")

	// Find the src package
	var srcPkg *struct {
		Stdlib   []string
		Internal []string
		External []string
	}
	for _, r := range results {
		if r.PackageName == "src" {
			srcPkg = &struct {
				Stdlib   []string
				Internal []string
				External []string
			}{r.StdlibImports, r.InternalImports, r.ExternalImports}
			break
		}
	}

	require.NotNil(t, srcPkg, "should have src package")
	assert.ElementsMatch(t, []string{"fs", "path", "crypto"}, srcPkg.Stdlib, "should have Node.js stdlib imports")
	assert.ElementsMatch(t, []string{"./utils", "../lib", "./helpers"}, srcPkg.Internal, "should have internal imports")
	assert.ElementsMatch(t, []string{"react", "lodash", "express"}, srcPkg.External, "should have external imports")
}

// The files import each other in more ways than the report has cycles.
func TestDetectCircularDependencies_SameEveryTime(t *testing.T) {
	const size = 8
	dir := t.TempDir()
	var files []*parser.FileMetrics
	for i := range size {
		file := &parser.FileMetrics{FilePath: filepath.Join(dir, fmt.Sprintf("m%d.ts", i))}
		write(t, file.FilePath, "", 0o644)
		for _, step := range []int{1, 2, 3} {
			addImport(file, fmt.Sprintf("./m%d", (i+step)%size), false)
		}
		files = append(files, file)
	}
	analyzer, err := NewDependencyAnalyzer(dir)
	require.NoError(t, err)

	want, err := analyzer.DetectCircularDependencies(files)
	require.NoError(t, err)
	require.Greater(t, len(want), 5)
	for range 20 {
		got, err := analyzer.DetectCircularDependencies(files)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestDependencyGraph(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, imports ...string) *parser.FileMetrics {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, nil, 0o644))
		metrics := &parser.FileMetrics{FilePath: path}
		for _, module := range imports {
			addImport(metrics, module, false)
		}
		return metrics
	}
	files := []*parser.FileMetrics{
		write("app.ts", "./src/ui", "./helper", "lodash/fp", "lodash", "@scope/kit/button"),
		write("helper.ts", "node:fs", "fs/promises"),
		write("src/ui/index.ts", "../data/store", "../missing/thing"),
		write("src/ui/view.ts", "./index"),
		write("src/data/store.ts", "../ui/view"),
		// one and two import each other, but no file is in a cycle
		write("one/a.ts", "../two/a"),
		write("one/b.ts"),
		write("two/a.ts"),
		write("two/b.ts", "../one/b"),
	}

	a, err := NewDependencyAnalyzer(dir)
	require.NoError(t, err)
	graph, err := a.DependencyGraph(files)
	require.NoError(t, err)

	assert.Equal(t, []dependencies.GraphEdge{
		{From: "(root)", To: "external:@scope/kit"},
		{From: "(root)", To: "external:lodash"},
		{From: "(root)", To: "src/ui"},
		{From: "(root)", To: "stdlib:fs"},
		{From: "one", To: "two"},
		{From: "src/data", To: "src/ui", Cyclic: true},
		{From: "src/ui", To: "src/data", Cyclic: true},
		{From: "src/ui", To: "src/missing"},
		{From: "two", To: "one"},
	}, graph.Edges)
}

// TypeScript removes the imports of types, so they can't make a cycle when the
// code runs.
func TestDetectCircularDependencies_TypeImports(t *testing.T) {
	for statement, isCycle := range map[string]bool{
		`import type { B } from "./b"`:                          false,
		`import type B from "./b"`:                              false,
		`import type * as b from "./b"`:                         false,
		`import { type B } from "./b"`:                          false,
		`import { type B, type C as D } from "./b"`:             false,
		`export type { B } from "./b"`:                          false,
		`import { B } from "./b"`:                               true,
		`import { type B, c } from "./b"`:                       true,
		`import b, { type B } from "./b"`:                       true,
		`import * as b from "./b"`:                              true,
		`import type from "./b"`:                                true, // A name like any other
		`import { type } from "./b"`:                            true,
		`import {} from "./b"`:                                  true,
		"import { type B, /* c */ } from './b'":                 false,
		"import /* c */ { type B } from './b'":                  false,
		`import "./b"`:                                          true,
		`const b = require("./b")`:                              true,
		"import type { B } from './b'\nimport { c } from './b'": true,
		`export type * from "./b"`:                              false,
		`export type * as b from "./b"`:                         false,
		`export { type B } from "./b"`:                          false,
		`export { type B, type C as D } from "./b"`:             false,
		`export { c } from "./b"`:                               true,
		`export { type B, c } from "./b"`:                       true,
		`export { default } from "./b"`:                         true,
		`export * from "./b"`:                                   true,
		`export * as b from "./b"`:                              true,
		`export * as type from "./b"`:                           true,
		`export {} from "./b"`:                                  true,
		`export { type } from "./b"`:                            true, // A name like any other
		`export { type B, type } from "./b"`:                    true,
		`export { type as c } from "./b"`:                       true,
	} {
		t.Run(statement, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "a.ts"), statement+"\nexport const a = 1\n", 0o644)
			write(t, filepath.Join(dir, "b.ts"), "import { a } from './a'\nexport const c = a\n", 0o644)
			var files []*parser.FileMetrics
			for _, name := range []string{"a.ts", "b.ts"} {
				file, err := NewParser(1).ParseFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, file)
			}
			analyzer, err := NewDependencyAnalyzer(dir)
			if err != nil {
				t.Fatal(err)
			}

			cycles, err := analyzer.DetectCircularDependencies(files)
			if err != nil {
				t.Fatal(err)
			}
			if len(cycles) > 0 != isCycle {
				t.Errorf("cycles = %v, want a cycle: %t", cycles, isCycle)
			}
			if !slices.Contains(files[0].Imports, "./b") {
				t.Errorf("imports = %v, the report still has to list ./b", files[0].Imports)
			}
		})
	}
}

// An import loads a file first, and the index file of a directory second.
func TestDetectCircularDependencies_DirectoryImports(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  bool
	}{
		"import":             {map[string]string{"a.ts": `import { b } from "./b"`, "b/index.ts": `import { a } from "../a"`}, true},
		"re-export":          {map[string]string{"a.ts": `export { b } from "./b"`, "b/index.ts": `export * from "../a"`}, true},
		"require":            {map[string]string{"a.js": `const b = require("./b")`, "b/index.js": `const a = require("../a")`}, true},
		"tsx":                {map[string]string{"a.ts": `import { b } from "./b"`, "b/index.tsx": `import { a } from "../a"`}, true},
		"slash at the end":   {map[string]string{"a.ts": `import { b } from "./b/"`, "b/index.ts": `import { a } from "../a"`}, true},
		"this directory":     {map[string]string{"index.ts": `import { a } from "./a"`, "a.ts": `import { i } from "."`}, true},
		"parent directory":   {map[string]string{"index.ts": `import { a } from "./b/a"`, "b/a.ts": `import { i } from ".."`}, true},
		"types only":         {map[string]string{"a.ts": `import type { B } from "./b"`, "b/index.ts": `import { a } from "../a"`}, false},
		"one direction":      {map[string]string{"a.ts": `import { b } from "./b"`, "b/index.ts": `export const b = 1`}, false},
		"no index file":      {map[string]string{"a.ts": `import { b } from "./b"`, "b/c.ts": `import { a } from "../a"`}, false},
		"file and directory": {map[string]string{"a.ts": `import { b } from "./b"`, "b.ts": `import { a } from "./a"`, "b/index.ts": ``}, true},
		"file wins":          {map[string]string{"a.ts": `import { b } from "./b"`, "b.ts": ``, "b/index.ts": `import { a } from "../a"`}, false},
		"slash skips a file": {map[string]string{"a.ts": `import { b } from "./b/"`, "b.ts": `import { a } from "./a"`, "b/index.ts": ``}, false},
		"dots skip a file":   {map[string]string{"b.ts": `import { a } from "./b/c/a"`, "b/c/a.ts": `import { b } from ".."`, "b/index.ts": ``}, false},
	} {
		t.Run(name, func(t *testing.T) {
			cycles := findCycles(t, tc.files)
			assert.Equal(t, tc.want, len(cycles) > 0, "cycles = %v", cycles)
		})
	}
}

// TypeScript projects with ES modules import the compiled file, and only its
// source is there.
func TestDetectCircularDependencies_CompiledNames(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  bool
	}{
		"import":            {map[string]string{"a.ts": `import { b } from "./b.js"`, "b.ts": `import { a } from "./a.js"`}, true},
		"re-export":         {map[string]string{"a.ts": `export { b } from "./b.js"`, "b.ts": `export * from "./a.js"`}, true},
		"tsx from js":       {map[string]string{"a.ts": `import { b } from "./b.js"`, "b.tsx": `import { a } from "./a.js"`}, true},
		"tsx from jsx":      {map[string]string{"a.ts": `import { b } from "./b.jsx"`, "b.tsx": `import { a } from "./a.js"`}, true},
		"index file":        {map[string]string{"a.ts": `import { b } from "./b/index.js"`, "b/index.ts": `import { a } from "../a.js"`}, true},
		"dots in the name":  {map[string]string{"a.ts": `import { b } from "./b.min.js"`, "b.min.ts": `import { a } from "./a.js"`}, true},
		"types only":        {map[string]string{"a.ts": `import type { B } from "./b.js"`, "b.ts": `import { a } from "./a.js"`}, false},
		"named file wins":   {map[string]string{"a.ts": `import { b } from "./b.js"`, "b.js": ``, "b.ts": `import { a } from "./a.js"`}, false},
		"another extension": {map[string]string{"a.ts": `import b from "./b.json"`, "b.ts": `import { a } from "./a.js"`}, false},
		"js for ts only":    {map[string]string{"a.ts": `import { b } from "./b.ts"`, "b.js": `import { a } from "./a.js"`}, false},
	} {
		t.Run(name, func(t *testing.T) {
			cycles := findCycles(t, tc.files)
			assert.Equal(t, tc.want, len(cycles) > 0, "cycles = %v", cycles)
		})
	}
}

// findCycles writes the files, by name, and returns the cycles between them.
func findCycles(t *testing.T, contents map[string]string) []*dependencies.CircularDependency {
	t.Helper()
	dir := t.TempDir()
	var files []*parser.FileMetrics
	for name, content := range contents {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		write(t, path, content+"\n", 0o644)
		metrics, err := NewParser(1).ParseFile(path)
		require.NoError(t, err)
		files = append(files, metrics)
	}
	analyzer, err := NewDependencyAnalyzer(dir)
	require.NoError(t, err)
	cycles, err := analyzer.DetectCircularDependencies(files)
	require.NoError(t, err)
	return cycles
}

// The graph links to the directory that the imported file is in.
func TestDependencyGraph_DirectoryImports(t *testing.T) {
	dir := t.TempDir()
	var files []*parser.FileMetrics
	for file, imports := range map[string][]string{
		"app/main.ts":    {"../ui", "../both", "../noindex", ".."},
		"ui/index.ts":    {"../app/main"},
		"both.ts":        nil,
		"both/index.ts":  nil,
		"noindex/one.ts": nil,
		"index.ts":       nil,
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		write(t, path, "", 0o644)
		metrics := &parser.FileMetrics{FilePath: path}
		for _, module := range imports {
			addImport(metrics, module, false)
		}
		files = append(files, metrics)
	}
	analyzer, err := NewDependencyAnalyzer(dir)
	require.NoError(t, err)
	graph, err := analyzer.DependencyGraph(files)
	require.NoError(t, err)

	assert.Equal(t, []dependencies.GraphEdge{
		{From: "app", To: "(root)"},
		{From: "app", To: "noindex"},
		{From: "app", To: "ui", Cyclic: true},
		{From: "ui", To: "app", Cyclic: true},
	}, graph.Edges)
}

func TestAnalyze_InOrder(t *testing.T) {
	analyzer := &DependencyAnalyzer{projectPath: "/p"}
	for range 20 {
		results, err := analyzer.Analyze([]*parser.FileMetrics{
			{FilePath: "/p/c/x.js", Imports: []string{"./b", "./a", "path", "fs", "react", "lodash"}}, {FilePath: "/p/a/x.js"}, {FilePath: "/p/b/x.js"},
		})
		require.NoError(t, err)
		require.Len(t, results, 3)
		assert.Equal(t, []string{"a", "b", "c"}, []string{results[0].PackageName, results[1].PackageName, results[2].PackageName})
		assert.Equal(t, []string{"./a", "./b"}, results[2].InternalImports)
		assert.Equal(t, []string{"fs", "path"}, results[2].StdlibImports)
		assert.Equal(t, []string{"lodash", "react"}, results[2].ExternalImports)
	}
}
