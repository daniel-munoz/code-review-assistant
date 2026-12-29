package duplicates

import (
	"cmp"
	"slices"
)

// File is one of the files to compare.
type File struct {
	Path string
	Code *Code
}

// Limits is the size from which a duplicate counts. It has to reach both.
type Limits struct {
	Lines  int // From the first to the last one of the statements
	Tokens int // Names, operators, brackets and so on
}

// Place is where a copy is.
type Place struct {
	Path          string
	Line, EndLine int
}

// Group is code that is in two or more places.
type Group struct {
	Exact  bool // Nothing differs but comments and formatting
	Tokens int  // Of each place
	Places []Place
}

// maxCompared limits how many statements in a row are compared to sort two runs.
// Without it, a long table of similar calls would take a time that grows with
// the square of its length. Longer duplicates are still found whole.
const maxCompared = 500

// run is a place where a duplicate can start: a statement and those after it in
// its block.
type run struct {
	order      int // Place among all runs, by file and line
	file       int
	code       *Code
	statements []statement
}

// Find returns the groups of duplicates in the files, which have to be in the
// same language. The largest come first. A smaller group that is inside of
// larger ones is left out, unless it has a place that they don't cover.
func Find(files []File, limits Limits) []Group {
	inOrder := startingPoints(files, limits)
	runs := slices.Clone(inOrder)
	slices.SortStableFunc(runs, func(a, b run) int {
		_, order := compare(a, b)
		return order
	})
	return largestFirst(files, candidates(runs, inOrder, limits))
}

// countShapes returns how often each shape occurs.
func countShapes(files []File) map[uint64]int {
	seen := map[uint64]int{}
	for _, file := range files {
		for _, block := range file.Code.blocks {
			for _, s := range block {
				seen[s.shape]++
			}
		}
	}
	return seen
}

// startingPoints returns the runs that are long enough, by file and line.
func startingPoints(files []File, limits Limits) []run {
	seen := countShapes(files)
	var runs []run
	for i, file := range files {
		for _, block := range file.Code.blocks {
			tokens := 0
			for _, s := range block {
				tokens += s.tokens
			}
			for j, s := range block {
				if tokens >= limits.Tokens && seen[s.shape] > 1 {
					runs = append(runs, run{file: i, code: file.Code, statements: block[j:]})
				}
				tokens -= s.tokens
			}
		}
	}
	// So far, the blocks inside a statement come before it
	slices.SortStableFunc(runs, func(a, b run) int {
		return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.statements[0].line, b.statements[0].line))
	})
	for i := range runs {
		runs[i].order = i
	}
	return runs
}

// compare returns how many statements two runs have in common at their start, and
// how to sort them. Runs with more in common are closer together.
func compare(a, b run) (common, order int) {
	length := min(len(a.statements), len(b.statements), maxCompared)
	for common < length {
		if order = compareAt(a, b, common); order != 0 {
			return common, order
		}
		common++
	}
	if common == maxCompared {
		return common, 0
	}
	return common, cmp.Compare(len(a.statements), len(b.statements))
}

// compareAt compares the statements at an index of two runs. They are equal if
// they have the same structure, and each name was last used at the same distance
// before it. So the names can differ, but only in the same way in the whole run.
func compareAt(a, b run, index int) int {
	s, t := a.statements[index], b.statements[index]
	if order := cmp.Compare(s.shape, t.shape); order != 0 {
		return order
	}
	for i := 0; i < s.names.to-s.names.from && i < t.names.to-t.names.from; i++ {
		if order := cmp.Compare(a.distance(s.names.from+i), b.distance(t.names.from+i)); order != 0 {
			return order
		}
	}
	return 0
}

// distance returns how many names before the given one the same name was last
// used, or 0 if it wasn't since the start of the run.
func (r run) distance(name int) int {
	before := r.code.names[name]
	if before < r.statements[0].names.from {
		return 0
	}
	return name - before
}

// candidate is a possible group: runs with the same statements at their start.
type candidate struct {
	runs   []run
	length int // In statements
	tokens int
}

