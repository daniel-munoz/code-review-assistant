package analyzer

import "slices"

// IssueFilter decides which of the issues that are added to a finished result
// are reported. The others are only counted.
type IssueFilter struct {
	// Touches reports whether a change is in the lines of an issue. Nil means yes.
	Touches func(*Issue) bool
	// Ignore splits the issues into those to report and the others. Nil reports all.
	Ignore func([]*Issue) (kept, ignored []*Issue)
}

func (f IssueFilter) touches(issue *Issue) bool { return f.Touches == nil || f.Touches(issue) }

// addTo adds the issues to the result and to its counts, and returns those that
// are reported.
func (f IssueFilter) addTo(r *AnalysisResult, issues []*Issue) []*Issue {
	kept, ignored := issues, []*Issue(nil)
	if f.Ignore != nil {
		kept, ignored = f.Ignore(issues)
	}
	reported := filter(kept, f.touches)

	r.Issues = append(r.Issues, reported...)
	r.Ignored = append(r.Ignored, filter(ignored, f.touches)...)
	r.IgnoredIssues = len(r.Ignored)
	if r.Scope != nil && r.Scope.Lines != nil {
		scope := r.Scope.Lines
		scope.Dropped = append(scope.Dropped, filter(kept, func(issue *Issue) bool { return !f.touches(issue) })...)
		scope.Issues += len(reported)
		scope.TotalIssues += len(kept)
	}
	for _, summary := range r.Languages {
		summary.IssueCount += len(filter(reported, func(i *Issue) bool { return i.Language == summary.Language }))
	}
	for _, summary := range r.Projects {
		summary.IssueCount += len(filter(reported, func(i *Issue) bool { return slices.Contains(i.Projects, summary.Name) }))
	}
	return reported
}
