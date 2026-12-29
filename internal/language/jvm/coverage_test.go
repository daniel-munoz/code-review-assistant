package jvm

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeGradleFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func TestDetectCoverageTask_Kover(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    kotlin("jvm") version "2.0.0"
    id("org.jetbrains.kotlinx.kover") version "0.9.1"
}
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "koverXmlReport", task.name)
	assert.Equal(t, []string{"koverXmlReport"}, task.args)
}

func TestDetectCoverageTask_JaCoCo(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle"), `
plugins {
    id 'org.jetbrains.kotlin.jvm' version '2.0.0'
    id 'jacoco'
}
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "jacocoTestReport", task.name)
	assert.Equal(t, []string{"test", "jacocoTestReport"}, task.args)
}

func TestDetectCoverageTask_KoverWinsOverJaCoCo(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    id("org.jetbrains.kotlinx.kover") version "0.9.1"
    jacoco
}
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "koverXmlReport", task.name)
}

func TestDetectCoverageTask_SubprojectBuildFile(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "settings.gradle.kts"), `include(":app")`)
	writeGradleFile(t, filepath.Join(dir, "app", "build.gradle.kts"), `
plugins {
    id("org.jetbrains.kotlinx.kover")
}
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "koverXmlReport", task.name)
}

func TestDetectCoverageTask_ApplyPluginJacocoGroovy(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle"), `
apply plugin: 'kotlin'
apply plugin: 'jacoco'
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "jacocoTestReport", task.name)
}

func TestDetectCoverageTask_ApplyPluginJacocoKts(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
apply(plugin = "jacoco")
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "jacocoTestReport", task.name)
}

func TestDetectCoverageTask_BareJacocoAccessorKts(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    kotlin("jvm") version "2.0.0"
    jacoco
}
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "jacocoTestReport", task.name)
}

func TestDetectCoverageTask_JacocoInLineCommentNotDetected(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle"), `
plugins {
    id 'org.jetbrains.kotlin.jvm' version '2.0.0'
}
// dependency locking and the jacoco plugin don't play together nicely
`)

	_, err := detectCoverageTask(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no coverage plugin detected")
}

func TestDetectCoverageTask_JacocoInStringLiteralNotDetected(t *testing.T) {
	dir := t.TempDir()
	// Real-world shape: a configuration-name check that mentions jacoco
	// without the plugin ever being applied.
	writeGradleFile(t, filepath.Join(dir, "build.gradle"), `
plugins {
    id 'org.jetbrains.kotlin.jvm' version '2.0.0'
}
configurations.all {
    if (!it.name.startsWith("jacoco")) {
        resolutionStrategy.activateDependencyLocking()
    }
}
`)

	_, err := detectCoverageTask(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no coverage plugin detected")
}

func TestDetectCoverageTask_JacocoInBlockCommentNotDetected(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
/*
To enable coverage, add:
    apply(plugin = "jacoco")
*/
plugins {
    kotlin("jvm")
}
`)

	_, err := detectCoverageTask(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no coverage plugin detected")
}

func TestDetectCoverageTask_CommentedOutKoverNotDetected(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    kotlin("jvm")
    // id("org.jetbrains.kotlinx.kover") version "0.9.1"
}
`)

	_, err := detectCoverageTask(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no coverage plugin detected")
}

func TestDetectCoverageTask_CommentedOutCatalogKoverNotDetected(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    kotlin("jvm")
}
`)
	writeGradleFile(t, filepath.Join(dir, "gradle", "libs.versions.toml"), `
[plugins]
# kover = { id = "org.jetbrains.kotlinx.kover", version = "0.9.1" }
`)

	_, err := detectCoverageTask(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no coverage plugin detected")
}

func TestDetectCoverageTask_NoPluginErrors(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    kotlin("jvm")
}
`)

	_, err := detectCoverageTask(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Kover")
	assert.Contains(t, err.Error(), "JaCoCo")
}

func TestDetectCoverageTask_KoverViaVersionCatalog(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    alias(libs.plugins.kover)
}
`)
	writeGradleFile(t, filepath.Join(dir, "gradle", "libs.versions.toml"), `
[plugins]
kover = { id = "org.jetbrains.kotlinx.kover", version = "0.9.1" }
`)

	task, err := detectCoverageTask(dir)
	require.NoError(t, err)
	assert.Equal(t, "koverXmlReport", task.name)
}

