package analyzer

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/duplicates"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// DuplicateReport has the code that is in more than one place. The lines and the
// percentage are over the files in the result.
type DuplicateReport struct {
	MinLines        int               `json:"min_lines"`
	MinTokens       int               `json:"min_tokens"`
	DuplicatedLines int               `json:"duplicated_lines"` // Code lines in any copy, the first one included
	CodeLines       int               `json:"code_lines"`
	Percent         float64           `json:"percent"`
	Groups          []*DuplicateGroup `json:"groups"` // Largest first
}

// DuplicateKind says how much the places of a group have in common.
type DuplicateKind string

const (
	// ExactDuplicate is for copies that only differ in comments and formatting.
	ExactDuplicate DuplicateKind = "exact"
	// SimilarDuplicate is for copies with other names, strings or numbers.
	SimilarDuplicate DuplicateKind = "similar"
)

// DuplicateGroup is code that is in two or more places.
type DuplicateGroup struct {
	Kind   DuplicateKind `json:"kind"`
	Lines  int           `json:"lines"`  // Of the first place
	Tokens int           `json:"tokens"` // Of each place
	Places []Place       `json:"places"` // By path and line
}

// SourceFile is a file to look for duplicates in. It doesn't have to be in the
// result: in a diff-based run, only the changed files are.
type SourceFile struct {
	Path     string
	Language string
	Projects []string
	Code     *duplicates.Code
}

// DuplicateOptions is how to look for duplicates, and what to report.
type DuplicateOptions struct {
	Limits duplicates.Limits
	Root   string // Directory that messages show paths relative to

	// Functions returns the functions of a file that is not in the result.
	Functions func(SourceFile) []*parser.FunctionMetrics
	// Touches reports whether a change is in the lines of an issue. Nil means yes.
	Touches func(*Issue) bool
	// Ignore splits the issues into those to report and the others.
	Ignore func([]*Issue) (kept, ignored []*Issue)
}

// AddDuplicates compares the files, each language with itself. It adds the
// report and an issue for each group with a place in the result.
func AddDuplicates(result *AnalysisResult, files []SourceFile, opts DuplicateOptions) {
	d := &duplicateFinder{result: result, opts: opts, sources: map[string]SourceFile{}, analyses: map[string]*FileAnalysis{}}
	for _, file := range result.Files {
		d.analyses[filepath.Clean(file.Path)] = file
	}
	for _, file := range files {
		d.sources[file.Path] = file
	}
	groups := d.find(files)
	d.report(groups, d.issues(groups))
}

type duplicateFinder struct {
	result   *AnalysisResult
	opts     DuplicateOptions
	sources  map[string]SourceFile
	analyses map[string]*FileAnalysis // By clean path
}

// find returns the groups that have a place in the result, and counts the
// duplicated lines of its files.
func (d *duplicateFinder) find(files []SourceFile) []*DuplicateGroup {
	byLanguage := map[string][]duplicates.File{}
	for _, file := range slices.SortedFunc(slices.Values(files), func(a, b SourceFile) int { return cmp.Compare(a.Path, b.Path) }) {
		byLanguage[file.Language] = append(byLanguage[file.Language], duplicates.File{Path: file.Path, Code: file.Code})
	}
	groups := []*DuplicateGroup{}
	lines := map[*FileAnalysis]map[int]bool{}
	for _, language := range slices.Sorted(maps.Keys(byLanguage)) {
		for _, found := range duplicates.Find(byLanguage[language], d.opts.Limits) {
			if d.countLines(found, lines) {
				groups = append(groups, d.newGroup(found))
			}
		}
	}
	for file, duplicated := range lines {
		file.DuplicatedLines = min(len(duplicated), file.Metrics.CodeLines) // The parsers count some lines differently
	}
	slices.SortStableFunc(groups, func(a, b *DuplicateGroup) int {
		return cmp.Or(cmp.Compare(b.Lines, a.Lines), cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(a.Places[0].File, b.Places[0].File))
	})
	return groups
}

// countLines adds the lines of the group to those of each file in the result. It
// returns false if none of its places are in one.
func (d *duplicateFinder) countLines(group duplicates.Group, lines map[*FileAnalysis]map[int]bool) bool {
	inResult := false
	for _, p := range group.Places {
		file := d.analyses[filepath.Clean(p.Path)]
		if file == nil {
			continue
		}
		inResult = true
		if lines[file] == nil {
			lines[file] = map[int]bool{}
		}
		for _, line := range d.sources[p.Path].Code.LinesBetween(p.Line, p.EndLine) {
			lines[file][line] = true
		}
	}
	return inResult
}

func (d *duplicateFinder) newGroup(found duplicates.Group) *DuplicateGroup {
	group := &DuplicateGroup{Kind: SimilarDuplicate, Tokens: found.Tokens}
	if found.Exact {
		group.Kind = ExactDuplicate
	}
	for _, p := range found.Places {
		group.Places = append(group.Places, Place{
			File: p.Path, Line: p.Line, EndLine: p.EndLine, Function: d.functionAt(p), Projects: d.sources[p.Path].Projects,
		})
	}
	group.Lines = group.Places[0].EndLine - group.Places[0].Line + 1
	return group
}

// functionAt returns the name of the innermost function that has the whole place.
func (d *duplicateFinder) functionAt(p duplicates.Place) string {
	var functions []*parser.FunctionMetrics
	if file := d.analyses[filepath.Clean(p.Path)]; file != nil {
		functions = file.Metrics.Functions
	} else if d.opts.Functions != nil {
		functions = d.opts.Functions(d.sources[p.Path])
	}
	var innermost *parser.FunctionMetrics
	for _, fn := range functions {
		if fn.StartLine <= p.Line && p.EndLine <= fn.EndLine && (innermost == nil || fn.StartLine >= innermost.StartLine) {
			innermost = fn
		}
	}
	if innermost == nil {
		return ""
	}
	return innermost.FullName()
}

