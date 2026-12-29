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

	"github.com/daniel-munoz/code-review-assistant/internal/astquery"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// CustomRulesConfig holds the rules that users define, by kind.
type CustomRulesConfig struct {
	Regex []RegexRule `mapstructure:"regex"`
	AST   []ASTRule   `mapstructure:"ast"`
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

// ASTRule reports every match of a tree-sitter query in the files of a language.
type ASTRule struct {
	Name         string       `mapstructure:"name" yaml:"name"` // also the issue type in reports
	Language     string       `mapstructure:"language" yaml:"language"`
	Query        string       `mapstructure:"query" yaml:"query"`
	Severity     string       `mapstructure:"severity" yaml:"severity"`
	Message      string       `mapstructure:"message" yaml:"message"` // may use captures, see CapturePlaceholder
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

// IsEnabled reports whether the rule is on.
func (r ASTRule) IsEnabled() bool { return r.Enabled == nil || *r.Enabled }

// Compile compiles the query for the rule's language.
func (r ASTRule) Compile() (*astquery.Query, error) {
	return astquery.Compile(r.Language, r.Query)
}

// Compile compiles the pattern so that ^ and $ match at every line.
func (r RegexRule) Compile() (*regexp.Regexp, error) {
	return regexp.Compile("(?m)" + r.Pattern)
}

// RulePlaceholder matches a reference to a capture group in a rule's message:
// {1}, {name}, or {0} for the whole match.
var RulePlaceholder = regexp.MustCompile(`\{(\w+)\}`)

// CapturePlaceholder matches a reference to a query's capture in a rule's
// message: {name} for @name. The names can contain dots and dashes.
var CapturePlaceholder = regexp.MustCompile(`\{(\w[\w.-]*)\}`)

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

	filePatternKeys = []string{"include", "exclude"}
)

// ruleKind is one of the lists of rules in a config file.
type ruleKind struct {
	keys []string
	// checkMatcher checks what is special about the kind. It returns a check
	// for the placeholders of the message, or nil when it can't check them.
	checkMatcher func(c *ruleChecker, key string, fields map[string]any) messageCheck
}

// messageCheck checks the placeholders of a rule's message.
type messageCheck func(key, message string)

var ruleKinds = map[string]ruleKind{
	"custom_rules.regex": {
		keys:         []string{"name", "pattern", "severity", "message", "file_patterns", "enabled"},
		checkMatcher: (*ruleChecker).checkRegexMatcher,
	},
	"custom_rules.ast": {
		keys:         []string{"name", "language", "query", "severity", "message", "file_patterns", "enabled"},
		checkMatcher: (*ruleChecker).checkASTMatcher,
	},
}

// ruleChecker checks a list of rules in a config file.
type ruleChecker struct {
	found *findings
	file  string
	lines map[string]int
}

// checkRules checks every rule of the list at p. value is what the file holds.
func (f *findings) checkRules(p Problem, value any, lines map[string]int) {
	rules, ok := value.([]any)
	if !ok {
		f.fail(p, fmt.Sprintf("expected %s, got %s", kindNames[kindRules], describe(value)))
		return
	}
	kind := ruleKinds[p.Name]
	c := ruleChecker{found: f, file: p.File, lines: lines}
	for i, rule := range rules {
		key := fmt.Sprintf("%s[%d]", p.Name, i)
		if fields, ok := c.section(key, rule, kind.keys); ok {
			c.checkRule(key, fields, kind)
		}
	}
}

func (c *ruleChecker) checkRule(key string, fields map[string]any, kind ruleKind) {
	if name, ok := c.text(key, fields, "name"); ok {
		c.checkName(key+".name", name, ruleNames)
	}
	checkMessage := kind.checkMatcher(c, key, fields)
	if severity, ok := c.text(key, fields, "severity"); ok {
		c.checkOption(key+".severity", severity, ruleSeverities)
	}
	if message, ok := c.text(key, fields, "message"); ok && checkMessage != nil {
		checkMessage(key+".message", message)
	}
	c.checkFilePatterns(key+".file_patterns", fields["file_patterns"])
	c.checkEnabled(key, fields)
}

func (c *ruleChecker) checkEnabled(key string, fields map[string]any) {
	if enabled := fields["enabled"]; enabled != nil {
		if _, ok := (setting{kind: kindBool}).parse(enabled); !ok {
			c.fail(key+".enabled", fmt.Sprintf("expected %s, got %s", kindNames[kindBool], describe(enabled)))
		}
	}
}

// checkOption reports whether value is one of options.
func (c *ruleChecker) checkOption(key, value string, options []string) bool {
	if slices.Contains(options, value) {
		return true
	}
	c.fail(key, fmt.Sprintf("unknown value %q (valid: %s)", value, strings.Join(options, ", ")))
	return false
}

func (c *ruleChecker) checkRegexMatcher(key string, fields map[string]any) messageCheck {
	pattern, ok := c.text(key, fields, "pattern")
	if !ok {
		return nil
	}
	re := c.checkPattern(key+".pattern", pattern)
	if re == nil {
		return nil
	}
	return func(key, message string) {
		for _, placeholder := range RulePlaceholder.FindAllStringSubmatch(message, -1) {
			if GroupIndex(re, placeholder[1]) < 0 {
				c.fail(key, placeholder[0]+" is not a group in the pattern")
			}
		}
	}
}

func (c *ruleChecker) checkASTMatcher(key string, fields map[string]any) messageCheck {
	language, hasLanguage := c.text(key, fields, "language")
	knownLanguage := hasLanguage && c.checkOption(key+".language", language, astquery.Languages())
	source, hasQuery := c.text(key, fields, "query")
	if !knownLanguage || !hasQuery {
		return nil
	}
	query := c.checkQuery(key+".query", language, source)
	if query == nil {
		return nil
	}
	return func(key, message string) {
		for _, placeholder := range CapturePlaceholder.FindAllStringSubmatch(message, -1) {
			if !query.HasCapture(placeholder[1]) {
				c.fail(key, placeholder[0]+" is not a capture in the query")
			}
		}
	}
}

// checkQuery returns the compiled query, or nil when it can't be used.
func (c *ruleChecker) checkQuery(key, language, source string) *astquery.Query {
	query, err := astquery.Compile(language, source)
	if err == nil {
		return query
	}
	message := err.Error()
	var unknown *astquery.UnknownNameError
	if errors.As(err, &unknown) {
		message += suggestName(unknown.Name, unknown.Known)
	}
	c.fail(key, message)
	return nil
}

// suggestName returns the end of a message about an unknown name. It is empty if
// no known name is close.
func suggestName(name string, known []string) string {
	if suggestion := closestOf(name, known); suggestion != "" {
		return fmt.Sprintf(" (did you mean %s?)", suggestion)
	}
	return ""
}

// namedKind is something with a name that becomes an issue type.
type namedKind struct{ noun, example string }

var (
	ruleNames   = namedKind{"rule", "no_console"}
	metricNames = namedKind{"metric", "risk_score"}
)

func (c *ruleChecker) checkName(key, name string, kind namedKind) {
	switch {
	case !ruleName.MatchString(name):
		c.fail(key, fmt.Sprintf("%q must be snake_case, like %s", name, kind.example))
	case slices.Contains(constants.BuiltinIssueTypes, name):
		c.fail(key, fmt.Sprintf("%q is a built-in issue type", name))
	case c.found.customNames[name] != "":
		c.fail(key, fmt.Sprintf("%q is already the name of another %s", name, c.found.customNames[name]))
	}
	if c.found.customNames == nil {
		c.found.customNames = map[string]string{}
	}
	c.found.customNames[name] = kind.noun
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
	for _, glob := range listItems(value) {
		if _, err := path.Match(glob, ""); err != nil {
			c.fail(key, fmt.Sprintf("%q is not a valid glob pattern", glob))
		}
	}
}

// listItems returns the items of a list that checkList accepts.
func listItems(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return strings.Split(fmt.Sprint(value), ",")
	}
	items := make([]string, 0, len(list))
	for _, item := range list {
		items = append(items, fmt.Sprint(item))
	}
	return items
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
