package jvm

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

// koverPluginID is the Gradle plugin id for Kover, JetBrains' Kotlin-first
// coverage tool. Its XML report is JaCoCo-format.
const koverPluginID = "org.jetbrains.kotlinx.kover"

// Default report locations per tool, for the root project and first-level
// subprojects (multi-module builds). They are for a run that can't list its
// reports.
var (
	koverReportGlobs = []string{
		filepath.Join("build", "reports", "kover", "report.xml"),
		filepath.Join("*", "build", "reports", "kover", "report.xml"),
	}
	jacocoReportGlobs = []string{
		filepath.Join("build", "reports", "jacoco", "test", "jacocoTestReport.xml"),
		filepath.Join("*", "build", "reports", "jacoco", "test", "jacocoTestReport.xml"),
	}
)

// gradleTask is the Gradle invocation that produces a coverage report.
type gradleTask struct {
	name        string           // for status/error messages, e.g. "koverXmlReport"
	args        []string         // Gradle CLI arguments
	reportGlobs []string         // where this tool writes its XML reports
	pluginRes   []*regexp.Regexp // ways a build file applies this tool's plugin
}

// appliedIn reports whether a build file applies this tool's plugin.
func (t *gradleTask) appliedIn(buildFile string) bool { return matchesAny(t.pluginRes, buildFile) }

func koverTask() *gradleTask {
	return &gradleTask{name: "koverXmlReport", args: []string{"koverXmlReport"}, reportGlobs: koverReportGlobs, pluginRes: koverApplyRes}
}

func jacocoTask() *gradleTask {
	return &gradleTask{name: "jacocoTestReport", args: []string{"test", "jacocoTestReport"}, reportGlobs: jacocoReportGlobs, pluginRes: jacocoApplyRes}
}

// Comment syntax across the scanned file types: /* */ and // in Gradle
// scripts, # in the version catalog (TOML). Stripping is lexical and does not
// track string literals, which is fine for a detection heuristic: it can only
// drop mentions, never invent an application.
var (
	blockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineCommentRe  = regexp.MustCompile(`(?m)(//|#).*$`)
)

// jacocoApplyRes match the ways a build actually applies the JaCoCo plugin:
// plugins-block entries (id 'jacoco', id("jacoco")), the legacy apply syntax
// (apply plugin: 'jacoco', apply(plugin = "jacoco")), and the Kotlin DSL
// type-safe accessor (a bare `jacoco` line inside plugins {}). Matching
// application forms instead of the substring "jacoco" keeps mentions in
// strings — e.g. it.name.startsWith("jacoco") — from triggering a doomed
// jacocoTestReport run.
var jacocoApplyRes = []*regexp.Regexp{
	regexp.MustCompile(`\bid\s*\(?\s*['"]jacoco['"]`),
	regexp.MustCompile(`\bapply\s*\(?\s*plugin\s*[:=]\s*['"]jacoco['"]`),
	regexp.MustCompile(`(?m)^\s*jacoco\s*$`),
}

// koverApplyRes match a build file that applies Kover, by plugin id or through
// a version catalog alias such as alias(libs.plugins.kover).
var koverApplyRes = []*regexp.Regexp{
	regexp.MustCompile(regexp.QuoteMeta(koverPluginID)),
	regexp.MustCompile(`\balias\s*\(\s*libs\.plugins\.[\w.]*kover`),
}

// classFileOffset is what a class file's major version adds to the JDK release.
const classFileOffset = 44

// unsupportedClassFileRe matches the Groovy failure produced when the JVM
// running Gradle is newer than that Gradle release supports. It captures the
// class file major version.
var unsupportedClassFileRe = regexp.MustCompile(`Unsupported class file major version (\d+)`)

func stripComments(s string) string {
	s = blockCommentRe.ReplaceAllString(s, " ")
	return lineCommentRe.ReplaceAllString(s, "")
}

// detectCoverageTask determines which coverage plugin the build applies.
// Kover wins when both are present (it is Kotlin-aware). The scan covers the
// root and one level of subprojects, matching common multi-module layouts.
// Comments are stripped first so a commented-out plugin or a passing mention
// never selects a task the build doesn't have. The project's own plugins come
// last.
func detectCoverageTask(projectPath string) (*gradleTask, error) {
	content := stripComments(readGradleBuildFiles(projectPath))

	if strings.Contains(content, koverPluginID) {
		return koverTask(), nil
	}
	if jacoco := jacocoTask(); jacoco.appliedIn(content) {
		return jacoco, nil
	}
	return detectInConventions(projectPath, content)
}

// readGradleBuildFiles concatenates the root and first-level subproject
// Gradle build/settings files, plus the version catalog (gradle/libs.versions.toml):
// modern builds declare plugins there and apply them via
// alias(libs.plugins.kover), so the plugin id never appears in the build
// file itself. Missing files are simply skipped.
func readGradleBuildFiles(projectPath string) string {
	patterns := []string{
		"build.gradle", "build.gradle.kts",
		"settings.gradle", "settings.gradle.kts",
		"*/build.gradle", "*/build.gradle.kts",
		filepath.Join("gradle", "libs.versions.toml"),
	}

	var sb strings.Builder
	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(projectPath, pattern))
		if err != nil {
			continue
		}
		for _, match := range matches {
			if data, err := os.ReadFile(match); err == nil {
				sb.Write(data)
				sb.WriteByte('\n')
			}
		}
	}
	return sb.String()
}

