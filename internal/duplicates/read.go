// Package duplicates finds code that appears in more than one place.
//
// It compares statements, not text. Read turns each statement of a file into a
// number for its structure, and notes which names it uses again. Find looks for
// the longest runs of statements, next to each other in a block, that have the
// same structure and use their names in the same way.
package duplicates

import (
	"bytes"
	"hash/maphash"
	"math/bits"
	"slices"
	"strings"
	"sync"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/daniel-munoz/code-review-assistant/internal/astquery"
)

// role is what a node of the syntax tree means for the comparison.
type role uint8

const (
	other   role = iota
	name         // Can differ between two copies
	literal      // Can differ too, with everything in it
	comment      // Left out
	header       // An import or package line: no statement, and copied everywhere
	block        // Its children are statements
	list         // A block that is no statement itself, only the inside of one
)

// roles holds the kinds of nodes, in all grammars, that aren't other. Every kind
// with "comment" in it is a comment, and with "identifier" a
// name, or several with dots between them.
var roles = map[string]role{}

func init() {
	for r, kinds := range map[role]string{
		literal: `interpreted_string_literal raw_string_literal rune_literal int_literal float_literal imaginary_literal
			string integer float number regex template_string
			string_literal multiline_string_literal character_literal number_literal
			decimal_integer_literal hex_integer_literal octal_integer_literal binary_integer_literal
			decimal_floating_point_literal hex_floating_point_literal`,
		header: `package_clause import_declaration import_statement import_from_statement future_import_statement
			package_header import package_declaration switch_label lambda_parameters`,
		list: `statement_list`,
		block: `source_file module block program statement_block class_body interface_body
			switch_case switch_default lambda_literal constructor_body enum_body_declarations switch_block_statement_group`,
	} {
		for _, kind := range strings.Fields(kinds) {
			roles[kind] = r
		}
	}
}

func roleOf(kind string) role {
	switch {
	case strings.Contains(kind, "comment"):
		return comment
	case strings.Contains(kind, "identifier"):
		return name
	}
	return roles[kind]
}

// grammarRoles has the roles by kind ID, which is much faster to get from a node
// than its kind.
type grammarRoles []role

var knownRoles sync.Map // grammarRoles by *sitter.Language

func rolesFor(grammar *sitter.Language) grammarRoles {
	if known, ok := knownRoles.Load(grammar); ok {
		return known.(grammarRoles)
	}
	table := make(grammarRoles, grammar.NodeKindCount())
	for id := range table {
		if kind := uint16(id); grammar.NodeKindIsNamed(kind) {
			table[id] = roleOf(grammar.NodeKindForId(kind))
		}
	}
	knownRoles.Store(grammar, table)
	return table
}

func (g grammarRoles) of(node *sitter.Node) role {
	if id := int(node.KindId()); id < len(g) {
		return g[id]
	}
	return other // Such as a syntax error
}

// Code is what Find needs to know about a file.
type Code struct {
	blocks [][]statement
	names  []int  // For each name, the index of the last one before it that is the same, or -1
	lines  []bool // By line: whether it has code
}

// statement is a statement, or a declaration outside functions.
type statement struct {
	shape     uint64 // Equal if only names, strings and numbers differ
	exact     uint64 // Equal if nothing differs
	line, end int
	tokens    int
	names     span
}

// span is a part of Code.names, without the one at to.
type span struct{ from, to int }

// token is a leaf of the syntax tree.
type token struct {
	shape, exact uint64
	line, end    int
}

// reader collects the tokens and statements of a file.
type reader struct {
	Code
	roles   grammarRoles
	content []byte
	tokens  []token
	last    map[uint64]int // The last index in names of each name
}

// The hashes are only compared within one run of the program.
var seed = maphash.MakeSeed()

var (
	anyName    = maphash.String(seed, "\x00name")
	anyLiteral = maphash.String(seed, "\x00literal")
)

// Read parses the content of the file at path.
func Read(language, path string, content []byte) (*Code, error) {
	file, err := astquery.Parse(language, path, content)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	r := &reader{roles: rolesFor(file.Grammar()), content: content, last: map[uint64]int{}}
	lines := bytes.Count(content, []byte("\n")) + 1
	r.lines = make([]bool, lines+1) // There is no line 0
	root := file.Root()
	cursor := root.Walk()
	defer cursor.Close()
	r.visit(cursor, root)
	r.markLines()
	return &r.Code, nil
}