func TestDetectGradleCommand_PrefersWrapperOverPathGradle(t *testing.T) {
	// Put a stub gradle on PATH so there is genuinely something to prefer over.
	binDir := t.TempDir()
	writeGradleFile(t, filepath.Join(binDir, "gradle"), "#!/bin/sh\n")
	require.NoError(t, os.Chmod(filepath.Join(binDir, "gradle"), 0o755))
	t.Setenv("PATH", binDir)

	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	cmd, err := detectGradleCommand(dir)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "gradlew"), cmd)
	assert.True(t, filepath.IsAbs(cmd), "callers exec with cmd.Dir set; the path must be absolute")
}

func TestDetectGradleCommand_RelativeProjectPathYieldsAbsoluteWrapper(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))
	t.Chdir(dir)

	cmd, err := detectGradleCommand(".")
	require.NoError(t, err)
	assert.True(t, filepath.IsAbs(cmd), "relative projectPath must still yield an absolute wrapper path")
	assert.FileExists(t, cmd)
}

func TestDetectGradleCommand_FallsBackToPathGradle(t *testing.T) {
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "gradle")
	writeGradleFile(t, stub, "#!/bin/sh\n")
	require.NoError(t, os.Chmod(stub, 0o755))
	t.Setenv("PATH", binDir)

	cmd, err := detectGradleCommand(t.TempDir()) // no wrapper in the project
	require.NoError(t, err)
	assert.Equal(t, stub, cmd)
	assert.True(t, filepath.IsAbs(cmd))
}

func TestDetectGradleCommand_BatOnlyCheckoutFallsThroughOnUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-Windows behavior")
	}
	t.Setenv("PATH", t.TempDir()) // no gradle on PATH either

	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "gradlew.bat"), "@echo off\r\n")

	_, err := detectGradleCommand(dir)
	require.Error(t, err, "a .bat wrapper is not executable on Unix; expect the no-Gradle error, not chmod advice")
	assert.NotContains(t, err.Error(), "chmod")
}

func TestDetectGradleCommand_NonExecutableWrapperErrors(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\n") // 0o644, not executable

	_, err := detectGradleCommand(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "chmod +x")
}

func TestDetectGradleCommand_NoWrapperNoPathGradleErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // empty dir: no gradle binary anywhere

	_, err := detectGradleCommand(t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gradlew")
}

func TestFindReports_KoverAndMultiModule(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build", "reports", "kover", "report.xml"), "<report/>")
	writeGradleFile(t, filepath.Join(dir, "app", "build", "reports", "kover", "report.xml"), "<report/>")
	// Stale report from the other tool: must never be returned when
	// searching for Kover's locations.
	writeGradleFile(t, filepath.Join(dir, "build", "reports", "jacoco", "test", "jacocoTestReport.xml"), "<report/>")

	reports := findReports(dir, koverReportGlobs)

	assert.ElementsMatch(t, []string{
		filepath.Join(dir, "build", "reports", "kover", "report.xml"),
		filepath.Join(dir, "app", "build", "reports", "kover", "report.xml"),
	}, reports)
}

func TestFindReports_JaCoCo(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build", "reports", "jacoco", "test", "jacocoTestReport.xml"), "<report/>")

	reports := findReports(dir, jacocoReportGlobs)

	assert.Equal(t, []string{
		filepath.Join(dir, "build", "reports", "jacoco", "test", "jacocoTestReport.xml"),
	}, reports)
}

func TestFindReports_NoneFound(t *testing.T) {
	assert.Empty(t, findReports(t.TempDir(), koverReportGlobs))
}

// TestRunCoverage_EndToEnd fakes Gradle with a shell script that writes a
// Kover report, exercising the full detect -> run -> parse pipeline without
// a real Gradle installation.
func TestRunCoverage_EndToEnd(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)

	reportPath := filepath.Join(dir, "build", "reports", "kover", "report.xml")
	require.NoError(t, os.MkdirAll(filepath.Dir(reportPath), 0o755))
	script := "#!/bin/sh\ncat > \"" + reportPath + "\" <<'EOF'\n" +
		`<?xml version="1.0" encoding="UTF-8"?>
<report name="fake">
  <package name="com/example/alpha">
    <counter type="LINE" missed="5" covered="15"/>
  </package>
</report>` + "\nEOF\n"
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	results, err := runner.RunCoverage(dir, nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "com.example.alpha", results[0].PackagePath)
	assert.InDelta(t, 75.0, results[0].Coverage, 0.001)
}

