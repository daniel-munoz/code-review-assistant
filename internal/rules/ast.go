package rules

import (
	"fmt"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/astquery"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// astRunner runs a language's detectors, then the AST rules.
type astRunner struct {
	detectors language.DetectorRunner // nil when the language has none
	rules     []config.ASTRule
	queries   *astquery.Set // one query for each rule
	language  string
	root      string
	timings   *detectors.Timings // nil unless the log needs them
}

// newASTRunner returns runner itself when no enabled rule is for the language.
func newASTRunner(runner language.DetectorRunner, rules []config.ASTRule, languageName, root string) (language.DetectorRunner, error) {
	var enabled []config.ASTRule
	for _, rule := range rules {
		if rule.IsEnabled() && rule.Language == languageName {
			enabled = append(enabled, rule)
		}
	}
	if len(enabled) == 0 {
		return runner, nil
	}
	queries, err := compile(enabled)
	if err != nil {
		return nil, err
	}
	return &astRunner{detectors: runner, rules: enabled, queries: queries, language: languageName, root: root}, nil
}

func compile(rules []config.ASTRule) (*astquery.Set, error) {
	queries := make([]*astquery.Query, len(rules))
	for i, rule := range rules {
		query, err := rule.Compile()
		if err != nil {
			return nil, fmt.Errorf("custom rule %s: %w", rule.Name, err)
		}
		queries[i] = query
	}
	return astquery.NewSet(queries)
}

// SetTimings implements language.TimedDetectors, for the rules and the detectors.
func (r *astRunner) SetTimings(timings *detectors.Timings) {
	r.timings = timings
	if timed, ok := r.detectors.(language.TimedDetectors); ok {
		timed.SetTimings(timings)
	}
}

// RunDetectors implements language.DetectorRunner.
func (r *astRunner) RunDetectors(cfg *config.AnalysisConfig, file *parser.FileMetrics) []*detectors.Issue {
	var issues []*detectors.Issue
	if r.detectors != nil {
		issues = r.detectors.RunDetectors(cfg, file)
	}

	applies := func(rule config.ASTRule) bool { return selects(rule.FilePatterns, file.FilePath, r.root) }
	if !slices.ContainsFunc(r.rules, applies) {
		return issues
	}
	// The rules run as one query, so they have one time
	return append(issues, r.timings.Run("ast rules", func() []*detectors.Issue { return r.check(file.FilePath, applies) })...)
}

// check runs the rules that apply to a file on it.
func (r *astRunner) check(path string, applies func(config.ASTRule) bool) []*detectors.Issue {
	parsed, err := r.parse(path)
	if err != nil {
		return nil // removed since it was parsed
	}
	defer parsed.Close()
	var issues []*detectors.Issue
	for i, matches := range r.queries.Matches(parsed) {
		if applies(r.rules[i]) {
			issues = append(issues, matchIssues(r.rules[i], path, matches)...)
		}
	}
	return issues
}

func (r *astRunner) parse(path string) (*astquery.File, error) {
	content, err := source.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return astquery.Parse(r.language, path, content)
}

// matchIssues returns an issue for each place that a rule matched in a file.
func matchIssues(rule config.ASTRule, path string, matches []astquery.Match) []*detectors.Issue {
	// A query matches a node once for each way its children fit.
	type place struct {
		start, end uint
		message    string
	}
	reported := map[place]bool{}

	var issues []*detectors.Issue
	for _, match := range matches {
		message := ruleMessage(rule.Message, match)
		at := place{match.Start, match.End, message}
		if reported[at] {
			continue
		}
		reported[at] = true
		issue := &detectors.Issue{Severity: rule.Severity, Type: rule.Name, File: path, Line: match.Line, Message: message}
		if match.EndLine > match.Line {
			issue.EndLine = match.EndLine
		}
		issues = append(issues, issue)
	}
	return issues
}

// ruleMessage fills in the captures of one match.
func ruleMessage(message string, match astquery.Match) string {
	return config.CapturePlaceholder.ReplaceAllStringFunc(message, func(placeholder string) string {
		return shorten(match.Text(strings.Trim(placeholder, "{}")))
	})
}
