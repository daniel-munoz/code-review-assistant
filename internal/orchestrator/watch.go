package orchestrator

import (
	"path/filepath"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/monorepo"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// NewForWatch is New for an Orchestrator that analyzes the same target again
// and again with Rerun or Analyze. The language, the projects and the settings are those
// at the start.
func NewForWatch(cfg *config.Config, targetPath string) (*Orchestrator, error) {
	return newOrchestrator(cfg, targetPath, newReuse(), logging.Default())
}

// RunStats says how much work a run was.
type RunStats struct {
	Files    int // In the report
	Analyzed int // New or changed since the last run
}

// Rerun is Run, but it analyzes only the files that changed since the last
// Rerun. The report still covers all of them. Result is nil after an error.
func (o *Orchestrator) Rerun(targetPath string) (RunStats, error) {
	o.result = nil
	o.reuse.begin()
	err := o.startAgain(targetPath)
	if err == nil {
		err = o.Run(targetPath)
	}
	stats := RunStats{Analyzed: o.reuse.end()}
	if o.result != nil {
		stats.Files = o.result.TotalFiles
	}
	return stats, err
}

// WatchScope is the part of the target whose changes can change the report. It
// implements watch.Scope.
type WatchScope struct{ dirs []watchedDir }

type watchedDir struct {
	sourceDir
	extensions []string
}

// neverWatched holds what is big, changes a lot, and that nobody edits.
var neverWatched = append([]string{".git"}, language.InstalledPackages...)

// WatchScope returns the directories and files that a run reads.
func (o *Orchestrator) WatchScope(targetPath string) *WatchScope {
	runs := o.runs
	if runs == nil {
		runs = []*Orchestrator{o}
	}
	scope := &WatchScope{}
	for _, run := range runs {
		for _, dir := range run.sourceDirs(targetPath) {
			dir.exclude = slices.Concat(neverWatched, dir.exclude)
			scope.dirs = append(scope.dirs, watchedDir{dir, run.lang.Extensions()})
		}
	}
	return scope
}

// Dirs implements watch.Scope.
func (s *WatchScope) Dirs() []string {
	var paths []string
	for _, dir := range s.dirs {
		if !slices.Contains(paths, dir.path) {
			paths = append(paths, dir.path)
		}
	}
	return paths
}

// HasDir implements watch.Scope.
func (s *WatchScope) HasDir(path string) bool {
	return slices.ContainsFunc(s.dirs, func(dir watchedDir) bool { return dir.contains(path) })
}

// HasFile implements watch.Scope. Manifest files count too: they name the
// module and the dependencies. So does the list of ignored issues.
func (s *WatchScope) HasFile(path string) bool {
	always := monorepo.IsManifest(filepath.Base(path)) || filepath.Base(path) == ignore.FileName
	return slices.ContainsFunc(s.dirs, func(dir watchedDir) bool {
		return (always || parser.HasMatchingExtension(path, dir.extensions)) && dir.contains(path)
	})
}

func (d watchedDir) contains(path string) bool {
	return isInside(d.path, path) && !parser.ShouldExclude(path, d.path, d.exclude)
}
