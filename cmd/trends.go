package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/orchestrator"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/reporter"
	"github.com/spf13/cobra"
)

const defaultTrendRuns = 10

// trendsOptions holds the flags of the trends command.
var trendsOptions struct {
	last           int
	format         string
	outputFile     string
	storageBackend string
	storagePath    string
	commits        string
	every          string
}

// allCommits is the value of --commits that analyzes the whole history.
const allCommits = "all"

var trendsCmd = &cobra.Command{
	Use:   "trends [path]",
	Short: "Show how the metrics changed over the stored runs or past commits",
	Long: `Show how average complexity, issue count, coverage, lines and functions
changed over the runs stored with "analyze --save-report". Nothing is analyzed
again.

With --commits, the last commits of the current branch are analyzed instead, and
those that made the code worse are listed. This happens in a temporary directory,
so your files, index and branch stay as they are. Coverage is not measured, and
nothing is saved.

A trend compares the first and the latest run shown that measured the metric.
The storage settings and comparison.stable_threshold are read from the
configuration, as analyze does.

Example usage:
  code-review-assistant trends
  code-review-assistant trends . --last 30
  code-review-assistant trends . --format json
  code-review-assistant trends . --format html --output-file trends.html
  code-review-assistant trends . --commits 50
  code-review-assistant trends . --commits all --every 4w --format csv`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeDir,
	RunE:              runTrends,
}

func init() {
	rootCmd.AddCommand(trendsCmd)

	opts, flags := &trendsOptions, trendsCmd.Flags()
	flags.IntVarP(&opts.last, "last", "n", defaultTrendRuns, "how many of the latest stored runs to show")
	flags.StringVarP(&opts.format, "format", "f", "console", "output format (console, json, html, csv)")
	flags.StringVarP(&opts.outputFile, "output-file", "o", "", "write output to file (default: stdout)")
	flags.StringVar(&opts.storageBackend, "storage-backend", "file", "storage backend: file or sqlite")
	flags.StringVar(&opts.storagePath, "storage-path", "", "custom storage path (default: ~/.cra)")

	flags.StringVar(&opts.commits, "commits", "", "analyze this many of the last commits, or all, instead of reading stored runs")
	flags.StringVar(&opts.every, "every", "", "with --commits, analyze only one in this many commits (10) or the last one of each period (7d, 4w)")

	completeFlag(trendsCmd, "commits", completeValues(allCommits))
	completeFlag(trendsCmd, "every", cobra.NoFileCompletions)
	completeFlag(trendsCmd, "last", cobra.NoFileCompletions)
	completeFlag(trendsCmd, "format", completeValues(reporter.TrendFormats...))
	completeFlag(trendsCmd, "storage-backend", completeValues(config.Options("storage.backend")...))
	completeFlag(trendsCmd, "storage-path", completeDirs)
}

func runTrends(cmd *cobra.Command, args []string) error {
	path := getTargetPath(args)
	if err := errors.Join(validatePath(path), validateTrendsFlags(cmd)); err != nil {
		return err
	}

	cfg, err := loadTrendsConfig(cmd)
	if err != nil {
		return err
	}
	load := loadHistory
	if trendsOptions.commits != "" {
		load = analyzeCommits
	}
	history, err := load(cmd.Context(), cfg, path)
	if err == nil {
		err = writeTrends(cmd.OutOrStdout(), history)
	}
	return err
}

func validateTrendsFlags(cmd *cobra.Command) error {
	if trendsOptions.last < 1 {
		return outOfRange("--last", "must be 1 or more", "how many runs to show, 1 or more")
	}
	if err := validateCommitFlags(cmd); err != nil {
		return err
	}
	return reporter.ValidateTrendFormat(trendsOptions.format)
}

func validateCommitFlags(cmd *cobra.Command) error {
	if !cmd.Flags().Changed("commits") {
		if cmd.Flags().Changed("every") {
			return needs("--every", "--commits")
		}
		return nil
	}
	for _, name := range []string{"last", "storage-backend", "storage-path"} {
		if cmd.Flags().Changed(name) {
			return problem.New(problem.FlagConflict, fmt.Sprintf("--%s is for stored runs, not for --commits", name), "leave one of them out")
		}
	}
	_, limitErr := commitLimit()
	_, everyErr := commitInterval()
	return errors.Join(limitErr, everyErr)
}

