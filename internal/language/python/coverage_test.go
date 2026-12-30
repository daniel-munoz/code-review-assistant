package python

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var pythonExcludes = (&PythonLanguage{}).DefaultExcludePatterns()

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
}

// fakePytest describes what a stand-in Python interpreter does. It answers the
// pytest-cov check, then acts like "python -m pytest": writes the reports to
// the paths it was given, prints output and exits.
type fakePytest struct {
	noPytestCov bool
	report      string // coverage JSON; "" writes none
	junit       string // attributes of <testsuite>; "" writes none
	output      string
	exit        int
	then        string // extra shell commands, run last
}

// install writes the fake as the interpreter of the virtualenv at venv.
func (f fakePytest) install(t *testing.T, venv string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake interpreter is a shell script")
	}
	script := "#!/bin/sh\nif [ \"$1\" = -c ]; then exit 0; fi\n"
	if f.noPytestCov {
		script = "#!/bin/sh\nif [ \"$1\" = -c ]; then echo \"No module named 'pytest_cov'\" >&2; exit 1; fi\n"
	}
	script += `for a in "$@"; do case "$a" in
  --cov-report=json:*) report=${a#--cov-report=json:} ;;
  --junitxml=*) junit=${a#--junitxml=} ;;
esac; done
printf '%s\n' "$@" > args.txt
echo "$COVERAGE_FILE" > data_file.txt
`
	if f.report != "" {
		script += "cat > \"$report\" <<'EOT'\n" + f.report + "\nEOT\n"
	}
	if f.junit != "" {
		script += "cat > \"$junit\" <<'EOT'\n<testsuites><testsuite " + f.junit + "/></testsuites>\nEOT\n"
	}
	script += "cat <<'EOT'\n" + f.output + "\nEOT\n" + f.then + "\n" + fmt.Sprintf("exit %d\n", f.exit)
	path := filepath.Join(venv, "bin", "python")
	writeFile(t, path, script, 0o755)
	return path
}

// project creates a project whose .venv holds the fake, with no other
// virtualenv active.
func (f fakePytest) project(t *testing.T) string {
	t.Helper()
	t.Setenv("VIRTUAL_ENV", "")
	dir := t.TempDir()
	f.install(t, filepath.Join(dir, ".venv"))
	return dir
}

func fileJSON(path string, statements int, percent float64) string {
	return fmt.Sprintf(`%q: {"summary": {"num_statements": %d, "percent_covered": %g}}`, path, statements, percent)
}

func reportJSON(files ...string) string {
	return `{"meta": {"version": "7.6.1"}, "files": {` + strings.Join(files, ", ") + `}, "totals": {"percent_covered": 50.0}}`
}

func runCoverage(dir string) ([]*coverage.PackageCoverage, error) {
	return NewCoverageRunner(60, &status.SilentReporter{}).RunCoverage(dir, pythonExcludes)
}

func TestRunCoverage_ReportsEachAnalyzedFile(t *testing.T) {
	dir := fakePytest{report: reportJSON(
		fileJSON("src/app/service.py", 10, 87.5),
		fileJSON("src/app/api.py", 4, 0),
		// Left out: nothing to cover, tests, and a dependency.
		fileJSON("src/app/__init__.py", 0, 100),
		fileJSON("tests/test_api.py", 8, 100),
		fileJSON("src/app/test_inline.py", 8, 100),
		fileJSON(".venv/lib/python3.13/site-packages/dep.py", 8, 10),
	)}.project(t)

	results, err := runCoverage(dir)

	require.NoError(t, err)
	assert.Equal(t, []*coverage.PackageCoverage{
		{PackagePath: "src/app/api.py", Coverage: 0},
		{PackagePath: "src/app/service.py", Coverage: 87.5},
	}, results)
}

func TestRunCoverage_NormalizesWindowsPaths(t *testing.T) {
	dir := fakePytest{report: reportJSON(
		fileJSON(`app\service.py`, 10, 50),
		fileJSON(`tests\test_service.py`, 10, 100),
	)}.project(t)

	results, err := runCoverage(dir)

	require.NoError(t, err)
	assert.Equal(t, []*coverage.PackageCoverage{{PackagePath: "app/service.py", Coverage: 50}}, results)
}

