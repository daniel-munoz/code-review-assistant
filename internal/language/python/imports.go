package python

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// importCollector gathers the import statements of a file in source order.
type importCollector struct {
	content    []byte
	statements []parser.ImportStatement
}

// extractImports extracts import statements from the AST.
func (p *PythonParser) extractImports(root *sitter.Node, content []byte, metrics *parser.FileMetrics) {
	c := &importCollector{content: content}
	c.walk(root, false)

	metrics.ImportStatements = c.statements
	for _, statement := range c.statements {
		metrics.Imports = append(metrics.Imports, statement.Module)
	}
}

// walk collects the imports below node. They are deferred when importing the
// module doesn't run them.
func (c *importCollector) walk(node *sitter.Node, deferred bool) {
	switch node.Kind() {
	case "import_statement":
		c.addImport(node, deferred)
		return
	case "import_from_statement":
		c.addFromImport(node, deferred)
		return
	case "function_definition":
		deferred = true
	}

	var skipped *sitter.Node // The branch that doesn't run on import
	if node.Kind() == "if_statement" && c.skippedOnImport(node.ChildByFieldName("condition")) {
		skipped = node.ChildByFieldName("consequence")
	}
	for i := uint(0); i < node.NamedChildCount(); i++ {
		child := node.NamedChild(i)
		c.walk(child, deferred || (skipped != nil && child.Id() == skipped.Id()))
	}
}

// skippedOnImport reports whether an if condition is false while the module is
// being imported: TYPE_CHECKING, or the __main__ guard.
func (c *importCollector) skippedOnImport(condition *sitter.Node) bool {
	if condition == nil {
		return false
	}
	text := strings.NewReplacer(" ", "", "'", `"`).Replace(c.text(condition))
	switch strings.Trim(text, "()") {
	case "TYPE_CHECKING", "typing.TYPE_CHECKING", "t.TYPE_CHECKING", `__name__=="__main__"`:
		return true
	}
	return false
}

// addImport handles "import foo, bar.baz as b", one statement per module.
func (c *importCollector) addImport(node *sitter.Node, deferred bool) {
	for _, module := range c.names(node) {
		c.statements = append(c.statements, parser.ImportStatement{Module: module, Deferred: deferred})
	}
}

// addFromImport handles "from foo import bar, baz as b" and "from foo import *".
func (c *importCollector) addFromImport(node *sitter.Node, deferred bool) {
	module := node.ChildByFieldName("module_name")
	if module == nil {
		return
	}
	names := c.names(node)
	if len(names) == 0 {
		names = []string{"*"}
	}
	c.statements = append(c.statements, parser.ImportStatement{Module: c.text(module), Names: names, Deferred: deferred})
}

// names returns what an import statement lists after "import", without aliases.
func (c *importCollector) names(node *sitter.Node) []string {
	cursor := node.Walk()
	defer cursor.Close()

	var names []string
	for _, name := range node.ChildrenByFieldName("name", cursor) {
		if name.Kind() == "aliased_import" {
			if original := name.ChildByFieldName("name"); original != nil {
				name = *original
			}
		}
		names = append(names, c.text(&name))
	}
	return names
}

func (c *importCollector) text(node *sitter.Node) string {
	return string(c.content[node.StartByte():node.EndByte()])
}
