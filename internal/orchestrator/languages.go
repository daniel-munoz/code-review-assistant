package orchestrator

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/monorepo"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// analyzeProjects is what to do with projects below the target.
const analyzeProjects = "use --project all to analyze each one from its own directory"

// AllLanguages is the --language value for a run over every language.
const AllLanguages = "all"

// unit is what one of the runs behind a combined report analyzes: a language,
// in a project if --project is used.
type unit struct {
	project *monorepo.Project
	lang    language.Language
}

// newLanguageRuns creates one Orchestrator for each language.
func (o *Orchestrator) newLanguageRuns(targetPath string) error {
	languages := language.All()
	sort.Slice(languages, func(i, j int) bool { return languages[i].Name() < languages[j].Name() })
	units := make([]unit, 0, len(languages))
	for _, lang := range languages {
		units = append(units, unit{lang: lang})
	}
	return o.newRuns(o.config, targetPath, units)
}

// newRuns creates one Orchestrator for each unit. They only parse and analyze:
// the one that holds them reports and keeps the history. root is the
// configuration for the whole run.
func (o *Orchestrator) newRuns(root *config.Config, targetPath string, units []unit) error {
	if o.config.Output.DepGraphFormat != "" {
		return problem.New(problem.FlagConflict, "--dep-graph-format needs a single language", "choose one with --language")
	}

	var statusLock, coverageTurn sync.Mutex
	o.stderr = &lockedWriter{w: o.stderr}
	for _, u := range units {
		cfg := *root // Each run has excludes of its own
		if u.project != nil {
			cfg = projectConfig(root, u.project)
		} else {
			cfg.Analysis.ExcludePatterns = mergeExcludePatterns(cfg.Analysis.ExcludePatterns, language.InstalledPackages)
		}
		label := o.labelOf(u)
		run := &Orchestrator{
			config:       &cfg,
			status:       &labeledStatus{Reporter: o.status, lock: &statusLock, name: label},
			stderr:       o.stderr,
			project:      u.project,
			label:        label,
			coverageTurn: &coverageTurn,
			reuse:        o.reuse,
			log:          o.log.With("run", label),
		}
		if err := run.setUpUnit(root, u, targetPath); err != nil {
			return err
		}
		o.runs = append(o.runs, run)
	}
	return nil
}

// labelOf names a run in messages: "Go", "services/api" or "services/api (Go)".
func (o *Orchestrator) labelOf(u unit) string {
	switch {
	case !o.allProjects():
		return u.lang.DisplayName()
	case len(u.project.Languages) == 1:
		return u.project.Name
	}
	return fmt.Sprintf("%s (%s)", u.project.Name, u.lang.DisplayName())
}

// analyzeRuns calls analyze for each run and combines the results. A run
// without files gives a nil result and is left out. It returns nil if they all
// are.
func (o *Orchestrator) analyzeRuns(targetPath string, analyze func(*Orchestrator) (*analyzer.AnalysisResult, error)) (*analyzer.AnalysisResult, error) {
	results := make([]*analyzer.AnalysisResult, len(o.runs))
	errs := make([]error, len(o.runs))

	slots := make(chan struct{}, o.parallelRuns())
	var wg sync.WaitGroup
	for i, run := range o.runs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			run.stderr = o.stderr
			results[i], errs[i] = analyze(run)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	o.addHotspots(results...)
	for i, run := range o.runs {
		run.dropIgnored(results[i], targetPath) // The hotspots
	}
	if o.allProjects() {
		return o.combineProjects(targetPath, results), nil
	}

	var parts []analyzer.LanguageResult
	for i, run := range o.runs {
		if results[i] != nil {
			parts = append(parts, languageResult(run, results[i]))
		}
	}
	if len(parts) == 0 {
		return nil, nil
	}
	return analyzer.CombineLanguages(o.projectDir(targetPath), parts), nil
}

func languageResult(run *Orchestrator, result *analyzer.AnalysisResult) analyzer.LanguageResult {
	return analyzer.LanguageResult{Language: run.lang.Name(), DisplayName: run.lang.DisplayName(), Result: result}
}

// parallelRuns is how many runs to do at a time: one if the user
// asked for a sequential run with --workers=1.
func (o *Orchestrator) parallelRuns() int {
	if o.config.Analysis.Workers == 1 {
		return 1
	}
	return max(runtime.NumCPU(), 1)
}

// noteOtherLanguages says when auto-detection chose one of several languages.
func (o *Orchestrator) noteOtherLanguages(targetPath string) {
	if partialRun(o.config) != "" || o.config.Project != "" || !isAuto(o.config.Language) {
		return
	}
	var others []string
	for _, lang := range language.DetectLanguages(targetPath) {
		if lang.Name() != o.lang.Name() {
			others = append(others, lang.DisplayName())
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(o.errOut(), "Note: analyzing only %s, but this project also has %s; use --language all to analyze every language\n",
			o.lang.DisplayName(), strings.Join(others, " and "))
	}
}

// mergeExcludePatterns merges language-specific patterns with config patterns,
// avoiding duplicates.
func mergeExcludePatterns(configPatterns, langPatterns []string) []string {
	seen := make(map[string]bool)
	for _, p := range configPatterns {
		seen[p] = true
	}

	result := make([]string, len(configPatterns))
	copy(result, configPatterns)

	for _, p := range langPatterns {
		if !seen[p] {
			result = append(result, p)
			seen[p] = true
		}
	}

	return result
}

func isAuto(name string) bool { return name == "" || name == "auto" }

// lockedWriter lets the runs write warnings at the same time.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// labeledStatus adds the name of a run to its status messages, and takes turns
// with the others, since they share a line on the terminal.
type labeledStatus struct {
	status.Reporter
	lock *sync.Mutex
	name string
}

func (s *labeledStatus) Update(message string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.Reporter.Update(s.label(message))
}

func (s *labeledStatus) UpdateProgress(prefix string, current, total int, detail string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.Reporter.UpdateProgress(s.label(prefix), current, total, detail)
}

func (s *labeledStatus) Clear() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.Reporter.Clear()
}

// label turns "[PARSE] Files" into "[PARSE] Go: Files".
func (s *labeledStatus) label(message string) string {
	if stage, rest, ok := strings.Cut(message, "] "); ok {
		return stage + "] " + s.name + ": " + rest
	}
	return s.name + ": " + message
}

// turnTakingCoverage runs the test suites of the runs one after another.
// Together they could slow each other down past the coverage timeout.
type turnTakingCoverage struct {
	inner language.CoverageRunner
	turn  *sync.Mutex
	name  string
}

func oneAtATime(runner language.CoverageRunner, turn *sync.Mutex, name string) language.CoverageRunner {
	if runner == nil {
		return nil
	}
	return &turnTakingCoverage{inner: runner, turn: turn, name: name}
}

// RunCoverage implements language.CoverageRunner. Its errors name the run.
func (c *turnTakingCoverage) RunCoverage(projectPath string, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	c.turn.Lock()
	defer c.turn.Unlock()
	packages, err := c.inner.RunCoverage(projectPath, excludePatterns)
	var unavailable *coverage.UnavailableError
	switch {
	case errors.As(err, &unavailable):
		err = &coverage.UnavailableError{Reason: c.name + ": " + unavailable.Reason}
	case err != nil:
		err = fmt.Errorf("%s: %w", c.name, err)
	}
	return packages, err
}
