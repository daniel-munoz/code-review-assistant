// Package rules runs the custom rules from the config file next to a
// language's own detectors.
package rules

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// maxGroupLength is how many characters of a capture group a message shows.
const maxGroupLength = 200

// offsetsPerGroup is how many numbers FindAllSubmatchIndex returns for each
// group: its start and its end.
const offsetsPerGroup = 2

var whitespace = regexp.MustCompile(`\s+`)

// regexRule is a rule ready to run.
type regexRule struct {
	config.RegexRule
	re       *regexp.Regexp
	literals []literal
}

// regexRunner runs a language's detectors, then the regex rules.
type regexRunner struct {
	detectors language.DetectorRunner // nil when the language has none
	rules     []regexRule
	root      string
	timings   *detectors.Timings // nil unless the log needs them
}

// NewRegexRunner adds the enabled rules to a language's detectors, which may be
// nil. File patterns are relative to root. With no enabled rule it returns
// runner itself.
func NewRegexRunner(runner language.DetectorRunner, rules []config.RegexRule, root string) (language.DetectorRunner, error) {
	var enabled []regexRule
	for _, rule := range rules {
		if !rule.IsEnabled() {
			continue
		}
		re, err := rule.Compile()
		if err != nil {
			return nil, fmt.Errorf("custom rule %s: %w", rule.Name, err)
		}
		enabled = append(enabled, regexRule{RegexRule: rule, re: re, literals: requiredLiterals(re)})
	}
	if len(enabled) == 0 {
		return runner, nil
	}
	return &regexRunner{detectors: runner, rules: enabled, root: root}, nil
}

// SetTimings implements language.TimedDetectors, for the rules and the detectors.
func (r *regexRunner) SetTimings(timings *detectors.Timings) {
	r.timings = timings
	if timed, ok := r.detectors.(language.TimedDetectors); ok {
		timed.SetTimings(timings)
	}
}

// RunDetectors implements language.DetectorRunner.
func (r *regexRunner) RunDetectors(cfg *config.AnalysisConfig, file *parser.FileMetrics) []*detectors.Issue {
	var issues []*detectors.Issue
	if r.detectors != nil {
		issues = r.detectors.RunDetectors(cfg, file)
	}

	var text *content // read when the first rule needs it
	for i := range r.rules {
		rule := &r.rules[i]
		if !selects(rule.FilePatterns, file.FilePath, r.root) {
			continue
		}
		if text == nil {
			data, err := source.ReadFile(file.FilePath)
			if err != nil {
				return issues // removed since it was parsed
			}
			text = newContent(data)
		}
		issues = append(issues, r.timings.Run(rule.Name, func() []*detectors.Issue { return rule.check(file.FilePath, text) })...)
	}
	return issues
}

// check returns an issue for every match in the file.
func (r *regexRule) check(path string, text *content) []*detectors.Issue {
	if !text.couldMatch(r.literals) {
		return nil
	}
	var issues []*detectors.Issue
	line, counted := 1, 0 // line is the line number at offset counted
	for _, groups := range r.re.FindAllSubmatchIndex(text.data, -1) {
		match := text.data[groups[0]:groups[1]]
		if len(match) == 0 {
			continue // from a pattern like \b
		}

		// Blank lines around the match are not where the problem is.
		trimmed := bytes.TrimSpace(match)
		start := groups[0] + bytes.Index(match, trimmed)
		line += bytes.Count(text.data[counted:start], []byte("\n"))
		counted = start

		issue := &detectors.Issue{
			Severity: r.Severity,
			Type:     r.Name,
			File:     path,
			Line:     line,
			Message:  r.message(text.data, groups),
		}
		if extra := bytes.Count(trimmed, []byte("\n")); extra > 0 {
			issue.EndLine = line + extra
		}
		issues = append(issues, issue)
	}
	return issues
}

// message fills in the groups of one match, as returned by
// FindAllSubmatchIndex.
func (r *regexRule) message(data []byte, groups []int) string {
	return config.RulePlaceholder.ReplaceAllStringFunc(r.Message, func(placeholder string) string {
		group := config.GroupIndex(r.re, strings.Trim(placeholder, "{}"))
		if group < 0 || groups[offsetsPerGroup*group] < 0 {
			return "" // the group took no part in the match
		}
		start := offsetsPerGroup * group
		return shorten(string(data[groups[start]:groups[start+1]]))
	})
}

// shorten puts text on one line and cuts it to maxGroupLength.
func shorten(text string) string {
	text = whitespace.ReplaceAllString(text, " ")
	if utf8.RuneCountInString(text) <= maxGroupLength {
		return text
	}
	return string([]rune(text)[:maxGroupLength]) + "…"
}
