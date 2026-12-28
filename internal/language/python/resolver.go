package python

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// category says where an imported module comes from.
type category int

const (
	stdlib category = iota
	internal
	external
)

// importTarget is a module or package that an import statement loads.
type importTarget struct {
	category category
	name     string // Dotted module name, or the package name if external
	analyzed bool   // True for a module among the analyzed files
}

// resolver finds the modules that import statements refer to. It looks for
// them on disk, as Python does, so excluded files such as tests are still
// recognized as part of the project.
type resolver struct {
	manifest *manifest
	base     string            // Directory that module names start from
	roots    []string          // Directories to look for absolute imports in
	names    map[string]string // Names of the analyzed modules, by absolute path
	modules  map[string]string // Cache of findModule
}

func newResolver(projectPath string, m *manifest, files []*parser.FileMetrics) (*resolver, error) {
	project, err := filepath.Abs(projectPath)
	if err != nil {
		return nil, err
	}

	r := &resolver{manifest: m, base: project, names: make(map[string]string), modules: make(map[string]string)}
	if !hasManifest(project) {
		r.base = importRoot(project, nil)
	}

	paths := make([]string, 0, len(files))
	for _, file := range files {
		path, err := filepath.Abs(file.FilePath)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)

	r.addRoots(paths)
	r.nameModules(paths)
	return r, nil
}

// addRoots collects the directories that Python would import from: the
// project, each directory below it with its own manifest, and their src/.
func (r *resolver) addRoots(paths []string) {
	seen := make(map[string]bool)
	add := func(dir string) {
		r.roots = append(r.roots, dir)
		src := filepath.Join(dir, "src")
		if source.Exists(src) && !isRegularPackage(src) {
			r.roots = append(r.roots, src)
		}
	}

	add(r.base)
	seen[r.base] = true
	for _, path := range paths {
		for dir := filepath.Dir(path); !seen[dir] && isWithin(dir, r.base); dir = filepath.Dir(dir) {
			seen[dir] = true
			if hasManifest(dir) && !isRegularPackage(dir) {
				add(dir)
			}
		}
	}
}

// nameModules gives every analyzed file a unique name. When two files would
// share one, such as x.py and src/x.py, the second is named by its path.
func (r *resolver) nameModules(paths []string) {
	taken := make(map[string]bool)
	for _, path := range paths {
		name := r.dottedName(path)
		if taken[name] {
			name = r.relative(path)
		}
		taken[name] = true
		r.names[path] = name
	}
}

// moduleName returns the name of an analyzed file.
func (r *resolver) moduleName(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return r.names[abs]
}

// dottedName converts the path of a module or a package directory to a dotted
// name. The project's own src/ is not part of the name.
func (r *resolver) dottedName(path string) string {
	name := strings.TrimSuffix(r.relative(path), ".py")
	if len(r.roots) > 1 && r.roots[1] == filepath.Join(r.base, "src") {
		name = strings.TrimPrefix(name, "src/")
	}
	name = strings.TrimSuffix(name, "/__init__")
	return strings.ReplaceAll(name, "/", ".")
}

