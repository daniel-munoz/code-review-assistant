package analyzer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockDetectorRunner is a test helper that returns no issues
type mockDetectorRunner struct{}

func (m *mockDetectorRunner) RunDetectors(cfg *config.AnalysisConfig, file *parser.FileMetrics) []*detectors.Issue {
	return nil
}

// newTestAnalyzer creates an analyzer for testing with minimal dependencies
func newTestAnalyzer(cfg *config.AnalysisConfig) Analyzer {
	return NewAnalyzer(cfg, status.NewSilentReporter(), &mockDetectorRunner{}, nil, nil)
}

func TestNewAnalyzer(t *testing.T) {
	t.Run("creates analyzer with default config", func(t *testing.T) {
		cfg := config.Default()

		analyzer := newTestAnalyzer(&cfg.Analysis)

		require.NotNil(t, analyzer, "analyzer should not be nil")
		assert.IsType(t, &MetricsAnalyzer{}, analyzer, "should be MetricsAnalyzer")
	})

	t.Run("creates analyzer with custom config", func(t *testing.T) {
		cfg := &config.AnalysisConfig{
			LargeFileThreshold:    1000,
			LongFunctionThreshold: 100,
			MinCommentRatio:       0.20,
			ComplexityThreshold:   15,
		}

		analyzer := newTestAnalyzer(cfg)

		require.NotNil(t, analyzer, "analyzer should not be nil")
	})
}

func TestAnalyze_BasicMetrics(t *testing.T) {
	t.Run("analyzes empty project", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err, "should analyze empty project without error")
		require.NotNil(t, result, "result should not be nil")
		assert.Equal(t, "/test/project", result.ProjectPath)
		assert.Equal(t, 0, result.TotalFiles)
		assert.Equal(t, 0, result.TotalLines)
		assert.Equal(t, 0, result.TotalCodeLines)
		assert.Equal(t, 0, result.TotalFunctions)
	})

	t.Run("analyzes single file", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:     "test.go",
				PackageName:  "test",
				TotalLines:   100,
				CodeLines:    80,
				CommentLines: 10,
				BlankLines:   10,
				Functions: []*parser.FunctionMetrics{
					{Name: "TestFunc", Lines: 20, Complexity: 5, StartLine: 10},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, 1, result.TotalFiles)
		assert.Equal(t, 100, result.TotalLines)
		assert.Equal(t, 80, result.TotalCodeLines)
		assert.Equal(t, 1, result.TotalFunctions)
	})

	t.Run("aggregates multiple files", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:     "file1.go",
				PackageName:  "test",
				TotalLines:   100,
				CodeLines:    80,
				CommentLines: 10,
				Functions: []*parser.FunctionMetrics{
					{Name: "Func1", Lines: 20, Complexity: 5},
				},
			},
			{
				FilePath:     "file2.go",
				PackageName:  "test",
				TotalLines:   200,
				CodeLines:    160,
				CommentLines: 20,
				Functions: []*parser.FunctionMetrics{
					{Name: "Func2", Lines: 30, Complexity: 8},
					{Name: "Func3", Lines: 40, Complexity: 12},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		assert.Equal(t, 2, result.TotalFiles)
		assert.Equal(t, 300, result.TotalLines)
		assert.Equal(t, 240, result.TotalCodeLines)
		assert.Equal(t, 3, result.TotalFunctions)
	})
}

