package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/notify"
	"github.com/daniel-munoz/code-review-assistant/internal/orchestrator"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/daniel-munoz/code-review-assistant/internal/watch"
	"github.com/spf13/cobra"
)

const (
	defaultDebounce  = 500 * time.Millisecond
	maxListedChanges = 3 // Changed files to name above a report
)

// watchOptions holds the flags of analyze --watch.
var watchOptions struct {
	enabled  bool
	debounce time.Duration
	noClear  bool
	notify   bool
}

// addWatchFlags registers --watch and the flags for it. It goes after the diff
// and storage flags, some of which it excludes.
func addWatchFlags(cmd *cobra.Command) {
	opts, flags := &watchOptions, cmd.Flags()
	flags.BoolVarP(&opts.enabled, "watch", "w", false, "keep running, and analyze again when source files change (no coverage unless --enable-coverage is given)")
	flags.DurationVar(&opts.debounce, "debounce", defaultDebounce, "with --watch: how long files must be unchanged before the next run")
	flags.BoolVar(&opts.noClear, "no-clear", false, "with --watch: don't clear the terminal before each run")
	flags.BoolVar(&opts.notify, "notify", false, "with --watch: desktop notification when a change adds issues at or above --fail-on (default: warning)")
	for _, other := range []string{"staged", "diff-file", "save-report", "compare"} {
		cmd.MarkFlagsMutuallyExclusive("watch", other)
	}
}

func validateWatchFlags(cmd *cobra.Command) error {
	if watchOptions.enabled && watchOptions.debounce <= 0 {
		return outOfRange("--debounce", "must be more than 0", "a duration, such as 500ms or 2s")
	}
	for _, name := range []string{"debounce", "no-clear", "notify"} {
		if cmd.Flags().Changed(name) && !watchOptions.enabled {
			return needs("--"+name, "--watch")
		}
	}
	return nil
}

// addWatchOverrides leaves the test suite out, which is too slow to run after
// every edit, unless a flag asks for it.
func addWatchOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if watchOptions.enabled && !cmd.Flags().Changed("enable-coverage") {
		overrides["enable_coverage"] = false
	}
}

// runWatch analyzes the target now and after every change, until the user
// interrupts it.
func runWatch(ctx context.Context, cfg *config.Config, targetPath string) error {
	orch, err := newWatchOrchestrator(cfg, targetPath)
	if err != nil {
		return err
	}
	defer orch.Close()

	// From here on an interrupt lets the current run finish. A second one ends
	// the process at once.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)

	// Watching starts first, so that no change during the first run is missed.
	watcher, err := watch.Start(orch.WatchScope(targetPath))
	if err != nil {
		return err
	}
	defer watcher.Close()
	return newWatchSession(orch, targetPath).loop(watch.Debounce(ctx, watcher.Changes(), watchOptions.debounce))
}

// newWatchOrchestrator prepares the analysis, without history.
func newWatchOrchestrator(cfg *config.Config, targetPath string) (*orchestrator.Orchestrator, error) {
	if watchOptions.notify {
		if err := notify.Available(); err != nil {
			return nil, err
		}
	}
	if cfg.Storage.Enabled || cfg.Comparison.Enabled {
		cfg.Storage.Enabled, cfg.Comparison.Enabled = false, false
		fmt.Fprintln(logging.Default().Copy(os.Stderr, "watch"), "Note: watch runs are not saved or compared (storage/comparison skipped)")
	}
	orch, err := orchestrator.NewForWatch(cfg, targetPath)
	if err != nil {
		return nil, err
	}
	return orch, nil
}

// watchSession prints the runs of analyze --watch.
type watchSession struct {
	analyze func() (*analyzer.AnalysisResult, orchestrator.RunStats, error) // Writes the report too
	status  io.Writer
	failOn  string
	clear   func()
	notify  func(text string)

	last *analyzer.AnalysisResult // Of the last run that worked
}

