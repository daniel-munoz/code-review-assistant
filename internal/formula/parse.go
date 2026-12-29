package formula

import (
	"errors"
	"fmt"
	"slices"
)

// maxDepth limits how deeply parentheses, functions and signs can be nested.
const maxDepth = 100

// parser turns tokens into nodes. Each method leaves out what binds looser than
// what it is named after.
type parser struct {
	tokens []token // The next one first
	level  Level
	names  map[string]bool // Those used so far
	depth  int

	within  string // The aggregation around the next token, if any
	metrics []name // Those in that aggregation
}

func (p *parser) parse() (node, error) {
	root, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.next().kind != endToken {
		return nil, p.unexpected()
	}
	if root.isCondition() {
		return nil, errors.New("gives true or false, not a number; use if(..., 1, 0)")
	}
	return root, nil
}

func (p *parser) next() token { return p.tokens[0] }

func (p *parser) skip() token {
	t := p.tokens[0]
	if t.kind != endToken {
		p.tokens = p.tokens[1:]
	}
	return t
}

// accept skips the next token if it is one of the texts.
func (p *parser) accept(texts ...string) (string, bool) {
	if t := p.next(); t.kind != endToken && slices.Contains(texts, t.text) {
		return p.skip().text, true
	}
	return "", false
}

func (p *parser) expect(text string) error {
	if _, ok := p.accept(text); ok {
		return nil
	}
	if t := p.next(); t.kind != endToken {
		return fmt.Errorf("expected %q at position %d, got %q", text, t.position, t.text)
	}
	return fmt.Errorf("expected %q at the end", text)
}

func (p *parser) unexpected() error {
	t := p.next()
	if t.kind == endToken {
		return errors.New("ends too early")
	}
	return fmt.Errorf("unexpected %q at position %d", t.text, t.position)
}

func (p *parser) or() (node, error) { return p.binary(p.and, logic, "or") }

func (p *parser) and() (node, error) { return p.binary(p.not, logic, "and") }

func (p *parser) not() (node, error) {
	return p.prefix("not", p.not, p.comparison, func(operand node) (node, error) {
		if !operand.isCondition() {
			return nil, errors.New(`"not" needs a comparison`)
		}
		return notNode{operand}, nil
	})
}

func (p *parser) comparison() (node, error) {
	return p.binary(p.sum, compare, "<=", ">=", "<", ">", "==", "!=")
}

func (p *parser) sum() (node, error) { return p.binary(p.product, calculate, "+", "-") }

func (p *parser) product() (node, error) { return p.binary(p.sign, calculate, "*", "/", "%") }

func (p *parser) sign() (node, error) {
	return p.prefix("-", p.sign, p.operand, func(operand node) (node, error) {
		if operand.isCondition() {
			return nil, errors.New(`"-" needs a number`)
		}
		return calculateNode{"-", numberNode(0), operand}, nil
	})
}

// binary reads operands with any of the operators between them, from left to right.
func (p *parser) binary(operand func() (node, error), join func(operator string, left, right node) (node, error), operators ...string) (node, error) {
	left, err := operand()
	for err == nil {
		operator, ok := p.accept(operators...)
		if !ok {
			return left, nil
		}
		var right node
		if right, err = operand(); err == nil {
			left, err = join(operator, left, right)
		}
	}
	return nil, err
}

// prefix reads an operator with what follows it, or what binds tighter.
func (p *parser) prefix(operator string, operand, tighter func() (node, error), apply func(node) (node, error)) (node, error) {
	if _, ok := p.accept(operator); !ok {
		return tighter()
	}
	value, err := p.nested(operand)
	if err != nil {
		return nil, err
	}
	return apply(value)
}

func (p *parser) nested(read func() (node, error)) (node, error) {
	if p.depth++; p.depth > maxDepth {
		return nil, errors.New("is nested too deeply")
	}
	defer func() { p.depth-- }()
	return read()
}

func (p *parser) operand() (node, error) {
	t := p.next()
	switch {
	case t.kind == numberToken:
		return numberNode(p.skip().number), nil
	case t.kind == wordToken:
		return p.word(p.skip().text)
	case t.text != "(":
		return nil, p.unexpected()
	}
	p.skip()
	inner, err := p.nested(p.or)
	if err == nil {
		err = p.expect(")")
	}
	return inner, err
}

func (p *parser) word(text string) (node, error) {
	if text == ifWord {
		return p.choice()
	}
	if aggregate, ok := aggregations[text]; ok {
		return p.aggregation(text, aggregate)
	}
	n, ok := names[text]
	switch {
	case !ok:
		return nil, &UnknownNameError{Name: text, Known: knownWords()}
	case p.within != "":
		p.metrics = append(p.metrics, n)
	case !slices.Contains(n.levels, p.level):
		return nil, needsAggregation(text, n)
	}
	p.names[text] = true
	return nameNode(text), nil
}

func needsAggregation(text string, n name) error {
	per := "file"
	if n.kind == Functions {
		per = "function"
	}
	return fmt.Errorf("%[1]s is a number per %[2]s; use avg(%[1]s), max(%[1]s) or sum(%[1]s)", text, per)
}

// arguments reads the values in parentheses after a function.
func (p *parser) arguments(function string, want int) ([]node, error) {
	if _, ok := p.accept("("); !ok {
		return nil, fmt.Errorf("%[1]s needs a value in parentheses, such as %[2]s", function, examples[function])
	}
	var arguments []node
	if _, ok := p.accept(")"); !ok {
		for more := true; more; _, more = p.accept(",") {
			argument, err := p.nested(p.or)
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, argument)
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
	}
	if len(arguments) != want {
		noun := "values"
		if want == 1 {
			noun = "value"
		}
		return nil, fmt.Errorf("%s needs %d %s, got %d", function, want, noun, len(arguments))
	}
	return arguments, nil
}

func (p *parser) choice() (node, error) {
	const parts = 3
	arguments, err := p.arguments(ifWord, parts)
	if err != nil {
		return nil, err
	}
	condition, then, otherwise := arguments[0], arguments[1], arguments[2]
	if !condition.isCondition() {
		return nil, errors.New("if needs a comparison first, such as " + examples[ifWord])
	}
	if then.isCondition() || otherwise.isCondition() {
		return nil, errors.New(`"if" needs numbers to choose from`)
	}
	return ifNode{condition, then, otherwise}, nil
}

func (p *parser) aggregation(function string, aggregate func([]float64) float64) (node, error) {
	if p.within != "" {
		return nil, fmt.Errorf("%s can't be inside %s", function, p.within)
	}
	p.within = function
	arguments, err := p.arguments(function, 1)
	metrics := p.metrics
	p.within, p.metrics = "", nil
	switch {
	case err != nil:
		return nil, err
	case len(metrics) == 0:
		return nil, fmt.Errorf("%s needs a metric inside", function)
	case arguments[0].isCondition() && function != countWord:
		return nil, fmt.Errorf("%s needs a number; only count takes a comparison", function)
	}
	kind := Coverages
	for _, metric := range metrics {
		kind = max(kind, metric.kind)
	}
	return aggregateNode{function: function, aggregate: aggregate, kind: kind, of: arguments[0]}, nil
}