func TestAnalyze_LargeFileDetection(t *testing.T) {
	t.Run("detects large files", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.LargeFileThreshold = 100
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "large.go",
				PackageName: "test",
				TotalLines:  150, // Exceeds threshold of 100
				CodeLines:   120,
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		assert.Len(t, result.Files, 1)
		assert.True(t, result.Files[0].LargeFile, "file should be marked as large")

		// Find large_file issue
		var largeFileIssue *Issue
		for _, issue := range result.Issues {
			if issue.Type == "large_file" {
				largeFileIssue = issue
				break
			}
		}

		require.NotNil(t, largeFileIssue, "should have large_file issue")
		assert.Equal(t, "warning", largeFileIssue.Severity)
		assert.Equal(t, "large.go", largeFileIssue.File)
		assert.Equal(t, 150, largeFileIssue.Value)
		assert.Equal(t, 100, largeFileIssue.Threshold)
	})

	t.Run("does not flag files below threshold", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.LargeFileThreshold = 100
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "small.go",
				PackageName: "test",
				TotalLines:  50, // Below threshold
				CodeLines:   40,
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		assert.Len(t, result.Files, 1)
		assert.False(t, result.Files[0].LargeFile, "file should not be marked as large")

		// No large_file issue
		for _, issue := range result.Issues {
			assert.NotEqual(t, "large_file", issue.Type, "should not have large_file issue")
		}
	})
}

func TestAnalyze_LongFunctionDetection(t *testing.T) {
	t.Run("detects long functions", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.LongFunctionThreshold = 50
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "test.go",
				PackageName: "test",
				TotalLines:  100,
				CodeLines:   80,
				Functions: []*parser.FunctionMetrics{
					{
						Name:      "LongFunc",
						Lines:     75, // Exceeds threshold
						StartLine: 10,
					},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)

		// Find long_function issue
		var longFuncIssue *Issue
		for _, issue := range result.Issues {
			if issue.Type == "long_function" {
				longFuncIssue = issue
				break
			}
		}

		require.NotNil(t, longFuncIssue, "should have long_function issue")
		assert.Equal(t, "warning", longFuncIssue.Severity)
		assert.Equal(t, "test.go", longFuncIssue.File)
		assert.Equal(t, "LongFunc", longFuncIssue.Function)
		assert.Equal(t, 75, longFuncIssue.Value)
		assert.Equal(t, 50, longFuncIssue.Threshold)
		assert.Equal(t, 10, longFuncIssue.Line)
	})

	t.Run("does not flag short functions", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.LongFunctionThreshold = 50
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "test.go",
				PackageName: "test",
				Functions: []*parser.FunctionMetrics{
					{Name: "ShortFunc", Lines: 20}, // Below threshold
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)

		// No long_function issue
		for _, issue := range result.Issues {
			assert.NotEqual(t, "long_function", issue.Type)
		}
	})
}

func TestAnalyze_HighComplexityDetection(t *testing.T) {
	t.Run("detects high complexity functions", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.ComplexityThreshold = 10
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "complex.go",
				PackageName: "test",
				Functions: []*parser.FunctionMetrics{
					{
						Name:       "ComplexFunc",
						Complexity: 15, // Exceeds threshold
						Lines:      50,
						StartLine:  20,
					},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)

		// Find high_complexity issue
		var complexIssue *Issue
		for _, issue := range result.Issues {
			if issue.Type == "high_complexity" {
				complexIssue = issue
				break
			}
		}

		require.NotNil(t, complexIssue, "should have high_complexity issue")
		assert.Equal(t, "warning", complexIssue.Severity)
		assert.Equal(t, "complex.go", complexIssue.File)
		assert.Equal(t, "ComplexFunc", complexIssue.Function)
		assert.Equal(t, 15, complexIssue.Value)
		assert.Equal(t, 10, complexIssue.Threshold)
	})
}

func TestAnalyze_CommentRatio(t *testing.T) {
	t.Run("flags low comment ratio", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.MinCommentRatio = 0.15
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:     "test.go",
				PackageName:  "test",
				TotalLines:   100,
				CodeLines:    90,
				CommentLines: 5, // 5% comment ratio, below 15% threshold
				BlankLines:   5,
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotNil(t, result.Metrics)
		assert.Less(t, result.Metrics.CommentRatio, 0.15)

		// Find low_comment_ratio issue
		var commentIssue *Issue
		for _, issue := range result.Issues {
			if issue.Type == "low_comment_ratio" {
				commentIssue = issue
				break
			}
		}

		require.NotNil(t, commentIssue, "should have low_comment_ratio issue")
		assert.Equal(t, "info", commentIssue.Severity)
	})

	t.Run("does not flag good comment ratio", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.MinCommentRatio = 0.15
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:     "test.go",
				PackageName:  "test",
				TotalLines:   100,
				CodeLines:    70,
				CommentLines: 20, // 20% comment ratio, above threshold
				BlankLines:   10,
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotNil(t, result.Metrics)
		assert.GreaterOrEqual(t, result.Metrics.CommentRatio, 0.15)

		// No low_comment_ratio issue
		for _, issue := range result.Issues {
			assert.NotEqual(t, "low_comment_ratio", issue.Type)
		}
	})
}