// visit reads the node that the cursor is at.
func (r *reader) visit(cursor *sitter.TreeCursor, node *sitter.Node) {
	role := r.roles.of(node)
	if role == name && node.ChildCount() > 0 {
		role = other
	}
	switch role {
	case comment:
	case literal:
		r.add(node, anyLiteral, r.hash(node))
	case name:
		r.addName(node)
	default:
		if !cursor.GotoFirstChild() {
			if text := r.hash(node); node.EndByte() > node.StartByte() {
				r.add(node, text, text)
			}
			return
		}
		r.visitChildren(cursor, role)
		cursor.GotoParent()
	}
}

// visitChildren reads the children of a node with the role, starting at the one
// that the cursor is at.
func (r *reader) visitChildren(cursor *sitter.TreeCursor, role role) {
	if role == block || role == list {
		r.visitBlock(cursor)
		return
	}
	for more := true; more; more = cursor.GotoNextSibling() {
		r.visit(cursor, cursor.Node())
	}
}

// addName adds a name, and where it was last used.
func (r *reader) addName(node *sitter.Node) {
	text := r.hash(node)
	r.add(node, anyName, text)
	before, ok := r.last[text]
	if !ok {
		before = -1
	}
	r.last[text] = len(r.names)
	r.names = append(r.names, before)
}

// visitBlock reads the children of a block, starting at the one that the cursor
// is at. A header or a syntax error splits it in two.
func (r *reader) visitBlock(cursor *sitter.TreeCursor) {
	var statements []statement
	split := func() {
		if len(statements) > 0 {
			r.blocks = append(r.blocks, statements)
		}
		statements = nil
	}
	for more := true; more; more = cursor.GotoNextSibling() {
		node := cursor.Node()
		firstToken := len(r.tokens)
		names := span{from: len(r.names)}
		r.visit(cursor, node)
		tokens, role := r.tokens[firstToken:], r.roles.of(node)
		names.to = len(r.names)
		switch {
		case !node.IsNamed() || len(tokens) == 0 || role == list:
		case isDocstring(node, tokens):
			r.tokens = r.tokens[:firstToken] // A docstring, which is a comment
		case role == header || node.HasError() || cursor.FieldName() == "value":
			split()
		default:
			statements = append(statements, newStatement(tokens, names))
		}
	}
	split()
}

func isDocstring(node *sitter.Node, tokens []token) bool {
	return node.Kind() == "expression_statement" && len(tokens) == 1 && tokens[0].shape == anyLiteral
}

func newStatement(tokens []token, names span) statement {
	s := statement{names: names, tokens: len(tokens), line: tokens[0].line, end: tokens[len(tokens)-1].end}
	for _, t := range tokens {
		s.shape, s.exact = mix(s.shape, t.shape), mix(s.exact, t.exact)
	}
	return s
}

// mix adds a hash to that of a list. The numbers are those of FxHash.
func mix(list, next uint64) uint64 {
	const rotation, factor = 5, 0x517cc1b727220a95
	return (bits.RotateLeft64(list, rotation) ^ next) * factor
}

func (r *reader) hash(node *sitter.Node) uint64 {
	return maphash.Bytes(seed, r.content[node.StartByte():node.EndByte()])
}

func (r *reader) add(node *sitter.Node, shape, exact uint64) {
	r.tokens = append(r.tokens, token{shape: shape, exact: exact, line: int(node.StartPosition().Row) + 1, end: int(node.EndPosition().Row) + 1})
}

// markLines notes which lines have a token. Blank lines in a string have none.
func (r *reader) markLines() {
	content := bytes.Split(r.content, []byte("\n"))
	for _, t := range r.tokens {
		for line := t.line; line <= t.end && line <= len(content); line++ {
			r.lines[line] = r.lines[line] || len(bytes.TrimSpace(content[line-1])) > 0
		}
	}
}

// LinesBetween returns the lines from first to last that have code.
func (c *Code) LinesBetween(first, last int) []int {
	var lines []int
	for line := max(first, 0); line <= last && line < len(c.lines); line++ {
		if c.lines[line] {
			lines = append(lines, line)
		}
	}
	return slices.Clip(lines)
}