func TestRunCoverage_StaleOtherToolReportIgnored(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)

	// Stale JaCoCo report from before a migration to Kover, with divergent numbers.
	writeGradleFile(t, filepath.Join(dir, "build", "reports", "jacoco", "test", "jacocoTestReport.xml"),
		`<?xml version="1.0"?><report name="stale"><package name="com/example/alpha"><counter type="LINE" missed="100" covered="0"/></package></report>`)

	reportPath := filepath.Join(dir, "build", "reports", "kover", "report.xml")
	require.NoError(t, os.MkdirAll(filepath.Dir(reportPath), 0o755))
	script := "#!/bin/sh\ncat > \"" + reportPath + "\" <<'EOF'\n" +
		`<?xml version="1.0" encoding="UTF-8"?>
<report name="fake">
  <package name="com/example/alpha">
    <counter type="LINE" missed="5" covered="15"/>
  </package>
</report>` + "\nEOF\n"
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	results, err := runner.RunCoverage(dir, nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.InDelta(t, 75.0, results[0].Coverage, 0.001,
		"stale JaCoCo report must not blend into Kover results")
}

func TestRunCoverage_SucceedsWhenDaemonHoldsPipe(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)

	reportPath := filepath.Join(dir, "build", "reports", "kover", "report.xml")
	require.NoError(t, os.MkdirAll(filepath.Dir(reportPath), 0o755))
	// Exits 0 immediately but leaves a background child holding stdout,
	// like a spawned Gradle daemon; WaitDelay drains after ~2s and the
	// run must still be treated as a success.
	script := "#!/bin/sh\ncat > \"" + reportPath + "\" <<'EOF'\n" +
		`<?xml version="1.0" encoding="UTF-8"?>
<report name="fake">
  <package name="com/example/alpha">
    <counter type="LINE" missed="5" covered="15"/>
  </package>
</report>` + "\nEOF\n" +
		"sleep 4 &\nexit 0\n"
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	results, err := runner.RunCoverage(dir, nil)
	require.NoError(t, err, "a successful build with a lingering daemon must not be reported as failure")
	require.Len(t, results, 1)
}

func TestRunCoverage_NoReportAfterRunErrors(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\nexit 0\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no coverage report found")
}

func TestRunCoverage_GradleFailureSurfacesOutput(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\necho 'BUILD FAILED: 3 tests failed' >&2\nexit 1\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "BUILD FAILED")
	assert.Contains(t, err.Error(), "koverXmlReport", "errors must name the Gradle task")
}

func TestRunCoverage_TaskNotFoundGetsFriendlyHint(t *testing.T) {
	dir := t.TempDir()
	// The plugin is genuinely applied in the build file, but Gradle still has
	// no such task (e.g. the application is conditional, or lives in a
	// subproject this Gradle invocation doesn't configure).
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `
plugins {
    jacoco
}
`)
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\necho \"Task 'jacocoTestReport' not found in root project 'demo'.\" >&2\nexit 1\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "applied conditionally", "task-not-found should hint why an applied plugin may still lack the task")
}

func TestRunCoverage_PartialReportsSalvagedWhenGradleFails(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)

	// Gradle writes a valid report for a module that completed, then fails
	// overall (e.g. another module's tests failed).
	reportPath := filepath.Join(dir, "build", "reports", "kover", "report.xml")
	require.NoError(t, os.MkdirAll(filepath.Dir(reportPath), 0o755))
	script := "#!/bin/sh\ncat > \"" + reportPath + "\" <<'EOF'\n" +
		`<?xml version="1.0" encoding="UTF-8"?>
<report name="fake">
  <package name="com/example/alpha">
    <counter type="LINE" missed="5" covered="15"/>
  </package>
</report>` + "\nEOF\n" +
		"echo '52 tests failed' >&2\nexit 1\n"
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	results, err := runner.RunCoverage(dir, nil)
	require.Error(t, err, "the failure must still be surfaced so the caller can warn")
	assert.Contains(t, err.Error(), "coverage may be incomplete")
	require.Len(t, results, 1, "reports written by the failed run must be salvaged")
	assert.InDelta(t, 75.0, results[0].Coverage, 0.001)
}

const jacocoReportXML = `<?xml version="1.0"?><report name="fake"><package name="com/example/%s"><counter type="LINE" missed="0" covered="10"/></package></report>`

func jacocoReportPath(module string) string {
	return filepath.Join(module, "build", "reports", "jacoco", "test", "jacocoTestReport.xml")
}

