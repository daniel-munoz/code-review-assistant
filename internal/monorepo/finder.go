package monorepo

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/language/jvm"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// manifests maps the files that make a directory a project to a language that
// uses them. tsconfig.json is missing on purpose: one project can have several.
var manifests = map[string]string{
	"go.mod":              "go",
	"package.json":        "javascript",
	"pyproject.toml":      "python",
	"setup.py":            "python",
	"requirements.txt":    "python",
	"pom.xml":             "java",
	"build.gradle":        "java",
	"build.gradle.kts":    "java",
	"settings.gradle":     "java",
	"settings.gradle.kts": "java",
}

// IsManifest reports whether a file with this name makes a directory a project.
func IsManifest(name string) bool { return manifests[name] != "" }

// finder looks for projects with one walk through the repository.
type finder struct {
	cfg       *config.Config
	root      string
	languages []language.Language // every supported one, by name
	exclude   []string

	found   map[string][]string // the manifest files in each directory
	sources []sourceFile
}

// sourceFile is a file of a supported language, relative to the root.
type sourceFile struct {
	path string
	lang language.Language
}

func newFinder(cfg *config.Config, root string) (*finder, error) {
	f := &finder{
		cfg:       cfg,
		root:      root,
		languages: language.All(),
		exclude:   slices.Concat(cfg.Analysis.ExcludePatterns, language.InstalledPackages),
		found:     map[string][]string{},
	}
	sort.Slice(f.languages, func(i, j int) bool { return f.languages[i].Name() < f.languages[j].Name() })
	if name := cfg.Language; name != "" && name != "auto" && name != "all" {
		if _, ok := language.Get(name); !ok {
			return nil, problem.UnknownValue("--language", name, config.Options("language"))
		}
	}
	return f, nil
}

// walk records the manifest and source files of the repository. Paths that
// can't be read are skipped here; parsing reports them.
func (f *finder) walk() {
	_ = filepath.WalkDir(f.root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if parser.ShouldExclude(file, f.root, f.exclude) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if rel, err := filepath.Rel(f.root, file); err == nil {
			f.record(filepath.ToSlash(rel))
		}
		return nil
	})
}

func (f *finder) record(file string) {
	for _, lang := range f.languages {
		if parser.HasMatchingExtension(file, lang.Extensions()) {
			f.sources = append(f.sources, sourceFile{path: file, lang: lang})
			break
		}
	}
	dir, name := path.Dir(file), path.Base(file)
	lang, ok := language.Get(manifests[name])
	// The language's own excludes tell a project from build output and fixtures.
	if ok && !isHidden(dir) && !parser.ShouldExclude(file, ".", lang.DefaultExcludePatterns()) {
		f.found[dir] = append(f.found[dir], name)
	}
}

func isHidden(dir string) bool {
	return dir != "." && (strings.HasPrefix(dir, ".") || strings.Contains(dir, "/."))
}

// candidates returns the directories with a manifest file, without the modules
// of a Gradle or Maven build that is in the list itself.
func (f *finder) candidates() []string {
	modules := map[string]bool{}
	var builds []string // directories with Gradle settings
	for dir, names := range f.found {
		if slices.Contains(names, "pom.xml") {
			for _, module := range jvm.MavenModules(filepath.Join(f.root, dir)) {
				modules[path.Join(dir, module)] = true
			}
		}
		if slices.ContainsFunc(names, isGradleSettings) {
			builds = append(builds, dir)
		}
	}

	var dirs []string
	for dir, names := range f.found {
		own := slices.ContainsFunc(names, func(name string) bool {
			switch {
			case name == "pom.xml":
				return !modules[dir]
			case strings.HasPrefix(name, "build.gradle"):
				return !slices.ContainsFunc(builds, func(build string) bool {
					rel, inside := below(build, dir)
					return inside && rel != "."
				})
			}
			return true
		})
		if own {
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	return dirs
}

func isGradleSettings(name string) bool { return strings.HasPrefix(name, "settings.gradle") }

// hasSources reports whether the project has files in the languages to analyze.
func (f *finder) hasSources(p *Project) bool {
	exclude := p.nestedPatterns()
	return slices.ContainsFunc(f.sources, func(file sourceFile) bool {
		rel, inside := below(p.Path, file.path)
		return inside && slices.Contains(p.Languages, file.lang) &&
			!parser.ShouldExclude(rel, ".", exclude) &&
			!parser.ShouldExclude(rel, ".", file.lang.DefaultExcludePatterns())
	})
}

// outside returns the source files that belong to no project.
func (f *finder) outside(projects []*Project) []string {
	var dirs []string
	for _, p := range projects {
		dirs = append(append(dirs, p.Path), p.Config.Shared...)
	}
	var files []string
	for _, file := range f.sources {
		if f.wants(file.lang) && !parser.ShouldExclude(file.path, ".", file.lang.DefaultExcludePatterns()) &&
			!slices.ContainsFunc(dirs, func(dir string) bool { _, inside := below(dir, file.path); return inside }) {
			files = append(files, file.path)
		}
	}
	return files
}

// wants reports whether --language covers lang in some project.
func (f *finder) wants(lang language.Language) bool {
	switch f.cfg.Language {
	case "", "auto", "all":
		return true
	}
	return f.cfg.Language == lang.Name()
}
