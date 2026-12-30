package suggest

import (
	"math"
	"slices"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// code is what the search for lines to extract needs to know about a function.
type code struct {
	blocks   []*block
	bindings []*binding
	branches [][]*span // Those of each "if", of which only one runs
	unfit    bool      // Something in it, such as "global" in Python, that this package can't follow
}

// block is a list of statements.
type block struct {
	statements []*statement
	loops      []*span // Those around it, the outermost first
	place      place
}

// isIn reports whether the block is in the node.
func (b *block) isIn(node *sitter.Node) bool {
	if len(b.statements) == 0 {
		return false
	}
	first := b.statements[0].node
	return first.StartByte() >= node.StartByte() && first.EndByte() <= node.EndByte()
}

// place says what follows a block or statement.
type place struct {
	last  bool // Nothing: the function or lambda ends
	next  bool // The next round of the loop
	value bool // The last statement is the value of the block, as in Kotlin's lambdas
}

// statement is a statement with everything in it.
type statement struct {
	span
	node       *sitter.Node
	complexity int
	returns    int // Those that leave the function around the statement
	bare       int // The ones of them without a value
	errors     int // The ones of them that only pass on a Go error
	continues  int // Those for a loop around the statement
	leaves     bool
	unmovable  bool // Has a jump or other code that only works where it is
	deferred   bool // Has a Go defer, which runs at the end of the function

	closure, function, target int // Where it is, to tell which jumps leave it
}

// reader walks through the syntax tree of a function in the order in which the
// code runs, as far as that is possible for a list.
type reader struct {
	code
	language string
	content  []byte
	clock    int
	scopes   []scope
	guards   []*span
	loops    []*span
	open     []*statement // The ones around the current node
	closures []int        // The IDs of the functions and lambdas around it
	place    place
	hoisted  bool // In a JavaScript "var", which belongs to the function

	nextClosure int
	function    int // The function that a return leaves. In Kotlin that isn't a lambda.
	target      int // How many loops and switches there are around the node
	choice      int // The index in branches of the "if" around the node
	goErrors    bool
	constructor bool
}

func (s *Source) read(function *sitter.Node) *code {
	r := &reader{language: s.language, content: s.content, guards: []*span{{from: -1, to: math.MaxInt}}, closures: []int{0}}
	r.constructor = function.Kind() == "constructor_declaration"
	r.inScope(true, func() { r.readClosure(function) })
	return &r.code
}

func (r *reader) tick() int { r.clock++; return r.clock }

func (r *reader) text(node *sitter.Node) string { return text(node, r.content) }

// visit reads a node with everything in it.
func (r *reader) visit(node *sitter.Node) {
	if node == nil || node.IsExtra() {
		return
	}
	kind := node.Kind()
	if n := r.complexity(node, kind); n > 0 {
		for _, s := range r.open {
			s.complexity += n
		}
	}
	switch {
	case closures[kind]:
		r.visitClosure(node)
	case blocks[kind]:
		r.visitBlock(node)
	case handlers[kind] != nil:
		handlers[kind](r, node)
	case ignored[kind]:
	default:
		r.visitChildren(node)
	}
}

func (r *reader) visitChildren(node *sitter.Node) {
	for i := uint(0); i < node.ChildCount(); i++ {
		r.visit(node.Child(i))
	}
}

func (r *reader) visitAll(nodes []*sitter.Node) {
	for _, node := range nodes {
		r.visit(node)
	}
}

// guarded marks the code that visit reads as code that may not run.
func (r *reader) guarded(visit func()) *span {
	guard := &span{from: r.tick()}
	r.guards = append(r.guards, guard)
	visit()
	r.guards = r.guards[:len(r.guards)-1]
	guard.to = r.tick()
	return guard
}

// visitClosure reads a function or lambda inside the function.
func (r *reader) visitClosure(node *sitter.Node) {
	r.declareFunction(node)
	r.nextClosure++
	outer := *r
	r.closures = append(r.closures, r.nextClosure)
	if node.Kind() != "lambda_literal" { // Return in a Kotlin lambda leaves the function around it
		r.function = r.nextClosure
	}
	r.loops, r.target = nil, 0
	r.constructor = r.constructor || node.Kind() == "constructor_declaration"
	r.guarded(func() { r.inScope(true, func() { r.readClosure(node) }) })
	r.closures, r.function, r.loops, r.target = outer.closures, outer.function, outer.loops, outer.target
	r.place, r.goErrors, r.constructor = outer.place, outer.goErrors, outer.constructor
}

func (r *reader) readClosure(node *sitter.Node) {
	r.place = place{last: true, value: node.Kind() == "lambda_literal"}
	r.readReceiver(node)
	r.readResult(node)
	if node.Kind() == "lambda_literal" {
		r.readKotlinLambda(node)
		return
	}
	for i := uint(0); i < node.ChildCount(); i++ {
		switch child, field := node.Child(i), node.FieldNameForChild(uint32(i)); {
		case field == "name" || field == "receiver" || field == "result" || field == "return_type":
		case field == "parameters" || field == "parameter":
			r.visitParameters(child)
		default:
			r.visit(child)
		}
	}
}

func (r *reader) readReceiver(node *sitter.Node) {
	receiver := node.ChildByFieldName("receiver")
	if receiver == nil {
		return
	}
	for _, parameter := range namedChildren(receiver) {
		for _, name := range childrenByField(parameter, "name") {
			if b := r.declare(r.text(name), false); b != nil {
				b.receiver = true
			}
		}
	}
}

// readResult notes what a Go function returns.
func (r *reader) readResult(node *sitter.Node) {
	r.goErrors = false
	result := node.ChildByFieldName("result")
	if result == nil {
		return
	}
	if result.Kind() != "parameter_list" {
		r.goErrors = r.text(result) == "error"
		return
	}
	results := namedChildren(result)
	if len(results) == 0 {
		return
	}
	last := results[len(results)-1].ChildByFieldName("type")
	r.goErrors = last != nil && r.text(last) == "error"
	for _, parameter := range results {
		for _, name := range childrenByField(parameter, "name") {
			if b := r.declare(r.text(name), false); b != nil {
				b.result = true
			}
		}
	}
}

// visitParameters declares the parameters. A lambda with one can have just its
// name there.
func (r *reader) visitParameters(node *sitter.Node) {
	if node.Kind() == "identifier" {
		r.declare(r.text(node), false)
		return
	}
	for _, child := range namedChildren(node) {
		if child.Kind() == "identifier" {
			if b := r.declare(r.text(child), false); b != nil && (b.name == "self" || b.name == "cls") {
				b.receiver = true
			}
		} else {
			r.visitParameter(child)
		}
	}
}

func (r *reader) visitParameter(node *sitter.Node) {
	switch node.Kind() {
	case "typed_parameter", "list_splat_pattern", "dictionary_splat_pattern":
		if children := namedChildren(node); len(children) > 0 {
			r.declareTarget(children[0])
		}
	case "default_parameter", "typed_default_parameter":
		r.visit(node.ChildByFieldName("value"))
		r.declareTarget(node.ChildByFieldName("name"))
	default:
		r.visit(node)
	}
}

// readKotlinLambda reads a lambda, which has its statements next to the
// parameters. Without parameters it can have the one named "it".
func (r *reader) readKotlinLambda(node *sitter.Node) {
	var statements []*sitter.Node
	parameters := false
	for _, child := range namedChildren(node) {
		if child.Kind() == "lambda_parameters" {
			parameters = true
			r.visitChildren(child)
		} else {
			statements = append(statements, child)
		}
	}
	if !parameters {
		r.declare("it", false)
	}
	r.readStatements(statements)
}

// visitBlock reads the statements of a block, or of a case in a switch.
func (r *reader) visitBlock(node *sitter.Node) {
	children := namedChildren(node)
	for len(children) > 0 && children[0].Kind() == "switch_label" { // Java has them in the block
		r.visit(children[0])
		children = children[1:]
	}
	if len(children) == 1 && children[0].Kind() == "statement_list" { // Go has a list in each block
		r.visitBlock(children[0])
		return
	}
	r.guarded(func() { r.inScope(false, func() { r.readStatements(children) }) })
}

// visitCase reads a case in JavaScript, which has the statements in it.
func (r *reader) visitCase(node *sitter.Node) {
	r.visit(node.ChildByFieldName("value"))
	r.guarded(func() { r.readStatements(childrenByField(node, "body")) })
}

func (r *reader) readStatements(nodes []*sitter.Node) {
	b := &block{loops: slices.Clone(r.loops), place: r.place}
	r.blocks = append(r.blocks, b)
	for i, node := range nodes {
		r.place = place{}
		if i == len(nodes)-1 {
			r.place = b.place
		}
		b.statements = append(b.statements, r.readStatement(node))
	}
	r.place = b.place
}

func (r *reader) readStatement(node *sitter.Node) *statement {
	s := &statement{node: node, leaves: leaves(node), closure: r.closures[len(r.closures)-1], function: r.function, target: r.target}
	if children := namedChildren(node); r.language == "python" && node.Kind() == "expression_statement" && len(children) == 1 {
		s.unmovable = children[0].Kind() == "string" // The documentation of the function
	}
	s.from = r.tick()
	r.open = append(r.open, s)
	r.visit(node)
	r.open = r.open[:len(r.open)-1]
	s.to = r.tick()
	return s
}

// visitLoop reads a loop. Its variables belong to it, and its body may not run.
func (r *reader) visitLoop(node *sitter.Node) {
	outer := r.place
	loop := &span{from: r.tick()}
	r.loops = append(r.loops, loop)
	r.target++
	r.inScope(false, func() {
		r.place = place{next: true}
		if visit := loopVariables[node.Kind()]; visit != nil {
			visit(r, node)
		} else {
			r.visitParts(node)
		}
	})
	r.target--
	r.loops, r.place = r.loops[:len(r.loops)-1], outer
	loop.to = r.tick()
	if other := node.ChildByFieldName("alternative"); other != nil { // Python's else, which runs after the loop
		r.guarded(func() { r.visit(other) })
	}
}

// visitSwitch reads a statement that "break" can leave.
func (r *reader) visitSwitch(node *sitter.Node) {
	r.target++
	r.inScope(false, func() {
		if alias := node.ChildByFieldName("alias"); alias != nil { // Go's "switch v := x.(type)"
			r.visit(node.ChildByFieldName("value"))
			r.declareTarget(alias)
		}
		r.visitParts(node)
	})
	r.target--
}

// visitParts reads the children. The ones that may not run are guarded also if
// they are no blocks, as in "if (x) y++;". The variables in front of a loop
// keep their values from one round to the next, so the loop starts after them.
func (r *reader) visitParts(node *sitter.Node) {
	for i := uint(0); i < node.ChildCount(); i++ {
		child := node.Child(i)
		switch node.FieldNameForChild(uint32(i)) {
		case "alternative", "consequence":
			if loops[node.Kind()] {
				continue // See visitLoop
			}
			branch := r.guarded(func() { r.visit(child) })
			if child.Kind() != "elif_clause" { // Its condition runs before the other branches
				r.addBranch(branch)
			}
		case "body", "handler":
			r.guarded(func() { r.visit(child) })
		case "init", "initializer":
			r.visit(child)
			if kind := node.Kind(); kind == "for_statement" || kind == "for_clause" {
				r.loops[len(r.loops)-1].from = r.tick()
			}
		default:
			r.visit(child)
		}
	}
}

// addBranch adds to the branches of the "if" that the reader is in.
func (r *reader) addBranch(branch *span) {
	r.branches[r.choice] = append(r.branches[r.choice], branch)
}