func TestRunCoverage_LeavesProjectCoverageFilesAlone(t *testing.T) {
	dir := fakePytest{report: reportJSON(fileJSON("app.py", 2, 100))}.project(t)

	_, err := runCoverage(dir)
	require.NoError(t, err)

	assert.NoFileExists(t, filepath.Join(dir, "coverage.json"))
	dataFile, err := os.ReadFile(filepath.Join(dir, "data_file.txt"))
	require.NoError(t, err)
	assert.True(t, filepath.IsAbs(strings.TrimSpace(string(dataFile))), "COVERAGE_FILE must point outside the project")
	assert.False(t, strings.HasPrefix(string(dataFile), dir))
}

// Coverage doesn't look for unimported files below a directory without
// __init__.py, which src/ normally is, so src has to be named.
func TestRunCoverage_NamesSrcDirectory(t *testing.T) {
	args := func(dir string) string {
		_, err := runCoverage(dir)
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(dir, "args.txt"))
		require.NoError(t, err)
		return string(data)
	}
	fake := fakePytest{report: reportJSON(fileJSON("app.py", 2, 100))}

	flat := args(fake.project(t))
	assert.Contains(t, flat, "--cov=.\n")
	assert.NotContains(t, flat, "--cov=src\n")

	dir := fake.project(t)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "src"), 0o755))
	assert.Contains(t, args(dir), "--cov=src\n")
}

func TestRunCoverage_FailedTestsMakeCoverageIncomplete(t *testing.T) {
	dir := fakePytest{
		report: reportJSON(fileJSON("app.py", 2, 60)),
		junit:  `errors="1" failures="2" tests="40"`,
		output: "FAILED tests/test_app.py::test_total",
		exit:   1,
	}.project(t)

	results, err := runCoverage(dir)

	require.Len(t, results, 1)
	var incomplete *coverage.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	assert.Equal(t, coverage.Incomplete{
		Reason: "3 of 40 tests failed", MissingModules: []coverage.MissingModule{},
	}, incomplete.Details)
	assert.Contains(t, err.Error(), "test_total")
}

func TestRunCoverage_FailedRunWithoutATestCountIsIncomplete(t *testing.T) {
	dir := fakePytest{report: reportJSON(fileJSON("app.py", 2, 60)), exit: 1}.project(t)

	_, err := runCoverage(dir)

	var incomplete *coverage.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	assert.Equal(t, "the pytest run failed", incomplete.Details.Reason)
}

// When a dependency is missing, no test file loads. The report then says 0%
// for everything, which is noise and not a measurement.
func TestRunCoverage_NoTestCouldRun(t *testing.T) {
	dir := fakePytest{
		report: reportJSON(fileJSON("app.py", 2, 0)),
		junit:  `errors="3" failures="0" tests="3"`,
		output: "ModuleNotFoundError: No module named 'requests'",
		exit:   1,
	}.project(t)

	results, err := runCoverage(dir)

	assert.Empty(t, results)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no test could run")
	assert.Contains(t, err.Error(), "No module named 'requests'")
}