// writeJacocoProject creates a multi-module build. Each module applies JaCoCo
// and has tests. The fake Gradle writes a report for each module in reports,
// prints output and fails.
func writeJacocoProject(t *testing.T, modules, reports []string, output string) string {
	t.Helper()
	dir := t.TempDir()
	for _, m := range modules {
		writeGradleFile(t, filepath.Join(dir, m, "build.gradle.kts"), "plugins {\n    jacoco\n}\n")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, m, "src", "test", "kotlin"), 0o755))
	}
	script := "#!/bin/sh\n"
	for _, m := range reports {
		path := filepath.Join(dir, jacocoReportPath(m))
		script += fmt.Sprintf("mkdir -p '%s'\ncat > '%s' <<'EOF'\n%s\nEOF\n", filepath.Dir(path), path, fmt.Sprintf(jacocoReportXML, m))
	}
	script += "cat <<'EOF'\n" + output + "\nEOF\nexit 1\n"
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))
	return dir
}

// writeOldReport leaves a report behind as if from a run an hour ago.
func writeOldReport(t *testing.T, dir, module string) {
	t.Helper()
	path := filepath.Join(dir, jacocoReportPath(module))
	writeGradleFile(t, path, fmt.Sprintf(jacocoReportXML, module))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
}

func runIncomplete(t *testing.T, dir string) ([]*coverage.PackageCoverage, coverage.Incomplete) {
	t.Helper()
	results, err := NewCoverageRunner(".kt", 60, &status.SilentReporter{}).RunCoverage(dir, nil)
	var incomplete *coverage.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	return results, incomplete.Details
}

