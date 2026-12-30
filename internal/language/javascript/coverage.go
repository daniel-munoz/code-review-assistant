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

	r.status.Update(fmt.Sprintf("[COVERAGE] Running tests with %s...", runner))

	// Run tests with coverage
	if err := r.runTestsWithCoverage(projectPath, runner); err != nil {
		return nil, fmt.Errorf("failed to run tests: %w", err)
	}

	// Parse coverage results
	r.status.Update("[COVERAGE] Parsing coverage results...")
	results, err := r.parseCoverageResults(projectPath)
	if err != nil {
		return nil, fmt.Errorf("failed to parse coverage: %w", err)
	}

	return results, nil
}

// testRunner represents a detected test runner configuration.
type testRunner struct {
	name    string
	command string
	args    []string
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
		// the coverage. The directory is where findCoverageFile looks, also if
		// the project's own settings have another one. Without reportOnFailure,
		// one failing test leaves no coverage at all.
		return &testRunner{name: "vitest", command: "npx", args: []string{
			"vitest", "run", "--coverage.enabled", "--coverage.reporter=json-summary",
			"--coverage.reportsDirectory=coverage", "--coverage.reportOnFailure",
		}}
	case m.uses("jest"), m.uses("@jest/core"):
		return &testRunner{name: "jest", command: "npx", args: []string{"jest", "--coverage", "--coverageReporters=json-summary", "--silent"}}
	case m.Scripts.Test != "":
		return &testRunner{name: "npm test", command: "npm", args: []string{"test", "--", "--coverage", "--coverageReporters=json-summary"}}
	}
	return nil
}

// runTestsWithCoverage executes the test runner with coverage enabled.
func (r *CoverageRunner) runTestsWithCoverage(projectPath string, runner *testRunner) error {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, runner.command, runner.args...)
	cmd.Dir = projectPath
	cmd.Env = append(os.Environ(), "CI=true") // Ensures non-interactive mode

	done := logging.Command("coverage", cmd)
	output, err := cmd.CombinedOutput()
	done(err)
	if errors.Is(err, exec.ErrNotFound) {
		return coverage.ToolError(err, runner.command, "Node.js", "https://nodejs.org/")
	}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("test timeout exceeded")
		}
		// Tests might fail but still produce coverage - check for coverage file
		coveragePath := r.findCoverageFile(projectPath)
		if coveragePath == "" {
			return fmt.Errorf("tests failed and no coverage produced: %s", string(output))
		}
		// Coverage file exists, continue parsing
	}

	return nil
}

// findCoverageFile locates the coverage summary JSON file.
func (r *CoverageRunner) findCoverageFile(projectPath string) string {
	// Common coverage file locations
	candidates := []string{
		filepath.Join(projectPath, "coverage", "coverage-summary.json"),
		filepath.Join(projectPath, "coverage", "coverage-final.json"),
		filepath.Join(projectPath, ".coverage", "coverage-summary.json"),
	}

	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}

	return ""
}

// parseCoverageResults reads and parses the coverage JSON file.
func (r *CoverageRunner) parseCoverageResults(projectPath string) ([]*coverage.PackageCoverage, error) {
	coveragePath := r.findCoverageFile(projectPath)
	if coveragePath == "" {
		return nil, fmt.Errorf("coverage file not found")
	}

	data, err := os.ReadFile(coveragePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read coverage file: %w", err)
	}

	// Jest/Vitest coverage-summary.json format
	var coverageData map[string]struct {
		Lines struct {
			Total   int     `json:"total"`
			Covered int     `json:"covered"`
			Skipped int     `json:"skipped"`
			Pct     float64 `json:"pct"`
		} `json:"lines"`
		Statements struct {
			Total   int     `json:"total"`
			Covered int     `json:"covered"`
			Skipped int     `json:"skipped"`
			Pct     float64 `json:"pct"`
		} `json:"statements"`
		Functions struct {
			Total   int     `json:"total"`
			Covered int     `json:"covered"`
			Skipped int     `json:"skipped"`
			Pct     float64 `json:"pct"`
		} `json:"functions"`
		Branches struct {
			Total   int     `json:"total"`
			Covered int     `json:"covered"`
			Skipped int     `json:"skipped"`
			Pct     float64 `json:"pct"`
		} `json:"branches"`
	}

	if err := json.Unmarshal(data, &coverageData); err != nil {
		return nil, fmt.Errorf("failed to parse coverage JSON: %w", err)
	}

	var results []*coverage.PackageCoverage

	for filePath, cov := range coverageData {
		// Skip the "total" entry
		if filePath == "total" {
			continue
		}

		// Make path relative to project
		relPath, err := filepath.Rel(projectPath, filePath)
		if err != nil {
			relPath = filePath
		}

		// Use statement coverage as the primary metric (most common)
		coveragePct := cov.Statements.Pct
		if coveragePct == 0 && cov.Lines.Pct > 0 {
			coveragePct = cov.Lines.Pct
		}

		results = append(results, &coverage.PackageCoverage{
			PackagePath: relPath,
			Coverage:    coveragePct,
		})
	}

	// If we have a total, add it as a summary
	if total, ok := coverageData["total"]; ok {
		results = append([]*coverage.PackageCoverage{{
			PackagePath: coverage.Total,
			Coverage:    total.Statements.Pct,
		}}, results...)
	}

	return results, nil
}
