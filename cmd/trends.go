package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/orchestrator"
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
}

var trendsCmd = &cobra.Command{
	Use:   "trends [path]",
	Short: "Show how the metrics changed over the stored runs",
	Long: `Show how average complexity, issue count, coverage, lines and functions
changed over the runs stored with "analyze --save-report". Nothing is analyzed
again.

A trend compares the first and the latest run shown that measured the metric.
The storage settings and comparison.stable_threshold are read from the
configuration, as analyze does.

Example usage:
  code-review-assistant trends
  code-review-assistant trends . --last 30
  code-review-assistant trends . --format json
  code-review-assistant trends . --format html --output-file trends.html`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeDir,
	RunE:              runTrends,
}

func init() {
	rootCmd.AddCommand(trendsCmd)

	opts, flags := &trendsOptions, trendsCmd.Flags()
	flags.IntVarP(&opts.last, "last", "n", defaultTrendRuns, "how many of the latest stored runs to show")
	flags.StringVarP(&opts.format, "format", "f", "console", "output format (console, json, html)")
	flags.StringVarP(&opts.outputFile, "output-file", "o", "", "write output to file (default: stdout)")
	flags.StringVar(&opts.storageBackend, "storage-backend", "file", "storage backend: file or sqlite")
	flags.StringVar(&opts.storagePath, "storage-path", "", "custom storage path (default: ~/.cra)")

	completeFlag(trendsCmd, "last", cobra.NoFileCompletions)
	completeFlag(trendsCmd, "format", completeValues(reporter.TrendFormats...))
	completeFlag(trendsCmd, "storage-backend", completeValues(config.Options("storage.backend")...))
	completeFlag(trendsCmd, "storage-path", completeDirs)
}

func runTrends(cmd *cobra.Command, args []string) error {
	path := getTargetPath(args)
	if err := errors.Join(validatePath(path), validateTrendsFlags()); err != nil {
		return err
	}
	cmd.SilenceUsage = true

	cfg, err := loadTrendsConfig(cmd)
	if err != nil {
		return err
	}
	history, err := loadHistory(cmd.Context(), cfg, path)
	if err == nil {
		err = writeTrends(cmd.OutOrStdout(), history)
	}
	return err
}

func validateTrendsFlags() error {
	if trendsOptions.last < 1 {
		return errors.New("--last must be 1 or more")
	}
	return reporter.ValidateTrendFormat(trendsOptions.format)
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
		return nil, fmt.Errorf("failed to open storage: %w", err)
	}
	defer store.Close()
	return comparison.NewComparator(cfg.Comparison.StableThreshold).History(ctx, store, absPath, trendsOptions.last)
}

// writeTrends writes history to --output-file, or to stdout without one.
func writeTrends(stdout io.Writer, history *comparison.History) error {
	if trendsOptions.outputFile == "" {
		return reporter.WriteTrends(stdout, trendsOptions.format, history)
	}
	file, err := reporter.CreateOutputFile(trendsOptions.outputFile)
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	return errors.Join(reporter.WriteTrends(file, trendsOptions.format, history), file.Close())
}
