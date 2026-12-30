package orchestrator

import (
	"context"
	"fmt"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/reporter"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
	"github.com/google/uuid"
)

// setUpHistory opens the storage and creates the comparator, where enabled.
func (o *Orchestrator) setUpHistory() error {
	cfg := o.config
	// Phase 3: Create storage if enabled
	if cfg.Storage.Enabled {
		var err error
		o.storage, err = OpenStorage(&cfg.Storage)
		if err != nil {
			return err
		}
	}

	// Inject storage into HTMLReporter for historical trends
	if o.storage != nil {
		if htmlReporter, ok := o.reporter.(*reporter.HTMLReporter); ok {
			htmlReporter.WithStorage(o.storage).WithTrendSettings(reporter.TrendSettings{
				StableThreshold: cfg.Comparison.StableThreshold,
				MaxComplexity:   cfg.Analysis.ComplexityThreshold,
				MinCoverage:     cfg.Analysis.MinCoverageThreshold,
			})
		}
	}

	// Phase 3: Create comparator if enabled
	if cfg.Comparison.Enabled {
		o.comparator = comparison.NewComparator(cfg.Comparison.StableThreshold)
	}

	return nil
}

// OpenStorage opens the storage backend that the configuration selects.
func OpenStorage(cfg *config.StorageConfig) (storage.Storage, error) {
	// Determine storage path
	storagePath := cfg.Path
	if storagePath == "" {
		// Use default path based on project mode
		if cfg.ProjectMode {
			storagePath = "./.cra"
		} else {
			storagePath = "~/.cra"
		}
	}

	var opened storage.Storage
	var err error
	switch cfg.Backend {
	case "file":
		opened, err = storage.NewFileStorage(storagePath)
	case "sqlite":
		// For SQLite, append database filename
		opened, err = storage.NewSQLiteStorage(storagePath + "/history.db")
	default:
		return nil, problem.UnknownValue("--storage-backend", cfg.Backend, config.Options("storage.backend"))
	}
	if err != nil {
		return nil, problem.ClosedStorage(storagePath, err)
	}
	return opened, nil
}

// warnOfMismatch says so when the compared runs used different settings.
func (o *Orchestrator) warnOfMismatch(result *comparison.ComparisonResult) {
	if result == nil {
		return
	}
	for _, note := range []string{result.PresetMismatchNote(), result.LanguageMismatchNote(), result.ProjectMismatchNote()} {
		if note != "" {
			fmt.Fprintf(o.errOut(), "Warning: %s\n", note)
		}
	}
}

// loadPreviousReport loads the most recent report for comparison
func (o *Orchestrator) loadPreviousReport(ctx context.Context, targetPath string) (*analyzer.AnalysisResult, time.Time) {
	if o.comparator == nil || o.storage == nil {
		return nil, time.Time{}
	}

	defer o.log.Phase("load")()
	prev, err := o.storage.GetLatest(ctx, targetPath)
	if err != nil || prev == nil {
		return nil, time.Time{}
	}

	return prev.Result, prev.Timestamp
}

// runComparison runs comparison if enabled and previous report exists
func (o *Orchestrator) runComparison(result, previousReport *analyzer.AnalysisResult, previousTimestamp time.Time) *comparison.ComparisonResult {
	if o.comparator == nil || previousReport == nil {
		return nil
	}
	defer o.log.Phase("compare")()
	return o.comparator.Compare(result, previousReport, previousTimestamp)
}

// saveReportIfEnabled saves the report to storage if storage is enabled
func (o *Orchestrator) saveReportIfEnabled(ctx context.Context, targetPath string, result *analyzer.AnalysisResult) {
	if o.storage == nil {
		return
	}

	defer o.log.Phase("save")()
	if err := o.saveReport(ctx, targetPath, result); err != nil {
		fmt.Fprintf(o.errOut(), "Warning: failed to save report: %v\n", err)
	}
}

// saveReport saves the analysis report to storage with metadata.
func (o *Orchestrator) saveReport(ctx context.Context, targetPath string, result *analyzer.AnalysisResult) error {
	// Extract Git metadata
	gitInfo := git.ExtractInfo(targetPath)

	// Create stored report
	report := &storage.StoredReport{
		ID:          uuid.New().String(),
		ProjectPath: targetPath,
		Timestamp:   time.Now(),
		GitCommit:   gitInfo.Commit,
		GitBranch:   gitInfo.Branch,
		Result:      result,
	}

	// Save to storage
	return o.storage.Save(ctx, report)
}
