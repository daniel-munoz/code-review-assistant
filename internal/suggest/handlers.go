package suggest

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// visitName reads a variable. In Kotlin, "break" and "continue" look the same.
func (r *reader) visitName(node *sitter.Node) {
	name := r.text(node)
	if r.language == "kotlin" && name == "break" {
		r.visitBreak(node)
		return
	}
	if r.language == "kotlin" && name == "continue" {
		r.visitContinue(node)
		return
	}
	r.read(name)
}

// visitString reads the variables in "$name", which Kotlin's grammar takes for
// text.
func (r *reader) visitString(node *sitter.Node) {
	afterDollar := false
	for i := uint(0); i < node.ChildCount(); i++ {
		child := node.Child(i)
		if child.Kind() != "string_content" {
			r.visit(child)
			continue
		}
		content := r.text(child)
		if afterDollar {
			r.read(content[:len(content)-len(strings.TrimLeft(content, nameCharacters))])
		}
		afterDollar = content == "$"
	}
}

const nameCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"

func (r *reader) visitNavigation(node *sitter.Node) {
	r.visit(node.NamedChild(0)) // What follows are members
}

func (r *reader) visitValueArgument(node *sitter.Node) {
	children := namedChildren(node)
	if len(children) > 1 && hasToken(node, "=") {
		children = children[1:] // Without the name of the parameter
	}
	r.visitAll(children)
}

// visitKeyedElement reads "name: value" in a Go literal. The name is a variable
// only in a map.
func (r *reader) visitKeyedElement(node *sitter.Node) {
	key := node.ChildByFieldName("key")
	literal := node.Parent().Parent()
	isField := key != nil && key.NamedChildCount() == 1 && key.NamedChild(0).Kind() == "identifier" &&
		!(literal.Kind() == "composite_literal" && strings.HasSuffix(literal.ChildByFieldName("type").Kind(), "map_type"))
	if !isField {
		r.visit(key)
	}
	r.visit(node.ChildByFieldName("value"))
}

func (r *reader) visitCall(node *sitter.Node) {
	if function := node.ChildByFieldName("function"); function != nil && function.Kind() == "super" {
		r.forbid() // Only a constructor can call it
	}
	r.visitChildren(node)
}

func (r *reader) visitUnmovable(node *sitter.Node) {
	r.forbid()
	r.visitChildren(node)
}

// visitType reads a type that the function declares. A class of Python or
// JavaScript is a value like any other.
func (r *reader) visitType(node *sitter.Node) {
	r.forbid()
	name := node.ChildByFieldName("name")
	for i := uint(0); i < node.ChildCount(); i++ {
		if child := node.Child(i); name == nil || child.Id() != name.Id() {
			r.visit(child)
		}
	}
	if name == nil {
		return
	}
	if b := r.declare(r.text(name), false); b != nil {
		b.fixed = !r.hoists()
	}
}

func (r *reader) visitTypeName(node *sitter.Node) {
	if b := r.resolve(r.text(node)); b != nil && b.fixed {
		r.use(b, use{})
	}
}

func (r *reader) visitUnfit(*sitter.Node) { r.unfit = true }

// visitBranches reads an "if" or "try". Go can declare variables in front of the
// condition.
func (r *reader) visitBranches(node *sitter.Node) {
	outer := r.place
	if hasToken(node, "finally_clause") { // It runs after all the other code in here
		r.place = place{}
	}
	choice := r.choice
	if node.Kind() != "elif_clause" {
		r.choice = len(r.branches)
		r.branches = append(r.branches, nil)
	}
	r.inScope(false, func() { r.visitParts(node) })
	r.place, r.choice = outer, choice
}

// visitKotlinBranches reads an "if", "when" or "try", which can be a statement
// or a value. As a value, each branch ends with one.
func (r *reader) visitKotlinBranches(node *sitter.Node) {
	outer := r.place
	if !isStatement(node) {
		r.place = place{value: true}
	} else if hasToken(node, "finally_block") {
		r.place = place{value: r.place.value}
	}
	choice := r.choice
	r.choice = len(r.branches)
	r.branches = append(r.branches, nil)
	r.inScope(false, func() {
		for i := uint(0); i < node.ChildCount(); i++ {
			child := node.Child(i)
			if node.FieldNameForChild(uint32(i)) == "condition" || child.Kind() == "when_subject" {
				r.visit(child)
			} else if branch := r.guarded(func() { r.visit(child) }); node.Kind() == "if_expression" {
				r.addBranch(branch)
			}
		}
	})
	r.place, r.choice = outer, choice
}

