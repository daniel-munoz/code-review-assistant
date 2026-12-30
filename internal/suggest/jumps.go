package suggest

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// exits are the statements after which nothing else in the block runs.
var exits = kinds(`return_statement return_expression throw_statement throw_expression raise_statement`)

// leaves reports whether nothing after the statement runs, because it always
// returns or throws.
func leaves(node *sitter.Node) bool {
	endings := endingsOf(node)
	return exits[node.Kind()] || len(endings) > 0 && !slices.ContainsFunc(endings, func(n *sitter.Node) bool { return !leaves(n) })
}

// endingsOf returns the parts of a statement of which one always runs last: the
// last statement of a block, or the branches of an "if" with an else.
func endingsOf(node *sitter.Node) []*sitter.Node {
	var endings []*sitter.Node
	hasElse := false
	switch children := namedChildren(node); node.Kind() {
	case "block", "statement_list", "statement_block", "else_clause", "elif_clause":
		return children[max(len(children)-1, 0):]
	case "if_statement":
		others := childrenByField(node, "alternative")
		endings = append(childrenByField(node, "consequence"), others...)
		hasElse = len(others) > 0 && others[len(others)-1].Kind() != "elif_clause"
	case "if_expression":
		endings = children[1:] // Without the condition
		hasElse = len(endings) > 1
	}
	if !hasElse {
		return nil
	}
	return endings
}

// forbid marks the statements around the current node as unmovable.
func (r *reader) forbid() {
	for _, s := range r.open {
		s.unmovable = true
	}
}

// visitReturn counts a return for the statements that it leaves.
func (r *reader) visitReturn(node *sitter.Node) {
	r.visitChildren(node)
	values := namedChildren(node)
	labeled := node.ChildByFieldName("label") != nil
	if labeled {
		values = values[1:]
	}
	passesError := r.passesError(node)
	for _, s := range r.open {
		if labeled && s.closure != r.closures[len(r.closures)-1] || !labeled && s.function != r.function {
			continue
		}
		s.returns++
		if len(values) == 0 {
			s.bare++
		}
		if passesError {
			s.errors++
		}
	}
}

// passesError recognizes a return in "if err != nil { return nil, err }".
func (r *reader) passesError(node *sitter.Node) bool {
	values := childrenOfOnly(node, "expression_list")
	if !r.goErrors || len(values) == 0 || values[len(values)-1].Kind() == "nil" {
		return false
	}
	for _, value := range values[:len(values)-1] {
		if !r.isZero(value) {
			return false
		}
	}
	branch := enclosingBranch(node)
	return branch != nil && branch.ChildByFieldName("alternative") == nil && r.checksError(branch.ChildByFieldName("condition"))
}

func childrenOfOnly(node *sitter.Node, kind string) []*sitter.Node {
	children := namedChildren(node)
	if len(children) != 1 || children[0].Kind() != kind {
		return nil
	}
	return namedChildren(children[0])
}

// enclosingBranch returns the "if" whose block the statement is in.
func enclosingBranch(node *sitter.Node) *sitter.Node {
	parent := node.Parent()
	for parent != nil && (parent.Kind() == "statement_list" || parent.Kind() == "block") {
		parent = parent.Parent()
	}
	if parent == nil || parent.Kind() != "if_statement" {
		return nil
	}
	return parent
}

func (r *reader) checksError(condition *sitter.Node) bool {
	if condition == nil || condition.Kind() != "binary_expression" || !hasToken(condition, "!=") {
		return false
	}
	name := strings.ToLower(r.text(condition.ChildByFieldName("left")))
	return condition.ChildByFieldName("right").Kind() == "nil" && (strings.HasPrefix(name, "err") || strings.HasSuffix(name, "err"))
}

func (r *reader) isZero(value *sitter.Node) bool {
	switch r.text(value) {
	case "nil", "0", `""`, "false":
		return true
	}
	return value.Kind() == "composite_literal" && len(namedChildren(value.ChildByFieldName("body"))) == 0
}

func (r *reader) visitContinue(node *sitter.Node) {
	if len(namedChildren(node)) > 0 { // To a label
		r.forbid()
		return
	}
	for _, s := range r.open {
		if s.closure == r.closures[len(r.closures)-1] && r.loopsAround(s) {
			s.continues++
		}
	}
}

// loopsAround reports whether the innermost loop is around the statement, and
// not in it.
func (r *reader) loopsAround(s *statement) bool {
	return len(r.loops) > 0 && r.loops[len(r.loops)-1].from < s.from
}

func (r *reader) visitBreak(node *sitter.Node) {
	if len(namedChildren(node)) > 0 {
		r.forbid()
		return
	}
	for _, s := range r.open {
		if s.closure == r.closures[len(r.closures)-1] && s.target == r.target {
			s.unmovable = true
		}
	}
}

// visitDefer notes where a defer is. It runs when the function ends that has it.
func (r *reader) visitDefer(node *sitter.Node) {
	r.visitChildren(node)
	for _, s := range r.open {
		s.deferred = s.deferred || s.closure == r.closures[len(r.closures)-1]
	}
}
