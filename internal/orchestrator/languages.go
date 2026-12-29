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
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// AllLanguages is the --language value for a run over every language.
const AllLanguages = "all"

// installedPackages holds directories of third-party code. The default excludes
// of a language apply only to its own files, but these directories can contain
// files in any language: node-gyp installs Python files in node_modules.
var installedPackages = []string{
	"**/node_modules/**",
	"vendor/**",
	"**/venv/**",
	"**/.venv/**",
	"**/site-packages/**",
	"**/.tox/**",
	"**/.gradle/**",
}

// newLanguageRuns creates one Orchestrator for each language. They only parse
// and analyze: the one that holds them reports and keeps the history.
func (o *Orchestrator) newLanguageRuns(targetPath string) error {
	if o.config.Output.DepGraphFormat != "" {
		return errors.New("--dep-graph-format needs a single language: choose one with --language")
	}

	languages := language.All()
	sort.Slice(languages, func(i, j int) bool { return languages[i].Name() < languages[j].Name() })

	var statusLock, coverageTurn sync.Mutex
	o.stderr = &lockedWriter{w: o.stderr}
	for _, lang := range languages {
		cfg := *o.config // Each language has excludes of its own
		cfg.Analysis.ExcludePatterns = mergeExcludePatterns(cfg.Analysis.ExcludePatterns, installedPackages)
		run := &Orchestrator{
			config:       &cfg,
			status:       &languageStatus{Reporter: o.status, lock: &statusLock, name: lang.DisplayName()},
			stderr:       o.stderr,
			coverageTurn: &coverageTurn,
		}
		if err := run.setUpLanguage(lang, targetPath); err != nil {
			return err
		}
		o.languageRuns = append(o.languageRuns, run)
	}
	return nil
}

// analyzeLanguages runs analyze for each language and combines the results. A
// language without files gives a nil result and is left out. It returns nil if
// they all are.
func (o *Orchestrator) analyzeLanguages(targetPath string, analyze func(*Orchestrator) (*analyzer.AnalysisResult, error)) (*analyzer.AnalysisResult, error) {
	results := make([]*analyzer.AnalysisResult, len(o.languageRuns))
	errs := make([]error, len(o.languageRuns))

	slots := make(chan struct{}, o.parallelLanguages())
	var wg sync.WaitGroup
	for i, run := range o.languageRuns {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			run.stderr = o.errOut()
			results[i], errs[i] = analyze(run)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	var parts []analyzer.LanguageResult
	for i, run := range o.languageRuns {
		if results[i] != nil {
			parts = append(parts, analyzer.LanguageResult{Language: run.lang.Name(), DisplayName: run.lang.DisplayName(), Result: results[i]})
		}
	}
	if len(parts) == 0 {
		return nil, nil
	}
	return analyzer.CombineLanguages(targetPath, parts), nil
}

// parallelLanguages is how many languages to analyze at a time: one if the user
// asked for a sequential run with --workers=1.
func (o *Orchestrator) parallelLanguages() int {
	if o.config.Analysis.Workers == 1 {
		return 1
	}
	return max(runtime.NumCPU(), 1)
}

// noteOtherLanguages says when auto-detection chose one of several languages.
func (o *Orchestrator) noteOtherLanguages(targetPath string) {
	if partialRun(o.config) != "" || !isAuto(o.config.Language) {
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

func isAuto(name string) bool { return name == "" || name == "auto" }

// lockedWriter lets the languages write warnings at the same time.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// languageStatus adds the language to the status messages of one language, and
// takes turns with the others, since they share a line on the terminal.
type languageStatus struct {
	status.Reporter
	lock *sync.Mutex
	name string
}

func (s *languageStatus) Update(message string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.Reporter.Update(s.label(message))
}

func (s *languageStatus) UpdateProgress(prefix string, current, total int, detail string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.Reporter.UpdateProgress(s.label(prefix), current, total, detail)
}

func (s *languageStatus) Clear() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.Reporter.Clear()
}

// label turns "[PARSE] Files" into "[PARSE] Go: Files".
func (s *languageStatus) label(message string) string {
	if stage, rest, ok := strings.Cut(message, "] "); ok {
		return stage + "] " + s.name + ": " + rest
	}
	return s.name + ": " + message
}

// turnTakingCoverage runs the test suites of the languages one after another.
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

// RunCoverage implements language.CoverageRunner. Its errors name the language.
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
