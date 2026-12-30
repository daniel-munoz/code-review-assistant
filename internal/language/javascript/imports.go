package javascript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// extractImports extracts the imports from the AST: import statements, exports
// from another module and calls of require().
func (p *JavaScriptParser) extractImports(node *sitter.Node, content []byte, metrics *parser.FileMetrics) {
	if module, onlyTypes := importedModule(node, content); module != "" {
		addImport(metrics, module, onlyTypes)
	}
	for i := uint(0); i < node.ChildCount(); i++ {
		if child := node.Child(i); child != nil {
			p.extractImports(child, content, metrics)
		}
	}
}

// importedModule returns the module that the node itself imports, if any, and
// whether it imports only types.
func importedModule(node *sitter.Node, content []byte) (module string, onlyTypes bool) {
	switch node.Kind() {
	case "import_statement":
		module, onlyTypes = extractImportSource(node, content), importsOnlyTypes(node)
	case "export_statement":
		// "export ... from" loads the other file, like an import
		module, onlyTypes = extractImportSource(node, content), reExportsOnlyTypes(node)
	case "call_expression":
		module = requiredModule(node, content)
	}
	return module, onlyTypes
}

// requiredModule returns the module of a call of require().
func requiredModule(call *sitter.Node, content []byte) string {
	function, arguments := call.ChildByFieldName("function"), call.ChildByFieldName("arguments")
	if function == nil || arguments == nil || function.Utf8Text(content) != "require" {
		return ""
	}
	return extractRequireSource(arguments, content)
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
	clauses := childrenOfKind(statement, "import_clause")
	if len(clauses) != 1 {
		return false
	}
	// With anything else in the clause, it has the default export, or everything
	lists := childrenOfKind(clauses[0], "named_imports")
	return len(lists) == 1 && clauses[0].NamedChildCount() == 1 && namesOnlyTypes(lists[0], "import_specifier")
}

// reExportsOnlyTypes recognizes "export type { A } from", "export type * from"
// and "export { type A } from".
func reExportsOnlyTypes(statement *sitter.Node) bool {
	if hasTypeKeyword(statement) {
		return true
	}
	// The grammar doesn't know "export type *", so "type" is an error there
	for _, unknown := range childrenOfKind(statement, "ERROR") {
		if hasTypeKeyword(unknown) {
			return true
		}
	}
	// Nor does it know a value with the name "type", which is an error in the clause
	clauses := childrenOfKind(statement, "export_clause")
	return len(clauses) == 1 && !clauses[0].HasError() && namesOnlyTypes(clauses[0], "export_specifier")
}

// namesOnlyTypes reports whether a list has names, all of them with "type".
func namesOnlyTypes(list *sitter.Node, kind string) bool {
	names := childrenOfKind(list, kind)
	for _, name := range names {
		if !hasTypeKeyword(name) {
			return false
		}
	}
	return len(names) > 0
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

// extractImportSource extracts the source module from an import or export statement.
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
