package orchestrator

import (
	"cmp"
	"fmt"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// addBlame adds who introduced and last changed each issue, if asked for. It
// runs on the final list of issues, so that an issue which several projects
// share, or which --changed-lines leaves out, costs nothing extra. A problem
// gets a note: the report is still useful without blame. people gives the authors
// their names, and peopleErr is why it can't.
func (o *Orchestrator) addBlame(result *analyzer.AnalysisResult, targetPath string, people *git.People, peopleErr error) {
	cfg := &o.config.Analysis
	if !cfg.IncludeBlame || o.config.Output.DepGraphFormat != "" {
		return
	}
	o.status.Update("[BLAME] Reading who changed the code with issues...")
	defer o.log.Phase("blame")()
	blamer, err := git.NewBlamer(targetPath)
	if err = cmp.Or(err, peopleErr); err != nil { // Without people, names could get into an anonymous report
		o.note("Note: blame skipped: %s\n", problem.Line(err))
		return
	}
	errs := analyzer.AddBlame(result, blamer, people, cfg.Workers, func(done, total int) {
		o.status.UpdateProgress("[BLAME] Reading who changed the code with issues", done, total, "")
	})
	unknown := result.Blame.Unknown
	switch {
	case len(errs) == 1:
		o.note("Note: blame is missing for one file: %v\n", errs[0])
	case len(errs) > 1:
		o.note("Note: blame is missing for %d files, such as %v\n", len(errs), errs[0])
	case unknown == 1 && blamer.Shallow():
		o.note("Note: 1 issue is older than this shallow clone, so its author is unknown; %s\n", fetchForBlame)
	case unknown > 1 && blamer.Shallow():
		o.note("Note: %d issues are older than this shallow clone, so their authors are unknown; %s\n", unknown, fetchForBlame)
	}
}

const fetchForBlame = "fetch the full history to see them (with actions/checkout, fetch-depth: 0)"

func (o *Orchestrator) note(format string, args ...any) {
	o.status.Clear()
	fmt.Fprintf(o.errOut(), format, args...)
}
