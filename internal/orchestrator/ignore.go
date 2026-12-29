package orchestrator

import (
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

// readIgnoreList reads .cra-ignore, unless --no-ignore is given.
func (o *Orchestrator) readIgnoreList(targetPath string) error {
	if o.config.Analysis.NoIgnore {
		return nil
	}
	list, err := ignore.Open(targetPath)
	if err == nil {
		o.useIgnoreList(list)
	}
	return err
}

// startAgain forgets the last run of an Orchestrator that has more than one,
// and reads .cra-ignore again.
func (o *Orchestrator) startAgain(targetPath string) error {
	o.parseErrors = nil
	for _, run := range o.runs {
		run.parseErrors = nil
	}
	return o.readIgnoreList(targetPath)
}

// useIgnoreList makes this run, and the ones it holds, leave out what is in list.
func (o *Orchestrator) useIgnoreList(list *ignore.List) {
	o.ignore = list
	for _, run := range o.runs {
		run.ignore = list
	}
}

// IgnoreList returns the list of issues to leave out, nil with --no-ignore.
func (o *Orchestrator) IgnoreList() *ignore.List { return o.ignore }

// Origin describes where the issues of this run come from.
func (o *Orchestrator) Origin(targetPath string) ignore.Origin {
	at := ignore.Origin{Target: targetPath}
	if o.project != nil {
		at.Project = o.project.Name
	}
	if o.lang != nil {
		at.Language = o.lang.Name()
	}
	return at
}

// dropIgnored moves the ignored issues of a result, if there is one, out of the
// reported ones. Calling it again covers issues that were added since.
func (o *Orchestrator) dropIgnored(result *analyzer.AnalysisResult, targetPath string) {
	if result == nil {
		return
	}
	kept, ignored := o.ignore.Filter(result.Issues, o.Origin(targetPath))
	result.Issues = kept
	result.Ignored = append(result.Ignored, ignored...)
	result.IgnoredIssues = len(result.Ignored)
}

// issueFilter leaves out what .cra-ignore covers and, with --changed-lines, what
// the change didn't touch. It is for issues that are added to a finished result.
func (o *Orchestrator) issueFilter(result *analyzer.AnalysisResult, targetPath string) analyzer.IssueFilter {
	filter := analyzer.IssueFilter{
		Ignore: func(issues []*analyzer.Issue) (kept, ignored []*analyzer.Issue) {
			return o.ignore.Filter(issues, o.Origin(targetPath))
		},
	}
	if result.Scope != nil && result.Scope.Lines != nil {
		scope := result.Scope.Lines
		filter.Touches = func(issue *analyzer.Issue) bool { return isInChangedLines(issue, scope.Changed, scope.Context) }
	}
	return filter
}