func TestAnalyze_AggregateMetrics(t *testing.T) {
	t.Run("calculates aggregate metrics", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:     "file1.go",
				PackageName:  "test",
				TotalLines:   200,
				CodeLines:    160,
				CommentLines: 30,
				Functions: []*parser.FunctionMetrics{
					{Name: "Func1", Lines: 20, Complexity: 5},
					{Name: "Func2", Lines: 30, Complexity: 8},
				},
			},
			{
				FilePath:     "file2.go",
				PackageName:  "test",
				TotalLines:   300,
				CodeLines:    240,
				CommentLines: 45,
				Functions: []*parser.FunctionMetrics{
					{Name: "Func3", Lines: 40, Complexity: 12},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotNil(t, result.Metrics)

		// Average function length: (20 + 30 + 40) / 3 = 30
		assert.Equal(t, 30.0, result.Metrics.AverageFunctionLength)

		// Comment ratio: (30 + 45) / (200 + 300) = 75 / 500 = 0.15
		assert.Equal(t, 0.15, result.Metrics.CommentRatio)

		// Average complexity: (5 + 8 + 12) / 3 = 8.33...
		assert.InDelta(t, 8.33, result.Metrics.AverageComplexity, 0.01)
	})

	t.Run("identifies largest files", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{FilePath: "small.go", TotalLines: 100},
			{FilePath: "medium.go", TotalLines: 200},
			{FilePath: "large.go", TotalLines: 500},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotNil(t, result.Metrics)
		require.NotNil(t, result.Metrics.LargestFiles)
		assert.GreaterOrEqual(t, len(result.Metrics.LargestFiles), 1)

		// Largest file should be large.go
		assert.Equal(t, "large.go", result.Metrics.LargestFiles[0].Path)
		assert.Equal(t, 500, result.Metrics.LargestFiles[0].Lines)
	})

	t.Run("identifies most complex functions", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "test.go",
				PackageName: "test",
				Functions: []*parser.FunctionMetrics{
					{Name: "Simple", Complexity: 3, Lines: 10},
					{Name: "Moderate", Complexity: 7, Lines: 20},
					{Name: "Complex", Complexity: 15, Lines: 50},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotNil(t, result.Metrics)
		require.NotNil(t, result.Metrics.MostComplexFunctions)
		assert.GreaterOrEqual(t, len(result.Metrics.MostComplexFunctions), 1)

		// Most complex function should be Complex
		assert.Equal(t, "Complex", result.Metrics.MostComplexFunctions[0].Function)
		assert.Equal(t, 15, result.Metrics.MostComplexFunctions[0].Complexity)
	})
}

func TestAnalyze_MultipleIssueTypes(t *testing.T) {
	t.Run("reports multiple issue types", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.LargeFileThreshold = 100
		cfg.Analysis.LongFunctionThreshold = 50
		cfg.Analysis.ComplexityThreshold = 10
		cfg.Analysis.MinCommentRatio = 0.15
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:     "problematic.go",
				PackageName:  "test",
				TotalLines:   150, // Triggers large_file
				CodeLines:    140,
				CommentLines: 5, // Low comment ratio
				Functions: []*parser.FunctionMetrics{
					{
						Name:       "BadFunc",
						Lines:      75, // Triggers long_function
						Complexity: 20, // Triggers high_complexity
						StartLine:  10,
					},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		require.NotEmpty(t, result.Issues)

		// Count issue types
		issueTypes := make(map[string]int)
		for _, issue := range result.Issues {
			issueTypes[issue.Type]++
		}

		assert.Contains(t, issueTypes, "large_file")
		assert.Contains(t, issueTypes, "long_function")
		assert.Contains(t, issueTypes, "high_complexity")
		assert.Contains(t, issueTypes, "low_comment_ratio")
	})
}

