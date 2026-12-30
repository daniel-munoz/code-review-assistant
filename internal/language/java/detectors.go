package java

import (
	"fmt"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	javalang "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// DetectorRunner implements language.DetectorRunner for Java source code.
type DetectorRunner struct {
	config   *config.AnalysisConfig
	language *sitter.Language
	timings  *detectors.Timings // nil unless the log needs them
}

// NewDetectorRunner creates a new detector runner for Java source code.
func NewDetectorRunner(cfg *config.AnalysisConfig) *DetectorRunner {
	return &DetectorRunner{config: cfg, language: sitter.NewLanguage(javalang.Language())}
}

// SetTimings implements language.TimedDetectors.
func (r *DetectorRunner) SetTimings(timings *detectors.Timings) { r.timings = timings }

// RunDetectors parses a Java file and runs all enabled detectors.
func (r *DetectorRunner) RunDetectors(cfg *config.AnalysisConfig, file *parser.FileMetrics) []*detectors.Issue {
	content, err := source.ReadFile(file.FilePath)
	if err != nil {
		return nil
	}
	tree := parseTree(r.language, content)
	defer tree.Close()

	var issues []*detectors.Issue
	walkMethods(tree.RootNode(), content, "", func(node *sitter.Node, typeName string) {
		m := &method{file: file.FilePath, metrics: newFunction(node, content, typeName), body: node.ChildByFieldName("body"), content: content}
		issues = append(issues, m.detect(cfg, r.timings)...)
	})
	return issues
}

// method is a method or constructor to check.
type method struct {
	file    string
	metrics *parser.FunctionMetrics
	body    *sitter.Node // nil for abstract methods
	content []byte
}

func (m *method) detect(cfg *config.AnalysisConfig, timings *detectors.Timings) []*detectors.Issue {
	issues := timings.Run("parameter_count", func() []*detectors.Issue {
		return m.overLimit("too_many_parameters", "warning", "Function has too many parameters (%d)", m.metrics.Parameters, cfg.MaxParameters)
	})
	if m.body == nil {
		return issues
	}
	issues = append(issues, timings.Run("nesting_depth", func() []*detectors.Issue {
		return m.overLimit("deep_nesting", "warning", "Function has deep nesting (depth: %d)", nestingDepth(m.body), cfg.MaxNestingDepth)
	})...)
	issues = append(issues, timings.Run("return_count", func() []*detectors.Issue {
		return m.overLimit("too_many_returns", "info", "Function has %d return statements", countReturns(m.body), cfg.MaxReturnStatements)
	})...)
	if cfg.DetectMagicNumbers {
		issues = append(issues, timings.Run("magic_numbers", m.magicNumbers)...)
	}
	return issues
}

// overLimit returns an issue about the whole method if value is over the limit.
// A limit of 0 turns the check off.
func (m *method) overLimit(issueType, severity, message string, value, limit int) []*detectors.Issue {
	if limit <= 0 || value <= limit {
		return nil
	}
	return []*detectors.Issue{{
		Severity:  severity,
		Type:      issueType,
		File:      m.file,
		Line:      m.metrics.StartLine,
		EndLine:   m.metrics.EndLine,
		Function:  m.metrics.FullName(),
		Message:   fmt.Sprintf(message, value),
		Value:     value,
		Threshold: limit,
	}}
}

// nestingDepth returns how deep the control structures under node are nested.
// Each "else if" is one level deeper, as in the other languages.
func nestingDepth(node *sitter.Node) int {
	deepest := 0
	for _, child := range children(node) {
		deepest = max(deepest, nestingDepth(child))
	}
	switch node.Kind() {
	case "if_statement", "for_statement", "enhanced_for_statement", "while_statement", "do_statement",
		"try_statement", "try_with_resources_statement", "switch_expression":
		deepest++
	}
	return deepest
}

// countReturns counts the return statements under node, without those of
// lambdas and of anonymous and local classes.
func countReturns(node *sitter.Node) int {
	switch node.Kind() {
	case "return_statement":
		return 1
	case "lambda_expression", "class_body", "interface_body", "enum_body":
		return 0
	}
	count := 0
	for _, child := range children(node) {
		count += countReturns(child)
	}
	return count
}

// commonNumbers are not magic, whatever their type suffix.
var commonNumbers = map[string]bool{"0": true, "1": true, "0.0": true, "1.0": true}

// constantName matches UPPER_CASE names.
var constantName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// magicNumbers reports the numbers in the method that aren't the value of a
// constant, each once per line.
func (m *method) magicNumbers() []*detectors.Issue {
	var issues []*detectors.Issue
	seen := make(map[string]bool)

	var walk func(node *sitter.Node)
	walk = func(node *sitter.Node) {
		if m.isConstant(node) {
			return
		}
		if isNumber(node) {
			number := text(node, m.content)
			line := int(node.StartPosition().Row) + 1
			key := fmt.Sprintf("%s:%d", number, line)
			if commonNumbers[strings.TrimRight(number, "lLfFdD")] || seen[key] {
				return
			}
			seen[key] = true
			issues = append(issues, &detectors.Issue{
				Severity: "info",
				Type:     "magic_number",
				File:     m.file,
				Line:     line,
				Function: m.metrics.FullName(),
				Message:  "Magic number should be replaced with a named constant: " + number,
			})
		}
		for _, child := range children(node) {
			walk(child)
		}
	}
	walk(m.body)
	return issues
}

func isNumber(node *sitter.Node) bool {
	kind := node.Kind()
	return strings.HasSuffix(kind, "_integer_literal") || strings.HasSuffix(kind, "_floating_point_literal")
}

// isConstant reports whether node declares a constant: a variable with an
// UPPER_CASE name, or a final one that is set to just a number.
func (m *method) isConstant(node *sitter.Node) bool {
	if node.Kind() != "variable_declarator" {
		return false
	}
	if constantName.MatchString(fieldText(node, "name", m.content)) {
		return true
	}
	value := node.ChildByFieldName("value")
	if value != nil && value.Kind() == "unary_expression" { // A negative number
		value = value.ChildByFieldName("operand")
	}
	return value != nil && isNumber(value) && isFinal(node.Parent())
}

func isFinal(declaration *sitter.Node) bool {
	if declaration == nil {
		return false
	}
	for _, child := range children(declaration) {
		if child.Kind() != "modifiers" {
			continue
		}
		for _, modifier := range children(child) {
			if modifier.Kind() == "final" {
				return true
			}
		}
	}
	return false
}
