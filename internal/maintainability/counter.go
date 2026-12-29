package maintainability

import "math"

// Counter counts what the index of a function is made from, one token or
// comment at a time.
type Counter struct {
	operators, operands     map[string]bool
	tokens                  int
	comments, documentation map[int]bool // By line
}

// NewCounter returns a Counter for one function.
func NewCounter() *Counter {
	return &Counter{
		operators: map[string]bool{}, operands: map[string]bool{},
		comments: map[int]bool{}, documentation: map[int]bool{},
	}
}

// Operator counts a keyword, operator or other punctuation. A pair of brackets
// is one operator.
func (c *Counter) Operator(text string) {
	c.operators[text] = true
	c.tokens++
}

// Operand counts a name or a literal.
func (c *Counter) Operand(text string) {
	c.operands[text] = true
	c.tokens++
}

// Comment counts a comment on the lines from first to last.
func (c *Counter) Comment(first, last int) { addLines(c.comments, first, last) }

// Documentation counts documentation inside the function, such as a Python
// docstring. Other languages have it above the function, where it is no part of
// the index.
func (c *Counter) Documentation(first, last int) { addLines(c.documentation, first, last) }

// CommentLines returns how many lines have a comment.
func (c *Counter) CommentLines() int { return len(c.comments) }

// DocumentationLines returns how many lines have documentation.
func (c *Counter) DocumentationLines() int { return len(c.documentation) }

// Volume returns the Halstead volume: the number of tokens times the bits it
// takes to tell the different ones apart.
func (c *Counter) Volume() float64 {
	if c.tokens == 0 {
		return 0
	}
	return round(float64(c.tokens) * math.Log2(float64(len(c.operators)+len(c.operands))))
}

func addLines(lines map[int]bool, first, last int) {
	for line := first; line <= last; line++ {
		lines[line] = true
	}
}