func TestAnalyze_MethodDetection(t *testing.T) {
	t.Run("handles methods with receiver types", func(t *testing.T) {
		cfg := config.Default()
		analyzer := newTestAnalyzer(&cfg.Analysis)

		metrics := []*parser.FileMetrics{
			{
				FilePath:    "methods.go",
				PackageName: "test",
				Functions: []*parser.FunctionMetrics{
					{
						Name:         "Process",
						ReceiverType: "*User",
						Lines:        20,
						Complexity:   5,
					},
				},
			},
		}

		result, err := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, err)
		assert.Equal(t, 1, result.TotalFunctions)
	})
}

// TestAnalyze_ParallelVsSequential verifies that parallel analysis produces
// the same aggregated results as sequential analysis.
func TestAnalyze_ParallelVsSequential(t *testing.T) {
	// Create test metrics with multiple files
	metrics := []*parser.FileMetrics{
		{
			FilePath:     "file1.go",
			PackageName:  "test",
			TotalLines:   100,
			CodeLines:    80,
			CommentLines: 10,
			BlankLines:   10,
			Functions: []*parser.FunctionMetrics{
				{Name: "Func1", Lines: 20, Complexity: 5, StartLine: 10},
				{Name: "Func2", Lines: 30, Complexity: 8, StartLine: 40},
			},
		},
		{
			FilePath:     "file2.go",
			PackageName:  "test",
			TotalLines:   150,
			CodeLines:    120,
			CommentLines: 15,
			BlankLines:   15,
			Functions: []*parser.FunctionMetrics{
				{Name: "Func3", Lines: 25, Complexity: 6, StartLine: 5},
			},
		},
		{
			FilePath:     "file3.go",
			PackageName:  "test",
			TotalLines:   80,
			CodeLines:    60,
			CommentLines: 10,
			BlankLines:   10,
			Functions: []*parser.FunctionMetrics{
				{Name: "Func4", Lines: 15, Complexity: 3, StartLine: 20},
				{Name: "Func5", Lines: 40, Complexity: 10, StartLine: 50},
			},
		},
	}

	// Analyze with sequential processing (workers=1)
	seqCfg := config.Default()
	seqCfg.Analysis.Workers = 1
	seqAnalyzer := newTestAnalyzer(&seqCfg.Analysis)
	seqResult, seqErr := seqAnalyzer.Analyze("/test/project", metrics)

	// Analyze with parallel processing (workers=4)
	parCfg := config.Default()
	parCfg.Analysis.Workers = 4
	parAnalyzer := newTestAnalyzer(&parCfg.Analysis)
	parResult, parErr := parAnalyzer.Analyze("/test/project", metrics)

	// Both should succeed
	require.NoError(t, seqErr)
	require.NoError(t, parErr)

	// Aggregated totals should match
	assert.Equal(t, seqResult.TotalFiles, parResult.TotalFiles, "TotalFiles should match")
	assert.Equal(t, seqResult.TotalLines, parResult.TotalLines, "TotalLines should match")
	assert.Equal(t, seqResult.TotalCodeLines, parResult.TotalCodeLines, "TotalCodeLines should match")
	assert.Equal(t, seqResult.TotalFunctions, parResult.TotalFunctions, "TotalFunctions should match")

	// Issue counts should match
	assert.Equal(t, len(seqResult.Issues), len(parResult.Issues), "Issue count should match")

	// File analysis count should match
	assert.Equal(t, len(seqResult.Files), len(parResult.Files), "File analysis count should match")
}

