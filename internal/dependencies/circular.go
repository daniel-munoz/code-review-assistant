package dependencies

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// CircularDependency represents a circular dependency between packages
type CircularDependency struct {
	Cycle []string `json:"cycle"` // The circular dependency chain
}

// DetectCircularDependencies finds circular dependencies using DFS
func (a *Analyzer) DetectCircularDependencies(files []*parser.FileMetrics) ([]*CircularDependency, error) {
	graph := a.buildDependencyGraph(files)
	return FindCycles(graph), nil
}

// FindCycles detects circular dependencies in a package graph using DFS.
// The graph maps each package to the packages it imports. Language providers
// build their own graph and delegate cycle detection here.
//
// Packages that depend on each other in many ways can have more cycles than
// anyone can list, so the result is a sample: one for each import that leads
// back to a package that the search came from. The search goes by name, so the
// same graph always gives the same cycles, each starting at its first name.
func FindCycles(graph map[string][]string) []*CircularDependency {
	return newCycleDetector(graph).findCycles()
}

// buildDependencyGraph creates a graph of internal package dependencies
func (a *Analyzer) buildDependencyGraph(files []*parser.FileMetrics) map[string][]string {
	// Group files by package import path (not package name!)
	packageFiles := a.groupFilesByImportPath(files)

	// Build graph of internal dependencies only
	graph := make(map[string][]string)
	for importPath, pkgFiles := range packageFiles {
		imports := a.extractInternalImports(pkgFiles)
		graph[importPath] = imports
	}

	return graph
}

// groupFilesByImportPath groups files by their import path
// This is critical - we must use import paths, not package names,
// because multiple directories can have the same package name
func (a *Analyzer) groupFilesByImportPath(files []*parser.FileMetrics) map[string][]*parser.FileMetrics {
	packageFiles := make(map[string][]*parser.FileMetrics)
	for _, file := range files {
		importPath := a.getImportPathForFile(file)
		if importPath != "" {
			packageFiles[importPath] = append(packageFiles[importPath], file)
		}
	}
	return packageFiles
}

// getImportPathForFile derives the import path from a file's path
func (a *Analyzer) getImportPathForFile(file *parser.FileMetrics) string {
	// If no module name, we can't determine import paths
	if a.moduleName == "" {
		return ""
	}

	// Get the directory containing the file
	cleanPath := filepath.Clean(file.FilePath)
	fileDir := filepath.Dir(cleanPath)

	// Get the relative path from project root to the file's directory
	relPath, err := filepath.Rel(a.projectPath, fileDir)
	if err != nil {
		// If we can't get a relative path, skip this file to avoid incorrect import paths
		return ""
	}

	// If the file is in the project root, use just the module name
	if relPath == "." {
		return a.moduleName
	}

	// Otherwise, combine module name with the relative path
	// Convert path separators to forward slashes for import paths
	relPath = filepath.ToSlash(relPath)
	return a.moduleName + "/" + relPath
}

// extractInternalImports extracts unique internal package imports from files
// Returns the full import paths, not just the last component
func (a *Analyzer) extractInternalImports(files []*parser.FileMetrics) []string {
	importSet := make(map[string]bool)
	for _, file := range files {
		for _, imp := range file.Imports {
			if a.categorizeImport(imp) == "internal" {
				// Use the full import path, not just the last component
				importSet[imp] = true
			}
		}
	}

	// Convert set to slice
	var imports []string
	for imp := range importSet {
		imports = append(imports, imp)
	}
	return imports
}

// cycleDetector encapsulates DFS state for cycle detection
type cycleDetector struct {
	graph   map[string][]string
	visited map[string]bool
	path    []string // From the start of the search to the current package
	cycles  []*CircularDependency
}

// newCycleDetector creates a new cycle detector
func newCycleDetector(graph map[string][]string) *cycleDetector {
	return &cycleDetector{graph: graph, visited: make(map[string]bool), cycles: []*CircularDependency{}}
}

// findCycles starts a search at each package that no other one has reached
func (d *cycleDetector) findCycles() []*CircularDependency {
	for _, node := range slices.Sorted(maps.Keys(d.graph)) {
		if !d.visited[node] {
			d.dfs(node)
		}
	}
	return d.cycles
}

// dfs performs depth-first search to detect cycles
func (d *cycleDetector) dfs(node string) {
	d.visited[node] = true
	d.path = append(d.path, node)

	for _, neighbor := range slices.Compact(slices.Sorted(slices.Values(d.graph[node]))) {
		if !d.visited[neighbor] {
			d.dfs(neighbor)
		} else if start := slices.Index(d.path, neighbor); start >= 0 {
			cycle := append(slices.Clone(d.path[start:]), neighbor) // Close the cycle
			d.cycles = append(d.cycles, &CircularDependency{Cycle: normalizeCycle(cycle)})
		}
	}

	d.path = d.path[:len(d.path)-1]
}

// normalizeCycle rotates a closed cycle to start and end with the smallest element
func normalizeCycle(cycle []string) []string {
	open := cycle[:len(cycle)-1]
	first := slices.Index(open, slices.Min(open))
	return append(slices.Concat(open[first:], open[:first]), open[first])
}

// FormatCycle returns a human-readable representation of a circular dependency
func (cd *CircularDependency) FormatCycle() string {
	if len(cd.Cycle) == 0 {
		return ""
	}
	return strings.Join(cd.Cycle, " -> ")
}