func newWatchSession(orch *orchestrator.Orchestrator, targetPath string) *watchSession {
	s := &watchSession{
		status: logging.Default().Copy(os.Stderr, "watch"),
		failOn: failOn,
		clear:  func() {},
		notify: func(string) {},
		analyze: func() (*analyzer.AnalysisResult, orchestrator.RunStats, error) {
			stats, err := orch.Rerun(targetPath)
			return orch.Result(), stats, err
		},
	}
	if !watchOptions.noClear && !logging.Default().OnStderr() && status.IsTTY(os.Stdout.Fd()) {
		s.clear = clearTerminal
	}
	if watchOptions.notify {
		s.notify = func(text string) {
			go func() { // On Windows this takes as long as the notification shows
				if err := notify.Send("CRA", text); err != nil {
					fmt.Fprintf(logging.Default().Copy(os.Stderr, "watch"), "Warning: notification failed: %v\n", err)
				}
			}()
		}
	}
	return s
}

// loop runs once, and then for every batch of changed files until there are no
// more. Only a failure of the first run ends it early.
func (s *watchSession) loop(batches <-chan []string) error {
	if err := s.run(nil); err != nil {
		return err
	}
	for changed := range batches {
		if err := s.run(changed); err != nil {
			problem.Print(s.status, err)
			fmt.Fprintln(s.status, "Waiting for changes. Press Ctrl+C to stop.")
		}
	}
	fmt.Fprintln(s.status, "Stopped watching.")
	return nil
}

// run analyzes the target once. changed holds the files that caused it.
func (s *watchSession) run(changed []string) error {
	s.clear()
	if len(changed) > 0 {
		fmt.Fprintf(s.status, "Changed: %s\n", listChanges(changed))
	}
	start := time.Now()
	result, stats, err := s.analyze()
	if err != nil {
		return fmt.Errorf("analysis failed: %w", err)
	}

	total := plural(len(result.Issues), "issue")
	if s.last != nil {
		added, fixed := compareIssues(s.last.Issues, result.Issues, result.Ignored)
		if len(added)+fixed == 0 {
			total += " (no change)"
		} else {
			total += fmt.Sprintf(" (%d new, %d fixed)", len(added), fixed)
		}
		s.notifyOf(added)
	}
	s.last = result

	if err := failOnCheck(result.Issues, s.failOn); err != nil {
		fmt.Fprintf(s.status, "Error: %v\n", err)
	}
	fmt.Fprintf(s.status, "[%s] %s. Analyzed %d of %s in %.1fs. Waiting for changes. Press Ctrl+C to stop.\n",
		start.Format(time.TimeOnly), total, stats.Analyzed, plural(stats.Files, "file"), time.Since(start).Seconds())
	return nil
}

func (s *watchSession) notifyOf(added []*analyzer.Issue) {
	severity := s.failOn
	if failOnLevels[severity] == 0 { // "" or "none"
		severity = "warning"
	}
	count := 0
	for _, issue := range added {
		if failOnLevels[issue.Severity] >= failOnLevels[severity] {
			count++
		}
	}
	if count > 0 {
		s.notify(fmt.Sprintf("%s at or above %s", plural(count, "new issue"), severity))
	}
}

// compareIssues returns the issues that are only in now, and how many are only
// in before. Lines and the numbers in messages don't matter: an edit can change
// them for an issue that was there already. One that is ignored now is not
// fixed.
func compareIssues(before, now, ignored []*analyzer.Issue) (added []*analyzer.Issue, fixed int) {
	type key struct{ kind, file, function, message string }
	keyOf := func(i *analyzer.Issue) key {
		if i.File == "" { // Only the message says which package it is about
			return key{kind: i.Type, message: i.Message}
		}
		return key{kind: i.Type, file: i.File, function: i.Function}
	}

	left := make(map[key]int, len(before))
	for _, issue := range before {
		left[keyOf(issue)]++
	}
	for _, issue := range now {
		if left[keyOf(issue)] > 0 {
			left[keyOf(issue)]--
		} else {
			added = append(added, issue)
		}
	}
	fixed = len(before) - (len(now) - len(added))
	for _, issue := range ignored {
		if left[keyOf(issue)] > 0 {
			left[keyOf(issue)]--
			fixed--
		}
	}
	return added, fixed
}

func listChanges(changed []string) string {
	if more := len(changed) - maxListedChanges; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(changed[:maxListedChanges], ", "), more)
	}
	return strings.Join(changed, ", ")
}

func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// clearTerminal keeps what is in the scrollback.
func clearTerminal() {
	if runtime.GOOS != "windows" {
		fmt.Print("\x1b[H\x1b[2J")
		return
	}
	cmd := exec.Command("cmd", "/c", "cls") // Older consoles don't know the codes
	cmd.Stdout = os.Stdout
	_ = cmd.Run()
}