func (r *resolver) relative(path string) string {
	rel, err := filepath.Rel(r.base, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// resolve returns what an import statement in file loads. That can be several
// modules: "from app import db, models" loads both app.db and app.models.
func (r *resolver) resolve(file string, statement parser.ImportStatement) []importTarget {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil
	}

	module := strings.TrimLeft(statement.Module, ".")
	if dots := len(statement.Module) - len(module); dots > 0 {
		dir := filepath.Dir(file)
		for ; dots > 1; dots-- {
			dir = filepath.Dir(dir)
		}
		return r.internalTargets(modulePath(dir, module), statement.Names)
	}
	return r.resolveAbsolute(file, statement)
}

// resolveAbsolute follows the order of sys.path: the project's modules, the
// standard library, then installed packages. A directory without __init__.py
// comes last, because Python prefers any regular module over it.
func (r *resolver) resolveAbsolute(file string, statement parser.ImportStatement) []importTarget {
	top, _, _ := strings.Cut(statement.Module, ".")
	if root := r.rootOfRegular(file, top); root != "" {
		return r.internalTargets(modulePath(root, statement.Module), statement.Names)
	}
	if stdlibModules[top] {
		return []importTarget{{category: stdlib, name: statement.Module}}
	}
	return r.resolveExternal(file, statement)
}

// rootOfRegular returns the root that has a module or regular package named
// top, or "". Only a root that contains file can hide the standard library.
func (r *resolver) rootOfRegular(file, top string) string {
	roots, others := r.rootsFor(file)
	if !stdlibModules[top] {
		roots = append(roots, others...)
	}
	for _, root := range roots {
		if r.findModule(filepath.Join(root, top)) != "" {
			return root
		}
	}
	return ""
}

// resolveExternal returns the packages that an import needs. If the project
// declares none of them, it can still be an import of the project's own code.
func (r *resolver) resolveExternal(file string, statement parser.ImportStatement) []importTarget {
	packages, declared := r.manifest.packagesFor(statement.Module, statement.Names)
	if !declared {
		if targets := r.resolveUndeclared(file, statement); targets != nil {
			return targets
		}
	}
	targets := make([]importTarget, 0, len(packages))
	for _, name := range packages {
		targets = append(targets, importTarget{category: external, name: name})
	}
	return targets
}

// resolveUndeclared looks for a module of the project in directories without
// __init__.py and next to the importing file. It returns nil if there is none.
func (r *resolver) resolveUndeclared(file string, statement parser.ImportStatement) []importTarget {
	own, others := r.rootsFor(file)
	dir := filepath.Dir(file)
	candidates := append(append(own, others...), importRoot(dir, r.roots), dir)
	for _, root := range candidates {
		if path := modulePath(root, statement.Module); r.isModuleImport(path, statement.Names) {
			return r.internalTargets(path, statement.Names)
		}
	}

	top, _, _ := strings.Cut(statement.Module, ".")
	if r.manifest.name != "" && normalizeName(top) == r.manifest.name {
		return []importTarget{{category: internal, name: statement.Module}}
	}
	return nil
}

// isModuleImport reports whether path is a module, or a directory with one of
// the imported names as a module.
func (r *resolver) isModuleImport(path string, names []string) bool {
	if r.findModule(path) != "" {
		return true
	}
	for _, name := range names {
		if r.findModule(filepath.Join(path, name)) != "" {
			return true
		}
	}
	return false
}

// rootsFor returns the roots that contain file, the closest first, and the
// remaining ones.
func (r *resolver) rootsFor(file string) (own, others []string) {
	for _, root := range r.roots {
		if isWithin(file, root) {
			own = append(own, root)
		} else {
			others = append(others, root)
		}
	}
	sort.SliceStable(own, func(i, j int) bool { return len(own[i]) > len(own[j]) })
	return own, others
}

// internalTargets returns the modules of the project that are loaded by
// importing names from the module or package at path.
func (r *resolver) internalTargets(path string, names []string) []importTarget {
	if len(names) == 0 {
		return []importTarget{r.internalTarget(path)}
	}
	targets := make([]importTarget, 0, len(names))
	for _, name := range names {
		if submodule := filepath.Join(path, name); r.findModule(submodule) != "" {
			targets = append(targets, r.internalTarget(submodule))
		} else {
			targets = append(targets, r.internalTarget(path))
		}
	}
	return targets
}

func (r *resolver) internalTarget(path string) importTarget {
	if module := r.findModule(path); module != "" {
		path = module
	}
	if name, ok := r.names[path]; ok {
		return importTarget{category: internal, name: name, analyzed: true}
	}
	return importTarget{category: internal, name: r.dottedName(path)}
}

// findModule returns the file of the module or regular package at path, which
// has no extension, or "" if there is none.
func (r *resolver) findModule(path string) string {
	if found, ok := r.modules[path]; ok {
		return found
	}
	found := ""
	for _, candidate := range []string{filepath.Join(path, "__init__.py"), path + ".py"} {
		if source.IsFile(candidate) {
			found = candidate
			break
		}
	}
	r.modules[path] = found
	return found
}

// modulePath returns the path of a dotted module below root, without extension.
func modulePath(root, module string) string {
	return filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(module, ".", "/")))
}

// importRoot returns the directory that the package containing dir is imported
// from: the closest one that is not a regular package, or is one of the roots.
func importRoot(dir string, roots []string) string {
	for isRegularPackage(dir) {
		for _, root := range roots {
			if dir == root {
				return dir
			}
		}
		dir = filepath.Dir(dir)
	}
	return dir
}

func isRegularPackage(dir string) bool {
	return source.IsFile(filepath.Join(dir, "__init__.py"))
}

// isWithin reports whether path is dir or below it.
func isWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
