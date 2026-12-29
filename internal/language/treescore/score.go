// Package treescore measures functions that tree-sitter has parsed, for the
// maintainability index. It works for every grammar that CRA uses.
package treescore

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// textLiterals are the nodes of strings and similar literals. Each is one
// operand, unless there is code in it.
var textLiterals = map[string]bool{
	"string": true, "template_string": true, "regex": true, // Python, JavaScript
	"string_literal": true, "multiline_string_literal": true, "character_literal": true, // Kotlin, Java
}

// embeddedCode are the nodes of code in a string.
var embeddedCode = map[string]bool{"interpolation": true, "template_substitution": true}

// builtinTypes are the nodes of type names that are keywords. They are operands
// like the names of all other types.
var builtinTypes = map[string]bool{
	"predefined_type": true, "integral_type": true, "floating_point_type": true, "boolean_type": true, "void_type": true,
}

// Score sets the Halstead volume and the maintainability index of a function
// from its node. The rest of fn has to be filled in already.
func Score(fn *parser.FunctionMetrics, node *sitter.Node, content []byte) {
	s := scorer{counter: maintainability.NewCounter(), content: content}
	s.visit(node)
	fn.Score(s.counter)
}

type scorer struct {
	counter *maintainability.Counter
	content []byte
}

func (s scorer) visit(node *sitter.Node) {
	kind := node.Kind()
	switch {
	case strings.HasSuffix(kind, "comment"):
		s.counter.Comment(lines(node))
	case isDocstring(node):
		s.counter.Documentation(lines(node))
	case textLiterals[kind]:
		s.visitText(node)
	case builtinTypes[kind]:
		s.counter.Operand(s.text(node))
	case node.ChildCount() > 0:
		s.visitChildren(node)
	default:
		s.visitToken(node)
	}
}

func (s scorer) visitChildren(node *sitter.Node) {
	for i := uint(0); i < node.ChildCount(); i++ {
		if child := node.Child(i); child != nil {
			s.visit(child)
		}
	}
}

// visitText counts a literal as one operand. If it has code in it, the code
// counts too, and so does each piece of text around it.
func (s scorer) visitText(node *sitter.Node) {
	hasCode := false
	for i := uint(0); i < node.ChildCount(); i++ {
		hasCode = hasCode || embeddedCode[node.Child(i).Kind()]
	}
	if !hasCode {
		s.counter.Operand(s.text(node))
		return
	}
	for i := uint(0); i < node.ChildCount(); i++ {
		child := node.Child(i)
		if embeddedCode[child.Kind()] {
			s.visit(child)
		} else if child.IsNamed() && child.Kind() != "string_start" && child.Kind() != "string_end" {
			s.counter.Operand(s.text(child))
		}
	}
}

// visitToken counts names and values as operands, and the rest as operators.
func (s scorer) visitToken(node *sitter.Node) {
	text := s.text(node)
	switch {
	case strings.TrimSpace(text) == "" || closesBracket(node): // A pair of brackets counts once
	case node.IsNamed():
		s.counter.Operand(text)
	default:
		s.counter.Operator(text)
	}
}

func (s scorer) text(node *sitter.Node) string {
	return string(s.content[node.StartByte():node.EndByte()])
}

func closesBracket(node *sitter.Node) bool {
	switch node.Kind() {
	case ")", "]", "}":
		return true
	case ">": // Also the operator, except around types
		parent := node.Parent()
		return parent != nil && strings.HasPrefix(parent.Kind(), "type_")
	}
	return false
}

// isDocstring recognizes the documentation of a Python function or class: a
// string that is its first statement.
func isDocstring(node *sitter.Node) bool {
	if node.Kind() != "expression_statement" || node.NamedChildCount() != 1 || node.NamedChild(0).Kind() != "string" {
		return false
	}
	block := node.Parent()
	return isDefinitionBody(block) && firstStatement(block).Id() == node.Id()
}

func isDefinitionBody(block *sitter.Node) bool {
	if block == nil || block.Kind() != "block" || block.Parent() == nil {
		return false
	}
	kind := block.Parent().Kind()
	return kind == "function_definition" || kind == "class_definition"
}

// firstStatement skips the comments at the start of a block, which has at least
// one statement.
func firstStatement(block *sitter.Node) *sitter.Node {
	i := uint(0)
	for block.NamedChild(i).IsExtra() {
		i++
	}
	return block.NamedChild(i)
}

// lines returns the first and last line of a node.
func lines(node *sitter.Node) (first, last int) {
	start, end := node.StartPosition(), node.EndPosition()
	first, last = int(start.Row)+1, int(end.Row)+1
	if end.Column == 0 && last > first { // It ends with the line break
		last--
	}
	return first, last
}
