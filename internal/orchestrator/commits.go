package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/monorepo"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
)

// maxCommitsAtOnce limits how many commits are on disk and in memory together.
// The files of each one are parsed in parallel already.
const maxCommitsAtOnce = 3

// CommitAnalyzer analyzes past commits in temporary directories, with the
// configuration of today and without coverage or churn. The repository isn't touched.
type CommitAnalyzer struct {
	cfg      config.Config
	target   string
	status   status.Reporter
	ignore   *ignore.List // The one of today
	trees    []*git.Tree  // One for each commit analyzed at once
	unparsed atomic.Int64
}

// NewCommitAnalyzer prepares the analysis of commits of the repository that
// targetPath is in. It fails if the configuration doesn't work for the files
// that are there now.
func NewCommitAnalyzer(cfg *config.Config, targetPath string) (*CommitAnalyzer, error) {
	a := &CommitAnalyzer{cfg: *cfg, target: targetPath, status: status.NewReporter(&cfg.Output)}
	a.cfg.Analysis.EnableCoverage = false
	a.cfg.Analysis.EnableChurn = false // The temporary directories have no history
	a.cfg.Analysis.Suggestions = false // Trends show no issues
	a.cfg.Storage.Enabled = false
	a.cfg.Comparison.Enabled = false
	a.cfg.Output = config.OutputConfig{Format: "console", QuietMode: true}

	check := a.cfg // New changes the configuration it gets
	today, err := New(&check, targetPath)
	if err != nil {
		return nil, err
	}
	a.ignore = today.ignore
	a.cfg.Analysis.NoIgnore = true // Old commits can have a list of their own
	// Detection could find another language, or none, in an older commit
	if a.cfg.Project == "" && isAuto(a.cfg.Language) {
		a.cfg.Language = today.lang.Name()
	}
	if len(a.cfg.Projects) > 0 && today.layout != nil {
		a.cfg.Projects = slices.Clone(a.cfg.Projects)
		for i, p := range today.layout.Projects { // In the order of the configuration
			if isAuto(a.cfg.Language) && isAuto(a.cfg.Projects[i].Language) {
				a.cfg.Projects[i].Language = p.Languages[0].Name()
			}
		}
	}
	return a, nil
}

// Unparsed returns how many of the analyzed commits have files that failed to
// parse and were left out.
func (a *CommitAnalyzer) Unparsed() int { return int(a.unparsed.Load()) }

// Close removes the temporary directories.
func (a *CommitAnalyzer) Close() error {
	var errs []error
	for _, tree := range a.trees {
		errs = append(errs, tree.Close())
	}
	a.trees = nil
	return errors.Join(errs...)
}

// Analyze returns the metrics of each commit, in the same order. It stops
// between two commits when ctx is canceled.
func (a *CommitAnalyzer) Analyze(ctx context.Context, commits []git.Commit) ([]comparison.Run, error) {
	workers := min(a.commitsAtOnce(), len(commits))
	for len(a.trees) < workers {
		tree, err := git.NewTree(a.target)
		if err != nil {
			return nil, err
		}
		a.trees = append(a.trees, tree)
	}

	a.status.Start()
	defer a.status.Stop()
	defer a.status.Clear()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	runs := make([]comparison.Run, len(commits))
	var next atomic.Int64
	var progress sync.Mutex
	done := 0
	var wg sync.WaitGroup
	for _, tree := range a.trees[:workers] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(commits) {
					return
				}
				run, err := a.analyzeCommit(tree, commits[i])
				if err != nil {
					cancel(fmt.Errorf("commit %.7s: %w", commits[i].Hash, err))
					return
				}
				runs[i] = run
				progress.Lock()
				done++
				a.status.UpdateProgress("[COMMITS] Analyzing past commits", done, len(commits), commits[i].Subject)
				progress.Unlock()
			}
		}()
	}
	wg.Wait()
	return runs, context.Cause(ctx)
}

func (a *CommitAnalyzer) commitsAtOnce() int {
	if a.cfg.Analysis.Workers == 1 {
		return 1
	}
	return min(maxCommitsAtOnce, runtime.NumCPU())
}

// analyzeCommit puts the files of a commit into the tree and analyzes them.
func (a *CommitAnalyzer) analyzeCommit(tree *git.Tree, commit git.Commit) (comparison.Run, error) {
	var result *analyzer.AnalysisResult
	err := tree.CheckOut(commit.Hash)
	if err == nil {
		result, err = a.analyzeDir(tree.Dir(), logging.Default().With("commit", commit.Hash))
	}
	run := comparison.NewRun(&storage.StoredReport{
		ID: commit.Hash, GitCommit: commit.Hash, Timestamp: commit.Time, Result: result,
	})
	run.Preset = a.cfg.Preset
	run.Author, run.Subject = commit.Author, commit.Subject
	return run, err
}

// analyzeDir returns nil if there is nothing to analyze in the directory.
func (a *CommitAnalyzer) analyzeDir(dir string, log *logging.Logger) (*analyzer.AnalysisResult, error) {
	if !isDir(dir) {
		return nil, nil
	}
	cfg := a.cfg
	if len(cfg.Projects) > 0 {
		if cfg.Projects = existingProjects(cfg.Projects, dir); len(cfg.Projects) == 0 && cfg.Project != "" {
			return nil, nil // An empty list would mean that projects are detected
		}
	}
	o, err := newOrchestrator(&cfg, dir, nil, log)
	if errors.Is(err, monorepo.ErrNoProjects) || errors.Is(err, monorepo.ErrUnknownProject) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.useIgnoreList(a.ignore)
	warned := &writeDetector{}
	o.stderr = &lockedWriter{w: warned}
	result, err := o.analyzeProject(dir)
	if warned.written {
		a.unparsed.Add(1)
	}
	return result, err
}

// existingProjects leaves out the directories that are not in root.
func existingProjects(projects []config.ProjectConfig, root string) []config.ProjectConfig {
	var existing []config.ProjectConfig
	for _, p := range projects {
		if !isDir(filepath.Join(root, filepath.FromSlash(p.Path))) {
			continue
		}
		p.Shared = slices.DeleteFunc(slices.Clone(p.Shared), func(shared string) bool {
			return !isDir(filepath.Join(root, filepath.FromSlash(shared)))
		})
		existing = append(existing, p)
	}
	return existing
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// writeDetector remembers whether something was written. An analysis writes
// only when files fail to parse.
type writeDetector struct{ written bool }

var _ io.Writer = (*writeDetector)(nil)

func (d *writeDetector) Write(p []byte) (int, error) {
	d.written = true
	return len(p), nil
}
