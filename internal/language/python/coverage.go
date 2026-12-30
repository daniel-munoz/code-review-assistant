package python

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

// pipeDrainDelay bounds how long to wait for processes that the tests left
// behind to release the output pipe once pytest itself has ended.
const pipeDrainDelay = 2 * time.Second

// pytest's exit codes, see https://docs.pytest.org/en/stable/reference/exit-codes.html
const (
	pytestOK          = 0
	pytestTestsFailed = 1
	pytestNoTests     = 5
)

// CoverageRunner measures Python test coverage with pytest and pytest-cov.
type CoverageRunner struct {
	timeout time.Duration
	status  status.Reporter
}

// NewCoverageRunner creates a Python coverage runner. The timeout covers the
// whole pytest run.
func NewCoverageRunner(timeoutSeconds int, statusReporter status.Reporter) *CoverageRunner {
	return &CoverageRunner{
		timeout: time.Duration(timeoutSeconds) * time.Second,
		status:  statusReporter,
	}
}

// RunCoverage runs the project's tests and returns the coverage of each file
// that excludePatterns doesn't exclude.
//
// When some tests fail, the coverage comes with a *coverage.IncompleteError.
// When there is nothing to run, because pytest-cov or the tests are missing,
// the error is a *coverage.UnavailableError.
func (r *CoverageRunner) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	r.status.Update("[COVERAGE] Looking for pytest-cov...")
	python, err := findPython(ctx, projectPath)
	if err != nil {
		return nil, err
	}
	return r.runPytest(ctx, python, projectPath, excludePatterns)
}

func (r *CoverageRunner) runPytest(ctx context.Context, python, projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	// CRA's reports go to a temporary directory, so the project's own coverage
	// files stay as they are and an old report is never taken for a new one.
	reportDir, err := os.MkdirTemp("", "cra-pytest-")
	if err != nil {
		return nil, fmt.Errorf("cannot create a directory for the coverage report: %w", err)
	}
	defer os.RemoveAll(reportDir)

	r.status.Update("[COVERAGE] Running pytest...")
	run := &pytestRun{python: python, projectPath: projectPath, reportDir: reportDir}
	runErr := run.execute(ctx)
	if runErr != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("pytest timed out after %s; raise analysis.coverage_timeout_seconds or --coverage-timeout", r.timeout)
	}
	return run.results(runErr, excludePatterns)
}

// findPython returns the first interpreter that can import pytest-cov.
func findPython(ctx context.Context, projectPath string) (string, error) {
	candidates := pythonCandidates(projectPath)
	for _, python := range candidates {
		cmd := exec.CommandContext(ctx, python, "-c", "import pytest_cov")
		cmd.Dir = projectPath
		done := logging.Command("coverage", cmd)
		err := cmd.Run()
		done(err)
		if err == nil {
			return python, nil
		}
	}

	if len(candidates) == 0 {
		return "", &coverage.UnavailableError{
			Reason: "no Python interpreter found; activate the project's virtualenv or install Python",
		}
	}
	return "", &coverage.UnavailableError{
		Reason: fmt.Sprintf("pytest-cov is not installed; to measure coverage, run: %s -m pip install pytest-cov", candidates[0]),
	}
}

// pythonCandidates lists the interpreters that may have the project's
// dependencies: the active virtualenv, a virtualenv in the project, then PATH.
// The paths are absolute, because pytest runs in the project directory.
func pythonCandidates(projectPath string) []string {
	var venvs []string
	if active := os.Getenv("VIRTUAL_ENV"); active != "" {
		venvs = append(venvs, active)
	}
	for _, name := range []string{".venv", "venv", "env"} {
		venvs = append(venvs, filepath.Join(projectPath, name))
	}

	executable := filepath.Join("bin", "python")
	if runtime.GOOS == "windows" {
		executable = filepath.Join("Scripts", "python.exe")
	}

	var candidates []string
	for _, venv := range venvs {
		candidates = appendExecutable(candidates, filepath.Join(venv, executable))
	}
	for _, name := range []string{"python3", "python"} {
		candidates = appendExecutable(candidates, name)
	}
	return candidates
}

// appendExecutable adds the absolute path of an executable, if it exists.
func appendExecutable(paths []string, name string) []string {
	path, err := exec.LookPath(name)
	if err != nil {
		return paths
	}
	if path, err = filepath.Abs(path); err != nil {
		return paths
	}
	return append(paths, path)
}

