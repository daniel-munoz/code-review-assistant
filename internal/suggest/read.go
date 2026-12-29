package suggest

import (
	"math"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// code is what the search for lines to extract needs to know about a function.
type code struct {
	blocks   []*block
	bindings []*binding
	unfit    bool // Something in it, such as "global" in Python, that this package can't follow
}

// block is a list of statements.
type block struct {
	statements []*statement
	loops      []*span // Those around it, the outermost first
	place      place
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
	errors     int // The ones of them that only pass on a Go error
	continues  int // Those for a loop around the statement
	leaves     bool
	unmovable  bool // Has a jump or other code that only works where it is
	deferred   bool // Has a Go defer, which runs at the end of the function
	bareReturn bool // One of the returns has no value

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
func (r *reader) guarded(visit func()) {
	guard := &span{from: r.tick()}
	r.guards = append(r.guards, guard)
	visit()
	r.guards = r.guards[:len(r.guards)-1]
	guard.to = r.tick()
}

// visitClosure reads a function or lambda inside the function.
func (r *reader) visitClosure(node *sitter.Node) {
	if name := node.ChildByFieldName("name"); name != nil && name.Kind() == "identifier" {
		r.declare(r.text(name), false)
	}
	r.nextClosure++
	outer := *r
	r.closures = append(r.closures, r.nextClosure)
	if node.Kind() != "lambda_literal" { // Return in a Kotlin lambda leaves the function around it
		r.function = r.nextClosure
	}
	r.loops, r.target = nil, 0
	r.guarded(func() { r.inScope(true, func() { r.readClosure(node) }) })
	r.closures, r.function, r.loops, r.target = outer.closures, outer.function, outer.loops, outer.target
	r.place, r.goErrors = outer.place, outer.goErrors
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
// they are no blocks, as in "if (x) y++;".
func (r *reader) visitParts(node *sitter.Node) {
	for i := uint(0); i < node.ChildCount(); i++ {
		child := node.Child(i)
		switch node.FieldNameForChild(uint32(i)) {
		case "body", "consequence", "alternative", "handler":
			r.guarded(func() { r.visit(child) })
		default:
			r.visit(child)
		}
	}
}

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
		s.bareReturn = s.bareReturn || len(values) == 0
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
