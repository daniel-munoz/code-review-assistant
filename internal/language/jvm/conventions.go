package jvm

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

// includedBuildRe matches a build that a settings file includes, which can have
// plugins for the project.
var includedBuildRe = regexp.MustCompile(`\bincludeBuild\s*\(?\s*['"]([^'"]+)['"]`)

// jacocoPluginRes match how the code of a plugin applies JaCoCo, in addition to
// how a build file does.
var jacocoPluginRes = append([]*regexp.Regexp{
	regexp.MustCompile(`\bapply\s*\(\s*['"]jacoco['"]`),
	regexp.MustCompile(`\bapply\s*[<(]\s*JacocoPlugin\b`),
	regexp.MustCompile(`\bapply\s+plugin\s*:\s*JacocoPlugin\b`),
}, jacocoApplyRes...)

// xmlReportRe matches code that turns the XML report of JaCoCo on.
var xmlReportRe = regexp.MustCompile(`\b(?:xml|getXml\(\))[\s.{]*(?:required|getRequired\(\)|enabled|isEnabled)[\s=.(]*(?:set\s*\(\s*)?true\b`)

// convention is a file with code of a plugin that the project itself has.
type convention struct {
	path    string // Relative to the project
	content string // Without comments
}

// detectInConventions looks for the coverage plugin in the project's own
// plugins, if its build files don't name one. JaCoCo writes no XML report unless
// the build asks for it, and running all tests to find that out takes long, so
// this needs to see that it does.
func detectInConventions(projectPath, buildFiles string) (*gradleTask, error) {
	conventions := readConventions(projectPath, buildFiles)
	for _, c := range conventions {
		if strings.Contains(c.content, koverPluginID) {
			return koverTask(), nil
		}
	}

	var without []string
	for _, c := range conventions {
		if !matchesAny(jacocoPluginRes, c.content) {
			continue
		}
		if xmlReportRe.MatchString(c.content) || xmlReportRe.MatchString(buildFiles) {
			return jacocoTask(), nil
		}
		without = append(without, c.path)
	}
	if len(without) > 0 {
		return nil, &coverage.UnavailableError{Reason: fmt.Sprintf("%s applies JaCoCo, but doesn't turn on the XML report that CRA reads; set xml.required = true in the reports of its jacocoTestReport task",
			strings.Join(without, " and "))}
	}
	return nil, &coverage.UnavailableError{Reason: fmt.Sprintf("no coverage plugin detected in the Gradle build files, buildSrc and included builds; apply Kover (%s) or JaCoCo to enable coverage", koverPluginID)}
}

// readConventions returns the scripts and plugin sources in buildSrc and in the
// builds that the project includes.
func readConventions(projectPath, buildFiles string) []convention {
	dirs := []string{"buildSrc"}
	for _, m := range includedBuildRe.FindAllStringSubmatch(buildFiles, -1) {
		dirs = append(dirs, filepath.FromSlash(m[1]))
	}

	var found []convention
	for _, dir := range dirs {
		for _, path := range pluginSources(filepath.Join(projectPath, dir)) {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			relative, err := filepath.Rel(projectPath, path)
			if err != nil {
				relative = path
			}
			found = append(found, convention{path: filepath.ToSlash(relative), content: stripComments(string(data))})
		}
	}
	return found
}

// outsideSources are the directories of a build that don't have its plugins.
var outsideSources = map[string]bool{"build": true, "test": true, ".gradle": true, ".git": true}

// pluginSources lists the files in dir that can have the code of a plugin. What
// it can't read has none.
func pluginSources(dir string) []string {
	var paths []string
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
		case entry.IsDir() && outsideSources[entry.Name()]:
			return filepath.SkipDir
		case isPluginSource(path):
			paths = append(paths, path)
		}
		return nil
	})
	return paths
}

func isPluginSource(path string) bool {
	switch filepath.Ext(path) {
	case ".kts", ".gradle", ".kt", ".groovy", ".java":
		return true
	}
	return false
}

func matchesAny(expressions []*regexp.Regexp, content string) bool {
	for _, re := range expressions {
		if re.MatchString(content) {
			return true
		}
	}
	return false
}