// isStatement reports whether nothing uses the value of a Kotlin expression,
// apart from the block that it is in.
func isStatement(node *sitter.Node) bool {
	switch node.Parent().Kind() {
	case "block", "lambda_literal", "when_entry", "if_expression", "catch_block", "finally_block":
		return true
	}
	return false
}

// visitBinary reads both sides of an operator. The right one of && and || may
// not run.
func (r *reader) visitBinary(node *sitter.Node) {
	if !hasToken(node, "&&", "||", "??", "?:", "and", "or") {
		r.visitChildren(node)
		return
	}
	for i := uint(0); i < node.ChildCount(); i++ {
		if node.FieldNameForChild(uint32(i)) == "right" {
			r.guarded(func() { r.visit(node.Child(i)) })
		} else {
			r.visit(node.Child(i))
		}
	}
}

func (r *reader) visitTernary(node *sitter.Node) { r.guarded(func() { r.visitChildren(node) }) }

// visitDeclaration reads the value before the names, like the program does.
func (r *reader) visitDeclaration(node *sitter.Node) {
	names := append(childrenByField(node, "name"), childrenByField(node, "left")...)
	values := append(childrenByField(node, "value"), childrenByField(node, "right")...)
	if node.Kind() == "property_declaration" {
		names, values = splitProperty(node)
	}
	r.visitAll(values)
	for _, name := range names {
		r.declareAll(name, len(values) == 0)
	}
}

func splitProperty(node *sitter.Node) (names, values []*sitter.Node) {
	for _, child := range namedChildren(node) {
		if strings.HasSuffix(child.Kind(), "variable_declaration") {
			names = append(names, child)
		} else {
			values = append(values, child)
		}
	}
	return names, values
}

// visitVariables reads JavaScript's "var", or a name that Kotlin declares, such
// as in "for (x in list)".
func (r *reader) visitVariables(node *sitter.Node) {
	if r.language == "kotlin" {
		r.declareTarget(node)
		return
	}
	r.hoisted = true
	r.visitChildren(node)
	r.hoisted = false
}

func (r *reader) visitDeclaredParameter(node *sitter.Node) {
	r.visitAll(childrenByField(node, "value"))
	names := append(childrenByField(node, "name"), childrenByField(node, "pattern")...)
	if node.Kind() == "parameter" {
		names = namedChildren(node)[:1]
	}
	for _, name := range names {
		r.declareTarget(name)
	}
}

// visitSpreadParameter reads Java's "String... names".
func (r *reader) visitSpreadParameter(node *sitter.Node) {
	for _, child := range namedChildren(node) {
		r.declareTarget(child.ChildByFieldName("name"))
	}
}

func (r *reader) declareTarget(node *sitter.Node) { r.declareAll(node, false) }

func (r *reader) declareAll(node *sitter.Node, unset bool) {
	r.eachTarget(node, func(name string) { r.declare(name, unset) })
}

// eachTarget calls set with each variable in the target of an assignment, and
// reads the rest, such as the index in "list[i] = 1".
func (r *reader) eachTarget(node *sitter.Node, set func(string)) {
	if node == nil {
		return
	}
	switch kind := node.Kind(); {
	case kind == "identifier" || kind == "shorthand_property_identifier_pattern":
		set(r.text(node))
	case kind == "pair_pattern":
		r.eachTarget(node.ChildByFieldName("value"), set)
	case kind == "assignment_pattern" || kind == "object_assignment_pattern":
		r.visit(node.ChildByFieldName("right"))
		r.eachTarget(node.ChildByFieldName("left"), set)
	case kind == "variable_declaration":
		r.eachTarget(namedChildren(node)[0], set) // Without its type
	case strings.HasSuffix(kind, "pattern"), kind == "pattern_list", kind == "expression_list", kind == "parenthesized_expression",
		kind == "multi_variable_declaration", kind == "as_pattern_target":
		for _, child := range namedChildren(node) {
			r.eachTarget(child, set)
		}
	default:
		r.visit(node)
	}
}

// visitAssignment reads "a = b", or "a += b", which needs the old value.
func (r *reader) visitAssignment(node *sitter.Node) {
	target := node.ChildByFieldName("left")
	if target == nil {
		target = node.ChildByFieldName("name")
	}
	values := append(childrenByField(node, "right"), childrenByField(node, "value")...)
	switch {
	case hasToken(node, ":=") && r.language == "go":
		r.visitAll(values)
		r.declareTarget(target)
	case len(values) == 0: // "x: int" in Python
		r.declareAll(target, true)
	case node.Kind() == "range_clause": // The list can be empty
		r.visitAll(values)
		r.guarded(func() { r.eachTarget(target, r.assign) })
	default:
		if !hasToken(node, "=", ":=") {
			r.visit(target)
		}
		r.visitAll(values)
		if r.constructor && target.Kind() != "identifier" {
			r.forbid() // It may be a final field, which only a constructor can set
		}
		r.eachTarget(target, r.assign)
	}
}

