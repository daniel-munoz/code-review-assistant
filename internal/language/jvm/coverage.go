package jvm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// pipeDrainDelay bounds how long run waits for a killed build tool's
// orphaned children (e.g. the daemon JVM) to release our stdout/stderr pipe
// after the process itself has exited or been cancelled.
const pipeDrainDelay = 2 * time.Second

// errTimedOut marks a run that was stopped at the timeout.
var errTimedOut = errors.New("timed out")

// buildTool runs a project's tests with coverage. Modules are identified by
// their directory relative to the project; the root project is rootModule.
type buildTool interface {
	name() string                // For messages, e.g. "Gradle"
	goal() string                // What it runs, e.g. "koverXmlReport"
	prepare(dir string) error    // Writes to dir what the run needs, before it starts
	command() (string, []string) // Executable and arguments
	findReports() []string       // All coverage reports, also of earlier runs
	moduleOf(report string) string

	// keepsReports tells whether a successful run can leave a valid report
	// from an earlier run in place.
	keepsReports() bool
	// upToDateModules returns the modules whose old report is still valid,
	// according to the output of a failed run.
	upToDateModules(output string) moduleSet
	// missingModules lists the modules that should have a report but aren't in
	// reported. known has the modules with a report of any age.
	missingModules(reported, known moduleSet, output string) []coverage.MissingModule

	setupHint() string            // What the build has to change before the run can work, or ""
	explain(output string) string // The cause of a failure, or "" if not known
	noReportHint() string         // What to check when a run writes no report
}

// detectBuildTool chooses the tool that measures the project's coverage. In a
// project with both, that's Gradle unless only Maven has a coverage plugin.
func detectBuildTool(projectPath string) (buildTool, error) {
	usesMaven := isFile(filepath.Join(projectPath, mavenManifest))
	if usesMaven && !hasAnyFile(projectPath, gradleManifests) {
		return asBuildTool(newMavenBuild(projectPath))
	}
	gradle, gradleErr := newGradleBuild(projectPath)
	if gradleErr != nil && usesMaven {
		if maven, err := newMavenBuild(projectPath); err == nil {
			return maven, nil
		}
	}
	return asBuildTool(gradle, gradleErr)
}

// asBuildTool keeps a nil pointer from becoming a non-nil buildTool.
func asBuildTool[T buildTool](tool T, err error) (buildTool, error) {
	if err != nil {
		return nil, err
	}
	return tool, nil
}

// findExecutable locates the wrapper script of a build tool in the project
// root, or falls back to its binary on PATH. The returned path is always
// absolute, so callers may exec it with cmd.Dir set to the project root
// regardless of whether projectPath was relative.
func findExecutable(projectPath, tool, binary, wrapper, windowsWrapper string) (string, error) {
	root, err := filepath.Abs(projectPath)
	if err != nil {
		return "", fmt.Errorf("cannot resolve project path %s: %w", projectPath, err)
	}

	wrappers := []string{wrapper}
	if runtime.GOOS == "windows" {
		wrappers = []string{windowsWrapper, wrapper}
	}
	for _, name := range wrappers {
		if path := filepath.Join(root, name); isFile(path) {
			return path, checkExecutable(path)
		}
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		err = &coverage.UnavailableError{Reason: fmt.Sprintf("no %s wrapper (%s) in %s and no %s binary on PATH; add the wrapper or install %s",
			tool, wrapper, projectPath, binary, tool)}
	}
	return path, err
}

// checkExecutable returns an error if path has no permission to run. Windows has
// no such permission.
func checkExecutable(path string) error {
	info, err := os.Stat(path)
	if err == nil && runtime.GOOS != "windows" && info.Mode()&anyExecutable == 0 {
		err = fmt.Errorf("found %s but it is not executable; run: chmod +x %s", path, path)
	}
	return err
}

// anyExecutable has the permission bits that let someone run a file.
const anyExecutable = 0o111

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func hasAnyFile(dir string, names []string) bool {
	for _, name := range names {
		if isFile(filepath.Join(dir, name)) {
			return true
		}
	}
	return false
}

// CoverageRunner measures test coverage via Gradle (Kover or JaCoCo) or Maven
// (JaCoCo) and parses the resulting JaCoCo-format XML reports.
type CoverageRunner struct {
	extension string // Of the files to count, since a report covers all JVM languages
	timeout   time.Duration
	status    status.Reporter
}

// NewCoverageRunner creates a coverage runner for the source files with the
// given extension, such as ".kt".
func NewCoverageRunner(extension string, timeoutSeconds int, statusReporter status.Reporter) *CoverageRunner {
	return &CoverageRunner{
		extension: extension,
		timeout:   time.Duration(timeoutSeconds) * time.Second,
		status:    statusReporter,
	}
}

