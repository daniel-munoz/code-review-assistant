package orchestrator

import (
	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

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