// pytestRun is one run of pytest and the files it writes.
type pytestRun struct {
	python      string
	projectPath string
	reportDir   string
	output      string // combined stdout and stderr, set by execute
}

func (p *pytestRun) coverageFile() string { return filepath.Join(p.reportDir, "coverage.json") }
func (p *pytestRun) testsFile() string    { return filepath.Join(p.reportDir, "tests.xml") }

// args returns the interpreter's arguments. They come after the project's own
// addopts, so they win over the same options there.
func (p *pytestRun) args() []string {
	args := []string{
		"-m", "pytest",
		"--continue-on-collection-errors", // one test file that doesn't load must not stop the others
		"--cov=.",
		// --cov overrides an include setting of the project. Coverage warns about
		// that, which stops pytest where warnings are errors.
		"-W", "ignore:--include is ignored because --source is set",
	}
	// Coverage lists unimported files only below directories with an
	// __init__.py. src/ usually has none, so it has to be named.
	if info, err := os.Stat(filepath.Join(p.projectPath, "src")); err == nil && info.IsDir() {
		args = append(args, "--cov=src")
	}
	return append(args,
		"--cov-report=json:"+p.coverageFile(),
		"--cov-fail-under=0", // CRA applies its own threshold
		"--junitxml="+p.testsFile(),
	)
}

// execute runs pytest. The error is nil when all tests passed.
func (p *pytestRun) execute(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, p.python, p.args()...)
	cmd.Dir = p.projectPath
	cmd.Env = append(os.Environ(), "COVERAGE_FILE="+filepath.Join(p.reportDir, ".coverage"))
	cmd.WaitDelay = pipeDrainDelay

	done := logging.Command("coverage", cmd)
	output, err := cmd.CombinedOutput()
	done(err)
	p.output = string(output)
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil // pytest succeeded, but a process that a test started is still running
	}
	return err
}

// results turns a finished run into coverage results.
func (p *pytestRun) results(runErr error, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	switch exitCode(runErr) {
	case pytestOK:
		return p.readCoverage(excludePatterns)
	case pytestTestsFailed:
		return p.partialResults(runErr, excludePatterns)
	}
	return nil, p.unusable(runErr)
}

// unusable explains a run that measured nothing.
func (p *pytestRun) unusable(runErr error) error {
	if exitCode(runErr) == pytestNoTests {
		return &coverage.UnavailableError{Reason: "pytest found no tests"}
	}
	if strings.Contains(p.output, "--cov-report: invalid choice") {
		return fmt.Errorf("coverage needs pytest-cov 4.1 or newer; run: %s -m pip install --upgrade pytest-cov", p.python)
	}
	return p.failure(runErr)
}

// partialResults returns the coverage of a run in which tests failed.
func (p *pytestRun) partialResults(runErr error, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	tests := readTestCounts(p.testsFile())
	if tests.noneRan() {
		return nil, fmt.Errorf("no test could run: %w", p.failure(runErr))
	}
	results, err := p.readCoverage(excludePatterns)
	if err != nil {
		return nil, fmt.Errorf("%w\n%w", err, p.failure(runErr))
	}

	reason := "the pytest run failed"
	if tests.Total > 0 {
		reason = fmt.Sprintf("%d of %d tests failed", tests.Failures+tests.Errors, tests.Total)
	}
	return results, &coverage.IncompleteError{
		Details: coverage.Incomplete{Reason: reason, MissingModules: []coverage.MissingModule{}},
		Err:     p.failure(runErr),
	}
}

func (p *pytestRun) readCoverage(excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	data, err := os.ReadFile(p.coverageFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("pytest wrote no coverage report; check its options for --no-cov or --no-cov-on-fail")
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read the coverage report: %w", err)
	}
	return parseCoverageReport(data, excludePatterns)
}

// failure describes a failed run with the end of its output, where pytest puts
// its summary.
func (p *pytestRun) failure(runErr error) error {
	const maxTail = 2000
	tail := strings.TrimSpace(p.output)
	if len(tail) > maxTail {
		tail = "..." + tail[len(tail)-maxTail:]
	}
	return fmt.Errorf("pytest failed: %w\n%s", runErr, tail)
}

// exitCode returns the exit code behind a run's error, or -1 if pytest didn't
// start or was killed.
func exitCode(runErr error) int {
	if runErr == nil {
		return pytestOK
	}
	var exit *exec.ExitError
	if errors.As(runErr, &exit) {
		return exit.ExitCode()
	}
	return -1
}