func TestRunCoverage_UnusableRuns(t *testing.T) {
	report := reportJSON(fileJSON("app.py", 2, 60))
	tests := map[string]struct {
		fake fakePytest
		want []string
	}{
		"usage error": {
			fakePytest{output: "error: unrecognized arguments: --lint", exit: 4},
			[]string{"pytest failed", "unrecognized arguments: --lint"},
		},
		"interrupted, with a report": {
			fakePytest{report: report, output: "Interrupted", exit: 2},
			[]string{"pytest failed", "Interrupted"},
		},
		"old pytest-cov": {
			fakePytest{output: `argument --cov-report: invalid choice: "json" (choose from "['term']")`, exit: 4},
			[]string{"pytest-cov 4.1 or newer"},
		},
		"no report": {
			fakePytest{output: "2 passed"},
			[]string{"no coverage report", "--no-cov"},
		},
		"failed without a report": {
			fakePytest{output: "FAILED test_a", exit: 1},
			[]string{"no coverage report", "FAILED test_a"},
		},
		"broken report": {
			fakePytest{report: "{"},
			[]string{"coverage report"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			results, err := runCoverage(tt.fake.project(t))
			assert.Empty(t, results)
			require.Error(t, err)
			for _, want := range tt.want {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}

func TestRunCoverage_TimeoutSaysWhichSettingToRaise(t *testing.T) {
	dir := fakePytest{then: "exec sleep 30"}.project(t)

	_, err := NewCoverageRunner(1, &status.SilentReporter{}).RunCoverage(dir, nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out after 1s")
	assert.Contains(t, err.Error(), "coverage_timeout_seconds")
}

// A test that leaves a server running keeps the output pipe open.
func TestRunCoverage_IgnoresProcessesLeftByTests(t *testing.T) {
	dir := fakePytest{report: reportJSON(fileJSON("app.py", 2, 60)), then: "sleep 5 &"}.project(t)

	results, err := runCoverage(dir)

	require.NoError(t, err)
	assert.Len(t, results, 1)
}

func requireUnavailable(t *testing.T, err error) string {
	t.Helper()
	var unavailable *coverage.UnavailableError
	require.ErrorAs(t, err, &unavailable)
	return unavailable.Error()
}

func TestRunCoverage_MissingPytestCovSaysHowToInstallIt(t *testing.T) {
	dir := fakePytest{noPytestCov: true}.project(t)
	t.Setenv("PATH", t.TempDir()+string(os.PathListSeparator)+"/nonexistent")

	_, err := runCoverage(dir)

	msg := requireUnavailable(t, err)
	assert.Contains(t, msg, filepath.Join(dir, ".venv", "bin", "python")+" -m pip install pytest-cov")
}

func TestRunCoverage_NoPython(t *testing.T) {
	t.Setenv("VIRTUAL_ENV", "")
	t.Setenv("PATH", t.TempDir())

	_, err := runCoverage(t.TempDir())

	assert.Contains(t, requireUnavailable(t, err), "no Python interpreter")
}

func TestRunCoverage_NoTests(t *testing.T) {
	dir := fakePytest{report: reportJSON(fileJSON("app.py", 2, 0)), exit: 5}.project(t)

	results, err := runCoverage(dir)

	assert.Empty(t, results)
	assert.Contains(t, requireUnavailable(t, err), "no tests")
}

func TestFindPython_Order(t *testing.T) {
	dir := t.TempDir()
	active, onPath := t.TempDir(), t.TempDir()
	good := fakePytest{}
	activePython := good.install(t, active)
	projectPython := good.install(t, filepath.Join(dir, "venv"))
	pathPython := good.install(t, onPath)
	require.NoError(t, os.Rename(pathPython, pathPython+"3"))
	find := func() string {
		python, err := findPython(t.Context(), dir)
		require.NoError(t, err)
		return python
	}

	t.Setenv("PATH", filepath.Join(onPath, "bin"))
	t.Setenv("VIRTUAL_ENV", active)
	assert.Equal(t, activePython, find(), "the active virtualenv comes first")

	fakePytest{noPytestCov: true}.install(t, active)
	assert.Equal(t, projectPython, find(), "one without pytest-cov is passed over")

	t.Setenv("VIRTUAL_ENV", "")
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "venv")))
	assert.Equal(t, pathPython+"3", find(), "PATH comes last")
}

func TestFindPython_RelativeProjectPath(t *testing.T) {
	dir := fakePytest{}.project(t)
	t.Chdir(dir)

	python, err := findPython(t.Context(), ".")

	require.NoError(t, err)
	assert.True(t, filepath.IsAbs(python), "pytest runs in the project directory, so the path must be absolute")
}

func TestCoverageRunner_TimeoutDefaultsToFiveMinutes(t *testing.T) {
	seconds := func(cfg config.AnalysisConfig) float64 {
		runner, ok := (&PythonLanguage{}).CoverageRunner(&cfg, &status.SilentReporter{}).(*CoverageRunner)
		require.True(t, ok)
		return runner.timeout.Seconds()
	}
	cfg := config.Default()
	assert.Equal(t, 300.0, seconds(cfg.Analysis))

	cfg.Merge(map[string]interface{}{"coverage_timeout": 30})
	assert.Equal(t, 30.0, seconds(cfg.Analysis), "a chosen timeout is kept, even one equal to the general default")
}

const mathModule = "def sign(x):\n    if x < 0:\n        return -1\n    return 1\n"

// TestRunCoverage_RealPytest runs the real tools on small projects. It needs a
// Python with pytest-cov: an active virtualenv or one on PATH. Without one it is
// skipped, or fails if CRA_TEST_REQUIRE_PYTEST is set, as it is in CI.
func TestRunCoverage_RealPytest(t *testing.T) {
	if testing.Short() {
		t.Skip("runs pytest")
	}
	if _, err := findPython(t.Context(), t.TempDir()); err != nil {
		require.Empty(t, os.Getenv("CRA_TEST_REQUIRE_PYTEST"), "needs pytest-cov: %v", err)
		t.Skipf("needs pytest-cov: %v", err)
	}
	test := "from calc.signs import sign\n\ndef test_sign():\n    assert sign(1) == 1\n"
	// The project's own options must not change what CRA gets.
	options := "[tool.pytest.ini_options]\naddopts = \"-qq --cov-fail-under=100 --cov-report=json\"\n"

	tests := map[string]struct {
		files      map[string]string
		want       []*coverage.PackageCoverage
		incomplete string
	}{
		"flat": {
			files: map[string]string{
				"pyproject.toml":     options,
				"calc/__init__.py":   "",
				"calc/signs.py":      mathModule,
				"calc/unused.py":     mathModule,
				"tests/test_calc.py": test,
			},
			want: []*coverage.PackageCoverage{
				{PackagePath: "calc/signs.py", Coverage: 75}, {PackagePath: "calc/unused.py", Coverage: 0},
			},
		},
		"src": {
			files: map[string]string{
				"pyproject.toml":       options + "pythonpath = [\"src\"]\n",
				"src/calc/__init__.py": "",
				"src/calc/signs.py":    mathModule,
				"src/calc/unused.py":   mathModule,
				"tests/test_calc.py":   test,
			},
			want: []*coverage.PackageCoverage{
				{PackagePath: "src/calc/signs.py", Coverage: 75}, {PackagePath: "src/calc/unused.py", Coverage: 0},
			},
		},
		"warnings are errors and coverage has an include": {
			files: map[string]string{
				"pyproject.toml":     "[tool.pytest.ini_options]\nfilterwarnings = [\"error\"]\n[tool.coverage.run]\ninclude = [\"calc/*\"]\n",
				"calc/__init__.py":   "",
				"calc/signs.py":      mathModule,
				"tests/test_calc.py": test,
			},
			want: []*coverage.PackageCoverage{{PackagePath: "calc/signs.py", Coverage: 75}},
		},
		"other warnings are still errors": {
			files: map[string]string{
				"pyproject.toml":     "[tool.pytest.ini_options]\nfilterwarnings = [\"error\"]\n",
				"calc/__init__.py":   "",
				"calc/signs.py":      mathModule,
				"tests/test_calc.py": test + "\ndef test_warns():\n    import warnings\n    warnings.warn(\"old\")\n",
			},
			want:       []*coverage.PackageCoverage{{PackagePath: "calc/signs.py", Coverage: 75}},
			incomplete: "1 of 2 tests failed",
		},
		"one test file doesn't load": {
			files: map[string]string{
				"calc/__init__.py":     "",
				"calc/signs.py":        mathModule,
				"tests/test_calc.py":   test,
				"tests/test_broken.py": "import not_installed\n",
			},
			want:       []*coverage.PackageCoverage{{PackagePath: "calc/signs.py", Coverage: 75}},
			incomplete: "1 of 2 tests failed",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for path, content := range tt.files {
				writeFile(t, filepath.Join(dir, path), content, 0o644)
			}

			results, err := runCoverage(dir)

			assert.Equal(t, tt.want, results)
			if tt.incomplete == "" {
				require.NoError(t, err)
			} else {
				var incomplete *coverage.IncompleteError
				require.ErrorAs(t, err, &incomplete)
				assert.Equal(t, tt.incomplete, incomplete.Details.Reason)
			}
			assert.NoFileExists(t, filepath.Join(dir, ".coverage"))
			assert.NoFileExists(t, filepath.Join(dir, "coverage.json"))
		})
	}
}
