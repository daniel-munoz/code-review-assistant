package analyzer

import (
	"cmp"
	"maps"
	"slices"
	"sort"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// LanguageResult is the result of analyzing one language of a project.
type LanguageResult struct {
	Language    string
	DisplayName string
	Result      *AnalysisResult
}

// ProjectResult is the result of analyzing the languages of one project.
type ProjectResult struct {
	Name      string
	Path      string
	Languages []LanguageResult
}

// CombineLanguages merges the results of several languages into one. Totals and
// averages are over all files and functions, and everything that belongs to one
// language is tagged with it.
func CombineLanguages(projectPath string, results []LanguageResult) *AnalysisResult {
	parts := languageParts(results)
	for _, p := range parts {
		p.tag()
	}
	combined := merge(projectPath, parts)
	combined.Languages = summarizeLanguages(parts)
	return combined
}

// CombineProjects merges the results of several projects like CombineLanguages.
// A file that projects share is counted once, and so is an issue in it that
// they all have.
func CombineProjects(rootPath string, projects []ProjectResult) *AnalysisResult {
	var all []part
	summaries := []*ProjectSummary{}
	for _, project := range projects {
		parts := languageParts(project.Languages)
		summary := &ProjectSummary{Name: project.Name, Path: project.Path, Languages: []string{}}
		for i := range parts {
			parts[i].project = project.Name
			parts[i].tag()
			summary.Languages = append(summary.Languages, parts[i].language)
		}
		summary.Summary = summarizeParts(parts)
		summaries = append(summaries, summary)

		for _, p := range parts {
			p.label, p.graphPrefix = project.Name, project.Name+"/"+p.graphPrefix
			if len(parts) > 1 {
				p.label += " (" + p.displayName + ")"
			}
			all = append(all, p)
		}
	}
	combined := merge(rootPath, all)
	combined.Languages = summarizeLanguages(all)
	combined.Projects = summaries
	return combined
}

// part is the result of one language, in one project if there are several.
type part struct {
	project, language, displayName string

	label       string // names the part in messages
	graphPrefix string // keeps packages with the same name apart in the graph
	result      *AnalysisResult
}

func languageParts(results []LanguageResult) []part {
	parts := make([]part, 0, len(results))
	for _, r := range results {
		parts = append(parts, part{language: r.Language, displayName: r.DisplayName, label: r.DisplayName, graphPrefix: r.Language + "/", result: r.Result})
	}
	return parts
}

// tag marks everything in the part with its language and project.
func (p part) tag() {
	var projects []string
	if p.project != "" {
		projects = []string{p.project}
	}
	for _, file := range p.result.Files {
		file.Language, file.Projects = p.language, projects
	}
	for _, issue := range slices.Concat(p.result.Issues, p.result.Ignored) {
		issue.Language, issue.Projects = p.language, projects
	}
	if report := p.result.Coverage; report != nil {
		for _, pkg := range report.Packages {
			pkg.Language, pkg.Project = p.language, p.project
		}
	}
	if report := p.result.Dependencies; report != nil {
		for _, pkg := range report.Packages {
			pkg.Language, pkg.Project = p.language, p.project
		}
		for _, cycle := range report.CircularDependencies {
			cycle.Language, cycle.Project = p.language, p.project
		}
	}
}

// merge puts the parts together, without changing them. Blame is not there yet:
// it is added to the merged issues.
func merge(projectPath string, parts []part) *AnalysisResult {
	merged := &AnalysisResult{
		ProjectPath:  projectPath,
		Files:        mergeFiles(parts),
		Issues:       mergeIssues(parts, func(r *AnalysisResult) []*Issue { return r.Issues }),
		Coverage:     combineCoverage(parts),
		Dependencies: combineDependencies(parts),
	}
	merged.Ignored = mergeIssues(parts, func(r *AnalysisResult) []*Issue { return r.Ignored })
	merged.IgnoredIssues = len(merged.Ignored)
	files := make([]*parser.FileMetrics, 0, len(merged.Files))
	var functions []*parser.FunctionMetrics
	for _, file := range merged.Files {
		files = append(files, file.Metrics)
		functions = append(functions, file.Metrics.Functions...)
		merged.TotalLines += file.Metrics.TotalLines
		merged.TotalCodeLines += file.Metrics.CodeLines
	}
	merged.TotalFiles, merged.TotalFunctions = len(files), len(functions)
	merged.Metrics = calculateAggregateMetrics(files, functions)
	merged.Maintainability = maintainabilityOf(merged.Files)
	merged.Churn = combineChurn(parts, merged.Files)
	merged.Hotspots = combineHotspots(parts, merged.Files)
	merged.Scope = combineScopes(parts, merged.Issues)
	return merged
}

// mergeFiles returns the files of the parts by path. One that is in several
// parts is in the result once, with the projects of them all.
func mergeFiles(parts []part) []*FileAnalysis {
	files := []*FileAnalysis{}
	index := map[string]int{}
	for _, p := range parts {
		for _, file := range p.result.Files {
			i, seen := index[file.Path]
			if !seen {
				index[file.Path] = len(files)
				files = append(files, file)
				continue
			}
			both := *files[i]
			both.Projects = slices.Concat(both.Projects, file.Projects)
			both.LargeFile = both.LargeFile || file.LargeFile
			both.Coverage = cmp.Or(both.Coverage, file.Coverage)
			files[i] = &both
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// issueID tells issues apart that differ in more than their projects. Two of
// them in the same part, such as two numbers on a line, differ in their nth.
type issueID struct {
	severity, kind, file, function, message string
	line, endLine, value, threshold, nth    int
}

// mergeIssues returns the issues of the parts. An issue about a file that
// several parts report the same way is in the result once.
func mergeIssues(parts []part, issuesOf func(*AnalysisResult) []*Issue) []*Issue {
	issues := []*Issue{}
	index := map[issueID]int{}
	for _, p := range parts {
		count := map[issueID]int{}
		for _, issue := range issuesOf(p.result) {
			if issue.File == "" {
				issues = append(issues, issue)
				continue
			}
			id := issueID{
				severity: issue.Severity, kind: issue.Type, file: issue.File, function: issue.Function, message: issue.Message,
				line: issue.Line, endLine: issue.EndLine, value: issue.Value, threshold: issue.Threshold,
			}
			count[id]++
			id.nth = count[id]
			i, seen := index[id]
			if !seen {
				index[id] = len(issues)
				issues = append(issues, issue)
				continue
			}
			both := *issues[i]
			both.Projects = slices.Concat(both.Projects, issue.Projects)
			issues[i] = &both
		}
	}
	return issues
}

// summarizeLanguages returns the numbers of each language over all parts.
func summarizeLanguages(parts []part) []*LanguageSummary {
	byLanguage := map[string][]part{}
	for _, p := range parts {
		byLanguage[p.language] = append(byLanguage[p.language], p)
	}
	summaries := []*LanguageSummary{}
	for _, language := range slices.Sorted(maps.Keys(byLanguage)) {
		of := byLanguage[language]
		summaries = append(summaries, &LanguageSummary{Language: language, DisplayName: of[0].displayName, Summary: summarizeParts(of)})
	}
	return summaries
}

// combineCoverage averages over the measured packages of every part. It returns
// nil when no part has coverage results.
func combineCoverage(parts []part) *CoverageReport {
	var combined *CoverageReport
	total, measured := 0.0, 0
	for _, p := range parts {
		report := p.result.Coverage
		if report == nil {
			continue
		}
		if combined == nil {
			combined = &CoverageReport{Packages: []*PackageCoverage{}}
		}
		combined.Packages = append(combined.Packages, report.Packages...)
		combined.LowCoverageCount += report.LowCoverageCount
		combined.Incomplete = combineIncomplete(combined.Incomplete, report.Incomplete, p.label)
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

// combineIncomplete adds what is missing in one part to what is missing in the
// ones before it. The reason names the part.
func combineIncomplete(all, next *coverage.Incomplete, label string) *coverage.Incomplete {
	if next == nil {
		return all
	}
	if all == nil {
		all = &coverage.Incomplete{MissingModules: []coverage.MissingModule{}}
	}
	if all.Reason != "" {
		all.Reason += "; "
	}
	all.Reason += label + ": " + next.Reason
	all.ModulesReported += next.ModulesReported
	all.ModulesExpected += next.ModulesExpected
	all.MissingModules = append(all.MissingModules, next.MissingModules...)
	return all
}

// combineDependencies returns nil when no part has dependency results.
func combineDependencies(parts []part) *DependencyReport {
	var combined *DependencyReport
	for _, p := range parts {
		report := p.result.Dependencies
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
		for _, name := range report.DeclaredDependencies {
			if !slices.Contains(combined.DeclaredDependencies, name) {
				combined.DeclaredDependencies = append(combined.DeclaredDependencies, name)
			}
		}
		combined.Graph = addGraph(combined.Graph, report.Graph, p.graphPrefix)
	}
	return combined
}

// addGraph puts the graph of a part next to the others. Its IDs start with the
// prefix, because two parts can have packages with the same name.
func addGraph(all, next *dependencies.Graph, prefix string) *dependencies.Graph {
	if next == nil {
		return all
	}
	if all == nil {
		all = &dependencies.Graph{}
	}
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

// combineScopes merges the scopes of a diff-based run, whose merged issues are
// given. It returns nil for a run over the full project.
func combineScopes(parts []part, issues []*Issue) *Scope {
	var combined *Scope
	for _, p := range parts {
		scope := p.result.Scope
		if scope == nil {
			continue
		}
		if combined == nil {
			combined = &Scope{Mode: scope.Mode, Ref: scope.Ref, Base: scope.Base, Files: []string{}}
		}
		combined.Files = append(combined.Files, scope.Files...)
		combined.Lines = combineLineScopes(combined.Lines, scope.Lines)
	}
	if combined == nil {
		return nil
	}
	sort.Strings(combined.Files)
	combined.Files = slices.Compact(combined.Files)
	if lines := combined.Lines; lines != nil {
		lines.Dropped = mergeIssues(parts, func(r *AnalysisResult) []*Issue {
			if r.Scope == nil || r.Scope.Lines == nil {
				return nil
			}
			return r.Scope.Lines.Dropped
		})
		lines.Issues = len(filter(issues, func(i *Issue) bool { return i.File != "" }))
		lines.TotalIssues = lines.Issues + len(lines.Dropped)
	}
	return combined
}

func combineLineScopes(all, next *LineScope) *LineScope {
	switch {
	case next == nil:
		return all
	case all == nil:
		return &LineScope{Context: next.Context, Changed: maps.Clone(next.Changed)}
	}
	maps.Copy(all.Changed, next.Changed)
	return all
}
