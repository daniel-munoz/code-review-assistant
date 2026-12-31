package analyzer

import (
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// Issue is an alias for detectors.Issue for backward compatibility and cleaner imports.
//
// This allows external packages to reference analyzer.Issue instead of
// analyzer/detectors.Issue, simplifying the API surface.
type Issue = detectors.Issue

// IssueBlame, LineChange and Place are aliases like Issue.
type (
	Place      = detectors.Place
	IssueBlame = detectors.Blame
	LineChange = detectors.LineChange
)

// AnalysisResult contains the complete analysis results for a codebase.
//
// This is the primary output type from the Analyzer.Analyze() method. It aggregates:
//   - Summary statistics (file count, line counts, function counts)
//   - Aggregate metrics (averages, percentiles, top-N lists)
//   - Per-file analysis details
//   - All detected issues sorted by severity
//   - Optional coverage report (if enabled)
//   - Optional dependency analysis (if enabled)
//   - Optional code churn and hotspots (if enabled, in a git repository)
//
// The result is designed to be serializable to JSON for programmatic consumption
// and can be passed to any Reporter implementation for output formatting.
type AnalysisResult struct {
	ProjectPath    string            `json:"project_path"`
	TotalFiles     int               `json:"total_files"`
	TotalLines     int               `json:"total_lines"`
	TotalCodeLines int               `json:"total_code_lines"`
	TotalFunctions int               `json:"total_functions"`
	Metrics        *AggregateMetrics `json:"metrics"`
	Files          []*FileAnalysis   `json:"files"`
	Issues         []*Issue          `json:"issues"`
	Coverage       *CoverageReport   `json:"coverage,omitempty"`
	Dependencies   *DependencyReport `json:"dependencies,omitempty"`
	Churn          *ChurnReport      `json:"churn,omitempty"`
	Hotspots       *HotspotReport    `json:"hotspots,omitempty"`
	Blame          *BlameReport      `json:"blame,omitempty"`   // Set only with --include-blame
	Authors        *AuthorReport     `json:"authors,omitempty"` // Set only with --include-authors
	Scope          *Scope            `json:"scope,omitempty"`   // Set only for diff-based runs
	Preset         string            `json:"preset,omitempty"`  // Active preset label; empty when none

	Maintainability *MaintainabilityReport `json:"maintainability,omitempty"` // Nil without functions

	Duplicates *DuplicateReport `json:"duplicates,omitempty"` // Nil if duplicates were not looked for

	// CustomMetrics are those that the configuration defines, in its order. They
	// are calculated for the merged result of a run over several languages.
	CustomMetrics []*CustomMetric `json:"custom_metrics,omitempty"`

	// Languages has the numbers of each language, by name. It is nil, and absent
	// from JSON, unless the run was over several languages (--language all). The
	// fields above are then over all of them.
	Languages []*LanguageSummary `json:"languages,omitzero"`

	// Projects has the numbers of each project. It is nil, and absent from JSON,
	// unless the run was over several projects (--project all). Then Languages
	// is set too, and everything above is over all of them.
	Projects []*ProjectSummary `json:"projects,omitzero"`

	// IgnoredIssues counts the issues that .cra-ignore covers. They are in Ignored,
	// and in none of the other fields.
	IgnoredIssues int      `json:"ignored_issues,omitempty"`
	Ignored       []*Issue `json:"-"`

	// RootPath is the analyzed directory when ProjectPath is one project in it
	// (--project <name>), whose files can also be in shared directories.
	RootPath string `json:"-"`
}

// Scope describes the subset of the project a diff-based run analyzed.
// It's nil for full-project runs, so the field is absent from their JSON.
type Scope struct {
	Mode  string   `json:"mode"`           // "staged", "since", "branch" or "diff-file"
	Ref   string   `json:"ref,omitempty"`  // Ref or patch file as given on the CLI (empty for staged)
	Base  string   `json:"base,omitempty"` // Resolved commit compared against (since: ref, branch: merge-base)
	Files []string `json:"files"`          // Analyzed files, same path form as issue "file" fields; [] when none

	Lines *LineScope `json:"lines,omitempty"` // Set only with --changed-lines
}

// LineScope describes how --changed-lines narrowed a diff-based run. The
// counts leave out project-level findings, which belong to no file.
type LineScope struct {
	Context     int                        `json:"context"`      // Lines around a change that still count as changed
	Changed     map[string][]git.LineRange `json:"changed"`      // Added or modified lines by file, same path form as Scope.Files
	Issues      int                        `json:"issues"`       // Issues in changed code (the reported ones)
	TotalIssues int                        `json:"total_issues"` // All issues in the changed files

	Dropped []*Issue `json:"-"` // The ones outside the changed code, to count those in shared files once
}

// AggregateMetrics contains statistical aggregations across all analyzed files.
//
// This type provides high-level insights into codebase quality:
//   - Central tendencies (averages)
//   - Distribution metrics (95th percentiles)
//   - Outlier identification (largest files, most complex functions)
//   - Overall documentation quality (comment ratio)
//
// Percentile metrics (P95) help identify outliers while being resistant to
// extreme values, making them more reliable than maximums for threshold setting.
type AggregateMetrics struct {
	AverageFunctionLength float64         `json:"average_function_length"`
	FunctionLengthP95     int             `json:"function_length_p95"` // 95th percentile
	CommentRatio          float64         `json:"comment_ratio"`       // Overall comment ratio
	LargestFiles          []*FileSize     `json:"largest_files"`       // Top 10
	AverageComplexity     float64         `json:"average_complexity"`
	ComplexityP95         int             `json:"complexity_p95"`         // 95th percentile
	MostComplexFunctions  []*FunctionInfo `json:"most_complex_functions"` // Top 10
}

// FileSize represents a file and its line count for size-based reporting.
//
// Used in the "largest files" report to identify files that may benefit from
// being split into smaller, more maintainable modules.
type FileSize struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
}

