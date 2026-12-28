package rules

import (
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// NewRunner adds the enabled custom rules for a project in the given language
// to the language's detectors, which may be nil. File patterns are relative to
// root.
func NewRunner(runner language.DetectorRunner, rules config.CustomRulesConfig, languageName, root string) (language.DetectorRunner, error) {
	runner, err := NewRegexRunner(runner, rules.Regex, root)
	if err != nil {
		return nil, err
	}
	return newASTRunner(runner, rules.AST, languageName, root)
}

// selects reports whether a rule's file patterns select path.
func selects(patterns config.FilePatterns, path, root string) bool {
	if len(patterns.Include) > 0 && !parser.ShouldExclude(path, root, patterns.Include) {
		return false
	}
	return !parser.ShouldExclude(path, root, patterns.Exclude)
}
