package config

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// CustomRulesConfig holds the rules that users define, by kind.
type CustomRulesConfig struct {
	Regex []RegexRule `mapstructure:"regex"`
}

// RegexRule reports every match of a regular expression.
type RegexRule struct {
	Name         string       `mapstructure:"name" yaml:"name"` // also the issue type in reports
	Pattern      string       `mapstructure:"pattern" yaml:"pattern"`
	Severity     string       `mapstructure:"severity" yaml:"severity"`
	Message      string       `mapstructure:"message" yaml:"message"` // may use groups, see RulePlaceholder
	FilePatterns FilePatterns `mapstructure:"file_patterns" yaml:"file_patterns,omitempty"`
	Enabled      *bool        `mapstructure:"enabled" yaml:"enabled,omitempty"` // nil means true
}

// FilePatterns limits a rule to some of the analyzed files. The globs work like
// analysis.exclude_patterns. No Include means every file.
type FilePatterns struct {
	Include []string `mapstructure:"include" yaml:"include,omitempty"`
	Exclude []string `mapstructure:"exclude" yaml:"exclude,omitempty"`
}

// IsEnabled reports whether the rule is on.
func (r RegexRule) IsEnabled() bool { return r.Enabled == nil || *r.Enabled }

// Compile compiles the pattern so that ^ and $ match at every line.
func (r RegexRule) Compile() (*regexp.Regexp, error) {
	return regexp.Compile("(?m)" + r.Pattern)
}

// RulePlaceholder matches a reference to a capture group in a rule's message:
// {1}, {name}, or {0} for the whole match.
var RulePlaceholder = regexp.MustCompile(`\{(\w+)\}`)

// GroupIndex returns the number of the capture group that a placeholder's
// content refers to, or -1 when re has no such group.
func GroupIndex(re *regexp.Regexp, reference string) int {
	if n, err := strconv.Atoi(reference); err == nil {
		if n > re.NumSubexp() {
			return -1
		}
		return n
	}
	return re.SubexpIndex(reference)
}

var (
	ruleName       = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	ruleSeverities = []string{"info", "warning", "error"}

	regexRuleKeys   = []string{"name", "pattern", "severity", "message", "file_patterns", "enabled"}
	filePatternKeys = []string{"include", "exclude"}
)

// ruleChecker checks the list of rules at key in a config file.
type ruleChecker struct {
	found *findings
	file  string
	lines map[string]int
	names map[string]bool // names of the rules checked so far
}

// checkRegexRules checks every rule of a list. value is what the file holds.
func (f *findings) checkRegexRules(p Problem, value any, lines map[string]int) {
	rules, ok := value.([]any)
	if !ok {
		f.fail(p, fmt.Sprintf("expected %s, got %s", kindNames[kindRules], describe(value)))
		return
	}
	c := ruleChecker{found: f, file: p.File, lines: lines, names: map[string]bool{}}
	for i, rule := range rules {
		key := fmt.Sprintf("%s[%d]", p.Name, i)
		if fields, ok := c.section(key, rule, regexRuleKeys); ok {
			c.checkRegexRule(key, fields)
		}
	}
}

func (c *ruleChecker) checkRegexRule(key string, fields map[string]any) {
	if name, ok := c.text(key, fields, "name"); ok {
		c.checkName(key+".name", name)
	}
	var re *regexp.Regexp
	if pattern, ok := c.text(key, fields, "pattern"); ok {
		re = c.checkPattern(key+".pattern", pattern)
	}
	if severity, ok := c.text(key, fields, "severity"); ok && !slices.Contains(ruleSeverities, severity) {
		c.fail(key+".severity", fmt.Sprintf("unknown value %q (valid: %s)", severity, strings.Join(ruleSeverities, ", ")))
	}
	if message, ok := c.text(key, fields, "message"); ok && re != nil {
		c.checkMessage(key+".message", message, re)
	}
	c.checkFilePatterns(key+".file_patterns", fields["file_patterns"])
	if enabled := fields["enabled"]; enabled != nil {
		if _, ok := (setting{kind: kindBool}).parse(enabled); !ok {
			c.fail(key+".enabled", fmt.Sprintf("expected %s, got %s", kindNames[kindBool], describe(enabled)))
		}
	}
}

