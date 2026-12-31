package coverage

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// Total is the PackagePath of a result over all the others, which only some
// tools report.
const Total = "(total)"

// PackageCoverage represents coverage data for a single package
type PackageCoverage struct {
	PackagePath string  `json:"package_path"`
	Coverage    float64 `json:"coverage"` // Percentage (0-100)
	Error       string  `json:"error"`    // Empty if successful
	Skipped     bool    `json:"skipped"`  // True if no tests found
}

// Runner executes go test -cover for packages
type Runner struct {
	timeout time.Duration
	status  status.Reporter
}

// NewRunner creates a new coverage runner
func NewRunner(timeoutSeconds int, statusReporter status.Reporter) *Runner {
	return &Runner{
		timeout: time.Duration(timeoutSeconds) * time.Second,
		status:  statusReporter,
	}
}

// RunCoverage executes tests and extracts coverage for all packages in projectPath
func (r *Runner) RunCoverage(projectPath string, excludePatterns []string) ([]*PackageCoverage, error) {
	// Find all packages
	packages, err := r.findPackages(projectPath, excludePatterns)
	if err != nil {
		return nil, fmt.Errorf("failed to find packages: %w", err)
	}

	total := len(packages)
	var results []*PackageCoverage

	// Run coverage for each package with progress reporting
	for i, pkg := range packages {
		r.status.UpdateProgress("[COVERAGE] Running tests", i+1, total, pkg)
		coverage := r.runPackageCoverage(projectPath, pkg)
		results = append(results, coverage)
	}

	return results, nil
}

// findPackages discovers all Go packages in the project
func (r *Runner) findPackages(projectPath string, excludePatterns []string) ([]string, error) {
	cmd := exec.Command("go", "list", "./...")
	cmd.Dir = projectPath
	cmd.Env = append(os.Environ(), "GOFLAGS=-buildvcs=false")

	done := logging.Command("coverage", cmd)
	output, err := cmd.Output()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("go list failed: %w%s", ToolError(err, "the go command", "Go", "https://go.dev/dl/"), goMessage(err))
	}

	var packages []string
	scanner := bufio.NewScanner(bytes.NewReader(output))

	for scanner.Scan() {
		pkg := scanner.Text()

		// Skip excluded packages
		if r.shouldExclude(pkg, excludePatterns) {
			continue
		}

		packages = append(packages, pkg)
	}

	return packages, nil
}

// maxMessageLines limits what goMessage returns. Go can say the same for every
// package.
const maxMessageLines = 10

// goMessage returns what Go says about a command that failed, on lines of its
// own, or "". It leaves out the list of downloads.
func goMessage(err error) string {
	var failed *exec.ExitError
	if !errors.As(err, &failed) {
		return ""
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(failed.Stderr)), "\n") {
		if line != "" && !strings.HasPrefix(line, "go: downloading ") {
			lines = append(lines, "\n"+line)
		}
	}
	if len(lines) > maxMessageLines {
		lines = append(lines[:maxMessageLines], fmt.Sprintf("\n... and %d more lines", len(lines)-maxMessageLines))
	}
	return strings.Join(lines, "")
}

// shouldExclude checks if package matches exclusion patterns
func (r *Runner) shouldExclude(pkg string, patterns []string) bool {
	// Skip common excludable packages
	if strings.Contains(pkg, "testdata") || strings.Contains(pkg, "vendor") {
		return true
	}

	// Additional pattern matching could be added here
	return false
}

// runPackageCoverage runs the tests of a package in the project's directory and
// extracts coverage
func (r *Runner) runPackageCoverage(projectPath, pkg string) *PackageCoverage {
	result := &PackageCoverage{
		PackagePath: pkg,
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	// Run go test -cover
	cmd := exec.CommandContext(ctx, "go", "test", "-cover", pkg)
	cmd.Dir = projectPath
	cmd.Env = append(os.Environ(), "GOFLAGS=-buildvcs=false")
	done := logging.Command("coverage", cmd)
	output, err := cmd.CombinedOutput()
	done(err)

	if err != nil {
		// Check if it's a timeout
		if ctx.Err() == context.DeadlineExceeded {
			result.Error = "test timeout exceeded"
			return result
		}

		// Check if there are no tests
		if strings.Contains(string(output), "no test files") {
			result.Skipped = true
			return result
		}

		// Other error
		result.Error = fmt.Sprintf("test failed: %v", err)
		return result
	}

	// Parse coverage from output
	// Expected format: "coverage: 75.2% of statements"
	if hasNothingToMeasure(string(output)) {
		result.Skipped = true
		return result
	}
	coverage, err := r.parseCoverage(string(output))
	if err != nil {
		result.Error = err.Error()
		return result
	}

	result.Coverage = coverage
	return result
}

// hasNothingToMeasure reports whether go test passed for a package that has only
// declarations, such as types. Without tests it has no test files, and with
// tests it has no statements.
func hasNothingToMeasure(output string) bool {
	return strings.Contains(output, "[no test files]") || strings.Contains(output, "coverage: [no statements]")
}

// parseCoverage extracts coverage percentage from go test output
func (r *Runner) parseCoverage(output string) (float64, error) {
	// Regex to match "coverage: XX.X% of statements"
	re := regexp.MustCompile(`coverage:\s+([\d.]+)%\s+of\s+statements`)

	matches := re.FindStringSubmatch(output)
	if len(matches) < 2 {
		return 0, fmt.Errorf("coverage data not found in output")
	}

	coverage, err := strconv.ParseFloat(matches[1], 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse coverage value: %w", err)
	}

	return coverage, nil
}
