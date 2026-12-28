package kotlin

import (
	"sort"
	"strings"
	"unicode"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// rootPackage is the shared label for the default/unnamed package: files
// with no package declaration in dependency analysis, and JaCoCo's empty
// package name in coverage reports.
const rootPackage = "(root)"

// stdlibPrefixes identify Kotlin/JVM standard library imports. kotlinx.* is
// deliberately NOT here: kotlinx libraries (coroutines, serialization, ...)
// are separate artifacts added via Gradle, so they count as external.
var stdlibPrefixes = []string{"kotlin.", "java.", "javax."}

// DependencyAnalyzer analyzes Kotlin package dependencies.
//
// Unlike the Go and JS analyzers it reads no manifest: the set of internal
// packages is derived from the `package` declarations of the analyzed files
// themselves, and the unit of analysis is the declared Kotlin package (not
// the directory).
type DependencyAnalyzer struct{}

// NewDependencyAnalyzer creates a new Kotlin dependency analyzer. The
// projectPath argument is required by the language.Language interface but
// unused: internal packages come from the files' own package declarations.
func NewDependencyAnalyzer(projectPath string) (*DependencyAnalyzer, error) {
	return &DependencyAnalyzer{}, nil
}

// Analyze categorizes imports for every declared package.
func (a *DependencyAnalyzer) Analyze(files []*parser.FileMetrics) ([]*dependencies.PackageDependencies, error) {
	declared := declaredPackages(files)

	var results []*dependencies.PackageDependencies
	for pkgName, pkgFiles := range groupByPackage(files) {
		importSet := make(map[string]bool)
		for _, file := range pkgFiles {
			for _, imp := range file.Imports {
				importSet[imp] = true
			}
		}

		var stdlibImports, internalImports, externalImports []string
		for imp := range importSet {
			switch categorizeImport(imp, declared) {
			case "stdlib":
				stdlibImports = append(stdlibImports, imp)
			case "internal":
				internalImports = append(internalImports, imp)
			case "external":
				externalImports = append(externalImports, imp)
			}
		}
		sort.Strings(stdlibImports)
		sort.Strings(internalImports)
		sort.Strings(externalImports)

		results = append(results, &dependencies.PackageDependencies{
			PackageName:         pkgName,
			StdlibImports:       stdlibImports,
			InternalImports:     internalImports,
			ExternalImports:     externalImports,
			TotalImports:        len(importSet),
			ExternalImportCount: len(externalImports),
		})
	}

	sort.Slice(results, func(i, j int) bool { return results[i].PackageName < results[j].PackageName })
	return results, nil
}

// DetectCircularDependencies finds circular import chains between declared
// packages. Only internal (project-declared) targets become graph edges;
// self-edges are excluded so intra-package imports never report a cycle.
func (a *DependencyAnalyzer) DetectCircularDependencies(files []*parser.FileMetrics) ([]*dependencies.CircularDependency, error) {
	return dependencies.FindCycles(internalImports(files, declaredPackages(files))), nil
}

// DependencyGraph returns the graph of the declared packages. Imports name a
// class or function, so they are drawn as the package that has it.
func (a *DependencyAnalyzer) DependencyGraph(files []*parser.FileMetrics) (*dependencies.Graph, error) {
	declared := declaredPackages(files)
	b := dependencies.NewGraphBuilder(dependencies.CyclicLinks(internalImports(files, declared)))
	for pkgName, pkgFiles := range groupByPackage(files) {
		b.AddPackage(pkgName)
		for _, file := range pkgFiles {
			for _, imp := range file.Imports {
				target := internalTarget(imp, declared)
				if target == "" {
					target = importedPackage(imp)
				}
				b.AddImport(pkgName, target, categorizeImport(imp, declared))
			}
		}
	}
	return b.Build(), nil
}

// importedPackage guesses the package of an import from outside the project.
// The last part names a class or function, and by convention only classes start
// with a capital letter, so java.util.Map.Entry is in java.util.
func importedPackage(imp string) string {
	segments := strings.Split(imp, ".")
	end := max(1, len(segments)-1)
	for i := 1; i < end; i++ {
		if unicode.IsUpper([]rune(segments[i] + " ")[0]) {
			end = i
		}
	}
	return strings.Join(segments[:end], ".")
}

// internalImports maps each declared package to the ones it imports.
func internalImports(files []*parser.FileMetrics, declared map[string]bool) map[string][]string {
	graph := make(map[string][]string)
	for pkgName, pkgFiles := range groupByPackage(files) {
		seen := make(map[string]bool)
		edges := []string{}
		for _, file := range pkgFiles {
			for _, imp := range file.Imports {
				target := internalTarget(imp, declared)
				if target == "" || target == pkgName || seen[target] {
					continue
				}
				seen[target] = true
				edges = append(edges, target)
			}
		}
		sort.Strings(edges)
		graph[pkgName] = edges
	}
	return graph
}

// declaredPackages collects the set of packages declared in the project.
func declaredPackages(files []*parser.FileMetrics) map[string]bool {
	declared := make(map[string]bool)
	for _, file := range files {
		if file.PackageName != "" {
			declared[file.PackageName] = true
		}
	}
	return declared
}

// groupByPackage groups files by declared package, with undeclared files
// under rootPackage.
func groupByPackage(files []*parser.FileMetrics) map[string][]*parser.FileMetrics {
	groups := make(map[string][]*parser.FileMetrics)
	for _, file := range files {
		name := file.PackageName
		if name == "" {
			name = rootPackage
		}
		groups[name] = append(groups[name], file)
	}
	return groups
}

// internalTarget returns the declared package an import resolves to, or ""
// when the import is not internal to the project. It walks dot-segments from
// the right so imports of nested classes, companion objects, and enum entries
// (e.g. com.example.alpha.Alpha.Companion) resolve to their declared package.
func internalTarget(imp string, declared map[string]bool) string {
	for c := strings.TrimSuffix(imp, ".*"); c != ""; {
		if declared[c] {
			return c
		}
		i := strings.LastIndex(c, ".")
		if i < 0 {
			return ""
		}
		c = c[:i]
	}
	return ""
}

// categorizeImport classifies an import as internal, stdlib, or external.
// Internal is checked first (mirroring the Go analyzer): a project could in
// principle declare a package under a stdlib-looking prefix, and the
// project's own declaration wins.
func categorizeImport(imp string, declared map[string]bool) string {
	if internalTarget(imp, declared) != "" {
		return "internal"
	}
	for _, prefix := range stdlibPrefixes {
		if strings.HasPrefix(imp, prefix) {
			return "stdlib"
		}
	}
	return "external"
}
