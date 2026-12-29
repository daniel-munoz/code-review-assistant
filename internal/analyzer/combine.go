package analyzer

import (
	"maps"
	"sort"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// LanguageSummary holds the numbers of one language in a run over several. The
// files, issues and packages behind them are in the AnalysisResult, tagged with
// the language.
type LanguageSummary struct {
	Language       string                `json:"language"`     // As in --language
	DisplayName    string                `json:"display_name"` // For people
	TotalFiles     int                   `json:"total_files"`
	TotalLines     int                   `json:"total_lines"`
	TotalCodeLines int                   `json:"total_code_lines"`
	TotalFunctions int                   `json:"total_functions"`
	IssueCount     int                   `json:"issue_count"`
	Metrics        *AggregateMetrics     `json:"metrics"`
	Coverage       *LanguageCoverage     `json:"coverage,omitempty"`
	Dependencies   *LanguageDependencies `json:"dependencies,omitempty"`
}

// LanguageCoverage is a CoverageReport without its packages.
type LanguageCoverage struct {
	AverageCoverage  float64              `json:"average_coverage"`
	LowCoverageCount int                  `json:"low_coverage_count"`
	Incomplete       *coverage.Incomplete `json:"incomplete,omitempty"`
}

// LanguageDependencies is a DependencyReport without its packages and cycles.
type LanguageDependencies struct {
	TotalPackages        int      `json:"total_packages"`
	HighImportCount      int      `json:"high_import_count"`
	HighExternalCount    int      `json:"high_external_count"`
	CircularCount        int      `json:"circular_dependency_count"`
	DeclaredDependencies []string `json:"declared_dependencies,omitempty"`

	Graph *dependencies.Graph `json:"-"`
}

// LanguageResult is the result of analyzing one language of a project.
type LanguageResult struct {
	Language    string
	DisplayName string
	Result      *AnalysisResult
}

// CombineLanguages merges the results of several languages into one. Totals and
// averages are over all files and functions, and everything that belongs to one
// language is tagged with it.
func CombineLanguages(projectPath string, parts []LanguageResult) *AnalysisResult {
	combined := &AnalysisResult{
		ProjectPath: projectPath,
		Files:       []*FileAnalysis{},
		Issues:      []*Issue{},
		Languages:   []*LanguageSummary{},
	}
	for _, part := range parts {
		tagLanguage(part)
		combined.Languages = append(combined.Languages, summarizeLanguage(part))
		combined.add(part.Result)
	}
	sort.SliceStable(combined.Files, func(i, j int) bool { return combined.Files[i].Path < combined.Files[j].Path })

	files := make([]*parser.FileMetrics, 0, len(combined.Files))
	var functions []*parser.FunctionMetrics
	for _, file := range combined.Files {
		files = append(files, file.Metrics)
		functions = append(functions, file.Metrics.Functions...)
	}
	combined.Metrics = calculateAggregateMetrics(files, functions)
	combined.Coverage = combineCoverage(parts)
	combined.Dependencies = combineDependencies(parts)
	combined.Scope = combineScopes(parts)
	return combined
}

func (r *AnalysisResult) add(part *AnalysisResult) {
	r.TotalFiles += part.TotalFiles
	r.TotalLines += part.TotalLines
	r.TotalCodeLines += part.TotalCodeLines
	r.TotalFunctions += part.TotalFunctions
	r.Files = append(r.Files, part.Files...)
	r.Issues = append(r.Issues, part.Issues...)
}

func tagLanguage(part LanguageResult) {
	for _, file := range part.Result.Files {
		file.Language = part.Language
	}
	for _, issue := range part.Result.Issues {
		issue.Language = part.Language
	}
	if report := part.Result.Coverage; report != nil {
		for _, pkg := range report.Packages {
			pkg.Language = part.Language
		}
	}
	if report := part.Result.Dependencies; report != nil {
		for _, pkg := range report.Packages {
			pkg.Language = part.Language
		}
		for _, cycle := range report.CircularDependencies {
			cycle.Language = part.Language
		}
	}
}

func summarizeLanguage(part LanguageResult) *LanguageSummary {
	r := part.Result
	summary := &LanguageSummary{
		Language:       part.Language,
		DisplayName:    part.DisplayName,
		TotalFiles:     r.TotalFiles,
		TotalLines:     r.TotalLines,
		TotalCodeLines: r.TotalCodeLines,
		TotalFunctions: r.TotalFunctions,
		IssueCount:     len(r.Issues),
		Metrics:        r.Metrics,
	}
	if c := r.Coverage; c != nil {
		summary.Coverage = &LanguageCoverage{AverageCoverage: c.AverageCoverage, LowCoverageCount: c.LowCoverageCount, Incomplete: c.Incomplete}
	}
	if d := r.Dependencies; d != nil {
		summary.Dependencies = &LanguageDependencies{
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

// combineCoverage averages over the measured packages of every language. It
// returns nil when no language has coverage results.
func combineCoverage(parts []LanguageResult) *CoverageReport {
	var combined *CoverageReport
	total, measured := 0.0, 0
	for _, part := range parts {
		report := part.Result.Coverage
		if report == nil {
			continue
		}
		if combined == nil {
			combined = &CoverageReport{Packages: []*PackageCoverage{}}
		}
		combined.Packages = append(combined.Packages, report.Packages...)
		combined.LowCoverageCount += report.LowCoverageCount
		combined.Incomplete = combineIncomplete(combined.Incomplete, report.Incomplete, part.DisplayName)
		for _, pkg := range report.Packages {
			if pkg.Error == "" && !pkg.Skipped {
				total += pkg.Coverage
				measured++
			}
		}
	}
	if measured > 0 {
		combined.AverageCoverage = total / float64(measured)
	}
	return combined
}

// combineIncomplete adds what is missing in one language to what is missing in
// the ones before it. The reason names the language.
func combineIncomplete(all, next *coverage.Incomplete, displayName string) *coverage.Incomplete {
	if next == nil {
		return all
	}
	if all == nil {
		all = &coverage.Incomplete{MissingModules: []coverage.MissingModule{}}
	}
	if all.Reason != "" {
		all.Reason += "; "
	}
	all.Reason += displayName + ": " + next.Reason
	all.ModulesReported += next.ModulesReported
	all.ModulesExpected += next.ModulesExpected
	all.MissingModules = append(all.MissingModules, next.MissingModules...)
	return all
}

// combineDependencies returns nil when no language has dependency results.
func combineDependencies(parts []LanguageResult) *DependencyReport {
	var combined *DependencyReport
	for _, part := range parts {
		report := part.Result.Dependencies
		if report == nil {
			continue
		}
		if combined == nil {
			combined = &DependencyReport{Packages: []*PackageDependencies{}}
		}
		combined.Packages = append(combined.Packages, report.Packages...)
		combined.CircularDependencies = append(combined.CircularDependencies, report.CircularDependencies...)
		combined.TotalPackages += report.TotalPackages
		combined.HighImportCount += report.HighImportCount
		combined.HighExternalCount += report.HighExternalCount
		combined.DeclaredDependencies = append(combined.DeclaredDependencies, report.DeclaredDependencies...)
		combined.Graph = addGraph(combined.Graph, report.Graph, part.Language)
	}
	return combined
}

// addGraph puts the graph of a language next to the others. Its IDs start with
// the language, because two languages can have packages with the same name.
func addGraph(all, next *dependencies.Graph, language string) *dependencies.Graph {
	if next == nil {
		return all
	}
	if all == nil {
		all = &dependencies.Graph{}
	}
	prefix := language + "/"
	for _, node := range next.Nodes {
		node.ID = prefix + node.ID
		all.Nodes = append(all.Nodes, node)
	}
	for _, edge := range next.Edges {
		edge.From, edge.To = prefix+edge.From, prefix+edge.To
		all.Edges = append(all.Edges, edge)
	}
	return all
}

// combineScopes merges the scopes of a diff-based run. It returns nil for a
// run over the full project.
func combineScopes(parts []LanguageResult) *Scope {
	var combined *Scope
	for _, part := range parts {
		scope := part.Result.Scope
		if scope == nil {
			continue
		}
		if combined == nil {
			combined = &Scope{Mode: scope.Mode, Ref: scope.Ref, Base: scope.Base, Files: []string{}}
		}
		combined.Files = append(combined.Files, scope.Files...)
		combined.Lines = combineLineScopes(combined.Lines, scope.Lines)
	}
	if combined != nil {
		sort.Strings(combined.Files)
	}
	return combined
}

func combineLineScopes(all, next *LineScope) *LineScope {
	if next == nil {
		return all
	}
	if all == nil {
		all = &LineScope{Context: next.Context, Changed: maps.Clone(next.Changed)}
	} else {
		maps.Copy(all.Changed, next.Changed)
	}
	all.Issues += next.Issues
	all.TotalIssues += next.TotalIssues
	return all
}

// ForLanguage returns the part of a combined result that belongs to one
// language, or nil if the result doesn't have that language.
func (r *AnalysisResult) ForLanguage(language string) *AnalysisResult {
	for _, summary := range r.Languages {
		if summary.Language == language {
			return r.languagePart(summary)
		}
	}
	return nil
}

func (r *AnalysisResult) languagePart(summary *LanguageSummary) *AnalysisResult {
	language := summary.Language
	part := &AnalysisResult{
		ProjectPath:    r.ProjectPath,
		TotalFiles:     summary.TotalFiles,
		TotalLines:     summary.TotalLines,
		TotalCodeLines: summary.TotalCodeLines,
		TotalFunctions: summary.TotalFunctions,
		Metrics:        summary.Metrics,
		Files:          filter(r.Files, func(f *FileAnalysis) bool { return f.Language == language }),
		Issues:         filter(r.Issues, func(i *Issue) bool { return i.Language == language }),
		Preset:         r.Preset,
	}
	if c := summary.Coverage; c != nil && r.Coverage != nil {
		part.Coverage = &CoverageReport{
			Packages:         filter(r.Coverage.Packages, func(p *PackageCoverage) bool { return p.Language == language }),
			AverageCoverage:  c.AverageCoverage,
			LowCoverageCount: c.LowCoverageCount,
			Incomplete:       c.Incomplete,
		}
	}
	if d := summary.Dependencies; d != nil && r.Dependencies != nil {
		part.Dependencies = &DependencyReport{
			Packages:             filter(r.Dependencies.Packages, func(p *PackageDependencies) bool { return p.Language == language }),
			CircularDependencies: filter(r.Dependencies.CircularDependencies, func(c *CircularDependency) bool { return c.Language == language }),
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
