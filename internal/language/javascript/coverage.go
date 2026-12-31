// Package javascript provides JavaScript/TypeScript language support for code analysis.
package javascript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// CoverageRunner executes JavaScript/TypeScript test coverage using Jest, Vitest, or npm test.
type CoverageRunner struct {
	timeout time.Duration
	status  status.Reporter
}

// NewCoverageRunner creates a new JavaScript/TypeScript coverage runner.
func NewCoverageRunner(timeoutSeconds int, statusReporter status.Reporter) *CoverageRunner {
	return &CoverageRunner{
		timeout: time.Duration(timeoutSeconds) * time.Second,
		status:  statusReporter,
	}
}

// RunCoverage executes tests and extracts coverage for the project.
func (r *CoverageRunner) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	r.status.Update("[COVERAGE] Detecting test runner...")

	// Detect and run the appropriate test runner
	runner, err := r.detectTestRunner(projectPath)
	if err != nil {
		return nil, fmt.Errorf("failed to detect test runner: %w", err)
	}

	r.status.Update(fmt.Sprintf("[COVERAGE] Running tests with %s...", runner.name))

	// Run tests with coverage
	report, err := r.runTestsWithCoverage(projectPath, runner)
	if err != nil {
		return nil, fmt.Errorf("failed to run tests: %w", err)
	}

	// Parse coverage results
	r.status.Update("[COVERAGE] Parsing coverage results...")
	results, err := readReport(report, projectPath)
	if err != nil {
		return nil, fmt.Errorf("failed to parse coverage: %w", err)
	}

	return results, nil
}

// testRunner represents a detected test runner configuration.
type testRunner struct {
	name      string
	command   string
	args      []string
	installed bool // The command comes with the project's dependencies
}

// manifest is what the choice of a test runner needs from package.json.
type manifest struct {
	Scripts struct {
		Test         string `json:"test"`
		TestCoverage string `json:"test:coverage"`
	} `json:"scripts"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func (m *manifest) uses(name string) bool {
	_, ok := m.DevDependencies[name]
	return ok
}

// detectTestRunner determines which test runner to use.
func (r *CoverageRunner) detectTestRunner(projectPath string) (*testRunner, error) {
	data, err := os.ReadFile(filepath.Join(projectPath, "package.json"))
	if err != nil {
		return nil, fmt.Errorf("no package.json found: %w", err)
	}
	var pkg manifest
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, fmt.Errorf("failed to parse package.json: %w", err)
	}
	if runner := pkg.testRunner(); runner != nil {
		return runner, nil
	}
	return nil, fmt.Errorf("no supported test runner found (jest or vitest required)")
}

// testRunner returns the command that measures coverage, or nil if there is
// none. The project's own script for coverage comes first.
func (m *manifest) testRunner() *testRunner {
	switch {
	case m.Scripts.TestCoverage != "":
		return &testRunner{name: "npm test:coverage", command: "npm", args: []string{"run", "test:coverage"}}
	case m.uses("vitest"):
		// --reporter and --outputFile are for the results of the tests, not for
		// the coverage. The directory is where findReports looks, also if
		// the project's own settings have another one. Without reportOnFailure,
		// one failing test leaves no coverage at all.
		return &testRunner{name: "vitest", command: "vitest", installed: true, args: []string{
			"run", "--coverage.enabled", "--coverage.reporter=json-summary",
			"--coverage.reportsDirectory=coverage", "--coverage.reportOnFailure",
		}}
	case m.uses("jest"), m.uses("@jest/core"):
		return &testRunner{name: "jest", command: "jest", installed: true, args: []string{"--coverage", "--coverageReporters=json-summary", "--silent"}}
	case m.Scripts.Test != "":
		return &testRunner{name: "npm test", command: "npm", args: []string{"test", "--", "--coverage", "--coverageReporters=json-summary"}}
	}
	return nil
}

// runTestsWithCoverage executes the test runner with coverage enabled, and
// returns the path of the report that it wrote.
func (r *CoverageRunner) runTestsWithCoverage(projectPath string, runner *testRunner) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	command, env := runner.command, append(os.Environ(), "CI=true") // Ensures non-interactive mode
	if runner.installed {
		var err error
		if command, env, err = installedCommand(projectPath, command, env); err != nil {
			return "", err
		}
	}
	cmd := exec.CommandContext(ctx, command, runner.args...)
	cmd.Dir = projectPath
	cmd.Env = env

	before := findReports(projectPath)
	done := logging.Command("coverage", cmd)
	output, err := cmd.CombinedOutput()
	done(err)
	if errors.Is(err, exec.ErrNotFound) {
		return "", nodeMissing(err, runner.command)
	}
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("test timeout exceeded")
	}

	// Tests that fail can still measure coverage
	report := findReports(projectPath).newSince(before)
	switch {
	case report != "":
		return report, nil
	case err != nil:
		return "", fmt.Errorf("tests failed and no coverage produced: %s", output)
	}
	return "", fmt.Errorf("%s wrote no coverage report (%s or %s)", runner.name, summaryReport, detailedReport)
}