// erroringCoverageRunner always fails, simulating an environment where the
// coverage tool (e.g. Kover/JaCoCo for Kotlin) isn't available.
type erroringCoverageRunner struct{}

func (m *erroringCoverageRunner) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	return nil, errors.New("coverage tool not found")
}

// partialCoverageRunner returns results alongside an error, like the Kotlin
// runner salvaging reports from a Gradle run where some tests failed.
type partialCoverageRunner struct{}

func (m *partialCoverageRunner) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	return []*coverage.PackageCoverage{
		{PackagePath: "com.example.alpha", Coverage: 75.0},
	}, errors.New("coverage may be incomplete — 1 report(s) parsed from a failed Gradle run")
}

// TestAnalyze_PartialCoverageResultsAreUsed: when a runner salvages coverage
// from a partially failed run, the results must land in the analysis instead
// of being discarded with the error.
func TestAnalyze_PartialCoverageResultsAreUsed(t *testing.T) {
	cfg := config.Default()
	cfg.Analysis.EnableCoverage = true

	analyzer := NewAnalyzer(
		&cfg.Analysis,
		status.NewSilentReporter(),
		&mockDetectorRunner{},
		&partialCoverageRunner{},
		nil,
	)

	metrics := []*parser.FileMetrics{
		{FilePath: "test.go", PackageName: "test"},
	}

	result, err := analyzer.Analyze("/test/project", metrics)
	require.NoError(t, err)
	require.NotNil(t, result.Coverage, "salvaged partial coverage must be analyzed, not discarded")
	require.NotNil(t, result.Coverage.Incomplete, "partial coverage must not look complete")
	assert.Equal(t, "coverage may be incomplete — 1 report(s) parsed from a failed Gradle run", result.Coverage.Incomplete.Reason)
	assert.NotNil(t, result.Coverage.Incomplete.MissingModules, "JSON lists are never null")
}

// fixedCoverageRunner returns the given results and error.
type fixedCoverageRunner struct {
	results []*coverage.PackageCoverage
	err     error
}

func (m *fixedCoverageRunner) RunCoverage(string, []string) ([]*coverage.PackageCoverage, error) {
	return m.results, m.err
}

func analyzeWithCoverage(t *testing.T, runner CoverageRunner, st status.Reporter) *AnalysisResult {
	t.Helper()
	cfg := config.Default()
	cfg.Analysis.EnableCoverage = true
	a := NewAnalyzer(&cfg.Analysis, st, &mockDetectorRunner{}, runner, nil)
	result, err := a.Analyze("/test/project", []*parser.FileMetrics{{FilePath: "test.go", PackageName: "test"}})
	require.NoError(t, err)
	return result
}

func TestAnalyze_IncompleteCoverageDetailsReachTheReport(t *testing.T) {
	alpha := []*coverage.PackageCoverage{{PackagePath: "com.example.alpha", Coverage: 100}}
	details := coverage.Incomplete{
		Reason: "the Gradle run failed", ModulesReported: 1, ModulesExpected: 2,
		MissingModules: []coverage.MissingModule{{Name: "server", Reason: "no new report"}},
	}

	partial := analyzeWithCoverage(t, &fixedCoverageRunner{alpha, &coverage.IncompleteError{Details: details, Err: errors.New("exit 1")}}, status.NewSilentReporter())
	require.NotNil(t, partial.Coverage.Incomplete)
	assert.Equal(t, details, *partial.Coverage.Incomplete)

	complete := analyzeWithCoverage(t, &fixedCoverageRunner{results: alpha}, status.NewSilentReporter())
	assert.Nil(t, complete.Coverage.Incomplete)
}

// The status line has no trailing newline, so a warning printed without
// clearing it first lands on the same line.
func TestAnalyze_CoverageWarningsClearTheStatusLine(t *testing.T) {
	for name, runner := range map[string]CoverageRunner{
		"partial": &partialCoverageRunner{},
		"failed":  &erroringCoverageRunner{},
	} {
		t.Run(name, func(t *testing.T) {
			st := status.NewTestReporter()
			analyzeWithCoverage(t, runner, st)
			assert.Contains(t, st.GetMessages(), "[CLEAR]")
		})
	}
}

