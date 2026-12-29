// Package java provides Java language support for code analysis.
//
// This package implements the language.Language interface for Java, using
// tree-sitter for parsing and custom detectors for anti-pattern detection.
package java

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	javalang "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/daniel-munoz/code-review-assistant/internal/language/jvm"
	"github.com/daniel-munoz/code-review-assistant/internal/language/treescore"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// Parser implements parser.Parser for Java source files using tree-sitter.
type Parser struct {
	language *sitter.Language
	workers  int // Number of parallel workers (0=auto, 1=sequential)
}

// NewParser creates a new Java parser.
// The workers parameter controls parallel parsing (0=auto, 1=sequential).
func NewParser(workers int) *Parser {
	return &Parser{language: sitter.NewLanguage(javalang.Language()), workers: workers}
}

// ParseFile parses a single Java file and extracts its metrics. Where the file
// has syntax that the grammar doesn't know, the rest of it is still reported.
func (p *Parser) ParseFile(path string) (*parser.FileMetrics, error) {
	if !strings.HasSuffix(path, ".java") {
		return nil, fmt.Errorf("not a Java file: %s", path)
	}

	content, err := source.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	tree := parseTree(p.language, content)
	defer tree.Close()
	root := tree.RootNode()

	metrics := &parser.FileMetrics{
		FilePath:    path,
		PackageName: packageName(root, content),
		Language:    "java",
		Functions:   []*parser.FunctionMetrics{},
		Imports:     imports(root, content),
	}
	walkMethods(root, content, "", func(node *sitter.Node, typeName string) {
		metrics.Functions = append(metrics.Functions, newFunction(node, content, typeName))
	})
	metrics.TotalLines, metrics.CodeLines, metrics.CommentLines, metrics.BlankLines = jvm.CountLines(content)
	return metrics, nil
}

// ParseDirectory recursively parses all Java files in a directory.
// If Workers is set to 1, parsing is sequential. Otherwise, files are parsed in parallel.
func (p *Parser) ParseDirectory(rootPath string, excludePatterns []string, extensions []string, statusReporter status.Reporter) ([]*parser.FileMetrics, []error) {
	return parser.ParseTree(p, rootPath, parser.FileFilter{Exclude: excludePatterns, Extensions: extensions}, p.workers, statusReporter)
}

func parseTree(language *sitter.Language, content []byte) *sitter.Tree {
	p := sitter.NewParser()
	defer p.Close()
	p.SetLanguage(language)
	return p.Parse(content, nil)
}

// walkMethods calls visit for each method and constructor under node with the
// name of the innermost type around it, or "" outside of a type. Methods of
// anonymous and local classes belong to the method that contains them, so they
// are not visited. Broken code can put methods inside an ERROR node.
func walkMethods(node *sitter.Node, content []byte, typeName string, visit func(node *sitter.Node, typeName string)) {
	for _, child := range children(node) {
		switch child.Kind() {
		case "method_declaration", "constructor_declaration", "compact_constructor_declaration":
			visit(child, typeName)
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
			if body := child.ChildByFieldName("body"); body != nil {
				walkMethods(body, content, fieldText(child, "name", content), visit)
			}
		case "enum_body_declarations", "enum_constant", "class_body", "ERROR":
			walkMethods(child, content, typeName, visit)
		}
	}
}

// newFunction extracts the metrics of a method or constructor.
func newFunction(node *sitter.Node, content []byte, typeName string) *parser.FunctionMetrics {
	fm := &parser.FunctionMetrics{
		Name:         fieldText(node, "name", content),
		ReceiverType: typeName,
		StartLine:    int(node.StartPosition().Row) + 1, // 0-indexed to 1-indexed
		EndLine:      int(node.EndPosition().Row) + 1,
		Parameters:   countParameters(node, content),
		Complexity:   1,
	}
	fm.Lines = fm.EndLine - fm.StartLine + 1
	if result := node.ChildByFieldName("type"); result != nil && result.Kind() != "void_type" {
		fm.ReturnValues = 1
	}
	if body := node.ChildByFieldName("body"); body != nil { // Abstract methods have none
		fm.Complexity += countDecisions(body, content)
	}
	treescore.Score(fm, node, content)
	return fm
}

