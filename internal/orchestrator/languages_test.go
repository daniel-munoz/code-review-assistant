package orchestrator

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var polyglot = filepath.Join("..", "..", "testdata", "polyglot")

func allLanguages(cfg *config.Config) {
	cfg.Language = "all"
	cfg.Analysis.EnableCoverage = false
}

// writeFiles creates files below dir from their contents.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func languageNames(r *analyzer.AnalysisResult) []string {
	names := []string{}
	for _, l := range r.Languages {
		names = append(names, l.Language)
	}
	return names
}

// filesByLanguage returns the paths relative to dir.
func filesByLanguage(t *testing.T, dir string, r *analyzer.AnalysisResult) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, f := range r.Files {
		rel, err := filepath.Rel(dir, f.Path)
		require.NoError(t, err)
		out[f.Language] = append(out[f.Language], filepath.ToSlash(rel))
	}
	return out
}

func TestRunAll_AnalyzesEachLanguage(t *testing.T) {
	r := runDiffJSON(t, polyglot, config.DiffConfig{}, allLanguages).result

	assert.Equal(t, []string{"go", "javascript", "python"}, languageNames(r))
	assert.Equal(t, map[string][]string{
		"go":         {"internal/tests/tests.go", "main.go"}, // Python skips tests/, Go does not
		"javascript": {"web/app.ts", "web/greet.ts"},
		"python":     {"scripts/release.py"},
	}, filesByLanguage(t, polyglot, r))
	assert.Equal(t, 5, r.TotalFiles)

	params := map[string]int{}
	for _, issue := range r.Issues {
		if issue.Type == "too_many_parameters" {
			params[issue.Language]++
		}
	}
	assert.Equal(t, map[string]int{"go": 1, "javascript": 1}, params, "each language has its own detectors")
	assert.NotNil(t, r.Languages[0].Dependencies)
}

func TestRunAll_SkipsInstalledPackages(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"index.js":                      "function a() { return 1 }\n",
		"node_modules/node-gyp/gyp.py":  "def f():\n    return 1\n",
		".yarn/unplugged/gyp/gyp.py":    "def f():\n    return 1\n",
		"web/node_modules/flat/flat.go": "package flat\n",
	})

	r := runDiffJSON(t, dir, config.DiffConfig{}, allLanguages).result

	assert.Equal(t, []string{"javascript"}, languageNames(r))
}

func TestRunAll_ConfiguredExcludesApplyToAll(t *testing.T) {
	r := runDiffJSON(t, polyglot, config.DiffConfig{}, func(cfg *config.Config) {
		allLanguages(cfg)
		cfg.Analysis.ExcludePatterns = append(cfg.Analysis.ExcludePatterns, "web/**")
	}).result

	assert.Equal(t, []string{"go", "python"}, languageNames(r))
}

func TestRunAll_SequentialGivesTheSameResult(t *testing.T) {
	parallel := runDiffJSON(t, polyglot, config.DiffConfig{}, allLanguages).result
	sequential := runDiffJSON(t, polyglot, config.DiffConfig{}, func(cfg *config.Config) {
		allLanguages(cfg)
		cfg.Analysis.Workers = 1
	}).result

	assert.Equal(t, languageNames(sequential), languageNames(parallel))
	assert.Len(t, parallel.Issues, len(sequential.Issues))
	assert.Equal(t, sequential.Files, parallel.Files)
}

func TestRunAll_NoSourceFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"Makefile": "all:\n"})
	cfg := config.Default()
	allLanguages(cfg)

	orch, err := New(cfg, dir)
	require.NoError(t, err)
	assert.ErrorContains(t, orch.Run(dir), "no source files of any supported language")
}

func TestRunAll_UnparseableLanguageIsReportedAndLeftOut(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "package {\n", "b.py": "def f():\n    return 1\n"})

	run := runDiffJSON(t, dir, config.DiffConfig{}, allLanguages)

	assert.Equal(t, []string{"python"}, languageNames(run.result))
	assert.Contains(t, run.stderr, "a.go")
}

func TestRunAll_Diff(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{"web/app.js": "function a() { return 1 }\n", "tool.py": "def f():\n    return 1\n"})
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-m", "more languages")

	t.Run("sends each file to its language", func(t *testing.T) {
		touch(t, dir, "a/a.go")
		writeFiles(t, dir, map[string]string{"web/app.js": "function a(b, c, d, e, f, g) {\n  return 1\n}\n"})
		gitT(t, dir, "add", ".")

		r := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged", ChangedLines: true}, allLanguages).result

		assert.Equal(t, []string{"go", "javascript"}, languageNames(r))
		assert.Equal(t, []string{filepath.Join(dir, "a", "a.go"), filepath.Join(dir, "web", "app.js")}, r.Scope.Files)
		assert.Len(t, r.Scope.Lines.Changed, 2)
		assert.Contains(t, issueFiles(r), filepath.Join(dir, "web", "app.js"))
	})

	t.Run("nothing to analyze", func(t *testing.T) {
		gitT(t, dir, "commit", "-m", "change")
		r := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged"}, allLanguages).result

		require.NotNil(t, r.Scope)
		assert.Empty(t, r.Scope.Files)
		assert.NotNil(t, r.Languages, "still marked as a run over several languages")
		assert.Empty(t, r.Languages)
	})
}

