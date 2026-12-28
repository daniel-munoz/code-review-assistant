package kotlin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// koverPluginID is the Gradle plugin id for Kover, JetBrains' Kotlin-first
// coverage tool. Its XML report is JaCoCo-format.
const koverPluginID = "org.jetbrains.kotlinx.kover"

// gradlePipeDrainDelay bounds how long runGradle waits for a killed Gradle's
// orphaned children (e.g. the daemon JVM) to release our stdout/stderr pipe
// after the process itself has exited or been cancelled.
const gradlePipeDrainDelay = 2 * time.Second

// Report locations per tool, for the root project and first-level
// subprojects (multi-module builds).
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
func (t *gradleTask) appliedIn(buildFile string) bool {
	for _, re := range t.pluginRes {
		if re.MatchString(buildFile) {
			return true
		}
	}
	return false
}

// errGradleTimedOut marks a Gradle run that was stopped at the timeout.
var errGradleTimedOut = errors.New("timed out")

// detectGradleCommand locates the Gradle wrapper in the project root, or
// falls back to a gradle binary on PATH. The returned path is always
// absolute, so callers may exec it with cmd.Dir set to the project root
// regardless of whether projectPath was relative.
func detectGradleCommand(projectPath string) (string, error) {
	root, err := filepath.Abs(projectPath)
	if err != nil {
		return "", fmt.Errorf("cannot resolve project path %s: %w", projectPath, err)
	}

	wrappers := []string{"gradlew"}
	if runtime.GOOS == "windows" {
		wrappers = []string{"gradlew.bat", "gradlew"}
	}
	for _, wrapper := range wrappers {
		path := filepath.Join(root, wrapper)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			return "", fmt.Errorf("found %s but it is not executable; run: chmod +x %s", path, path)
		}
		return path, nil
	}
	if path, err := exec.LookPath("gradle"); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("no Gradle wrapper (gradlew) in %s and no gradle binary on PATH; add the wrapper or install Gradle", projectPath)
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

// unsupportedClassFileRe matches the Groovy failure produced when the JVM
// running Gradle is newer than that Gradle release supports. The captured
// class file major version maps to a JDK release as (major - 44).
var unsupportedClassFileRe = regexp.MustCompile(`Unsupported class file major version (\d+)`)

func stripComments(s string) string {
	s = blockCommentRe.ReplaceAllString(s, " ")
	return lineCommentRe.ReplaceAllString(s, "")
}

// detectCoverageTask determines which coverage plugin the build applies.
// Kover wins when both are present (it is Kotlin-aware). The scan covers the
// root and one level of subprojects, matching common multi-module layouts.
// Comments are stripped first so a commented-out plugin or a passing mention
// never selects a task the build doesn't have.
func detectCoverageTask(projectPath string) (*gradleTask, error) {
	content := stripComments(readGradleBuildFiles(projectPath))

	if strings.Contains(content, koverPluginID) {
		return &gradleTask{name: "koverXmlReport", args: []string{"koverXmlReport"}, reportGlobs: koverReportGlobs, pluginRes: koverApplyRes}, nil
	}
	jacoco := &gradleTask{name: "jacocoTestReport", args: []string{"test", "jacocoTestReport"}, reportGlobs: jacocoReportGlobs, pluginRes: jacocoApplyRes}
	if jacoco.appliedIn(content) {
		return jacoco, nil
	}
	return nil, fmt.Errorf("no coverage plugin detected in Gradle build files; apply Kover (%s) or JaCoCo to enable coverage", koverPluginID)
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

// CoverageRunner executes Kotlin test coverage via Gradle (Kover or JaCoCo)
// and parses the resulting JaCoCo-format XML reports.
type CoverageRunner struct {
	timeout time.Duration
	status  status.Reporter
}

// NewCoverageRunner creates a new Kotlin coverage runner.
func NewCoverageRunner(timeoutSeconds int, statusReporter status.Reporter) *CoverageRunner {
	return &CoverageRunner{
		timeout: time.Duration(timeoutSeconds) * time.Second,
		status:  statusReporter,
	}
}

// RunCoverage runs the Gradle coverage task and parses the reports.
// excludePatterns is unused: exclusions are governed by the Gradle build
// itself (mirroring the JS runner, which also ignores them).
//
// When the Gradle run fails but wrote valid reports (e.g. one module's tests
// failed while others completed), those reports are returned ALONGSIDE a
// *coverage.IncompleteError, so the caller can use the partial coverage and
// still surface the failure and the modules that are missing.
func (r *CoverageRunner) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	r.status.Update("[COVERAGE] Detecting Gradle build...")
	gradleCmd, err := detectGradleCommand(projectPath)
	if err != nil {
		return nil, err
	}
	task, err := detectCoverageTask(projectPath)
	if err != nil {
		return nil, err
	}

	r.status.Update(fmt.Sprintf("[COVERAGE] Running Gradle task %s...", task.name))
	start := time.Now()
	if output, runErr := r.runGradle(projectPath, gradleCmd, task); runErr != nil {
		return salvageReports(projectPath, task, start, output, runErr)
	}

	r.status.Update("[COVERAGE] Parsing coverage reports...")
	reports := findReports(projectPath, task.reportGlobs)
	if len(reports) == 0 {
		return nil, fmt.Errorf("no coverage report found after Gradle run; check the %s report task configuration", task.name)
	}
	return parseReports(reports)
}