// candidates finds the groups in sorted runs: neighbors that have something in
// common, with as many statements as they all share. inOrder has the same runs by
// file and line.
func candidates(runs, inOrder []run, limits Limits) []candidate {
	type open struct{ length, first int }
	var found []candidate
	stack := []open{}
	for i := range runs {
		common := 0
		if i+1 < len(runs) {
			common, _ = compare(runs[i], runs[i+1])
		}
		first := i
		for len(stack) > 0 && stack[len(stack)-1].length > common {
			group := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			first = group.first
			together := inFileOrder(runs[group.first:i+1], inOrder)
			if group.length == maxCompared {
				found = append(found, longer(together, limits)...)
			}
			found = append(found, newCandidate(together, group.length, limits)...)
		}
		if common > 0 && (len(stack) == 0 || stack[len(stack)-1].length < common) {
			stack = append(stack, open{common, first})
		}
	}
	return found
}

// inFileOrder sorts some of the runs back. Sorting numbers is much faster, which
// counts for the many groups in a long table of similar calls.
func inFileOrder(runs, inOrder []run) []run {
	orders := make([]int, len(runs))
	for i, r := range runs {
		orders[i] = r.order
	}
	slices.Sort(orders)
	sorted := make([]run, len(runs))
	for i, order := range orders {
		sorted[i] = inOrder[order]
	}
	return sorted
}

// newCandidate leaves out the runs that are too short or overlap another one. It
// returns nothing if only one is left.
func newCandidate(runs []run, length int, limits Limits) []candidate {
	c := candidate{length: length}
	for _, s := range runs[0].statements[:length] {
		c.tokens += s.tokens
	}
	if c.tokens < limits.Tokens {
		return nil
	}
	for _, r := range runs {
		line, end := r.lines(length)
		if end-line+1 < limits.Lines {
			continue
		}
		if last := len(c.runs) - 1; last >= 0 && c.runs[last].file == r.file {
			if _, lastEnd := c.runs[last].lines(length); lastEnd >= line {
				continue
			}
		}
		c.runs = append(c.runs, r)
	}
	if len(c.runs) <= 1 {
		return nil
	}
	return []candidate{c}
}

// longer finds the group in runs that have more in common than compare looks at.
// Of runs that start one after the other in a block, only the first can be the
// longest.
func longer(runs []run, limits Limits) []candidate {
	var first []run
	for i, r := range runs {
		if i == 0 || &runs[i-1].statements[1] != &r.statements[0] {
			first = append(first, r)
		}
	}
	length := maxCompared
	for !slices.ContainsFunc(first, func(r run) bool { return len(r.statements) == length || compareAt(first[0], r, length) != 0 }) {
		length++
	}
	return newCandidate(first, length, limits)
}

func (r run) lines(length int) (first, last int) {
	return r.statements[0].line, r.statements[length-1].end
}

// largestFirst turns the candidates that add something into groups.
func largestFirst(files []File, found []candidate) []Group {
	slices.SortStableFunc(found, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.tokens, a.tokens), cmp.Compare(len(b.runs), len(a.runs)),
			cmp.Compare(a.runs[0].file, b.runs[0].file), cmp.Compare(a.runs[0].statements[0].line, b.runs[0].statements[0].line))
	})
	covered := make([]map[int]bool, len(files)) // The lines in larger groups, by file
	var groups []Group
	for _, c := range found {
		adds := false
		for _, r := range c.runs {
			if covered[r.file] == nil {
				covered[r.file] = map[int]bool{}
			}
			first, last := r.lines(c.length)
			for _, line := range r.code.LinesBetween(first, last) {
				adds = adds || !covered[r.file][line]
			}
		}
		if !adds {
			continue
		}
		for _, r := range c.runs {
			first, last := r.lines(c.length)
			for _, line := range r.code.LinesBetween(first, last) {
				covered[r.file][line] = true
			}
		}
		groups = append(groups, c.group(files))
	}
	return groups
}

func (c candidate) group(files []File) Group {
	group := Group{Exact: true, Tokens: c.tokens}
	for _, r := range c.runs {
		first, last := r.lines(c.length)
		group.Places = append(group.Places, Place{Path: files[r.file].Path, Line: first, EndLine: last})
		for i := range c.length {
			group.Exact = group.Exact && r.statements[i].exact == c.runs[0].statements[i].exact
		}
	}
	return group
}