// countParameters counts the parameters of a method. A compact constructor
// takes the components of its record.
func countParameters(method *sitter.Node, content []byte) int {
	owner := method
	if method.Kind() == "compact_constructor_declaration" {
		for owner != nil && owner.Kind() != "record_declaration" {
			owner = owner.Parent()
		}
	}
	var list *sitter.Node
	if owner != nil { // Broken code can have the constructor without its record
		list = owner.ChildByFieldName("parameters")
	}
	if list == nil {
		return 0
	}
	if list.HasError() {
		return countParametersInText(text(list, content))
	}
	count := 0
	for _, child := range children(list) {
		if kind := child.Kind(); kind == "formal_parameter" || kind == "spread_parameter" {
			count++
		}
	}
	return count
}

// countParametersInText counts the parameters in a list such as "(int a, int b)"
// that the grammar can't parse, by the commas between them.
func countParametersInText(list string) int {
	list = strings.TrimSuffix(strings.TrimPrefix(list, "("), ")")
	if strings.TrimSpace(list) == "" {
		return 0
	}
	count, depth := 1, 0
	for _, char := range list {
		switch char {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			depth--
		case ',':
			if depth == 0 {
				count++
			}
		}
	}
	return count
}

// countDecisions counts the branches under node, for cyclomatic complexity.
func countDecisions(node *sitter.Node, content []byte) int {
	count := 0
	switch node.Kind() {
	case "if_statement", "for_statement", "enhanced_for_statement", "while_statement", "do_statement",
		"catch_clause", "ternary_expression", "&&", "||":
		count = 1
	case "switch_block_statement_group", "switch_rule":
		if isSwitchPath(node, content) {
			count = 1
		}
	}
	for _, child := range children(node) {
		count += countDecisions(child, content)
	}
	return count
}

// isSwitchPath reports whether a switch branch adds a path. The default branch
// doesn't, and neither does a label without code, which shares the next one's.
func isSwitchPath(branch *sitter.Node, content []byte) bool {
	hasCode := false
	for _, child := range children(branch) {
		if child.Kind() == "switch_label" {
			if isDefaultLabel(child, content) {
				return false
			}
		} else if child.IsNamed() && !child.IsExtra() {
			hasCode = true
		}
	}
	return hasCode
}

// isDefaultLabel recognizes "default" and "case null, default". The grammar
// takes the second one for an identifier, which can't have that name.
func isDefaultLabel(label *sitter.Node, content []byte) bool {
	for _, child := range children(label) {
		if text(child, content) == "default" {
			return true
		}
	}
	return false
}

// packageName returns the declared package, such as "com.example.service".
func packageName(root *sitter.Node, content []byte) string {
	for _, child := range children(root) {
		if child.Kind() != "package_declaration" {
			continue
		}
		for _, part := range children(child) {
			if kind := part.Kind(); kind == "scoped_identifier" || kind == "identifier" {
				return text(part, content)
			}
		}
	}
	return ""
}

// imports lists the imported names. Imports of a whole package end in ".*", and
// so do module imports, which the grammar reads as a name after "module".
func imports(root *sitter.Node, content []byte) []string {
	found := []string{}
	for _, child := range children(root) {
		if child.Kind() != "import_declaration" {
			continue
		}
		name, wildcard := "", false
		for _, part := range children(child) {
			switch part.Kind() {
			case "scoped_identifier", "identifier":
				name = text(part, content)
			case "asterisk":
				wildcard = true
			}
		}
		if module, ok := strings.CutPrefix(name, "module "); ok {
			name, wildcard = strings.TrimSpace(module), true
		}
		if name == "" {
			continue
		}
		if wildcard {
			name += ".*"
		}
		found = append(found, name)
	}
	return found
}

func children(node *sitter.Node) []*sitter.Node {
	all := make([]*sitter.Node, 0, node.ChildCount())
	for i := uint(0); i < node.ChildCount(); i++ {
		if child := node.Child(i); child != nil {
			all = append(all, child)
		}
	}
	return all
}

func text(node *sitter.Node, content []byte) string {
	return string(content[node.StartByte():node.EndByte()])
}

func fieldText(node *sitter.Node, field string, content []byte) string {
	if child := node.ChildByFieldName(field); child != nil {
		return text(child, content)
	}
	return ""
}