// issues returns the issue for each group, in the same order.
func (d *duplicateFinder) issues(groups []*DuplicateGroup) []*Issue {
	issues := make([]*Issue, 0, len(groups))
	for _, group := range groups {
		issues = append(issues, d.newIssue(group))
	}
	return issues
}

// newIssue puts the issue at the first place in the result that a change
// touches, or at the first one in the result.
func (d *duplicateFinder) newIssue(group *DuplicateGroup) *Issue {
	at := -1
	for i, place := range group.Places {
		if d.analyses[filepath.Clean(place.File)] == nil {
			continue
		}
		if d.touches(&Issue{File: place.File, Line: place.Line, EndLine: place.EndLine}) {
			at = i
			break
		}
		if at < 0 {
			at = i
		}
	}
	place := group.Places[at]
	issue := &Issue{
		Severity: "info", Type: constants.DuplicateCode,
		File: place.File, Line: place.Line, EndLine: place.EndLine, Function: place.Function,
		Value: place.EndLine - place.Line + 1, Threshold: d.opts.Limits.Lines,
		Language: d.analyses[filepath.Clean(place.File)].Language,
		Related:  slices.Concat(group.Places[:at], group.Places[at+1:]),
	}
	for _, p := range group.Places {
		for _, project := range p.Projects {
			if !slices.Contains(issue.Projects, project) {
				issue.Projects = append(issue.Projects, project)
			}
		}
	}
	issue.Message = d.message(group.Kind, issue.Related)
	return issue
}

func (d *duplicateFinder) touches(issue *Issue) bool {
	return d.opts.Touches == nil || d.opts.Touches(issue)
}

// message names the other places, or the first few if there are many.
func (d *duplicateFinder) message(kind DuplicateKind, others []Place) string {
	const named = 3
	var names []string
	for _, place := range others[:min(len(others), named)] {
		path := place.File
		if rel, err := filepath.Rel(d.opts.Root, path); err == nil {
			path = rel
		}
		names = append(names, fmt.Sprintf("%s:%d-%d", filepath.ToSlash(path), place.Line, place.EndLine))
	}
	if more := len(others) - named; more > 0 {
		names = append(names, fmt.Sprintf("%d more", more))
	}
	text := strings.Join(names, ", ")
	if last := len(names) - 1; last > 0 {
		text = strings.Join(names[:last], ", ") + " and " + names[last]
	}
	if kind == ExactDuplicate {
		return "The same code is in " + text
	}
	return "Similar code is in " + text
}

// report adds the groups and their issues to the result, except for those that
// are ignored or that the change didn't touch. The percentage has them all.
func (d *duplicateFinder) report(groups []*DuplicateGroup, issues []*Issue) {
	kept, ignored := issues, []*Issue(nil)
	if d.opts.Ignore != nil {
		kept, ignored = d.opts.Ignore(issues)
	}
	untouched := func(issue *Issue) bool { return !d.touches(issue) }
	reported := filter(kept, d.touches)

	r := d.result
	r.Issues = append(r.Issues, reported...)
	r.Ignored = append(r.Ignored, filter(ignored, d.touches)...)
	r.IgnoredIssues = len(r.Ignored)
	if r.Scope != nil && r.Scope.Lines != nil {
		scope := r.Scope.Lines
		scope.Dropped = append(scope.Dropped, filter(kept, untouched)...)
		scope.Issues += len(reported)
		scope.TotalIssues += len(kept)
	}
	for _, summary := range r.Languages {
		summary.IssueCount += len(filter(reported, func(i *Issue) bool { return i.Language == summary.Language }))
	}
	for _, summary := range r.Projects {
		summary.IssueCount += len(filter(reported, func(i *Issue) bool { return slices.Contains(i.Projects, summary.Name) }))
	}

	r.Duplicates = newDuplicateReport(r.Files, d.opts.Limits)
	for i, group := range groups {
		if slices.Contains(reported, issues[i]) {
			r.Duplicates.Groups = append(r.Duplicates.Groups, group)
		}
	}
}

// newDuplicateReport returns the report on the files, without groups.
func newDuplicateReport(files []*FileAnalysis, limits duplicates.Limits) *DuplicateReport {
	const decimals = 10 // Round to one
	report := &DuplicateReport{MinLines: limits.Lines, MinTokens: limits.Tokens, Groups: []*DuplicateGroup{}}
	for _, file := range files {
		report.DuplicatedLines += file.DuplicatedLines
		report.CodeLines += file.Metrics.CodeLines
	}
	percent := float64(report.DuplicatedLines) * constants.PercentageMultiplier / float64(max(report.CodeLines, 1))
	report.Percent = math.Round(percent*decimals) / decimals
	return report
}

// over returns the report on some of the files, with the groups that have a
// place in them. It returns nil if duplicates were not looked for.
func (r *DuplicateReport) over(files []*FileAnalysis) *DuplicateReport {
	if r == nil {
		return nil
	}
	paths := map[string]bool{}
	for _, file := range files {
		paths[file.Path] = true
	}
	report := newDuplicateReport(files, duplicates.Limits{Lines: r.MinLines, Tokens: r.MinTokens})
	report.Groups = filter(r.Groups, func(g *DuplicateGroup) bool {
		return slices.ContainsFunc(g.Places, func(p Place) bool { return paths[p.File] })
	})
	return report
}
