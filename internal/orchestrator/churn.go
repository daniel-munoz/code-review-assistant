package orchestrator

import (
	"fmt"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
)

const hoursPerDay = 24

// fetchHistory says how to get what a shallow clone leaves out.
const fetchHistory = "fetch the full history to measure it (with actions/checkout, fetch-depth: 0)"

// readHistory reads the git history that churn is measured from, once for all
// runs. Without one the report has no churn. That is normal outside git, and
// gets a note otherwise.
func (o *Orchestrator) readHistory(targetPath string) {
	cfg := &o.config.Analysis
	if !cfg.EnableChurn || partialRun(o.config) != "" {
		return
	}
	head := ""
	if o.reuse != nil {
		if head = git.ExtractInfo(targetPath).Commit; head != "" && head == o.historyHead {
			return // Only commits change it
		}
	}
	o.status.Update("[CHURN] Reading the git history...")
	opts := git.HistoryOptions{MaxCommits: cfg.ChurnMaxCommits}
	if cfg.ChurnDays > 0 {
		opts.Since = time.Now().Add(-time.Duration(cfg.ChurnDays) * hoursPerDay * time.Hour)
	}
	history, err := git.ReadHistory(targetPath, opts)
	if err == nil {
		err = o.checkShallow(history)
	}
	if err == git.ErrNotARepo {
		return
	}
	if err != nil {
		o.status.Clear()
		fmt.Fprintf(o.errOut(), "Note: code churn skipped: %v\n", err)
		return
	}
	o.history, o.historyHead = history, head
	for _, run := range o.runs {
		run.history = history
	}
}

// checkShallow says so when a shallow clone lacks part of the period, and
// returns an error when it has none of it.
func (o *Orchestrator) checkShallow(history *git.History) error {
	if !history.Shallow {
		return nil
	}
	if history.Commits == 0 {
		return fmt.Errorf("this shallow clone has no history; %s", fetchHistory)
	}
	noun := "commits"
	if history.Commits == 1 {
		noun = "commit"
	}
	o.status.Clear()
	fmt.Fprintf(o.errOut(), "Note: code churn covers only %d %s, because this is a shallow clone; %s\n", history.Commits, noun, fetchHistory)
	return nil
}

// addChurn adds the churn of the analyzed files, if there is a history.
func (o *Orchestrator) addChurn(result *analyzer.AnalysisResult, targetPath string) {
	if o.history != nil {
		analyzer.AddChurn(result, targetPath, &o.config.Analysis, o.history)
	}
}
