// Package javascript provides JavaScript/TypeScript language support for code analysis.
package javascript

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// DependencyAnalyzer analyzes JavaScript/TypeScript package dependencies.
type DependencyAnalyzer struct {
	projectName string
	projectPath string
}

// NewDependencyAnalyzer creates a new JavaScript/TypeScript dependency analyzer.
func NewDependencyAnalyzer(projectPath string) (*DependencyAnalyzer, error) {
	projectName, err := getProjectName(projectPath)
	if err != nil {
		// If no package.json, use empty project name
		projectName = ""
	}

	cleanPath := filepath.Clean(projectPath)

	return &DependencyAnalyzer{
		projectName: projectName,
		projectPath: cleanPath,
	}, nil
}

// Analyze analyzes dependencies across all files.
func (a *DependencyAnalyzer) Analyze(files []*parser.FileMetrics) ([]*dependencies.PackageDependencies, error) {
	// Group files by directory (as "package" in JS/TS)
	packageFiles := make(map[string][]*parser.FileMetrics)
	for _, file := range files {
		dir := filepath.Dir(file.FilePath)
		relDir, err := filepath.Rel(a.projectPath, dir)
		if err != nil {
			relDir = dir
		}
		packageFiles[relDir] = append(packageFiles[relDir], file)
	}

	var results []*dependencies.PackageDependencies

	for _, pkgDir := range slices.Sorted(maps.Keys(packageFiles)) {
		results = append(results, a.packageDependencies(pkgDir, packageFiles[pkgDir]))
	}

	return results, nil
}

// packageDependencies sorts the unique imports of a directory's files by where
// they come from.
func (a *DependencyAnalyzer) packageDependencies(pkgDir string, files []*parser.FileMetrics) *dependencies.PackageDependencies {
	importSet := make(map[string]bool)
	for _, file := range files {
		for _, imp := range file.Imports {
			importSet[imp] = true
		}
	}

	pkgName := pkgDir
	if pkgName == "." {
		pkgName = "(root)"
	}
	result := &dependencies.PackageDependencies{
		PackageName:  pkgName,
		TotalImports: len(importSet),
		Files:        dependencies.FilePaths(files),
	}
	for _, imp := range slices.Sorted(maps.Keys(importSet)) {
		switch a.categorizeImport(imp) {
		case "stdlib":
			result.StdlibImports = append(result.StdlibImports, imp)
		case "internal":
			result.InternalImports = append(result.InternalImports, imp)
		case "external":
			result.ExternalImports = append(result.ExternalImports, imp)
		}
	}
	result.ExternalImportCount = len(result.ExternalImports)
	return result
}

// DetectCircularDependencies finds circular import chains in JavaScript/TypeScript code.
// Imports and re-exports of types don't count, because they are gone when the code runs.
func (a *DependencyAnalyzer) DetectCircularDependencies(files []*parser.FileMetrics) ([]*dependencies.CircularDependency, error) {
	return dependencies.FindCycles(a.buildDependencyGraph(files)), nil
}

// DependencyGraph returns the graph of the project's directories and the
// packages they import. A link is part of a cycle if it comes from a circular
// import between files, which is what DetectCircularDependencies reports.
func (a *DependencyAnalyzer) DependencyGraph(files []*parser.FileMetrics) (*dependencies.Graph, error) {
	cyclic := make(map[dependencies.Link]bool)
	for link := range dependencies.CyclicLinks(a.buildDependencyGraph(files)) {
		cyclic[dependencies.Link{From: directoryName(filepath.Dir(link.From)), To: directoryName(filepath.Dir(link.To))}] = true
	}

	b := dependencies.NewGraphBuilder(cyclic)
	for _, file := range files {
		dir := filepath.Dir(file.FilePath)
		from := a.relativeDirectory(dir)
		b.AddPackage(from)
		for _, imp := range file.Imports {
			kind := a.categorizeImport(imp)
			target := importedPackage(imp)
			if kind == dependencies.KindInternal {
				target = a.relativeDirectory(a.importedDirectory(dir, imp))
			}
			b.AddImport(from, target, kind)
		}
	}
	return b.Build(), nil
}

// importedDirectory returns the directory that a relative import loads from.
func (a *DependencyAnalyzer) importedDirectory(fromDir, imp string) string {
	if file := a.resolveImport(fromDir, imp); file != "" {
		return filepath.Dir(file)
	}
	path := filepath.Join(fromDir, imp)
	if namesDirectory(imp) || source.Exists(path) {
		return path // A directory without an index file
	}
	return filepath.Dir(path)
}

// importedPackage returns the npm package or Node.js module of an import:
// lodash for lodash/fp, @scope/kit for @scope/kit/button, fs for node:fs.
func importedPackage(imp string) string {
	segments := strings.Split(strings.TrimPrefix(imp, "node:"), "/")
	if strings.HasPrefix(imp, "@") && len(segments) > 1 {
		return segments[0] + "/" + segments[1]
	}
	return segments[0]
}

// relativeDirectory names a directory by its path in the project.
func (a *DependencyAnalyzer) relativeDirectory(dir string) string {
	rel, err := filepath.Rel(a.projectPath, dir)
	if err != nil {
		rel = dir
	}
	return directoryName(rel)
}

// directoryName is the name that reports use for a directory of the project.
func directoryName(rel string) string {
	if rel == "." {
		return "(root)"
	}
	return filepath.ToSlash(rel)
}

