package language

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

var (
	// registry holds all registered language providers
	registry = make(map[string]Language)
	// registryMu protects concurrent access to the registry
	registryMu sync.RWMutex
)

// InstalledPackages holds directories of third-party code. The default excludes
// of a language apply only to its own files, but these directories can contain
// files in any language: node-gyp installs Python files in node_modules.
var InstalledPackages = []string{
	"**/node_modules/**",
	"**/.yarn/**",
	"vendor/**",
	"**/venv/**",
	"**/.venv/**",
	"**/site-packages/**",
	"**/.tox/**",
	"**/.gradle/**",
}

// Register adds a language provider to the registry.
// This is typically called from init() functions in language packages.
// Panics if a language with the same name is already registered.
func Register(lang Language) {
	registryMu.Lock()
	defer registryMu.Unlock()

	name := lang.Name()
	if _, exists := registry[name]; exists {
		panic(fmt.Sprintf("language already registered: %s", name))
	}
	registry[name] = lang
}

// Get retrieves a language provider by name.
// Returns the language and true if found, or nil and false if not found.
func Get(name string) (Language, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()

	lang, ok := registry[name]
	return lang, ok
}

// All returns all registered language providers.
func All() []Language {
	registryMu.RLock()
	defer registryMu.RUnlock()

	languages := make([]Language, 0, len(registry))
	for _, lang := range registry {
		languages = append(languages, lang)
	}
	return languages
}

// DetectLanguage auto-detects the primary language of a project.
//
// Detection is based on the presence of language-specific manifest files:
//   - go.mod → Go
//   - pyproject.toml, setup.py, requirements.txt → Python
//   - package.json, tsconfig.json → JavaScript/TypeScript
//   - Gradle build files, pom.xml → Java or Kotlin, whichever has more files
//
// The first match wins; DetectLanguages returns them all.
//
// Returns an error if no supported language can be detected.
func DetectLanguage(projectPath string) (Language, error) {
	if languages := DetectLanguages(projectPath); len(languages) > 0 {
		return languages[0], nil
	}
	message := "could not detect language in " + projectPath
	if info, err := os.Stat(projectPath); err == nil && !info.IsDir() {
		return nil, problem.New(problem.NoLanguage, message+": it is a file", "analyze the directory that it is in")
	}
	return nil, problem.New(problem.NoLanguage, message+": no supported manifest files found",
		"choose one with analyze --language, or language in the config file, or add its manifest file, such as go.mod, requirements.txt, package.json or pom.xml")
}

// DetectLanguages returns every language with a manifest file in the project
// directory, in the priority order of DetectLanguage. Files that match exclude
// don't count when telling Java from Kotlin.
func DetectLanguages(projectPath string, exclude ...string) []Language {
	// Check for language-specific manifest files in priority order
	// Only includes languages that are currently implemented
	manifestChecks := []struct {
		file     string
		langName string
	}{
		// Go: go.mod
		{"go.mod", "go"},
		// Python: pyproject.toml, setup.py, or requirements.txt
		{"pyproject.toml", "python"},
		{"setup.py", "python"},
		{"requirements.txt", "python"},
		// JavaScript/TypeScript: package.json or tsconfig.json
		{"package.json", "javascript"},
		{"tsconfig.json", "javascript"},
	}

	var found []Language
	seen := make(map[string]bool)
	for _, check := range manifestChecks {
		if seen[check.langName] || !fileExists(filepath.Join(projectPath, check.file)) {
			continue
		}
		if lang, ok := Get(check.langName); ok {
			seen[check.langName] = true
			found = append(found, lang)
		}
	}
	return append(found, detectJVMLanguages(projectPath, exclude)...)
}

// detectJVMLanguages tells Java from Kotlin in a Gradle or Maven project, since
// both use the same manifest files. The language with the most source files
// comes first, or Kotlin if they have as many. Tests and build output don't
// count. Without any source files, Gradle means Kotlin and Maven means Java.
func detectJVMLanguages(projectPath string, exclude []string) []Language {
	fallback := ""
	if fileExists(filepath.Join(projectPath, "pom.xml")) {
		fallback = "java"
	}
	for _, name := range []string{"settings.gradle.kts", "build.gradle.kts", "settings.gradle", "build.gradle"} {
		if fileExists(filepath.Join(projectPath, name)) {
			fallback = "kotlin"
		}
	}
	if fallback == "" {
		return nil
	}

	var found []Language
	files := make(map[string]int)
	for _, name := range []string{"kotlin", "java"} {
		lang, ok := Get(name)
		if !ok {
			continue
		}
		paths, _ := parser.FindFiles(projectPath, parser.FileFilter{Exclude: slices.Concat(lang.DefaultExcludePatterns(), exclude), Extensions: lang.Extensions()})
		if files[name] = len(paths); len(paths) > 0 {
			found = append(found, lang)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return files[found[i].Name()] > files[found[j].Name()] })
	if len(found) == 0 {
		if lang, ok := Get(fallback); ok {
			found = append(found, lang)
		}
	}
	return found
}

// fileExists checks if a file exists at the given path.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

// SupportedLanguages returns the names of all registered languages.
func SupportedLanguages() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()

	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	return names
}