// commitLimit returns how many commits --commits asks for, 0 for all.
func commitLimit() (int, error) {
	if trendsOptions.commits == allCommits {
		return 0, nil
	}
	n, err := strconv.Atoi(trendsOptions.commits)
	if err != nil || n < 1 {
		return 0, outOfRange("--commits", "must be 1 or more, or all", "a number of commits, or all")
	}
	return n, nil
}

func commitInterval() (comparison.Interval, error) {
	if trendsOptions.every == "" {
		return comparison.Interval{}, nil
	}
	every, err := comparison.ParseInterval(trendsOptions.every)
	if err != nil {
		return every, problem.New(problem.BadValue, fmt.Sprintf("invalid --every value %q", trendsOptions.every), "use a number of commits, days or weeks, such as 10, 7d or 4w").Because(err)
	}
	return every, nil
}

// loadTrendsConfig loads the configuration and applies the storage flags.
func loadTrendsConfig(cmd *cobra.Command) (*config.Config, error) {
	loaded, err := loadConfig(cmd, "")
	if err != nil {
		return nil, err
	}
	cfg := loaded.Config
	// The flag defaults to "file", which must not override the configuration
	if cmd.Flags().Changed("storage-backend") {
		cfg.Storage.Backend = trendsOptions.storageBackend
	}
	if trendsOptions.storagePath != "" {
		cfg.Storage.Path = trendsOptions.storagePath
	}
	return cfg, nil
}

// loadHistory reads the stored runs of the project at path.
func loadHistory(ctx context.Context, cfg *config.Config, path string) (*comparison.History, error) {
	// Reports are stored by absolute path
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}
	store, err := orchestrator.OpenStorage(&cfg.Storage)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return comparison.NewComparator(cfg.Comparison.StableThreshold).History(ctx, store, absPath, trendsOptions.last)
}

// analyzeCommits analyzes the commits that the flags ask for. An interrupt
// stops it after the temporary directory is removed.
func analyzeCommits(ctx context.Context, cfg *config.Config, path string) (*comparison.History, error) {
	absPath, pathErr := filepath.Abs(path)
	limit, limitErr := commitLimit()
	every, everyErr := commitInterval()
	if err := errors.Join(pathErr, limitErr, everyErr); err != nil {
		return nil, err
	}
	commits, err := git.MainLine(absPath, limit)
	if err != nil {
		return nil, err
	}

	cfg.Output = config.OutputConfig{OutputFile: trendsOptions.outputFile} // The settings of the file are for analyze
	past, err := orchestrator.NewCommitAnalyzer(cfg, absPath)
	if err != nil {
		return nil, err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	history, err := comparison.NewComparator(cfg.Comparison.StableThreshold).CommitHistory(absPath, commits, every,
		func(commits []git.Commit) ([]comparison.Run, error) { return past.Analyze(ctx, commits) })
	if ctx.Err() != nil {
		err = &problem.Error{Message: "interrupted"} // Not a mistake, so there is no code
	}
	if err := errors.Join(err, past.Close()); err != nil {
		return nil, err
	}

	reachedEnd := limit == 0 || len(commits) < limit
	if reachedEnd && git.IsShallow(absPath) {
		history.Notes = append(history.Notes, "this is a shallow clone, so older commits are missing (git fetch --unshallow gets them)")
	}
	if n := past.Unparsed(); n > 0 {
		history.Notes = append(history.Notes, fmt.Sprintf("in %d of the analyzed commits, files that failed to parse were left out", n))
	}
	return history, nil
}

// writeTrends writes history to --output-file, or to stdout without one.
func writeTrends(stdout io.Writer, history *comparison.History) error {
	if trendsOptions.outputFile == "" {
		return reporter.WriteTrends(stdout, trendsOptions.format, history)
	}
	file, err := reporter.CreateOutputFile(trendsOptions.outputFile)
	if err != nil {
		return reporter.CantWrite(trendsOptions.outputFile, err)
	}
	return errors.Join(reporter.WriteTrends(file, trendsOptions.format, history), file.Close())
}
