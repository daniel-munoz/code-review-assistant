package jvm

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

// Modules are identified by their directory, which for Gradle is also their path
// in the usual layout. The root project is the empty string.
const (
	rootModule     = ""
	rootModuleName = "(root project)"
)

// failedTaskRe matches Gradle's report of a failed task and captures its path.
var failedTaskRe = regexp.MustCompile(`Execution failed for task '(:[^']+)'`)

// upToDateTaskRe matches a task whose output Gradle kept because nothing
// changed since it was produced, and captures its path.
var upToDateTaskRe = regexp.MustCompile(`(?m)^> Task (:\S+) UP-TO-DATE\s*$`)

// sharedConfigRe matches a root build file that configures its subprojects.
var sharedConfigRe = regexp.MustCompile(`\b(subprojects|allprojects)\b`)

// moduleSet is a set of module names.
type moduleSet map[string]bool

// moduleOf returns the module a report path belongs to: the directory above
// the report's build directory.
func moduleOf(projectPath, report string) string {
	first := firstDirectory(projectPath, report)
	if first == "build" {
		return rootModule
	}
	return first
}

// firstDirectory returns the part of path right below the project, or
// rootModule if path is the project or isn't in it. Gradle resolves the links
// in its paths, so either can have them.
func firstDirectory(projectPath, path string) string {
	rel, err := filepath.Rel(realPath(projectPath), realPath(path))
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return rootModule
	}
	first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	return first
}

// realPath returns the absolute path without links, or path if there is none.
func realPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if real, err := filepath.EvalSymlinks(absolute); err == nil {
		return real
	}
	return absolute
}

// splitTaskPath splits a Gradle task path such as ":server:test" into its
// first-level module and the rest. Root project tasks have no module.
func splitTaskPath(path string) (module, task string) {
	path = strings.TrimPrefix(path, ":")
	module, task, found := strings.Cut(path, ":")
	if !found {
		return rootModule, path
	}
	return module, task
}

// upToDateModules returns the modules whose taskName Gradle found up to date.
func upToDateModules(output, taskName string) moduleSet {
	modules := moduleSet{}
	for _, m := range upToDateTaskRe.FindAllStringSubmatch(output, -1) {
		if module, task := splitTaskPath(m[1]); task == taskName {
			modules[module] = true
		}
	}
	return modules
}

// failedTasks maps each module to the first of its tasks that failed.
func failedTasks(output string) map[string]string {
	failed := map[string]string{}
	for _, m := range failedTaskRe.FindAllStringSubmatch(output, -1) {
		module, _ := splitTaskPath(m[1])
		if _, ok := failed[module]; !ok {
			failed[module] = m[1]
		}
	}
	return failed
}

// missingModules lists the root project and first-level modules that should
// have a coverage report but aren't in reported. A module should have one if
// a task of its own failed, if an earlier run left one (it is in known), or if
// it has tests and its build applies the coverage plugin. The first two catch
// modules that get the plugin from a convention plugin, which the build-file
// scan can't see.
func missingModules(projectPath string, task *gradleTask, reported, known moduleSet, output string) []coverage.MissingModule {
	failed := failedTasks(output)
	rootBuild := readBuildFile(projectPath)
	shared := sharedConfigRe.MatchString(rootBuild) && task.appliedIn(rootBuild)

	missing := []coverage.MissingModule{}
	for _, module := range candidateModules(projectPath) {
		if reported[module] {
			continue
		}
		dir := filepath.Join(projectPath, module)
		if failed[module] != "" || known[module] || measuresTests(dir, task, shared) {
			missing = append(missing, newMissingModule(module, failed[module]))
		}
	}
	return missing
}

// measuresTests reports whether dir is a Gradle module with tests whose
// coverage the task measures. shared means the root build file applies the
// plugin to every module.
func measuresTests(dir string, task *gradleTask, shared bool) bool {
	return isGradleModule(dir) && hasTests(dir) && (shared || task.appliedIn(readBuildFile(dir)))
}

// newMissingModule describes a module without a report. failedTask is empty
// when none of its tasks failed, e.g. because Gradle never got to them.
func newMissingModule(module, failedTask string) coverage.MissingModule {
	m := coverage.MissingModule{Name: module, Reason: "no new report"}
	if module == rootModule {
		m.Name = rootModuleName
	}
	if failedTask != "" {
		m.Reason += " (Gradle task " + failedTask + " failed)"
	}
	return m
}

// candidateModules returns the root project and every first-level directory.
func candidateModules(projectPath string) []string {
	modules := []string{rootModule}
	entries, err := os.ReadDir(projectPath)
	if err != nil {
		return modules
	}
	for _, entry := range entries {
		if entry.IsDir() {
			modules = append(modules, entry.Name())
		}
	}
	return modules
}

// buildFileNames are the Gradle build scripts a module can have.
var buildFileNames = []string{"build.gradle", "build.gradle.kts"}

func isGradleModule(dir string) bool {
	for _, name := range buildFileNames {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// readBuildFile returns the module's build script without comments, or "".
func readBuildFile(dir string) string {
	var sb strings.Builder
	for _, name := range buildFileNames {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			sb.Write(data)
			sb.WriteByte('\n')
		}
	}
	return stripComments(sb.String())
}

// hasTests reports whether the module has a test source set: src/test, or a
// multiplatform one such as src/jvmTest.
func hasTests(dir string) bool {
	entries, err := os.ReadDir(filepath.Join(dir, "src"))
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() && (entry.Name() == "test" || strings.HasSuffix(entry.Name(), "Test")) {
			return true
		}
	}
	return false
}
