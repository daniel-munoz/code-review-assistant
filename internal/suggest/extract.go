package suggest

import (
	"bytes"
	"cmp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// The limits below keep a hint worth following.
const (
	minLines     = 5 // Of the code to extract
	maxInputs    = 4 // Variables that the new function takes
	maxOutputs   = 1 // Variables that it returns
	maxGoOutputs = 2
	maxParts     = 3  // Pieces that one function is split into
	minDecisions = 2  // Of the code to extract, if only the complexity is too high
	wholeShare   = 10 // Code that leaves less than a tenth of the function is nearly all of it
	ownLines     = 2  // Lines that the new function has around the code

	errorCheckLines = 3 // Of "if err != nil { return err }"
)

// Weights of what makes one place better than another. The evenness of lines
// and of complexity count up to 0.5 each.
const (
	perInput     = 0.05
	perOutput    = 0.1
	atBlankLine  = 0.15
	underComment = 0.1
	withinLimits = 10 // More than everything else together
)

// Limits are those that a function should stay within. 0 means no limit.
type Limits struct {
	Lines, Complexity int
	ForLength         bool // A hint doesn't have to lower the complexity, also if that is too high
}

func (l Limits) allow(lines, complexity int) bool {
	return l.allowLines(lines) && (l.Complexity <= 0 || complexity <= l.Complexity)
}

// reachedBy reports whether a function of this size needs no other hint.
func (l Limits) reachedBy(lines, complexity int) bool {
	if l.ForLength {
		return l.allowLines(lines)
	}
	return l.allow(lines, complexity)
}

func (l Limits) allowLines(lines int) bool { return l.Lines <= 0 || lines <= l.Lines }

// run is a list of statements, next to each other, that can be a function.
type run struct {
	span
	first, last     int // Lines
	closure         int // The function or lambda that has it
	complexity      int
	inputs, outputs []string
	returnsError    bool
	leaves          bool // The function around it returns right after
	returnsValue    bool // Set if leaves, for a return with a value
	returnsAfter    bool // Set if leaves, for a return without a value before the end
	continues       bool
	score           float64
}

// after returns the size of the function when the run is a function of its own.
func (r run) after(lines, complexity int) (int, int) {
	if r.returnsError {
		lines, complexity = lines+errorCheckLines, complexity+1
	}
	return lines - (r.last - r.first), complexity - r.complexity
}

// parts chooses the runs to extract, the best one first, until the function is
// within the limits. It also returns the size that this leaves.
func (s *Source) parts(f Function, limits Limits) (parts []run, lines, complexity int) {
	lines, complexity = f.lines(), f.Complexity
	node := s.find(f.Line, f.EndLine)
	if node == nil {
		return nil, lines, complexity
	}
	runs := s.runs(node, f, limits)
	for _, r := range runs {
		if len(parts) == maxParts || limits.reachedBy(lines, complexity) {
			break
		}
		if slices.ContainsFunc(parts, func(p run) bool { return r.first <= p.last && p.first <= r.last }) {
			continue
		}
		if limits.allowLines(lines) && !limits.ForLength { // Only the complexity is too high
			if _, left := r.after(lines, complexity); complexity-left < minDecisions {
				continue
			}
		}
		parts = append(parts, r)
		lines, complexity = r.after(lines, complexity)
	}
	slices.SortFunc(parts, func(a, b run) int { return cmp.Compare(a.first, b.first) })
	return parts, lines, complexity
}

// search looks for the runs in one function.
type search struct {
	*code
	source     *Source
	function   Function
	limits     Limits
	maxOutputs int
	found      []run
}

// runs returns the runs of statements that can be extracted, the best one first.
func (s *Source) runs(node *sitter.Node, f Function, limits Limits) []run {
	c := s.read(s.outermost(node))
	if c.unfit {
		return nil
	}
	finder := &search{code: c, source: s, function: f, limits: limits, maxOutputs: maxOutputs}
	if s.language == "go" {
		finder.maxOutputs = maxGoOutputs
	}
	for _, b := range c.blocks {
		if !b.isIn(node) {
			continue
		}
		for i := range b.statements {
			finder.from(b, i)
		}
	}
	slices.SortStableFunc(finder.found, func(a, b run) int { return cmp.Compare(b.score, a.score) })
	return finder.found
}

// from adds the runs that start with one statement of the block.
func (s *search) from(b *block, first int) {
	start := b.statements[first]
	if !s.source.startsLine(start.node) {
		return
	}
	r := run{span: start.span, first: firstLine(start.node), closure: start.closure}
	var j jumps
	for i, st := range b.statements[first:] {
		r.to, r.last = st.to, lastLine(st.node)
		r.complexity += st.complexity
		if st.unmovable || !s.fits(r) {
			return
		}
		j.add(st)
		end := b.placeOf(first + i)
		r.leaveBy(j, st.leaves, end.last)
		if j.canMove(r.leaves, end) && s.source.endsLine(st.node) && s.isWorthwhile(r) && s.passVariables(&r, b, j.bare > 0) {
			s.rate(&r)
			s.found = append(s.found, r)
		}
	}
}

// placeOf says what follows a statement of the block.
func (b *block) placeOf(statement int) place {
	if statement == len(b.statements)-1 {
		return b.place
	}
	return place{}
}

// leaveBy notes what the function around the run does after it.
func (r *run) leaveBy(j jumps, leaves, last bool) {
	r.leaves = leaves || last
	r.returnsValue = r.leaves && j.returns > j.bare
	r.returnsAfter = !last && leaves && j.bare > 0 && !r.returnsValue
	r.returnsError = !r.leaves && j.returns > 0
	r.continues = j.continues > 0
}

// jumps are those in a run that leave it.
type jumps struct {
	returns, bare, errors, continues int
	deferred                         bool
}

func (j *jumps) add(s *statement) {
	j.returns, j.errors, j.continues = j.returns+s.returns, j.errors+s.errors, j.continues+s.continues
	j.bare, j.deferred = j.bare+s.bare, j.deferred || s.deferred
}

// canMove reports whether the run does the same in a function of its own. end
// says what follows it if it is at the end of its block.
func (j *jumps) canMove(leaves bool, end place) bool {
	if end.value || !leaves && (j.deferred || j.returns != j.errors) {
		return false
	}
	return j.continues == 0 || end.next && j.returns == 0
}

// fits reports whether the new function would be within the limits.
func (s *search) fits(r run) bool {
	return s.limits.allow(r.last-r.first+1+ownLines, r.complexity+1)
}

// isWorthwhile reports whether the run has enough lines, and leaves enough.
func (s *search) isWorthwhile(r run) bool {
	lines := r.last - r.first + 1
	return lines >= minLines && lines*wholeShare < s.function.lines()*(wholeShare-1)
}

// passVariables finds the variables that the new function takes and returns. It
// reports false if there are too many, or if they can't be passed around.
func (s *search) passVariables(r *run, b *block, bareReturn bool) bool {
	r.inputs, r.outputs = nil, nil
	for _, v := range s.bindings {
		f := s.flow(v, *r, b.loops)
		if v.isBound(f, bareReturn) {
			return false
		}
		if f.output {
			r.outputs = append(r.outputs, v.name)
		}
		if f.input && !v.receiver {
			r.inputs = append(r.inputs, v.name)
		}
	}
	return len(r.inputs) <= maxInputs && len(r.outputs) <= s.maxOutputs
}

// isBound reports whether the code of a run has to stay in the function because
// of a variable: a closure can change it, or a bare return or a defer can use it,
// or it can't be passed around.
func (b *binding) isBound(f flow, bareReturn bool) bool {
	return b.result && (f.written || bareReturn) || f.crosses && (b.fixed || b.shared()) || f.early
}

// flow is what a run does with a variable.
type flow struct {
	written bool
	crosses bool // The run uses it, and so does the code outside
	input   bool // The run needs the value from before it
	output  bool // The code after it needs the value from the run
	early   bool // The run is before the declaration, or has it when code before needs it
}

func (c *code) flow(b *binding, r run, loops []*span) flow {
	before, inside, after := b.split(r.span)
	f := flow{written: slices.ContainsFunc(inside, isWrite)}
	f.crosses = len(inside) > 0 && len(before)+len(after) > 0
	if !f.crosses {
		return f
	}
	f.output = f.written && !r.leaves && b.isOutput(r, loops)
	declared := slices.ContainsFunc(before, isWrite)
	switch {
	case declared:
		f.input = c.isInput(b, r, loops, f.output)
	case f.written: // Here
		f.early = b.hoisted && len(before) > 0
	case b.hoisted || r.closure != b.closure: // The run is only called when it has its value
		f.input = true
	default:
		f.early = true
	}
	return f
}

// isInput reports whether the run needs the value that the variable has before
// it.
func (c *code) isInput(b *binding, r run, loops []*span, output bool) bool {
	before, inside, after := b.split(r.span)
	needed := b.reads(inside, r.span) || output && !b.sets(inside, r.span)
	if !needed {
		return false
	}
	before = slices.DeleteFunc(slices.Clone(before), func(u use) bool { return c.excludes(b, u, r, loops) })
	addressed := len(after) > 0 && !output // Such as "json.Unmarshal(data, &v)"
	return hasValue(before) || addressed || b.loop(loops) != nil
}

// excludes reports whether the use is in a branch that doesn't run if the run
// does, such as the other one of an "if". In a loop, each round can take another.
func (c *code) excludes(b *binding, u use, r run, loops []*span) bool {
	if u.closure != r.closure {
		return false
	}
	for _, loop := range loops {
		if loop.from < u.at && (b.wide || loop.from > b.declared()) {
			return false
		}
	}
	return slices.ContainsFunc(c.branches, func(branches []*span) bool {
		of := func(at int) int {
			return slices.IndexFunc(branches, func(s *span) bool { return s.from < at && at < s.to })
		}
		return of(u.at) >= 0 && of(r.from) >= 0 && of(u.at) != of(r.from)
	})
}

// isOutput reports whether the value that the run writes is read later, which
// can be in the next round of a loop.
func (b *binding) isOutput(r run, loops []*span) bool {
	before, inside, after := b.split(r.span)
	if b.reads(after, r.span) {
		return true
	}
	loop := b.loop(loops)
	return loop != nil && (b.reads(inside, r.span) || b.readsIn(before, loop))
}

// split divides the uses into those before, in and after the code.
func (b *binding) split(at span) (before, inside, after []use) {
	compare := func(u use, at int) int { return cmp.Compare(u.at, at) }
	from, _ := slices.BinarySearchFunc(b.uses, at.from, compare)
	to, _ := slices.BinarySearchFunc(b.uses, at.to, compare)
	return b.uses[:from], b.uses[from:to], b.uses[to:]
}

func isWrite(u use) bool { return u.write }

// hasValue reports whether the uses do more than declare the variable.
func hasValue(uses []use) bool {
	declaration := slices.IndexFunc(uses, isWrite)
	if declaration < 0 {
		return false
	}
	return len(uses) > declaration+1 || !uses[declaration].unset
}

// loop returns the outermost of the loops that the variable is declared outside
// of.
func (b *binding) loop(loops []*span) *span {
	for _, loop := range loops {
		if loop.from > b.declared() {
			return loop
		}
	}
	return nil
}

func (b *binding) readsIn(uses []use, loop *span) bool {
	return slices.ContainsFunc(uses, func(u use) bool { return !u.write && u.at > loop.from })
}

// reads reports whether the value from before the uses is read in them, when
// the code at the span runs. An earlier write replaces it if that always runs
// as well, or if it runs whenever the read does.
func (b *binding) reads(uses []use, at span) bool {
	for i, u := range uses {
		if !u.write && !b.sets(uses[:i], at) && !b.sets(uses[:i], span{u.at, u.at}) {
			return true
		}
	}
	return false
}

func (b *binding) sets(uses []use, at span) bool {
	return slices.ContainsFunc(uses, func(u use) bool { return u.write && u.guard.contains(at) })
}

// rate prefers a run that brings the function within the limits, divides it
// evenly, passes few variables and is a paragraph of the code.
func (s *search) rate(r *run) {
	lines, complexity := s.function.lines(), s.function.Complexity
	left, leftComplexity := r.after(lines, complexity)
	r.score = evenness(r.last-r.first+1, lines) + evenness(r.complexity, complexity) -
		perInput*float64(len(r.inputs)) - perOutput*float64(len(r.outputs)) + s.source.paragraph(*r)
	if s.limits.reachedBy(left, leftComplexity) {
		r.score += withinLimits
	}
}

// evenness is 0.5 for one half, and less for a smaller or larger part.
func evenness(part, whole int) float64 {
	share := float64(part) / float64(max(whole, 1))
	return min(share, 1-share)
}

// paragraph rates whether the lines are set apart in the file.
func (s *Source) paragraph(r run) float64 {
	score := 0.0
	above := r.first - 1
	if isComment(s.line(above)) {
		score += underComment
	}
	for isComment(s.line(above)) {
		above--
	}
	if before := s.line(above); before == "" || strings.HasSuffix(before, "{") || strings.HasSuffix(before, ":") {
		score += atBlankLine
	}
	if after := s.line(r.last + 1); after == "" || strings.HasPrefix(after, "}") {
		score += atBlankLine
	}
	return score
}

func isComment(line string) bool {
	return strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#")
}

// line returns a line of the file without the space around it. The first one is 1.
func (s *Source) line(number int) string {
	if number < 1 || number > len(s.lines) {
		return ""
	}
	return string(bytes.TrimSpace(s.lines[number-1]))
}

// startsLine and endsLine report whether the node shares its first or last line
// with other code.
func (s *Source) startsLine(node *sitter.Node) bool {
	start := node.StartPosition()
	return len(bytes.TrimSpace(s.lines[start.Row][:start.Column])) == 0
}

func (s *Source) endsLine(node *sitter.Node) bool {
	end := node.EndPosition()
	rest := string(bytes.TrimSpace(s.lines[end.Row][end.Column:]))
	return rest == "" || rest == ";" || isComment(rest)
}