func TestNew_DependencyGraphExportNeedsOneLanguage(t *testing.T) {
	cfg := config.Default()
	cfg.Language = "all"
	cfg.Output.DepGraphFormat = "dot"

	_, err := New(cfg, polyglot)

	assert.ErrorContains(t, err, "--dep-graph-format needs a single language")
}

func TestRun_AutoSuggestsAll(t *testing.T) {
	const note = "Note: analyzing only Go, but this project also has JavaScript/TypeScript; use --language all to analyze every language\n"
	languageOnly := func(language string) func(*config.Config) {
		return func(cfg *config.Config) {
			cfg.Language = language
			cfg.Analysis.EnableCoverage = false
			cfg.Analysis.EnableChurn = false // it adds its own note when CI checks out a shallow clone
		}
	}

	auto := runDiffJSON(t, polyglot, config.DiffConfig{}, languageOnly("auto"))
	assert.Equal(t, note, auto.stderr)
	assert.Nil(t, auto.result.Languages, "auto still analyzes one language")
	assert.Equal(t, 2, auto.result.TotalFiles)

	assert.Empty(t, runDiffJSON(t, polyglot, config.DiffConfig{}, languageOnly("go")).stderr)
	assert.Empty(t, runDiffJSON(t, polyglot, config.DiffConfig{}, languageOnly("all")).stderr)
	assert.Empty(t, runDiffJSON(t, filepath.Join("..", "..", "testdata", "sample"), config.DiffConfig{}, languageOnly("auto")).stderr)
}

func TestRunAll_WarnsWhenTheLanguagesDiffer(t *testing.T) {
	run := func(store, language string) string {
		return runDiffJSON(t, polyglot, config.DiffConfig{}, func(cfg *config.Config) {
			allLanguages(cfg)
			cfg.Language = language
			cfg.Storage = config.StorageConfig{Enabled: true, Backend: "file", Path: store, AutoSave: true}
			cfg.Comparison = config.ComparisonConfig{Enabled: true, StableThreshold: 5}
		}).stderr
	}

	// A store of files can't tell which of two runs in the same second is the
	// latest, so each pair of runs has its own store.
	differ := t.TempDir()
	run(differ, "go")
	assert.Contains(t, run(differ, "all"), "Warning: comparing runs over different languages (one language → go, javascript, python)")

	same := t.TempDir()
	run(same, "all")
	assert.NotContains(t, run(same, "all"), "different languages")
}

// slowCoverage records how many runs overlap.
type slowCoverage struct {
	running, most *atomic.Int32
	err           error
}

func (s slowCoverage) RunCoverage(string, []string) ([]*coverage.PackageCoverage, error) {
	s.most.Store(max(s.most.Load(), s.running.Add(1)))
	time.Sleep(20 * time.Millisecond)
	s.running.Add(-1)
	return nil, s.err
}

func TestTurnTakingCoverage(t *testing.T) {
	var running, most atomic.Int32
	var turn sync.Mutex
	var wg sync.WaitGroup
	for range 4 {
		runner := oneAtATime(slowCoverage{&running, &most, nil}, &turn, "Go")
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = runner.RunCoverage("", nil) }()
	}
	wg.Wait()
	assert.EqualValues(t, 1, most.Load(), "test suites must not run at the same time")

	run := func(err error) error {
		_, got := oneAtATime(slowCoverage{&running, &most, err}, &turn, "Python").RunCoverage("", nil)
		return got
	}
	assert.EqualError(t, run(errors.New("boom")), "Python: boom")
	var unavailable *coverage.UnavailableError
	require.ErrorAs(t, run(&coverage.UnavailableError{Reason: "no pytest"}), &unavailable)
	assert.Equal(t, "Python: no pytest", unavailable.Reason)
	assert.Nil(t, oneAtATime(nil, &turn, "Go"), "no runner stays no runner")
}

func TestLockedWriter(t *testing.T) {
	var buf bytes.Buffer
	w := &lockedWriter{w: &buf}
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = w.Write([]byte("ab")) }()
	}
	wg.Wait()
	assert.Equal(t, 100, buf.Len())
}