func (r *reader) visitIncrement(node *sitter.Node) {
	r.visitChildren(node)
	if operand := node.NamedChild(0); hasToken(node, "++", "--") && operand.Kind() == "identifier" {
		r.assign(r.text(operand))
	}
}

// visitForIn reads "for (const x of list)", or Python's comprehension.
func (r *reader) visitForIn(node *sitter.Node) {
	r.visit(node.ChildByFieldName("right"))
	r.guarded(func() {
		if left := node.ChildByFieldName("left"); node.ChildByFieldName("kind") != nil {
			r.declareTarget(left)
		} else {
			r.eachTarget(left, r.assign)
		}
		r.visit(node.ChildByFieldName("body"))
	})
}

func (r *reader) visitForClause(node *sitter.Node) {
	r.visit(node.ChildByFieldName("right"))
	r.eachTarget(node.ChildByFieldName("left"), func(name string) {
		b := &binding{name: name, closure: r.closures[len(r.closures)-1]}
		r.scopes[len(r.scopes)-1].names[name] = b
		r.bindings = append(r.bindings, b)
		r.use(b, use{write: true})
	})
}

func (r *reader) visitForEach(node *sitter.Node) {
	r.visit(node.ChildByFieldName("value"))
	r.guarded(func() {
		r.declareTarget(node.ChildByFieldName("name"))
		r.visit(node.ChildByFieldName("body"))
	})
}

// visitFor reads the loop that Python, Kotlin, Go, Java and JavaScript all call
// for_statement.
func (r *reader) visitFor(node *sitter.Node) {
	switch r.language {
	case "python":
		r.visit(node.ChildByFieldName("right"))
		r.guarded(func() {
			r.eachTarget(node.ChildByFieldName("left"), r.assign)
			r.visit(node.ChildByFieldName("body"))
		})
	case "kotlin":
		children := namedChildren(node)
		if children[0].Kind() == "label" {
			children = children[1:]
		}
		variable, rest := children[0], children[1:] // The list and the body
		r.visit(rest[0])
		r.guarded(func() {
			r.declareTarget(variable)
			r.visitAll(rest[1:])
		})
	default:
		r.visitParts(node)
	}
}

func (r *reader) visitCasePattern(node *sitter.Node) {
	for _, child := range namedChildren(node) {
		if name := childrenOfOnly(node, "dotted_name"); len(name) == 1 {
			r.assign(r.text(name[0]))
		} else if child.Kind() == "splat_pattern" {
			r.declareTarget(child)
		} else {
			r.visit(child)
		}
	}
}

func (r *reader) visitInstanceof(node *sitter.Node) {
	r.visit(node.ChildByFieldName("left"))
	r.declareTarget(node.ChildByFieldName("name"))
	r.visit(node.ChildByFieldName("pattern"))
}

// visitTypePattern reads "String s" in a Java pattern. The type comes first.
func (r *reader) visitTypePattern(node *sitter.Node) {
	children := namedChildren(node)
	if name := children[len(children)-1]; len(children) > 1 && name.Kind() == "identifier" {
		r.declareTarget(name)
	}
}

// visitRule reads "case A a -> code" in Java.
func (r *reader) visitRule(node *sitter.Node) {
	r.guarded(func() { r.inScope(false, func() { r.visitChildren(node) }) })
}

// visitCatch reads the handler of an exception in JavaScript or Java.
func (r *reader) visitCatch(node *sitter.Node) {
	r.inScope(false, func() {
		r.declareTarget(node.ChildByFieldName("parameter"))
		r.visitParts(node)
	})
}

func (r *reader) visitKotlinCatch(node *sitter.Node) {
	r.inScope(false, func() {
		children := namedChildren(node)
		r.declareTarget(children[0])
		r.visitAll(children[1:])
	})
}

// visitComprehension reads what comes after "for" first, because it declares
// the names in front of it.
func (r *reader) visitComprehension(node *sitter.Node) {
	r.guarded(func() {
		r.inScope(false, func() {
			for _, child := range namedChildren(node) {
				if strings.HasSuffix(child.Kind(), "_clause") {
					r.visit(child)
				}
			}
			r.visit(node.ChildByFieldName("body"))
		})
	})
}

func (r *reader) visitImport(node *sitter.Node) {
	for _, name := range childrenByField(node, "name") {
		if alias := name.ChildByFieldName("alias"); alias != nil {
			name = alias
		} else if name.NamedChildCount() > 0 {
			name = name.NamedChild(0)
		}
		r.declare(r.text(name), false)
	}
}