func (c *ruleChecker) checkName(key, name string) {
	switch {
	case !ruleName.MatchString(name):
		c.fail(key, fmt.Sprintf("%q must be snake_case, like no_console", name))
	case slices.Contains(constants.BuiltinIssueTypes, name):
		c.fail(key, fmt.Sprintf("%q is a built-in issue type", name))
	case c.names[name]:
		c.fail(key, fmt.Sprintf("%q is already the name of another rule", name))
	}
	c.names[name] = true
}

// checkPattern returns the compiled pattern, or nil when it can't be used.
func (c *ruleChecker) checkPattern(key, pattern string) *regexp.Regexp {
	re, err := regexp.Compile(pattern)
	if err != nil {
		message := err.Error()
		var syntaxErr *syntax.Error
		if errors.As(err, &syntaxErr) {
			message = fmt.Sprintf("%s: `%s`", syntaxErr.Code, syntaxErr.Expr)
		}
		c.fail(key, message)
		return nil
	}
	if re.MatchString("") {
		c.fail(key, "matches empty text, so it would match everywhere")
	}
	return re
}

func (c *ruleChecker) checkMessage(key, message string, re *regexp.Regexp) {
	for _, placeholder := range RulePlaceholder.FindAllStringSubmatch(message, -1) {
		if GroupIndex(re, placeholder[1]) < 0 {
			c.fail(key, placeholder[0]+" is not a group in the pattern")
		}
	}
}

func (c *ruleChecker) checkFilePatterns(key string, value any) {
	if value == nil {
		return
	}
	fields, ok := c.section(key, value, filePatternKeys)
	if !ok {
		return
	}
	for _, name := range filePatternKeys {
		if globs := fields[name]; globs != nil {
			c.checkGlobs(key+"."+name, globs)
		}
	}
}

func (c *ruleChecker) checkGlobs(key string, value any) {
	if problem := checkList(value); problem != "" {
		c.fail(key, problem)
		return
	}
	globs, ok := value.([]any)
	if !ok {
		for _, glob := range strings.Split(fmt.Sprint(value), ",") {
			globs = append(globs, glob)
		}
	}
	for _, glob := range globs {
		if _, err := path.Match(fmt.Sprint(glob), ""); err != nil {
			c.fail(key, fmt.Sprintf("%q is not a valid glob pattern", fmt.Sprint(glob)))
		}
	}
}

// section returns value as a map, and warns about keys that aren't in known.
func (c *ruleChecker) section(key string, value any, known []string) (map[string]any, bool) {
	fields, ok := value.(map[string]any)
	if !ok {
		c.fail(key, "expected a section, got "+describe(value))
		return nil, false
	}
	var unknown []string
	for name := range fields {
		if !slices.Contains(known, name) {
			unknown = append(unknown, name)
		}
	}
	slices.SortFunc(unknown, func(a, b string) int { return c.lines[key+"."+a] - c.lines[key+"."+b] })
	for _, name := range unknown {
		c.found.warn(c.problem(key+"."+name), unknownMessage(closestOf(name, known)))
	}
	return fields, true
}

// text returns a required text field, and reports it when it is missing.
func (c *ruleChecker) text(key string, fields map[string]any, name string) (string, bool) {
	value := fields[name]
	text, ok := value.(string)
	switch {
	case value == nil || (ok && text == ""):
		c.fail(key+"."+name, "required")
		return "", false
	case !ok:
		c.fail(key+"."+name, "expected text, got "+describe(value))
	}
	return text, ok
}

func (c *ruleChecker) fail(key, message string) { c.found.fail(c.problem(key), message) }

// problem locates key, or the closest section around it that the file has.
func (c *ruleChecker) problem(key string) Problem {
	line := c.lines[key]
	for parent := key; line == 0 && strings.Contains(parent, "."); {
		parent = parent[:strings.LastIndex(parent, ".")]
		line = c.lines[parent]
	}
	return Problem{File: c.file, Line: line, Name: key}
}