// captureStderr returns what run writes to stderr.
func captureStderr(t *testing.T, run func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	require.NoError(t, err)
	defer file.Close()
	old := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = old }()
	run()
	data, err := os.ReadFile(file.Name())
	require.NoError(t, err)
	return string(data)
}

// JavaScript coverage has the project's total next to the files. It isn't a
// file, so it's only listed.
func TestAnalyze_CoverageTotalIsNotAPackage(t *testing.T) {
	result := analyzeWithCoverage(t, &fixedCoverageRunner{results: []*coverage.PackageCoverage{
		{PackagePath: coverage.Total, Coverage: 10}, {PackagePath: "src/a.js", Coverage: 20}, {PackagePath: "src/b.js", Coverage: 90},
	}}, status.NewSilentReporter())

	assert.InDelta(t, 55, result.Coverage.AverageCoverage, 0.001)
	assert.Equal(t, 1, result.Coverage.LowCoverageCount)
	assert.Equal(t, 2, result.Coverage.PackageCount())
	assert.Len(t, result.Coverage.Packages, 3, "the total stays in the list")
	var messages []string
	for _, issue := range result.Issues {
		if issue.Type == "low_coverage" {
			messages = append(messages, issue.Message)
		}
	}
	assert.Equal(t, []string{"Package src/a.js has low test coverage"}, messages)
}

// A missing coverage tool is a setup hint, not a failed analysis.
func TestAnalyze_UnavailableCoverageIsNotAFailure(t *testing.T) {
	stderr := func(runErr error) string {
		return captureStderr(t, func() {
			result := analyzeWithCoverage(t, &fixedCoverageRunner{err: runErr}, status.NewSilentReporter())
			assert.Nil(t, result.Coverage)
		})
	}

	assert.Equal(t, "Coverage skipped: install pytest-cov\n", stderr(&coverage.UnavailableError{Reason: "install pytest-cov"}))
	assert.Equal(t, "Warning: Coverage analysis failed: exit 1\n", stderr(errors.New("exit 1")))
}

// erroringDependencyAnalyzerFactory always fails to build a DependencyAnalyzer.
func erroringDependencyAnalyzerFactory(projectPath string) (DependencyAnalyzer, error) {
	return nil, errors.New("dependency analyzer unavailable")
}

// TestAnalyze_WarningsDoNotCorruptStdout is a regression test: the JSON
// reporter writes to stdout, so any diagnostic warnings printed via
// fmt.Printf would corrupt --format json output. Coverage and dependency
// failures must be reported on stderr instead.
func TestAnalyze_WarningsDoNotCorruptStdout(t *testing.T) {
	t.Run("coverage and dependency failures do not write to stdout", func(t *testing.T) {
		cfg := config.Default()
		cfg.Analysis.EnableCoverage = true
		cfg.Analysis.DetectCircularDeps = true

		analyzer := NewAnalyzer(
			&cfg.Analysis,
			status.NewSilentReporter(),
			&mockDetectorRunner{},
			&erroringCoverageRunner{},
			erroringDependencyAnalyzerFactory,
		)

		metrics := []*parser.FileMetrics{
			{FilePath: "test.go", PackageName: "test"},
		}

		// Redirect os.Stdout to a pipe for the duration of Analyze so we can
		// assert nothing lands there.
		origStdout := os.Stdout
		r, w, err := os.Pipe()
		require.NoError(t, err)
		os.Stdout = w

		result, analyzeErr := analyzer.Analyze("/test/project", metrics)

		require.NoError(t, w.Close())
		os.Stdout = origStdout

		var captured bytes.Buffer
		_, readErr := captured.ReadFrom(r)
		require.NoError(t, readErr)

		require.NoError(t, analyzeErr)
		require.NotNil(t, result)
		assert.Empty(t, captured.String(), "coverage/dependency warnings must not be written to stdout")
	})
}
