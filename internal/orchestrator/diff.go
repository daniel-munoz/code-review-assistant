package orchestrator

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// runDiff analyzes only the files changed according to the configured diff
// mode. Diff runs are never saved or compared.
func (o *Orchestrator) runDiff(targetPath string) error {
	changes, err := loadChanges(targetPath, o.config.Analysis.Diff)
	if err != nil {
		return err
	}
	defer source.Overlay(stagedContent(targetPath, changes.Unstaged))()
	o.noteHistorySkipped()

	o.status.Start()
	defer o.status.Stop()

	result, err := o.analyzeChanges(targetPath, changes)
	if err != nil {
		return fmt.Errorf("analysis failed: %w", err)
	}
	if err = o.report(result); err != nil {
		err = fmt.Errorf("failed to generate report: %w", err)
	}
	return err
}

// noteHistorySkipped tells users whose config enables history that this kind of
// run has none.
func (o *Orchestrator) noteHistorySkipped() {
	kind := partialRun(o.config)
	if kind != "" && (o.config.Storage.Enabled || o.config.Comparison.Enabled) {
		fmt.Fprintf(o.errOut(), "Note: %s runs are not saved or compared (storage/comparison skipped)\n", kind)
	}
}

// analyzeChanges parses and analyzes the changed files this run covers.
func (o *Orchestrator) analyzeChanges(targetPath string, changes *git.ChangeSet) (*analyzer.AnalysisResult, error) {
	diff := o.config.Analysis.Diff
	scope := &analyzer.Scope{Mode: diff.Mode, Ref: diff.Ref, Base: changes.Base, Files: []string{}}
	if diff.ChangedLines {
		scope.Lines = newLineScope(diff.Context)
	}

	if o.languageRuns != nil {
		return o.analyzeChangesByLanguage(targetPath, changes, scope)
	}

	changed := o.parseCandidates(targetPath, o.filterChanged(targetPath, changes.Files))
	if len(changed) == 0 {
		return o.emptyResult(targetPath, scope), nil
	}
	for _, m := range changed {
		scope.Files = append(scope.Files, m.FilePath)
	}
	sort.Strings(scope.Files)

	result, err := o.analyzer.Analyze(targetPath, changed)
	if err != nil {
		return nil, err
	}
	result.Scope = scope
	result.Preset = o.config.Preset
	if diff.ChangedLines {
		filterToChangedLines(result, targetPath, changes)
	}
	return result, nil
}

// analyzeChangesByLanguage analyzes the changed files of each language. The
// scope is for a run without any.
func (o *Orchestrator) analyzeChangesByLanguage(targetPath string, changes *git.ChangeSet, scope *analyzer.Scope) (*analyzer.AnalysisResult, error) {
	result, err := o.analyzeLanguages(targetPath, func(run *Orchestrator) (*analyzer.AnalysisResult, error) {
		result, err := run.analyzeChanges(targetPath, changes)
		if err != nil || len(result.Scope.Files) == 0 {
			return nil, err
		}
		return result, nil
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		result = o.emptyResult(targetPath, scope)
		result.Languages = []*analyzer.LanguageSummary{}
	}
	result.Preset = o.config.Preset
	return result, nil
}

// parseCandidates parses the candidate files, if any, and reports the ones
// that fail.
func (o *Orchestrator) parseCandidates(targetPath string, candidates []string) []*parser.FileMetrics {
	if len(candidates) == 0 {
		return nil
	}
	o.status.Update(fmt.Sprintf("[PARSE] Parsing %d changed %s files...", len(candidates), o.lang.DisplayName()))
	changed, parseErrors := o.parseChanged(targetPath, candidates)
	o.reportParseErrors(parseErrors)
	return changed
}

// loadChanges resolves the configured diff mode to a change set, with line
// information when --changed-lines needs it.
func loadChanges(targetPath string, diff config.DiffConfig) (*git.ChangeSet, error) {
	spec := git.Spec{Mode: git.Mode(diff.Mode), Ref: diff.Ref}
	if spec.Mode == git.ModePatch {
		return git.PatchChanges(targetPath, diff.Ref)
	}
	changes, err := git.ChangedFiles(targetPath, spec)
	if err == nil && diff.ChangedLines {
		err = git.AddChangedLines(targetPath, spec, changes)
	}
	return changes, err
}

// report clears the status line, records result for Result, and writes it.
func (o *Orchestrator) report(result *analyzer.AnalysisResult) error {
	o.status.Clear()
	o.result = result
	return o.reporter.Report(result, nil)
}

// filterChanged joins git's target-relative paths onto targetPath (the same
// form a directory walk produces) and keeps the files this language analyzes:
// matching extension, not excluded, and a file.
func (o *Orchestrator) filterChanged(targetPath string, rel []string) []string {
	exts := o.lang.Extensions()
	out := make([]string, 0, len(rel))
	for _, r := range rel {
		p := filepath.Join(targetPath, r)
		if !parser.HasMatchingExtension(p, exts) || parser.ShouldExclude(p, targetPath, o.config.Analysis.ExcludePatterns) {
			continue
		}
		if !source.IsFile(p) {
			continue // e.g. a submodule
		}
		out = append(out, p)
	}
	return out
}

// parseChanged parses the candidate files. With --with-deps it parses the
// whole project (kept in o.fullMetrics for dependency analysis) and returns the
// changed subset, so detectors still only see changed files.
func (o *Orchestrator) parseChanged(targetPath string, candidates []string) ([]*parser.FileMetrics, []error) {
	if !o.config.Analysis.Diff.WithDeps {
		return parser.ParseFiles(o.parser, candidates, o.config.Analysis.Workers, o.status)
	}

	all, errs := o.parseProject(targetPath)
	o.fullMetrics = all

	want := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		want[filepath.Clean(c)] = true
	}
	var changed []*parser.FileMetrics
	for _, m := range all {
		if want[filepath.Clean(m.FilePath)] {
			changed = append(changed, m)
		}
	}
	return changed, errs
}