// RunCoverage runs the tests with coverage and parses the reports.
// excludePatterns is unused: exclusions are governed by the build itself
// (mirroring the JS runner, which also ignores them).
//
// When the run fails but wrote valid reports (e.g. one module's tests failed
// while others completed), those reports are returned ALONGSIDE a
// *coverage.IncompleteError, so the caller can use the partial coverage and
// still surface the failure and the modules that are missing.
func (r *CoverageRunner) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	r.status.Update("[COVERAGE] Detecting the build tool...")
	tool, err := detectBuildTool(projectPath)
	if err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "cra-coverage-")
	if err != nil {
		return nil, fmt.Errorf("cannot prepare the %s run: %w", tool.name(), err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := tool.prepare(dir); err != nil {
		return nil, fmt.Errorf("cannot prepare the %s run: %w", tool.name(), err)
	}

	r.status.Update(fmt.Sprintf("[COVERAGE] Running %s %s...", tool.name(), tool.goal()))
	start := time.Now()
	if output, runErr := r.run(projectPath, tool); runErr != nil {
		if hint := tool.setupHint(); hint != "" {
			return nil, &coverage.UnavailableError{Reason: hint}
		}
		return r.salvageReports(tool, start, output, runErr)
	}

	r.status.Update("[COVERAGE] Parsing coverage reports...")
	return r.readReports(tool, start)
}

// readReports returns the coverage of a successful run that began at start.
func (r *CoverageRunner) readReports(tool buildTool, start time.Time) ([]*coverage.PackageCoverage, error) {
	reports := tool.findReports()
	if !tool.keepsReports() {
		reports = reportsWrittenBy(reports, start)
	}
	if len(reports) == 0 {
		return nil, fmt.Errorf("no coverage report found after the %s run; %s", tool.name(), tool.noReportHint())
	}
	return parseReports(r.extension, reports)
}

// salvageReports returns the coverage that a failed run still produced, with an
// error that says what is missing. A handful of failing tests (often
// environment-dependent) shouldn't discard the coverage every other module
// produced. Only reports that are current for THIS run count: written by it, or
// confirmed up to date by the tool. A stale report from an earlier run would
// silently misreport old coverage as current.
func (r *CoverageRunner) salvageReports(tool buildTool, start time.Time, output string, runErr error) ([]*coverage.PackageCoverage, error) {
	all := tool.findReports()
	current := reportsWrittenBy(all, start)
	written := reportModules(tool, current)
	upToDate := tool.upToDateModules(output)
	for _, report := range all {
		if module := tool.moduleOf(report); upToDate[module] && !written[module] {
			current = append(current, report)
		}
	}
	if len(current) == 0 {
		return nil, runErr
	}
	results, err := parseReports(r.extension, current)
	if err != nil {
		return nil, runErr
	}

	reported := reportModules(tool, current)
	missing := tool.missingModules(reported, reportModules(tool, all), output)
	reason := fmt.Sprintf("the %s run failed", tool.name())
	if errors.Is(runErr, errTimedOut) {
		reason = fmt.Sprintf("the %s run timed out", tool.name())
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

// reportModules returns the modules that the given reports belong to.
func reportModules(tool buildTool, reports []string) moduleSet {
	modules := moduleSet{}
	for _, report := range reports {
		modules[tool.moduleOf(report)] = true
	}
	return modules
}

// run executes the build tool with a timeout and returns its combined output,
// also when it fails. Failures embed the goal and a bounded excerpt of that
// output, which is what makes a surprising failure diagnosable. A run that hits
// the timeout surfaces its error only after timeout + pipeDrainDelay, since
// CombinedOutput waits up to pipeDrainDelay for orphaned children to release
// the output pipe before giving up.
func (r *CoverageRunner) run(projectPath string, tool buildTool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	executable, args := tool.command()
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = projectPath
	// A killed build can leave children (the JVM/daemon) holding our stdout
	// pipe; without a WaitDelay, CombinedOutput would block until they exit,
	// making the timeout error arrive arbitrarily late.
	cmd.WaitDelay = pipeDrainDelay

	done := logging.Command("coverage", cmd)
	combined, err := cmd.CombinedOutput()
	done(err)
	out := string(combined)
	// With ErrWaitDelay, the build tool itself exited successfully; only an
	// orphaned child (e.g. the Gradle daemon) held our pipe past the drain delay.
	// Output may be truncated, but we only need the report files.
	if err == nil || errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		return out, nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("%s %w after %s", describe(tool), errTimedOut, r.timeout)
	}
	return out, failure(tool, out, err)
}

// describe names what a tool runs, such as "gradle jacocoTestReport".
func describe(tool buildTool) string {
	return strings.ToLower(tool.name()) + " " + tool.goal()
}

// failure wraps the error of a failed run with its cause, if known, and the end
// of its output.
func failure(tool buildTool, output string, err error) error {
	cause := tool.explain(output)
	if cause == "" {
		cause = describe(tool) + " failed"
	}
	if tail := outputTail(output); tail != "" {
		return fmt.Errorf("%s: %w\n%s", cause, err, tail)
	}
	return fmt.Errorf("%s: %w", cause, err)
}

// outputTail returns the last portion of build output for error messages.
func outputTail(s string) string {
	const maxTail = 2000
	if len(s) <= maxTail {
		return s
	}
	return "..." + s[len(s)-maxTail:]
}

// reportsWrittenBy filters report paths down to those written by the run that
// began at start, not left behind by an earlier one.
func reportsWrittenBy(paths []string, start time.Time) []string {
	since := start.Add(-time.Second) // File times can be less precise
	var fresh []string
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(since) {
			fresh = append(fresh, p)
		}
	}
	return fresh
}