// categorizeImport determines if an import is stdlib (Node.js built-in), internal, or external.
func (a *DependencyAnalyzer) categorizeImport(importPath string) string {
	// Relative imports are internal
	if first, _, _ := strings.Cut(importPath, "/"); first == "." || first == ".." {
		return "internal"
	}

	// Node.js built-in modules
	if isNodeBuiltin(importPath) {
		return "stdlib"
	}

	// Scoped packages or regular npm packages are external
	return "external"
}

// nodeBuiltins is a set of Node.js built-in module names.
var nodeBuiltins = map[string]bool{
	// Core modules
	"assert":              true,
	"async_hooks":         true,
	"buffer":              true,
	"child_process":       true,
	"cluster":             true,
	"console":             true,
	"constants":           true,
	"crypto":              true,
	"dgram":               true,
	"diagnostics_channel": true,
	"dns":                 true,
	"domain":              true,
	"events":              true,
	"fs":                  true,
	"http":                true,
	"http2":               true,
	"https":               true,
	"inspector":           true,
	"module":              true,
	"net":                 true,
	"os":                  true,
	"path":                true,
	"perf_hooks":          true,
	"process":             true,
	"punycode":            true,
	"querystring":         true,
	"readline":            true,
	"repl":                true,
	"stream":              true,
	"string_decoder":      true,
	"sys":                 true,
	"timers":              true,
	"tls":                 true,
	"trace_events":        true,
	"tty":                 true,
	"url":                 true,
	"util":                true,
	"v8":                  true,
	"vm":                  true,
	"wasi":                true,
	"worker_threads":      true,
	"zlib":                true,
}

// isNodeBuiltin checks if an import path is a Node.js built-in module.
func isNodeBuiltin(importPath string) bool {
	// Handle node: prefix (Node.js 16+)
	if strings.HasPrefix(importPath, "node:") {
		importPath = strings.TrimPrefix(importPath, "node:")
	}

	// Get the base module name (before any path separator)
	baseName := importPath
	if idx := strings.Index(importPath, "/"); idx != -1 {
		baseName = importPath[:idx]
	}

	return nodeBuiltins[baseName]
}

// getProjectName reads the project name from package.json.
func getProjectName(projectPath string) (string, error) {
	pkgPath := filepath.Join(projectPath, "package.json")

	data, err := source.ReadFile(pkgPath)
	if err != nil {
		return "", err
	}

	var pkg struct {
		Name string `json:"name"`
	}

	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", err
	}

	return pkg.Name, nil
}

// buildDependencyGraph creates a graph of internal file dependencies.
func (a *DependencyAnalyzer) buildDependencyGraph(files []*parser.FileMetrics) map[string][]string {
	graph := make(map[string][]string, len(files))
	for _, file := range files {
		graph[a.relativePath(file.FilePath)] = nil
	}
	for _, file := range files {
		var deps []string
		for _, statement := range file.ImportStatements {
			if statement.Deferred || a.categorizeImport(statement.Module) != "internal" {
				continue
			}
			resolved := a.resolveImport(filepath.Dir(file.FilePath), statement.Module)
			if resolved == "" {
				continue
			}
			// Only add if it's a file we're analyzing
			dep := a.relativePath(resolved)
			if _, ok := graph[dep]; ok {
				deps = append(deps, dep)
			}
		}
		graph[a.relativePath(file.FilePath)] = deps
	}
	return graph
}

// relativePath returns the path from the project, or the path itself if there
// is none.
func (a *DependencyAnalyzer) relativePath(path string) string {
	if rel, err := filepath.Rel(a.projectPath, path); err == nil {
		return rel
	}
	return path
}

// sourceExtensions are the endings that an import can leave out, in the order
// in which they are tried.
var sourceExtensions = []string{".ts", ".tsx", ".js", ".jsx"}

// compiledFrom has the extensions of the TypeScript files that the compiler
// turns into a JavaScript file. TypeScript projects with ES modules import
// ./ui.js, and only ui.ts is there.
var compiledFrom = map[string][]string{
	".js":  {".ts", ".tsx"},
	".jsx": {".tsx"},
}

// resolveImport returns the file that a relative import loads, or "" if there
// is none: the file itself, its TypeScript source, the file with an extension,
// or else the index file of the directory.
func (a *DependencyAnalyzer) resolveImport(fromDir, importPath string) string {
	path := filepath.Join(fromDir, importPath)
	index := filepath.Join(path, "index")

	var candidates []string
	if !namesDirectory(importPath) {
		candidates = append(candidates, path)
		compiled := filepath.Ext(path)
		for _, ext := range compiledFrom[compiled] {
			candidates = append(candidates, strings.TrimSuffix(path, compiled)+ext)
		}
		for _, ext := range sourceExtensions {
			candidates = append(candidates, path+ext)
		}
	}
	for _, ext := range sourceExtensions {
		candidates = append(candidates, index+ext)
	}

	for _, candidate := range candidates {
		if source.IsFile(candidate) {
			return candidate
		}
	}
	return ""
}

// namesDirectory reports whether an import can only mean a directory, such as
// "..", "../.." or "./ui/". It never loads a file next to it, such as ui.ts.
func namesDirectory(importPath string) bool {
	last := importPath[strings.LastIndex(importPath, "/")+1:]
	return last == "" || last == "." || last == ".."
}
