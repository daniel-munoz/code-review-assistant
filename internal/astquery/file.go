package astquery

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// File is a parsed source file.
type File struct {
	grammar *grammar
	content []byte
	tree    *sitter.Tree
}

// Parse parses the content of the file at path. Close the result after use.
func Parse(language, path string, content []byte) (*File, error) {
	g, err := grammarFor(language, path)
	if err != nil {
		return nil, err
	}
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(g.load()); err != nil {
		return nil, fmt.Errorf("failed to load the %s grammar: %w", language, err)
	}
	return &File{grammar: g, content: content, tree: parser.Parse(content, nil)}, nil
}

// Close frees the syntax tree.
func (f *File) Close() { f.tree.Close() }

// Root returns the top of the syntax tree, which is gone after Close.
func (f *File) Root() *sitter.Node { return f.tree.RootNode() }

// Grammar returns the grammar that parsed the file. It is the same one for every
// file that has it.
func (f *File) Grammar() *sitter.Language { return f.grammar.load() }

// WriteTree writes the syntax tree the way a query spells it, with the line and
// column of each node.
func (f *File) WriteTree(w io.Writer) error {
	out := bufio.NewWriter(w)
	f.writeNode(out, f.tree.RootNode(), "", 0)
	return out.Flush()
}

func (f *File) writeNode(out *bufio.Writer, node *sitter.Node, field string, depth int) {
	start := node.StartPosition()
	position := fmt.Sprintf("%d:%d", start.Row+1, start.Column+1)
	fmt.Fprintf(out, "%-*s %s", positionWidth, position, strings.Repeat("  ", depth))
	if field != "" {
		fmt.Fprintf(out, "%s: ", field)
	}
	fmt.Fprintln(out, f.label(node))

	for i := uint(0); i < node.ChildCount(); i++ {
		child, childField := node.Child(i), node.FieldNameForChild(uint32(i))
		if child.IsNamed() || child.IsMissing() || childField != "" || !isPunctuation(child.Kind()) {
			f.writeNode(out, child, childField, depth+1)
		}
	}
}

// positionWidth fits "line:column" up to line 99.
const positionWidth = 4

// label returns a node as a query would match it, and the text of a node
// without children.
func (f *File) label(node *sitter.Node) string {
	label := fmt.Sprintf("(%s)", node.Kind())
	switch {
	case node.IsMissing():
		label = fmt.Sprintf("(MISSING %q)", node.Kind())
	case !node.IsNamed():
		label = fmt.Sprintf("%q", node.Kind())
	case node.ChildCount() == 0:
		label += fmt.Sprintf(" %q", node.Utf8Text(f.content))
	}
	return label
}

// isPunctuation reports whether a token only separates or groups code.
func isPunctuation(token string) bool {
	return strings.Trim(token, "()[]{},;:.\n") == ""
}
