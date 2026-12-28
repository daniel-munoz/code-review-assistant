package python

import (
	"fmt"
	"os"
	"sort"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// DependencyAnalyzer analyzes the imports of Python modules. Its unit is the
// module (one file), because that is what circular imports are made of.
type DependencyAnalyzer struct {
	projectPath string
	manifest    *manifest
}

// NewDependencyAnalyzer creates an analyzer that knows the packages declared in
// the project's pyproject.toml and requirements.txt. A manifest that can't be
// read is reported on stderr: imports can be analyzed without it.
func NewDependencyAnalyzer(projectPath string) (*DependencyAnalyzer, error) {
	m, err := readManifest(projectPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Failed to read the project's dependencies: %v\n", err)
	}
	return &DependencyAnalyzer{projectPath: projectPath, manifest: m}, nil
}

// DeclaredDependencies returns the normalized names of the declared packages.
func (a *DependencyAnalyzer) DeclaredDependencies() []string {
	return a.manifest.declaredNames()
}

// Analyze categorizes the imports of every module. External imports are listed
// by package, so several modules of one package count once.
func (a *DependencyAnalyzer) Analyze(files []*parser.FileMetrics) ([]*dependencies.PackageDependencies, error) {
	r, err := newResolver(a.projectPath, a.manifest, files)
	if err != nil {
		return nil, err
	}

	results := make([]*dependencies.PackageDependencies, 0, len(files))
	for _, file := range files {
		names := map[category]map[string]bool{stdlib: {}, internal: {}, external: {}}
		for _, statement := range file.ImportStatements {
			for _, target := range r.resolve(file.FilePath, statement) {
				names[target.category][target.name] = true
			}
		}
		module := r.moduleName(file.FilePath)
		delete(names[internal], module)

		result := &dependencies.PackageDependencies{
			PackageName:         module,
			StdlibImports:       sortedKeys(names[stdlib]),
			InternalImports:     sortedKeys(names[internal]),
			ExternalImports:     sortedKeys(names[external]),
			ExternalImportCount: len(names[external]),
		}
		result.TotalImports = len(names[stdlib]) + len(names[internal]) + len(names[external])
		results = append(results, result)
	}

	sort.Slice(results, func(i, j int) bool { return results[i].PackageName < results[j].PackageName })
	return results, nil
}

// DetectCircularDependencies finds circular imports between modules. Deferred
// imports (in a function, or under TYPE_CHECKING) don't count: they are the
// usual way to break a cycle.
func (a *DependencyAnalyzer) DetectCircularDependencies(files []*parser.FileMetrics) ([]*dependencies.CircularDependency, error) {
	r, err := newResolver(a.projectPath, a.manifest, files)
	if err != nil {
		return nil, err
	}

	graph := make(map[string][]string, len(files))
	for _, file := range files {
		module := r.moduleName(file.FilePath)
		graph[module] = r.importedAtLoad(module, file)
	}
	return dependencies.FindCycles(graph), nil
}

// importedAtLoad returns the other analyzed modules that importing file runs.
func (r *resolver) importedAtLoad(module string, file *parser.FileMetrics) []string {
	targets := make(map[string]bool)
	for _, statement := range file.ImportStatements {
		if statement.Deferred {
			continue
		}
		for _, target := range r.resolve(file.FilePath, statement) {
			if target.analyzed && target.name != module {
				targets[target.name] = true
			}
		}
	}
	return sortedKeys(targets)
}

// sortedKeys returns the members of a set in order, or nil if it is empty.
func sortedKeys(set map[string]bool) []string {
	var keys []string
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