// parseProject parses every file of the project: the ones in the index for
// --staged, and the ones on disk otherwise.
func (o *Orchestrator) parseProject(targetPath string) ([]*parser.FileMetrics, []error) {
	if git.Mode(o.config.Analysis.Diff.Mode) != git.ModeStaged {
		return o.parseAndValidate(targetPath)
	}
	files, err := git.IndexFiles(targetPath)
	if err != nil {
		return nil, []error{err}
	}
	return parser.ParseFiles(o.parser, o.filterChanged(targetPath, files), o.config.Analysis.Workers, o.status)
}

// stagedContent returns loaders for the files whose content on disk is not
// what is staged, so that --staged analyzes what will be committed.
func stagedContent(targetPath string, unstaged []string) map[string]source.Loader {
	loaders := make(map[string]source.Loader, len(unstaged))
	for _, rel := range unstaged {
		loaders[filepath.Join(targetPath, rel)] = func() ([]byte, error) { return git.IndexContent(targetPath, rel) }
	}
	return loaders
}

// emptyResult is the report for a diff run with nothing to analyze.
func (o *Orchestrator) emptyResult(targetPath string, scope *analyzer.Scope) *analyzer.AnalysisResult {
	return &analyzer.AnalysisResult{
		ProjectPath: targetPath,
		Metrics: &analyzer.AggregateMetrics{
			LargestFiles:         []*analyzer.FileSize{},
			MostComplexFunctions: []*analyzer.FunctionInfo{},
		},
		Files:  []*analyzer.FileAnalysis{},
		Issues: []*analyzer.Issue{},
		Scope:  scope,
		Preset: o.config.Preset,
	}
}

// depFactory returns the dependency-analyzer factory for this run, or nil
// when dependency analysis is skipped (--quick, or diff mode without --with-deps).
func (o *Orchestrator) depFactory() analyzer.DependencyAnalyzerFactory {
	diff := o.config.Analysis.Diff
	if o.config.Analysis.Quick || (diff.Enabled() && !diff.WithDeps) {
		return nil
	}
	return func(projectPath string) (analyzer.DependencyAnalyzer, error) {
		da, err := o.lang.DependencyAnalyzer(projectPath)
		if err != nil || da == nil {
			return nil, err
		}
		if diff.Enabled() {
			return &fullProjectDeps{inner: da, files: o.fullMetrics}, nil
		}
		return da, nil
	}
}

// fullProjectDeps runs dependency analysis over the whole project even though
// the analyzer only sees the changed files (diff mode with --with-deps), so
// the import graph and cycle detection are complete.
type fullProjectDeps struct {
	inner language.DependencyAnalyzer
	files []*parser.FileMetrics
}

func (d *fullProjectDeps) Analyze(_ []*parser.FileMetrics) ([]*dependencies.PackageDependencies, error) {
	return d.inner.Analyze(d.files)
}

func (d *fullProjectDeps) DetectCircularDependencies(_ []*parser.FileMetrics) ([]*dependencies.CircularDependency, error) {
	return d.inner.DetectCircularDependencies(d.files)
}

func (d *fullProjectDeps) DependencyGraph(_ []*parser.FileMetrics) (*dependencies.Graph, error) {
	return d.inner.DependencyGraph(d.files)
}

// DeclaredDependencies implements analyzer.DeclaredDependencyLister. It returns
// nil for a language that doesn't read them.
func (d *fullProjectDeps) DeclaredDependencies() []string {
	if lister, ok := d.inner.(analyzer.DeclaredDependencyLister); ok {
		return lister.DeclaredDependencies()
	}
	return nil
}
