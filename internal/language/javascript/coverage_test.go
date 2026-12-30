package javascript

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// fakeVitest stands in for npx. Like Vitest, it writes the results of the
// tests to --outputFile, and a coverage summary only if it is asked for one.
// After a failed test it writes no coverage without reportOnFailure.
const fakeVitest = `#!/bin/sh
dir=coverage
for arg in "$@"; do
  case "$arg" in
    --coverage|--coverage.enabled) enabled=1 ;;
    --coverage.reporter=json-summary) summary=1 ;;
    --coverage.reportsDirectory=*) dir="${arg#*=}" ;;
    --coverage.reportOnFailure) always=1 ;;
    --outputFile=*) results="${arg#*=}" ;;
  esac
done
if [ -n "$enabled" ] && [ -n "$summary" ] && { [ -z "$FAKE_FAILS" ] || [ -n "$always" ]; }; then
  mkdir -p "$dir"
  cat > "$dir/coverage-summary.json" <<EOF
{"total": {"statements": {"pct": 75}}, "$PWD/src/add.js": {"statements": {"pct": 75}}}
EOF
fi
if [ -n "$results" ]; then
  mkdir -p "$(dirname "$results")"
  echo '{"numTotalTestSuites": 1, "testResults": []}' > "$results"
fi
[ -z "$FAKE_FAILS" ]
`

// TestRunCoverage_Vitest runs a project with Vitest and no script of its own
// for coverage, in which the tests pass or fail.
func TestRunCoverage_Vitest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script in place of npx")
	}
	for name, fails := range map[string]string{"tests pass": "", "a test fails": "1"} {
		t.Run(name, func(t *testing.T) {
			bin, project := t.TempDir(), t.TempDir()
			write(t, filepath.Join(bin, "npx"), fakeVitest, 0o755)
			write(t, filepath.Join(project, "package.json"), `{"devDependencies": {"vitest": "^5"}}`, 0o644)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("FAKE_FAILS", fails)

			results, err := NewCoverageRunner(30, status.NewSilentReporter()).RunCoverage(project, nil)
			if err != nil {
				t.Fatalf("RunCoverage() failed: %v", err)
			}
			got := map[string]float64{}
			for _, r := range results {
				got[r.PackagePath] = r.Coverage
			}
			for _, path := range []string{coverage.Total, filepath.Join("src", "add.js")} {
				if got[path] != 75 {
					t.Errorf("coverage of %q = %v, want 75; all: %v", path, got[path], got)
				}
			}
		})
	}
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// TestDetectTestRunner checks which command each kind of package.json gets.
func TestDetectTestRunner(t *testing.T) {
	for pkg, want := range map[string]string{
		`{"scripts": {"test:coverage": "x"}, "devDependencies": {"vitest": "1"}}`: "npm test:coverage",
		`{"devDependencies": {"vitest": "1", "jest": "1"}}`:                       "vitest",
		`{"devDependencies": {"jest": "1"}, "scripts": {"test": "x"}}`:            "jest",
		`{"devDependencies": {"@jest/core": "1"}}`:                                "jest",
		`{"scripts": {"test": "x"}}`:                                              "npm test",
		`{"dependencies": {"vitest": "1"}}`:                                       "",
	} {
		project := t.TempDir()
		write(t, filepath.Join(project, "package.json"), pkg, 0o644)
		runner, err := NewCoverageRunner(30, status.NewSilentReporter()).detectTestRunner(project)
		if (want == "") != (err != nil) {
			t.Errorf("%s: err = %v", pkg, err)
		} else if err == nil && runner.name != want {
			t.Errorf("%s: runner = %q, want %q", pkg, runner.name, want)
		}
	}
}
