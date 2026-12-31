package javascript

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// fakeVitest stands in for Vitest. Like Vitest, it writes the results of the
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
		t.Skip("needs a shell script in place of Vitest")
	}
	noDownloads(t)
	for name, fails := range map[string]string{"tests pass": "", "a test fails": "1"} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			installTool(t, project, "vitest", fakeVitest)
			write(t, filepath.Join(project, "package.json"), `{"devDependencies": {"vitest": "^5"}}`, 0o644)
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

// TestRunCoverage_RelativeProject: Jest and Vitest write absolute paths, and
// the results have the path in the project however the project is given.
func TestRunCoverage_RelativeProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script in place of Vitest")
	}
	noDownloads(t)
	parent := t.TempDir()
	project := filepath.Join(parent, "app")
	installTool(t, project, "vitest", fakeVitest)
	write(t, filepath.Join(project, "package.json"), `{"devDependencies": {"vitest": "^5"}}`, 0o644)

	for _, given := range []struct{ dir, path string }{{project, "."}, {parent, "app"}, {parent, project}} {
		t.Run(given.path, func(t *testing.T) {
			t.Chdir(given.dir)
			results, err := NewCoverageRunner(30, status.NewSilentReporter()).RunCoverage(given.path, nil)
			if err != nil {
				t.Fatalf("RunCoverage() failed: %v", err)
			}
			for _, r := range results {
				if r.PackagePath != coverage.Total && r.PackagePath != filepath.Join("src", "add.js") {
					t.Errorf("path = %q, want src/add.js", r.PackagePath)
				}
			}
		})
	}
}

// TestReadReport_LinkedProject: Jest writes the paths behind links.
func TestReadReport_LinkedProject(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(dir, "real", "app")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(project, link); err != nil {
		t.Skip(err)
	}
	report := filepath.Join(project, summaryReport)
	file, err := json.Marshal(filepath.Join(project, "src", "add.js"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, report, `{`+string(file)+`: {"statements": {"pct": 75}}}`, 0o644)

	results, err := readReport(report, link)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].PackagePath != filepath.Join("src", "add.js") {
		t.Errorf("results = %+v, want only src/add.js", results[0])
	}
}

// noDownloads makes a test fail that runs npx, which downloads what isn't
// installed. It puts a command named node in PATH too, which only has to exist.
func noDownloads(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	used := filepath.Join(bin, "used")
	write(t, filepath.Join(bin, "npx"), "#!/bin/sh\ntouch '"+used+"'\nexit 1\n", 0o755)
	write(t, filepath.Join(bin, "node"), "#!/bin/sh\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		if _, err := os.Stat(used); err == nil {
			t.Error("npx was called")
		}
	})
}

// installTool puts a command where npm puts those of the packages in dir.
func installTool(t *testing.T, dir, name, script string) {
	t.Helper()
	bin := filepath.Join(dir, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(bin, name), script, 0o755)
}

func TestRunCoverage_ToolNotInstalled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script in place of npx")
	}
	for _, tool := range []string{"vitest", "jest"} {
		t.Run(tool, func(t *testing.T) {
			noDownloads(t)
			project := t.TempDir()
			write(t, filepath.Join(project, "package.json"), `{"devDependencies": {"`+tool+`": "1.6.0"}}`, 0o644)

			_, err := NewCoverageRunner(30, status.NewSilentReporter()).RunCoverage(project, nil)
			var unavailable *coverage.UnavailableError
			if !errors.As(err, &unavailable) {
				t.Fatalf("RunCoverage() error = %v, want an UnavailableError", err)
			}
			want := tool + " is in package.json but not installed; install the project's dependencies first, for example with npm ci"
			if unavailable.Error() != want {
				t.Errorf("error = %q, want %q", unavailable, want)
			}
		})
	}
}

// TestRunCoverage_ToolInParentDirectory runs a package of a workspace, whose
// tools are in the root directory. The tests find other tools there too.
func TestRunCoverage_ToolInParentDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs shell scripts in place of the tools")
	}
	noDownloads(t)
	root := t.TempDir()
	project := filepath.Join(root, "packages", "a")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	installTool(t, root, "vitest", strings.Replace(fakeVitest, "\n", "\nother-tool || exit 1\n", 1))
	installTool(t, root, "other-tool", "#!/bin/sh\n")
	write(t, filepath.Join(project, "package.json"), `{"devDependencies": {"vitest": "^5"}}`, 0o644)
	t.Chdir(project)

	results, err := NewCoverageRunner(30, status.NewSilentReporter()).RunCoverage(".", nil)
	if err != nil || len(results) != 2 {
		t.Fatalf("RunCoverage() = %d results, error %v", len(results), err)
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
