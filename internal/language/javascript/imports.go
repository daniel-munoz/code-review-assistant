package javascript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// extractImports extracts import statements from the AST.
func (p *JavaScriptParser) extractImports(node *sitter.Node, content []byte, metrics *parser.FileMetrics) {
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		switch n.Kind() {
		case "import_statement":
			source := extractImportSource(n, content)
			if source != "" {
				addImport(metrics, source, importsOnlyTypes(n))
			}
		case "call_expression":
			// Check for require() calls
			funcNode := n.ChildByFieldName("function")
			if funcNode != nil && string(content[funcNode.StartByte():funcNode.EndByte()]) == "require" {
				argsNode := n.ChildByFieldName("arguments")
				if argsNode != nil {
					source := extractRequireSource(argsNode, content)
					if source != "" {
						addImport(metrics, source, false)
					}
				}
			}
		}

		for i := uint(0); i < n.ChildCount(); i++ {
			if child := n.Child(i); child != nil {
				walk(child)
			}
		}
	}

	walk(node)
}

// addImport adds an import. TypeScript removes one that is only for types, so it
// doesn't load the other file.
func addImport(metrics *parser.FileMetrics, module string, onlyTypes bool) {
	metrics.Imports = append(metrics.Imports, module)
	metrics.ImportStatements = append(metrics.ImportStatements, parser.ImportStatement{Module: module, Deferred: onlyTypes})
}

// importsOnlyTypes recognizes "import type { A }" and "import { type A }".
func importsOnlyTypes(statement *sitter.Node) bool {
	if hasTypeKeyword(statement) {
		return true
	}
	types := 0
	for _, clause := range childrenOfKind(statement, "import_clause") {
		lists := childrenOfKind(clause, "named_imports")
		if len(lists) != 1 || clause.NamedChildCount() > 1 {
			return false // It has the default export, or everything
		}
		for _, name := range childrenOfKind(lists[0], "import_specifier") {
			if !hasTypeKeyword(name) {
				return false
			}
			types++
		}
	}
	return types > 0
}

// hasTypeKeyword reports whether "type" is a keyword in the node, and not a name.
func hasTypeKeyword(node *sitter.Node) bool { return len(childrenOfKind(node, "type")) > 0 }

func childrenOfKind(node *sitter.Node, kind string) []*sitter.Node {
	var children []*sitter.Node
	for i := uint(0); i < node.ChildCount(); i++ {
		if child := node.Child(i); child.Kind() == kind {
			children = append(children, child)
		}
	}
	return children
}

// extractImportSource extracts the source module from an import statement.
func extractImportSource(node *sitter.Node, content []byte) string {
	sourceNode := node.ChildByFieldName("source")
	if sourceNode != nil {
		text := string(content[sourceNode.StartByte():sourceNode.EndByte()])
		// Remove quotes
		return strings.Trim(text, "\"'`")
	}
	return ""
}

// extractRequireSource extracts the source module from require() arguments.
func extractRequireSource(argsNode *sitter.Node, content []byte) string {
	for i := uint(0); i < argsNode.ChildCount(); i++ {
		child := argsNode.Child(i)
		if child != nil && child.Kind() == "string" {
			text := string(content[child.StartByte():child.EndByte()])
			return strings.Trim(text, "\"'`")
		}
	}
	return ""
}
