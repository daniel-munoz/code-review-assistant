package orchestrator

import (
	"crypto/sha256"
	"maps"
	"sync"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/duplicates"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// reuse keeps what the last run found in each file, in memory, so that the next
// run of the same Orchestrator only analyzes the files that changed. It is for
// one configuration: the settings must stay the same between runs.
type reuse struct {
	mu     sync.Mutex
	run    int // Counts the runs
	files  map[fileKey]*parsedFile
	issues map[issuesKey]*foundIssues
	code   map[fileKey]*readCode
	parsed map[string]bool // The files parsed in this run
}

// fileKey is a file in one language: with --language all, each parses its own.
type fileKey struct{ language, path string }

type parsedFile struct {
	hash    [sha256.Size]byte
	metrics *parser.FileMetrics
	usedIn  int
}

// readCode is what the search for duplicates compares.
type readCode struct {
	hash   [sha256.Size]byte
	code   *duplicates.Code
	usedIn int
}

// issuesKey is a file in one of the runs over projects, which can have different
// limits. A changed file has new metrics, so its old issues are not found.
type issuesKey struct {
	run     string
	metrics *parser.FileMetrics
}

type foundIssues struct {
	issues []*detectors.Issue
	usedIn int
}

func newReuse() *reuse {
	return &reuse{files: map[fileKey]*parsedFile{}, issues: map[issuesKey]*foundIssues{}, code: map[fileKey]*readCode{}}
}

func (r *reuse) begin() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.run++
	r.parsed = map[string]bool{}
}

// end forgets what this run didn't use, such as deleted files. It returns how
// many files were parsed.
func (r *reuse) end() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.files, func(_ fileKey, file *parsedFile) bool { return file.usedIn != r.run })
	maps.DeleteFunc(r.issues, func(_ issuesKey, found *foundIssues) bool { return found.usedIn != r.run })
	maps.DeleteFunc(r.code, func(_ fileKey, read *readCode) bool { return read.usedIn != r.run })
	return len(r.parsed)
}

// parser and detectors add the memory to those of a language. label names the
// run, for the detectors.
func (r *reuse) parser(inner parser.Parser, language string, workers int) parser.Parser {
	return &reusingParser{inner: inner, reuse: r, language: language, workers: workers}
}

func (r *reuse) detectors(inner language.DetectorRunner, label string) language.DetectorRunner {
	return &reusingDetectors{inner: inner, reuse: r, label: label}
}

type reusingParser struct {
	inner    parser.Parser
	reuse    *reuse
	language string
	workers  int
}

// ParseFile implements parser.Parser. It parses the file if its content is not
// what it was in the last run. A file that fails is not kept, so that every run
// reports it.
func (p *reusingParser) ParseFile(path string) (*parser.FileMetrics, error) {
	content, err := source.ReadFile(path)
	if err != nil {
		return p.inner.ParseFile(path)
	}
	hash, key := sha256.Sum256(content), fileKey{p.language, path}
	if metrics := p.reuse.file(key, hash); metrics != nil {
		return metrics, nil
	}
	metrics, err := p.inner.ParseFile(path)
	p.reuse.keepFile(key, hash, metrics, err)
	return metrics, err
}

// ParseDirectory implements parser.Parser.
func (p *reusingParser) ParseDirectory(rootPath string, excludePatterns []string, extensions []string, statusReporter status.Reporter) ([]*parser.FileMetrics, []error) {
	return parser.ParseTree(p, rootPath, parser.FileFilter{Exclude: excludePatterns, Extensions: extensions}, p.workers, statusReporter)
}

func (r *reuse) file(key fileKey, hash [sha256.Size]byte) *parser.FileMetrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	file, ok := r.files[key]
	if !ok || file.hash != hash {
		return nil
	}
	file.usedIn = r.run
	return file.metrics
}

func (r *reuse) keepFile(key fileKey, hash [sha256.Size]byte, metrics *parser.FileMetrics, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parsed[key.path] = true
	if err == nil {
		r.files[key] = &parsedFile{hash: hash, metrics: metrics, usedIn: r.run}
	}
}

type reusingDetectors struct {
	inner language.DetectorRunner
	reuse *reuse
	label string
}

// RunDetectors implements language.DetectorRunner.
func (d *reusingDetectors) RunDetectors(cfg *config.AnalysisConfig, file *parser.FileMetrics) []*detectors.Issue {
	key := issuesKey{d.label, file}
	issues, ok := d.reuse.issuesOf(key)
	if !ok {
		issues = d.inner.RunDetectors(cfg, file)
		d.reuse.keepIssues(key, issues)
	}
	// Combined reports add the language and projects to the issues they get
	copies := make([]*detectors.Issue, len(issues))
	for i, issue := range issues {
		c := *issue
		copies[i] = &c
	}
	return copies
}

func (r *reuse) issuesOf(key issuesKey) ([]*detectors.Issue, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	found, ok := r.issues[key]
	if !ok {
		return nil, false
	}
	found.usedIn = r.run
	return found.issues, true
}

func (r *reuse) keepIssues(key issuesKey, issues []*detectors.Issue) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.issues[key] = &foundIssues{issues: issues, usedIn: r.run}
}

func (r *reuse) codeOf(key fileKey, hash [sha256.Size]byte) *duplicates.Code {
	r.mu.Lock()
	defer r.mu.Unlock()
	read, ok := r.code[key]
	if !ok || read.hash != hash {
		return nil
	}
	read.usedIn = r.run
	return read.code
}

func (r *reuse) keepCode(key fileKey, hash [sha256.Size]byte, code *duplicates.Code) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.code[key] = &readCode{hash: hash, code: code, usedIn: r.run}
}
