package orchestrator

import (
	"fmt"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

const hoursPerDay = 24

// fetchHistory says how to get what a shallow clone leaves out.
const fetchHistory = "fetch the full history to measure it (with actions/checkout, fetch-depth: 0)"

// readHistory reads the git history that churn is measured from, once for all
// runs. Without one the report has no churn. That is normal outside git, and
// gets a note otherwise.
func (o *Orchestrator) readHistory(targetPath string) {
	cfg := &o.config.Analysis
	if !cfg.EnableChurn || partialRun(o.config) != "" || o.historyIsCurrent(targetPath) {
		return
	}
	o.status.Update("[CHURN] Reading the git history...")
	defer o.log.Phase("history")()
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
		fmt.Fprintf(o.errOut(), "Note: code churn skipped: %s\n", problem.Line(err))
		return
	}
	o.history = history
	for _, run := range o.runs {
		run.history = history
	}
}

// historyIsCurrent reports whether the history from the last run can be used
// again, when watching: only commits change it. It also notes the commit.
func (o *Orchestrator) historyIsCurrent(targetPath string) bool {
	if o.reuse == nil {
		return false
	}
	last := o.historyHead
	o.historyHead = git.ExtractInfo(targetPath).Commit
	return o.history != nil && last == o.historyHead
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

// addChurn adds the churn of the analyzed files, if there is a history, and the
// hotspots. One of several runs leaves those to the Orchestrator that holds it,
// which scores the files of them all together.
func (o *Orchestrator) addChurn(result *analyzer.AnalysisResult, targetPath string) {
	if o.history != nil {
		analyzer.AddChurn(result, targetPath, &o.config.Analysis, o.history)
		if o.label == "" {
			o.addHotspots(result)
		}
	}
}

// addHotspots scores the files of all results against each other, if there is a
// history. The results are those of o.runs, in the same order, or the only one.
func (o *Orchestrator) addHotspots(results ...*analyzer.AnalysisResult) {
	if o.history == nil {
		return
	}
	var parts []analyzer.HotspotPart
	for i, result := range results {
		cfg := &o.config.Analysis
		if o.runs != nil {
			cfg = &o.runs[i].config.Analysis
		}
		if result != nil {
			parts = append(parts, analyzer.HotspotPart{Result: result, Config: cfg})
		}
	}
	analyzer.AddHotspots(parts, &o.config.Analysis)
}