func TestRunCoverage_NamesModulesWithoutANewReport(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client", "server", "worker"}, []string{"client"}, `
> Task :server:test FAILED

* What went wrong:
Execution failed for task ':server:test'.
> There were failing tests.`)
	writeOldReport(t, dir, "server")
	// Near misses: no tests, no coverage plugin, not a module.
	writeGradleFile(t, filepath.Join(dir, "notests", "build.gradle.kts"), "plugins {\n    jacoco\n}\n")
	writeGradleFile(t, filepath.Join(dir, "docs", "build.gradle.kts"), "plugins {\n    base\n}\n")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "docs", "src", "test"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts", "src", "test"), 0o755))

	results, details := runIncomplete(t, dir)

	require.Len(t, results, 1, "the old server report must stay out")
	assert.Equal(t, coverage.Incomplete{
		Reason: "the Gradle run failed", ModulesReported: 1, ModulesExpected: 3,
		MissingModules: []coverage.MissingModule{
			{Name: "server", Reason: "no new report (Gradle task :server:test failed)"},
			{Name: "worker", Reason: "no new report"},
		},
	}, details)
}

// Convention plugins hide the coverage plugin from the build-file scan, but a
// failed task or an old report still shows that the module matters.
func TestRunCoverage_NamesModulesWithoutAVisiblePlugin(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client"}, []string{"client"}, "Execution failed for task ':server:compileKotlin'.")
	writeGradleFile(t, filepath.Join(dir, "server", "build.gradle.kts"), `plugins { id("my.conventions") }`)
	writeGradleFile(t, filepath.Join(dir, "worker", "build.gradle.kts"), `plugins { id("my.conventions") }`)
	writeOldReport(t, dir, "worker")

	_, details := runIncomplete(t, dir)

	assert.Equal(t, []coverage.MissingModule{
		{Name: "server", Reason: "no new report (Gradle task :server:compileKotlin failed)"},
		{Name: "worker", Reason: "no new report"},
	}, details.MissingModules)
}

func TestRunCoverage_NamesModulesConfiguredFromTheRoot(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client"}, []string{"client"}, "failed")
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `subprojects { apply(plugin = "jacoco") }`)
	writeGradleFile(t, filepath.Join(dir, "server", "build.gradle.kts"), "")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "server", "src", "jvmTest"), 0o755))

	_, details := runIncomplete(t, dir)

	assert.Equal(t, []coverage.MissingModule{{Name: "server", Reason: "no new report"}}, details.MissingModules)
}

func TestRunCoverage_NamesTheRootProject(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client"}, []string{"client"}, "Execution failed for task ':test'.")

	_, details := runIncomplete(t, dir)

	assert.Equal(t, []coverage.MissingModule{{Name: "(root project)", Reason: "no new report (Gradle task :test failed)"}}, details.MissingModules)
}

func TestRunCoverage_FailedRunIsIncompleteEvenIfAllModulesReport(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client", "server"}, []string{"client", "server"}, "Execution failed for task ':server:test'.")

	results, details := runIncomplete(t, dir)

	assert.Len(t, results, 2)
	assert.Equal(t, coverage.Incomplete{
		Reason: "the Gradle run failed", ModulesReported: 2, ModulesExpected: 2,
		MissingModules: []coverage.MissingModule{},
	}, details)
}

// Gradle leaves a report untouched when nothing changed since it was written,
// so on a second failing run the healthy modules' reports are old but valid.
func TestRunCoverage_UpToDateReportCountsAsReported(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client", "server"}, nil, `> Task :client:jacocoTestReport UP-TO-DATE
> Task :server:classes UP-TO-DATE
Execution failed for task ':server:test'.`)
	writeOldReport(t, dir, "client")
	writeOldReport(t, dir, "server")

	results, details := runIncomplete(t, dir)

	require.Len(t, results, 1)
	assert.Equal(t, "com.example.client", results[0].PackagePath)
	require.Len(t, details.MissingModules, 1)
	assert.Equal(t, "server", details.MissingModules[0].Name)
}

func TestRunCoverage_TimeoutReasonIsReported(t *testing.T) {
	dir := writeJacocoProject(t, []string{"client", "server"}, []string{"client"}, "")
	path := filepath.Join(dir, "gradlew")
	script, err := os.ReadFile(path)
	require.NoError(t, err)
	writeGradleFile(t, path, strings.Replace(string(script), "exit 1", "exec sleep 10", 1))

	_, err = NewCoverageRunner(".kt", 1, &status.SilentReporter{}).RunCoverage(dir, nil)

	var incomplete *coverage.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	assert.Equal(t, "the Gradle run timed out", incomplete.Details.Reason)
	assert.Contains(t, err.Error(), "timed out after 1s")
}

func TestRunCoverage_StaleReportNotSalvagedWhenGradleFails(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)

	// A report from an earlier run must not be presented as this run's
	// coverage when Gradle fails without producing anything.
	reportPath := filepath.Join(dir, "build", "reports", "kover", "report.xml")
	writeGradleFile(t, reportPath,
		`<?xml version="1.0"?><report name="stale"><package name="com/example/alpha"><counter type="LINE" missed="1" covered="1"/></package></report>`)
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(reportPath, old, old))

	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\necho 'compilation failed' >&2\nexit 1\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	results, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "coverage may be incomplete")
	assert.Empty(t, results)
}

func TestRunCoverage_PassesContinueFlag(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)

	reportPath := filepath.Join(dir, "build", "reports", "kover", "report.xml")
	require.NoError(t, os.MkdirAll(filepath.Dir(reportPath), 0o755))
	argsPath := filepath.Join(dir, "args.txt")
	script := "#!/bin/sh\necho \"$@\" > \"" + argsPath + "\"\ncat > \"" + reportPath + "\" <<'EOF'\n" +
		`<?xml version="1.0"?><report name="fake"><package name="com/example/alpha"><counter type="LINE" missed="5" covered="15"/></package></report>` + "\nEOF\n"
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.NoError(t, err)

	args, readErr := os.ReadFile(argsPath)
	require.NoError(t, readErr)
	assert.Contains(t, string(args), "--continue",
		"one module's failure must not stop other modules' reports from generating")
}

func TestRunCoverage_UnsupportedJdkGetsFriendlyHint(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)
	// Gradle 7.x on a too-new JVM dies while parsing the build scripts.
	writeGradleFile(t, filepath.Join(dir, "gradlew"),
		"#!/bin/sh\necho \"BUG! exception in phase 'semantic analysis' in source unit '_BuildScript_' Unsupported class file major version 64\" >&2\nexit 1\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Java 20", "class file major version 64 must be translated to the JDK release")
	assert.Contains(t, err.Error(), "JAVA_HOME", "the fix is pointing JAVA_HOME at an older JDK")
}

func TestRunCoverage_TimeoutSurfaced(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\nsleep 5\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 1, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
}

func TestRunCoverage_FailureWithNoOutputHasCleanMessage(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "build.gradle.kts"), `id("org.jetbrains.kotlinx.kover")`)
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\nexit 1\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))

	runner := NewCoverageRunner(".kt", 60, &status.SilentReporter{})
	_, err := runner.RunCoverage(dir, nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "\n", "empty Gradle output must not leave a dangling newline")
}

func TestOutputTail_TruncatesLongOutput(t *testing.T) {
	long := strings.Repeat("x", 3000)

	tail := outputTail(long)

	assert.Len(t, tail, 2003, "3-char ellipsis prefix plus 2000-char tail")
	assert.True(t, strings.HasPrefix(tail, "..."))
}