// FunctionInfo represents function information for complexity reporting.
//
// Used in the "most complex functions" report to identify functions that may
// need refactoring or additional testing due to high cyclomatic complexity.
// Includes both complexity and size metrics for context.
type FunctionInfo struct {
	File       string `json:"file"`
	Function   string `json:"function"`
	Complexity int    `json:"complexity"`
	Lines      int    `json:"lines"`
}

// FileAnalysis contains detailed analysis results for a single file.
//
// This type combines the raw metrics from parsing with analysis results:
//   - All parsed metrics (lines, functions, complexity, etc.)
//   - Large file flag (exceeds configured threshold)
//
// Used in verbose reporting mode to show per-file details.
type FileAnalysis struct {
	Path      string              `json:"path"`
	Metrics   *parser.FileMetrics `json:"metrics"`
	LargeFile bool                `json:"large_file"`         // Exceeds threshold
	Churn     *FileChurn          `json:"churn,omitempty"`    // Nil if it was not measured
	Hotspot   *FileHotspot        `json:"hotspot,omitempty"`  // Nil without churn
	Owners    []*FileOwner        `json:"owners,omitempty"`   // Most lines first; set only with --include-authors
	Language  string              `json:"language,omitempty"` // Set only with --language all or --project all
	Projects  []string            `json:"projects,omitempty"` // Set only with --project all; a shared file has several

	DuplicatedLines int `json:"duplicated_lines,omitempty"` // Code lines that are also elsewhere

	Maintainability *float64 `json:"maintainability,omitempty"` // Average index of the functions, nil without any

	// Coverage is the result that covers this file, which can be that of its
	// package. It is set only for custom metrics that use it.
	Coverage *PackageCoverage `json:"-"`
}

// CoverageReport contains test coverage analysis results.
//
// This report is generated by running `go test -cover` on all packages
// (excluding test files, vendor, and other configured patterns). It provides:
//   - Per-package coverage percentages
//   - Average coverage across all packages
//   - Count of packages below the configured threshold
//
// Packages without tests are marked as skipped. Packages with compilation
// errors include error messages in the Error field.
type CoverageReport struct {
	Packages         []*PackageCoverage `json:"packages"`
	AverageCoverage  float64            `json:"average_coverage"`
	LowCoverageCount int                `json:"low_coverage_count"`

	// Incomplete is set only when the results are partial, e.g. salvaged from
	// a failed run. The numbers above then cover only what was reported.
	Incomplete *coverage.Incomplete `json:"incomplete,omitempty"`
}

