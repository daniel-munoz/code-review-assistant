package python

import (
	"fmt"
	"os"
	"sort"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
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
		fmt.Fprintf(logging.Default().Copy(os.Stderr, "dependencies"), "Warning: Failed to read the project's dependencies: %v\n", err)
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
			Files:               []string{file.FilePath},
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

	return dependencies.FindCycles(r.importsAtLoad(files)), nil
}

// graphKinds translates import categories for the dependency graph.
var graphKinds = map[category]string{
	stdlib:   dependencies.KindStdlib,
	internal: dependencies.KindInternal,
	external: dependencies.KindExternal,
}

// DependencyGraph returns the graph of the modules and what they import.
// Deferred imports are drawn, but never as part of a cycle.
func (a *DependencyAnalyzer) DependencyGraph(files []*parser.FileMetrics) (*dependencies.Graph, error) {
	r, err := newResolver(a.projectPath, a.manifest, files)
	if err != nil {
		return nil, err
	}

	b := dependencies.NewGraphBuilder(dependencies.CyclicLinks(r.importsAtLoad(files)))
	for _, file := range files {
		module := r.moduleName(file.FilePath)
		b.AddPackage(module)
		for _, statement := range file.ImportStatements {
			for _, target := range r.resolve(file.FilePath, statement) {
				b.AddImport(module, target.name, graphKinds[target.category])
			}
		}
	}
	return b.Build(), nil
}

// importsAtLoad maps each analyzed module to the ones that importing it runs.
func (r *resolver) importsAtLoad(files []*parser.FileMetrics) map[string][]string {
	graph := make(map[string][]string, len(files))
	for _, file := range files {
		module := r.moduleName(file.FilePath)
		graph[module] = r.importedAtLoad(module, file)
	}
	return graph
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
