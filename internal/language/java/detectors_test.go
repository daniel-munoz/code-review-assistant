package java

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
)

func detect(t *testing.T, fixture string, change func(*config.AnalysisConfig)) []*detectors.Issue {
	t.Helper()
	cfg := &config.AnalysisConfig{MaxParameters: 5, MaxNestingDepth: 4, MaxReturnStatements: 3, DetectMagicNumbers: true}
	if change != nil {
		change(cfg)
	}
	return NewDetectorRunner(cfg).RunDetectors(cfg, parseFixture(t, fixture))
}

func ofType(issues []*detectors.Issue, issueType string) []*detectors.Issue {
	var found []*detectors.Issue
	for _, issue := range issues {
		if issue.Type == issueType {
			found = append(found, issue)
		}
	}
	return found
}

// Each fixture has a method that goes over the limit and one that reaches it.
func TestRunDetectors_FunctionIssues(t *testing.T) {
	issues := detect(t, "AntiPatterns.java", nil)

	for _, want := range []struct {
		issueType, function, severity string
		value, threshold              int
	}{
		{"too_many_parameters", "AntiPatterns.tooManyParams", "warning", 6, 5},
		{"too_many_returns", "AntiPatterns.manyReturns", "info", 4, 3},
		{"deep_nesting", "AntiPatterns.deepNesting", "warning", 5, 4},
	} {
		found := ofType(issues, want.issueType)
		if assert.Len(t, found, 1, want.issueType) {
			assert.Equal(t, want.function, found[0].Function)
			assert.Equal(t, want.severity, found[0].Severity)
			assert.Equal(t, want.value, found[0].Value)
			assert.Equal(t, want.threshold, found[0].Threshold)
			assert.Greater(t, found[0].EndLine, found[0].Line)
		}
	}
}

func TestRunDetectors_ReturnsOfLambdasAndClassesDoNotCount(t *testing.T) {
	issues := detect(t, "AntiPatterns.java", func(cfg *config.AnalysisConfig) { cfg.MaxReturnStatements = 1 })
	for _, issue := range ofType(issues, "too_many_returns") {
		if issue.Function == "AntiPatterns.fewReturns" {
			assert.Equal(t, 2, issue.Value)
			return
		}
	}
	assert.Fail(t, "fewReturns has two returns of its own")
}

func TestRunDetectors_MagicNumbers(t *testing.T) {
	var numbers []string
	for _, issue := range ofType(detect(t, "AntiPatterns.java", nil), "magic_number") {
		if issue.Function == "AntiPatterns.magicNumbers" {
			numbers = append(numbers, issue.Message[strings.LastIndex(issue.Message, " ")+1:])
		}
		assert.NotEqual(t, "AntiPatterns.commonNumbers", issue.Function)
	}
	assert.Equal(t, []string{"77", "86_400L", "0xFF", "2.5"}, numbers, "a number that a constant is set to is not magic")
}

func TestRunDetectors_Disabled(t *testing.T) {
	assert.Empty(t, detect(t, "AntiPatterns.java", func(cfg *config.AnalysisConfig) { *cfg = config.AnalysisConfig{} }))
}

func TestRunDetectors_SyntaxTheGrammarDoesNotKnow(t *testing.T) {
	issues := detect(t, "NewSyntax.java", func(cfg *config.AnalysisConfig) { cfg.MaxParameters = 1 })
	found := ofType(issues, "too_many_parameters")
	if assert.Len(t, found, 1) {
		assert.Equal(t, "NewSyntax.log", found[0].Function)
	}
}
