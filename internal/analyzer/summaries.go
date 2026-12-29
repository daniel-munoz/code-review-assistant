package analyzer

import (
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
)

// Summary holds the numbers of one part of a run: a language or a project. The
// files, issues and packages behind them are in the AnalysisResult, tagged with
// the part.
type Summary struct {
	TotalFiles     int                  `json:"total_files"`
	TotalLines     int                  `json:"total_lines"`
	TotalCodeLines int                  `json:"total_code_lines"`
	TotalFunctions int                  `json:"total_functions"`
	IssueCount     int                  `json:"issue_count"`
	Metrics        *AggregateMetrics    `json:"metrics"`
	Coverage       *CoverageSummary     `json:"coverage,omitempty"`
	Dependencies   *DependenciesSummary `json:"dependencies,omitempty"`
}

// LanguageSummary holds the numbers of one language in a run over several
// languages or projects.
type LanguageSummary struct {
	Language    string `json:"language"`     // As in --language
	DisplayName string `json:"display_name"` // For people
	Summary
}

// ProjectSummary holds the numbers of one project in a run over several. Files
// that projects share count in each of them, so the numbers can add up to more
// than the totals.
type ProjectSummary struct {
	Name      string   `json:"name"` // As in --project
	Path      string   `json:"path"` // Relative to the analyzed directory, with slashes
	Languages []string `json:"languages"`
	Summary
}

// CoverageSummary is a CoverageReport without its packages.
type CoverageSummary struct {
	AverageCoverage  float64              `json:"average_coverage"`
	LowCoverageCount int                  `json:"low_coverage_count"`
	Incomplete       *coverage.Incomplete `json:"incomplete,omitempty"`
}

// DependenciesSummary is a DependencyReport without its packages and cycles.
type DependenciesSummary struct {
	TotalPackages        int      `json:"total_packages"`
	HighImportCount      int      `json:"high_import_count"`
	HighExternalCount    int      `json:"high_external_count"`
	CircularCount        int      `json:"circular_dependency_count"`
	DeclaredDependencies []string `json:"declared_dependencies,omitempty"`

	Graph *dependencies.Graph `json:"-"`
}

func summarizeParts(parts []part) Summary {
	if len(parts) == 1 {
		return summarize(parts[0].result)
	}
	return summarize(merge("", parts))
}

func summarize(r *AnalysisResult) Summary {
	summary := Summary{
		TotalFiles:     r.TotalFiles,
		TotalLines:     r.TotalLines,
		TotalCodeLines: r.TotalCodeLines,
		TotalFunctions: r.TotalFunctions,
		IssueCount:     len(r.Issues),
		Metrics:        r.Metrics,
	}
	if c := r.Coverage; c != nil {
		summary.Coverage = &CoverageSummary{AverageCoverage: c.AverageCoverage, LowCoverageCount: c.LowCoverageCount, Incomplete: c.Incomplete}
	}
	if d := r.Dependencies; d != nil {
		summary.Dependencies = &DependenciesSummary{
			TotalPackages:        d.TotalPackages,
			HighImportCount:      d.HighImportCount,
			HighExternalCount:    d.HighExternalCount,
			CircularCount:        len(d.CircularDependencies),
			DeclaredDependencies: d.DeclaredDependencies,
			Graph:                d.Graph,
		}
	}
	return summary
}

// ForLanguage returns the part of a combined result that belongs to one
// language, or nil if the result doesn't have that language.
func (r *AnalysisResult) ForLanguage(language string) *AnalysisResult {
	for _, summary := range r.Languages {
		if summary.Language == language {
			return r.partOf(summary.Summary, func(of tags) bool { return of.language == language })
		}
	}
	return nil
}

// ForProject returns the part of a combined result that belongs to one project,
// with the files it shares, or nil if the result doesn't have that project.
func (r *AnalysisResult) ForProject(name string) *AnalysisResult {
	for _, summary := range r.Projects {
		if summary.Name == name {
			return r.partOf(summary.Summary, func(of tags) bool { return slices.Contains(of.projects, name) })
		}
	}
	return nil
}

// tags are the marks that say which parts of a result something belongs to.
type tags struct {
	language string
	projects []string
}

func (r *AnalysisResult) partOf(summary Summary, has func(tags) bool) *AnalysisResult {
	part := &AnalysisResult{
		ProjectPath:    r.ProjectPath,
		TotalFiles:     summary.TotalFiles,
		TotalLines:     summary.TotalLines,
		TotalCodeLines: summary.TotalCodeLines,
		TotalFunctions: summary.TotalFunctions,
		Metrics:        summary.Metrics,
		Files:          filter(r.Files, func(f *FileAnalysis) bool { return has(tags{f.Language, f.Projects}) }),
		Issues:         filter(r.Issues, func(i *Issue) bool { return has(tags{i.Language, i.Projects}) }),
		Preset:         r.Preset,
		RootPath:       r.RootPath,
	}
	part.Ignored = filter(r.Ignored, func(i *Issue) bool { return has(tags{i.Language, i.Projects}) })
	part.IgnoredIssues = len(part.Ignored)
	part.Maintainability = maintainabilityOf(part.Files)
	part.Churn = r.Churn.over(part.Files)
	part.Hotspots = r.Hotspots.over(part.Files)
	part.Duplicates = r.Duplicates.over(part.Files)
	part.CustomMetrics = metricsOver(r.CustomMetrics, has)
	part.Blame = r.Blame.over(part.Issues)
	if c := summary.Coverage; c != nil && r.Coverage != nil {
		part.Coverage = &CoverageReport{
			Packages:         filter(r.Coverage.Packages, func(p *PackageCoverage) bool { return has(tags{p.Language, []string{p.Project}}) }),
			AverageCoverage:  c.AverageCoverage,
			LowCoverageCount: c.LowCoverageCount,
			Incomplete:       c.Incomplete,
		}
	}
	if d := summary.Dependencies; d != nil && r.Dependencies != nil {
		part.Dependencies = &DependencyReport{
			Packages:             filter(r.Dependencies.Packages, func(p *PackageDependencies) bool { return has(tags{p.Language, []string{p.Project}}) }),
			CircularDependencies: filter(r.Dependencies.CircularDependencies, func(c *CircularDependency) bool { return has(tags{c.Language, []string{c.Project}}) }),
			TotalPackages:        d.TotalPackages,
			HighImportCount:      d.HighImportCount,
			HighExternalCount:    d.HighExternalCount,
			DeclaredDependencies: d.DeclaredDependencies,
			Graph:                d.Graph,
		}
	}
	return part
}

func filter[T any](items []T, keep func(T) bool) []T {
	kept := make([]T, 0, len(items))
	for _, item := range items {
		if keep(item) {
			kept = append(kept, item)
		}
	}
	return kept
}