// salvageReports returns the coverage that a failed Gradle run still produced,
// with an error that says what is missing. A handful of failing tests (often
// environment-dependent) shouldn't discard the coverage every other module
// produced. Only reports that are current for THIS run count: written by it, or
// confirmed up to date by Gradle. A stale report from an earlier run would
// silently misreport old coverage as current.
func salvageReports(projectPath string, task *gradleTask, start time.Time, output string, runErr error) ([]*coverage.PackageCoverage, error) {
	all := findReports(projectPath, task.reportGlobs)
	current := reportsWrittenSince(all, start.Add(-time.Second))
	written := reportModules(projectPath, current)
	upToDate := upToDateModules(output, task.name)
	for _, report := range all {
		if module := moduleOf(projectPath, report); upToDate[module] && !written[module] {
			current = append(current, report)
		}
	}
	if len(current) == 0 {
		return nil, runErr
	}
	results, err := parseReports(current)
	if err != nil {
		return nil, runErr
	}

	reported := reportModules(projectPath, current)
	missing := missingModules(projectPath, task, reported, reportModules(projectPath, all), output)
	reason := "the Gradle run failed"
	if errors.Is(runErr, errGradleTimedOut) {
		reason = "the Gradle run timed out"
	}
	return results, &coverage.IncompleteError{
		Details: coverage.Incomplete{
			Reason:          reason,
			ModulesReported: len(reported),
			ModulesExpected: len(reported) + len(missing),
			MissingModules:  missing,
		},
		Err: runErr,
	}
}

// runGradle executes the Gradle coverage task with a timeout and returns
// Gradle's combined output, also when it fails. Failures embed the task name
// and a bounded excerpt of that output, because plugin detection is heuristic and the output is what makes a surprising
// failure ("Task 'jacocoTestReport' not found") diagnosable. A run that
// hits the timeout surfaces its error only after timeout + gradlePipeDrainDelay,
// since CombinedOutput waits up to gradlePipeDrainDelay for orphaned children
// to release the output pipe before giving up.
func (r *CoverageRunner) runGradle(projectPath, command string, task *gradleTask) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	// --continue lets independent modules finish (and write their reports)
	// even when one module's tests fail, maximizing what a partial run can
	// salvage.
	args := append(append([]string{}, task.args...), "--continue")
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = projectPath
	// A killed Gradle can leave children (the JVM/daemon) holding our stdout
	// pipe; without a WaitDelay, CombinedOutput would block until they exit,
	// making the timeout error arrive arbitrarily late.
	cmd.WaitDelay = gradlePipeDrainDelay

	combined, err := cmd.CombinedOutput()
	out := string(combined)
	if err != nil {
		if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
			// The Gradle process itself exited successfully; only an orphaned
			// child (e.g. the Gradle daemon) held our pipe past the drain delay.
			// Output may be truncated, but we only need the report files.
			return out, nil
		}
		if ctx.Err() == context.DeadlineExceeded {
			return out, fmt.Errorf("gradle %s %w after %s", task.name, errGradleTimedOut, r.timeout)
		}
		if strings.Contains(out, "not found in root project") || strings.Contains(out, "not found in project") {
			return out, fmt.Errorf("gradle has no task %q — the coverage plugin is applied in the Gradle build files but the task is missing (e.g. the plugin is applied conditionally, or only in subprojects this invocation doesn't configure): %w\n%s",
				task.name, err, outputTail(out))
		}
		if m := unsupportedClassFileRe.FindStringSubmatch(out); m != nil {
			major, _ := strconv.Atoi(m[1])
			return out, fmt.Errorf("gradle %s failed: this project's Gradle release cannot run on the current JDK (Java %d); set JAVA_HOME to an older JDK this Gradle version supports: %w\n%s",
				task.name, major-44, err, outputTail(out))
		}
		if tail := outputTail(out); tail != "" {
			return out, fmt.Errorf("gradle %s failed: %w\n%s", task.name, err, tail)
		}
		return out, fmt.Errorf("gradle %s failed: %w", task.name, err)
	}
	return out, nil
}

// outputTail returns the last portion of Gradle output for error messages.
func outputTail(s string) string {
	const maxTail = 2000
	if len(s) <= maxTail {
		return s
	}
	return "..." + s[len(s)-maxTail:]
}

// reportsWrittenSince filters report paths down to those modified after the
// given instant — i.e. written by the Gradle run that just executed, not left
// behind by an earlier one.
func reportsWrittenSince(paths []string, since time.Time) []string {
	var fresh []string
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(since) {
			fresh = append(fresh, p)
		}
	}
	return fresh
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
