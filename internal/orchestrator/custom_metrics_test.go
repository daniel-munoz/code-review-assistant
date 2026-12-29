package orchestrator

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func flagged(name, formula, level string, threshold float64) config.CustomMetric {
	return config.CustomMetric{Name: name, Description: "D", Formula: formula, Level: level, Threshold: &threshold, Severity: "warning"}
}

func withMetrics(coverage bool, metrics ...config.CustomMetric) func(*config.Config) {
	return func(cfg *config.Config) {
		cfg.Analysis.EnableCoverage = coverage
		cfg.CustomMetrics = metrics
	}
}

// metricValues returns the values of one metric by path relative to dir.
func metricValues(t *testing.T, dir string, r *analyzer.AnalysisResult, name string) map[string]any {
	t.Helper()
	for _, metric := range r.CustomMetrics {
		if metric.Name != name {
			continue
		}
		values := map[string]any{}
		for _, v := range metric.Values {
			rel := ""
			if v.Path != "" {
				var err error
				rel, err = filepath.Rel(dir, v.Path)
				require.NoError(t, err)
			}
			values[filepath.ToSlash(rel)] = nil
			if v.Value != nil {
				values[filepath.ToSlash(rel)] = *v.Value
			}
		}
		return values
	}
	require.Fail(t, "no metric "+name)
	return nil
}

func metricIssues(r *analyzer.AnalysisResult, name string) []*analyzer.Issue {
	var issues []*analyzer.Issue
	for _, issue := range r.Issues {
		if issue.Type == name {
			issues = append(issues, issue)
		}
	}
	return issues
}

func TestCustomMetrics_FullRunWithCoverage(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{
		"half/half.go":      "package half\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n",
		"half/half_test.go": "package half\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { A() }\n",
	})
	r := runDiffJSON(t, dir, config.DiffConfig{}, withMetrics(true,
		flagged("untested", "sum(complexity) * (100 - coverage) / 100", "", 0.5),
		flagged("covered", "coverage", "project", 90),
	)).result
	assert.Equal(t, 1.0, metricValues(t, dir, r, "untested")["half/half.go"], "2 functions, half of them covered")
	assert.InDelta(t, r.Coverage.AverageCoverage, metricValues(t, dir, r, "covered")[""], 0.0001)
	assert.True(t, slices.ContainsFunc(metricIssues(r, "untested"), func(i *analyzer.Issue) bool {
		return i.File == filepath.Join(dir, "half", "half.go") && *i.ExactValue == 1
	}))
}

func TestCustomMetrics_Ignored(t *testing.T) {
	dir := newGoRepo(t)
	writeFiles(t, dir, map[string]string{".cra-ignore": "ignore:\n  - type: size\n    message: size of package a is too high\n"})
	r := runDiffJSON(t, dir, config.DiffConfig{}, withMetrics(false, flagged("size", "lines", "package", 0))).result
	require.Len(t, metricIssues(r, "size"), 1)
	assert.Equal(t, "size of package b is too high", metricIssues(r, "size")[0].Message)
	assert.Equal(t, 1, r.IgnoredIssues)
}

func TestCustomMetrics_DiffRun(t *testing.T) {
	dir := newGoRepo(t)
	touch(t, dir, "a/a.go")
	r := runDiffJSON(t, dir, config.DiffConfig{Mode: "since", Ref: "HEAD", ChangedLines: true},
		withMetrics(false, flagged("size", "lines", "", 0), flagged("total", "lines", "project", 0))).result
	require.Len(t, r.CustomMetrics, 1)
	assert.Len(t, metricIssues(r, "size"), 1)
	assert.Empty(t, metricIssues(r, "total"))
	assert.Equal(t, 1, r.Scope.Lines.Issues)
}

func TestCustomMetrics_InvalidFormula(t *testing.T) {
	cfg := config.Default()
	cfg.Language = "go"
	cfg.CustomMetrics = []config.CustomMetric{{Name: "m", Formula: "loc +"}}
	_, err := New(cfg, t.TempDir())
	assert.EqualError(t, err, "custom metric m: ends too early")
}

func TestAddFileCoverage(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/m\n", "sub/x.go": "", "y.go": "", "nested/go.mod": "module example.com/n\n", "nested/deep/z.go": "",
		"src/a.py": "", "src/b.ts": "",
	})
	tests := []struct {
		name, language, file, pkg, covered string
	}{
		{"go package", "go", "sub/x.go", "sub", "example.com/m/sub"},
		{"go root", "go", "y.go", "main", "example.com/m"},
		{"go module inside", "go", "nested/deep/z.go", "deep", "example.com/n/deep"},
		{"python", "python", "src/a.py", "src.a", "src/a.py"},
		{"javascript", "javascript", "src/b.ts", "src/b", "src/b.ts"},
		{"javascript with a whole path", "javascript", "src/b.ts", "src/b", filepath.Join(dir, "src", "b.ts")},
		{"java", "java", "src/A.java", "com.example", "com.example"},
		{"kotlin without a package", "kotlin", "src/A.kt", "", "(root)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lang, ok := language.Get(tt.language)
			require.True(t, ok)
			metrics, err := analyzer.NewMetrics([]config.CustomMetric{{Name: "m", Formula: "coverage"}})
			require.NoError(t, err)
			o := &Orchestrator{lang: lang, metrics: metrics}

			path := filepath.Join(dir, filepath.FromSlash(tt.file))
			covered := &analyzer.PackageCoverage{PackagePath: tt.covered}
			file := &analyzer.FileAnalysis{Path: path, Metrics: &parser.FileMetrics{FilePath: path, PackageName: tt.pkg}}
			result := &analyzer.AnalysisResult{
				Files:    []*analyzer.FileAnalysis{file},
				Coverage: &analyzer.CoverageReport{Packages: []*analyzer.PackageCoverage{{PackagePath: "other"}, covered}},
			}
			o.addFileCoverage(result, dir)
			assert.Same(t, covered, file.Coverage)

			file.Coverage, o.metrics = nil, nil
			o.addFileCoverage(result, dir)
			assert.Nil(t, file.Coverage, "no metric asks for it")
		})
	}
}
