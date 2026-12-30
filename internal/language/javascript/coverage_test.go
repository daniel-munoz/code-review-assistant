package javascript

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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

// TestRunCoverage_Reports runs a project with its own script for coverage. The
// script leaves its reports in the coverage directory, next to what an earlier
// run may have left there.
func TestRunCoverage_Reports(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script in place of npm")
	}
	const (
		oldSummary = `{"total": {"statements": {"pct": 90}}, "$PWD/src/add.js": {"statements": {"pct": 90}}}`
		summary    = `{"total": {"statements": {"pct": 75}}, "$PWD/src/add.js": {"statements": {"pct": 75}}}`
		// 2 of 3 statements, 1 of 4, and a file without statements.
		final = `{"$PWD/src/add.js": {"path": "$PWD/src/add.js", "s": {"0": 1, "1": 0, "2": 7}, "f": {"0": 1}},
			"$PWD/src/sub.js": {"path": "$PWD/src/sub.js", "s": {"0": 1, "1": 0, "2": 0, "3": 0}},
			"$PWD/src/types.ts": {"path": "$PWD/src/types.ts", "s": {}}}`
	)
	var (
		fromSummary = map[string]float64{coverage.Total: 75, "src/add.js": 75}
		fromFinal   = map[string]float64{coverage.Total: 42.85, "src/add.js": 66.66, "src/sub.js": 25, "src/types.ts": 100}
	)
	tests := map[string]struct {
		old, written map[string]string
		exit         string
		want         map[string]float64 // nil: no coverage, but an error
	}{
		"only the detailed report": {
			written: map[string]string{"coverage-final.json": final}, exit: "0", want: fromFinal,
		},
		"only the detailed report, a test fails": {
			written: map[string]string{"coverage-final.json": final}, exit: "1", want: fromFinal,
		},
		"both reports": {
			written: map[string]string{"coverage-final.json": final, "coverage-summary.json": summary}, exit: "0", want: fromSummary,
		},
		"an old summary and a new detailed report": {
			old:     map[string]string{"coverage-summary.json": oldSummary},
			written: map[string]string{"coverage-final.json": final}, exit: "0", want: fromFinal,
		},
		"an old summary that is written again": {
			old:     map[string]string{"coverage-summary.json": oldSummary},
			written: map[string]string{"coverage-summary.json": summary}, exit: "1", want: fromSummary,
		},
		"an old summary and tests that can't start": {
			old: map[string]string{"coverage-summary.json": oldSummary}, exit: "1",
		},
		"an old summary and tests that write no report": {
			old: map[string]string{"coverage-summary.json": oldSummary}, exit: "0",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			bin, project := t.TempDir(), t.TempDir()
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			write(t, filepath.Join(project, "package.json"), `{"scripts": {"test:coverage": "x"}}`, 0o644)
			dir := filepath.Join(project, "coverage")
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			hourAgo := time.Now().Add(-time.Hour)
			for file, content := range tt.old {
				path := filepath.Join(dir, file)
				write(t, path, strings.ReplaceAll(content, "$PWD", project), 0o644)
				if err := os.Chtimes(path, hourAgo, hourAgo); err != nil {
					t.Fatal(err)
				}
			}
			script := "#!/bin/sh\n"
			for file, content := range tt.written {
				script += "cat > coverage/" + file + " <<EOF\n" + content + "\nEOF\n"
			}
			write(t, filepath.Join(bin, "npm"), script+"exit "+tt.exit+"\n", 0o755)

			results, err := NewCoverageRunner(30, status.NewSilentReporter()).RunCoverage(project, nil)
			if (err != nil) != (tt.want == nil) {
				t.Fatalf("RunCoverage() = %d results, error %v", len(results), err)
			}
			got := map[string]float64{}
			for _, r := range results {
				got[filepath.ToSlash(r.PackagePath)] = r.Coverage
			}
			if len(got) != len(tt.want) {
				t.Errorf("coverage = %v, want %v", got, tt.want)
			}
			for path, want := range tt.want {
				if got[path] != want {
					t.Errorf("coverage of %q = %v, want %v", path, got[path], want)
				}
			}
		})
	}
}