// gradleManifests are the files that make a directory a Gradle project.
var gradleManifests = []string{"settings.gradle.kts", "build.gradle.kts", "settings.gradle", "build.gradle"}

// gradleBuild implements buildTool for Gradle, with Kover or JaCoCo.
type gradleBuild struct {
	projectPath string
	executable  string
	task        *gradleTask
	reports     reportList
}

func newGradleBuild(projectPath string) (*gradleBuild, error) {
	executable, err := detectGradleCommand(projectPath)
	if err != nil {
		return nil, err
	}
	task, err := detectCoverageTask(projectPath)
	if err != nil {
		return nil, err
	}
	return &gradleBuild{projectPath: projectPath, executable: executable, task: task}, nil
}

// detectGradleCommand locates the Gradle wrapper or a gradle binary on PATH.
func detectGradleCommand(projectPath string) (string, error) {
	return findExecutable(projectPath, "Gradle", "gradle", "gradlew", "gradlew.bat")
}

func (b *gradleBuild) name() string { return "Gradle" }
func (b *gradleBuild) goal() string { return b.task.name }

func (b *gradleBuild) prepare(dir string) error { return b.reports.write(dir) }

// command runs the task with --continue, which lets independent modules finish
// (and write their reports) even when one module's tests fail, maximizing what
// a partial run can salvage.
func (b *gradleBuild) command() (string, []string) {
	return b.executable, slices.Concat(b.task.args, []string{"--continue"}, b.reports.args(b.task.name))
}

func (b *gradleBuild) findReports() []string {
	listed := b.reports.read()
	if len(listed) == 0 {
		return findReports(b.projectPath, b.task.reportGlobs)
	}
	var reports []string
	for _, report := range slices.Sorted(maps.Keys(listed)) {
		if isFile(report) {
			reports = append(reports, report)
		}
	}
	return reports
}

func (b *gradleBuild) moduleOf(report string) string {
	if project := b.reports.read()[report]; project != "" {
		return firstDirectory(b.projectPath, project)
	}
	return moduleOf(b.projectPath, report)
}

// keepsReports is true: Gradle doesn't rewrite a report that is up to date.
func (b *gradleBuild) keepsReports() bool { return true }

func (b *gradleBuild) upToDateModules(output string) moduleSet {
	return upToDateModules(output, b.task.name)
}

func (b *gradleBuild) missingModules(reported, known moduleSet, output string) []coverage.MissingModule {
	return missingModules(b.projectPath, b.task, reported, known, output)
}

func (b *gradleBuild) noReportHint() string {
	if listed := slices.Sorted(maps.Keys(b.reports.read())); len(listed) > 0 {
		return fmt.Sprintf("the %s task was to write %s; check that the project has tests, because the task is skipped without test data", b.task.name, strings.Join(listed, " and "))
	}
	if b.task.name == "jacocoTestReport" {
		return "check the jacocoTestReport report task configuration, which must turn on the XML report (reports { xml.required = true })"
	}
	return fmt.Sprintf("check the %s report task configuration", b.task.name)
}

func (b *gradleBuild) setupHint() string {
	if b.reports.xmlIsOff() {
		return fmt.Sprintf("JaCoCo doesn't write the XML report that CRA reads; set xml.required = true in the reports of the %s task", b.task.name)
	}
	return ""
}

// explain recognizes failures that Gradle's output doesn't explain well. Plugin
// detection is heuristic, so the task can turn out to be missing.
func (b *gradleBuild) explain(output string) string {
	if strings.Contains(output, "not found in root project") || strings.Contains(output, "not found in project") {
		return fmt.Sprintf("gradle has no task %q — the coverage plugin is applied in the Gradle build files but the task is missing (e.g. the plugin is applied conditionally, or only in subprojects this invocation doesn't configure)", b.task.name)
	}
	if m := unsupportedClassFileRe.FindStringSubmatch(output); m != nil {
		major, _ := strconv.Atoi(m[1])
		return fmt.Sprintf("gradle %s failed: this project's Gradle release cannot run on the current JDK (Java %d); set JAVA_HOME to an older JDK this Gradle version supports", b.task.name, major-classFileOffset)
	}
	return ""
}

// findReports globs the given report-location patterns (relative to
// projectPath) for the selected coverage tool only. Restricting the glob to
// the tool that actually ran keeps a stale report left behind by the other
// tool (e.g. a leftover jacocoTestReport.xml after migrating to Kover) from
// silently blending into the results.
func findReports(projectPath string, patterns []string) []string {
	var reports []string
	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(projectPath, pattern))
		if err != nil {
			continue
		}
		reports = append(reports, matches...)
	}
	return reports
}
