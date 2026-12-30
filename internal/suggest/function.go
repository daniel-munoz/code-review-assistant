package suggest

import (
	"bytes"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/astquery"
)

// Source is a parsed file.
type Source struct {
	language string
	content  []byte
	lines    [][]byte
	file     *astquery.File
}

// Parse parses the content of the file at path. Close the result after use.
func Parse(language, path string, content []byte) (*Source, error) {
	file, err := astquery.Parse(language, path, content)
	if err != nil {
		return nil, err
	}
	return &Source{language: language, content: content, lines: bytes.Split(content, []byte("\n")), file: file}, nil
}

// Close frees the syntax tree.
func (s *Source) Close() { s.file.Close() }

// Function says which function a hint is for, and its size.
type Function struct {
	Name          string // As it is shown
	Line, EndLine int
	Complexity    int
	Parameters    int
}

func (f Function) lines() int { return f.EndLine - f.Line + 1 }

// find returns the syntax tree of the function, or nil if it isn't in the file
// or has syntax errors.
func (s *Source) find(line, end int) *sitter.Node {
	node := findFunction(s.file.Root(), line, end)
	if node == nil || node.HasError() {
		return nil
	}
	return node
}

// outermost returns the function around all others that the node is in, or the
// node itself. The variables of all of them can be in the code.
func (s *Source) outermost(node *sitter.Node) *sitter.Node {
	found := node
	for parent := node.Parent(); parent != nil; parent = parent.Parent() {
		if isFunction(parent.Kind()) && !parent.HasError() {
			found = parent
		}
	}
	return found
}

func findFunction(node *sitter.Node, line, end int) *sitter.Node {
	if isFunction(node.Kind()) && firstLine(node) == line && lastLine(node) == end {
		return node
	}
	for _, child := range namedChildren(node) {
		if firstLine(child) > line || lastLine(child) < end {
			continue
		}
		if found := findFunction(child, line, end); found != nil {
			return found
		}
	}
	return nil
}

func isFunction(kind string) bool { return closures[kind] }

func firstLine(node *sitter.Node) int { return int(node.StartPosition().Row) + 1 }

func lastLine(node *sitter.Node) int { return int(node.EndPosition().Row) + 1 }

// namedChildren returns the children that are more than a token, without the
// comments.
func namedChildren(node *sitter.Node) []*sitter.Node {
	var children []*sitter.Node
	for i := uint(0); i < node.NamedChildCount(); i++ {
		if child := node.NamedChild(i); !child.IsExtra() {
			children = append(children, child)
		}
	}
	return children
}

// childrenByField returns the children with the name, such as the two names in
// "a, b int".
func childrenByField(node *sitter.Node, field string) []*sitter.Node {
	var children []*sitter.Node
	for i := uint(0); i < node.ChildCount(); i++ {
		if node.FieldNameForChild(uint32(i)) == field && node.Child(i).IsNamed() {
			children = append(children, node.Child(i))
		}
	}
	return children
}

// hasToken reports whether one of the node's own children is the token.
func hasToken(node *sitter.Node, tokens ...string) bool {
	for i := uint(0); i < node.ChildCount(); i++ {
		for _, token := range tokens {
			if node.Child(i).Kind() == token {
				return true
			}
		}
	}
	return false
}

func text(node *sitter.Node, content []byte) string { return node.Utf8Text(content) }