// PackageCount returns the number of packages, without the project's totals.
func (r *CoverageReport) PackageCount() int {
	return len(filter(r.Packages, func(p *PackageCoverage) bool { return p.PackagePath != coverage.Total }))
}

// PackageCoverage represents test coverage results for a single Go package.
//
// JavaScript coverage also has one named coverage.Total, for the whole project.
//
// The Coverage field is only meaningful when both Error and Skipped are false.
// Skipped indicates no test files were found. Error contains compilation or
// test execution errors if any occurred.
type PackageCoverage struct {
	PackagePath string  `json:"package_path"`
	Coverage    float64 `json:"coverage"`
	Error       string  `json:"error,omitempty"`
	Skipped     bool    `json:"skipped"`
	Language    string  `json:"language,omitempty"` // Set only with --language all or --project all
	Project     string  `json:"project,omitempty"`  // Set only with --project all
}

// Measured reports whether the coverage counts toward the average. The
// project's total doesn't, since it's made of the others.
func (p *PackageCoverage) Measured() bool {
	return p.Error == "" && !p.Skipped && p.PackagePath != coverage.Total
}

// DependencyReport contains comprehensive dependency analysis results.
//
// This report categorizes imports and identifies dependency-related issues:
//   - Import categorization (stdlib, internal, external)
//   - Packages exceeding import thresholds
//   - Packages with too many external dependencies
//   - Circular dependencies (if detection is enabled)
//
// Circular dependencies are particularly problematic as they can cause
// compilation errors and indicate architectural issues.
type DependencyReport struct {
	Packages             []*PackageDependencies `json:"packages"`
	CircularDependencies []*CircularDependency  `json:"circular_dependencies,omitempty"`
	TotalPackages        int                    `json:"total_packages"`
	HighImportCount      int                    `json:"high_import_count"`   // Packages exceeding import threshold
	HighExternalCount    int                    `json:"high_external_count"` // Packages with too many external deps

	// DeclaredDependencies are the packages that the project's manifest files
	// ask for. Only Python reports them.
	DeclaredDependencies []string `json:"declared_dependencies,omitempty"`

	// Graph is what the graph in the HTML report and --dep-graph-format draw.
	// It isn't part of JSON output or saved reports.
	Graph *dependencies.Graph `json:"-"`
}

// PackageDependencies represents import analysis for a single Go package.
//
// Imports are categorized into three types:
//   - StdlibImports: Go standard library packages (e.g., "fmt", "net/http")
//   - InternalImports: Project-internal packages (same module path prefix)
//   - ExternalImports: Third-party dependencies (external module paths)
//
// This categorization helps identify external dependencies and assess
// package coupling.
type PackageDependencies struct {
	PackageName         string   `json:"package_name"`
	StdlibImports       []string `json:"stdlib_imports"`
	InternalImports     []string `json:"internal_imports"`
	ExternalImports     []string `json:"external_imports"`
	TotalImports        int      `json:"total_imports"`
	ExternalImportCount int      `json:"external_import_count"`
	Language            string   `json:"language,omitempty"` // Set only with --language all or --project all
	Project             string   `json:"project,omitempty"`  // Set only with --project all
}

// CircularDependency represents a circular import dependency between packages.
//
// The Cycle field contains the package names forming the circular chain,
// where the first and last packages create the cycle. For example:
//
//	["pkg/a", "pkg/b", "pkg/c", "pkg/a"]
//
// Circular dependencies prevent compilation and indicate architectural
// problems that should be resolved by restructuring package boundaries.
type CircularDependency struct {
	Cycle    []string `json:"cycle"`              // The circular dependency chain
	Language string   `json:"language,omitempty"` // Set only with --language all or --project all
	Project  string   `json:"project,omitempty"`  // Set only with --project all
}
