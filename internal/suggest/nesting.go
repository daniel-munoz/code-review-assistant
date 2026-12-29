package suggest

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// nested are the nodes that add a level, by language. They are those that the
// detector of deep nesting in each language counts.
var nested = map[string]map[string]bool{
	"go":     kinds(`if_statement for_statement expression_switch_statement type_switch_statement select_statement`),
	"python": kinds(`if_statement for_statement while_statement try_statement with_statement match_statement`),
	"javascript": kinds(`if_statement for_statement for_in_statement while_statement do_statement try_statement with_statement
		switch_statement`),
	"kotlin": kinds(`if_expression for_statement while_statement do_while_statement try_expression when_expression`),
	"java": kinds(`if_statement for_statement enhanced_for_statement while_statement do_statement try_statement
		try_with_resources_statement switch_expression`),
}

var loops = kinds(`for_statement for_in_statement enhanced_for_statement while_statement do_statement do_while_statement`)

// guard is an "if" that can end the function or the round of the loop when its
// condition is false, in place of having the rest of the code in it.
type guard struct {
	node *sitter.Node
	jump string // "return" or "continue"
}

// nesting finds out how deep a function is without some of its levels.
type nesting struct {
	language string
	flat     map[uintptr]bool // The IDs of the guards
}

func (n nesting) depth(node *sitter.Node) int {
	deepest := 0
	for i := uint(0); i < node.ChildCount(); i++ {
		if n.language == "go" && node.FieldNameForChild(uint32(i)) == "alternative" {
			continue // The Go detector leaves out what is after an else
		}
		deepest = max(deepest, n.depth(node.Child(i)))
	}
	if nested[n.language][node.Kind()] && !n.flat[node.Id()] {
		deepest++
	}
	return deepest
}

// guards chooses the conditions to invert until the function is within the
// limit. It also returns the depths before and after.
func (s *Source) guards(f Function, limit int) (chosen []guard, before, after int) {
	node := s.find(f.Line, f.EndLine)
	if node == nil {
		return nil, 0, 0
	}
	n := nesting{language: s.language, flat: map[uintptr]bool{}}
	before = n.depth(node)
	after = before
	for _, g := range guardsIn(node, nil) {
		if after <= limit {
			break
		}
		n.flat[g.node.Id()] = true
		if depth := n.depth(node); depth < after {
			chosen, after = append(chosen, g), depth
		} else {
			delete(n.flat, g.node.Id())
		}
	}
	return chosen, before, after
}

// guardsIn adds the possible guards in the node, the outer ones first. It has
// none for a Kotlin lambda, whose last statement can be its value: statementsOf
// finds no block in it.
func guardsIn(node *sitter.Node, found []guard) []guard {
	kind := node.Kind()
	switch {
	case closures[kind]:
		found = guardsAtEnd(statementsOf(node), "return", found)
	case loops[kind]:
		found = guardsAtEnd(statementsOf(node), "continue", found)
	}
	for _, child := range namedChildren(node) {
		found = guardsIn(child, found)
	}
	return found
}

// guardsAtEnd adds the "if" that ends the statements, and the one that ends its
// block, and so on. A return can follow it, which then goes into the guard.
func guardsAtEnd(statements []*sitter.Node, jump string, found []guard) []guard {
	last := len(statements) - 1
	if last > 0 && isReturn(statements[last]) && firstLine(statements[last]) == lastLine(statements[last]) {
		last, jump = last-1, "return"
	}
	if last < 0 {
		return found
	}
	block := onlyBlock(statements[last])
	if block == nil {
		return found
	}
	found = append(found, guard{node: statements[last], jump: jump})
	return guardsAtEnd(statementsOf(block), jump, found)
}

func isReturn(node *sitter.Node) bool {
	return node.Kind() == "return_statement" || node.Kind() == "return_expression"
}

// onlyBlock returns the block of an "if" that has no else, and nil for all other
// nodes.
func onlyBlock(node *sitter.Node) *sitter.Node {
	var block *sitter.Node
	switch node.Kind() {
	case "if_statement":
		if node.ChildByFieldName("alternative") == nil {
			block = node.ChildByFieldName("consequence")
		}
	case "if_expression":
		if branches := namedChildren(node)[1:]; len(branches) == 1 { // After the condition
			block = branches[0]
		}
	}
	if block == nil || !blocks[block.Kind()] {
		return nil
	}
	return block
}

// statementsOf returns the statements in the block of a function or loop, or in
// a block itself.
func statementsOf(node *sitter.Node) []*sitter.Node {
	children := namedChildren(node)
	for !blocks[node.Kind()] {
		if len(children) == 0 {
			return nil
		}
		node = children[len(children)-1]
		children = namedChildren(node)
		if body := node.Kind(); !blocks[body] && body != "function_body" {
			children = nil
			break
		}
	}
	if len(children) == 1 && children[0].Kind() == "statement_list" {
		return namedChildren(children[0])
	}
	return children
}
