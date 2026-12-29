package formula

import (
	"fmt"
	"math"
	"slices"
)

const (
	ifWord    = "if"
	countWord = "count"
)

// node is a part of a formula. A condition gives 1 for true and 0 for false,
// but the parser never lets it stand for a number.
type node interface {
	isCondition() bool
	// eval returns false if there is no number.
	eval(scope Scope) (float64, bool)
}

func truth(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

type numberNode float64

func (numberNode) isCondition() bool            { return false }
func (n numberNode) eval(Scope) (float64, bool) { return float64(n), true }

type nameNode string

func (nameNode) isCondition() bool                  { return false }
func (n nameNode) eval(scope Scope) (float64, bool) { return scope.Value(string(n)) }

// operation is an operator with the two values around it.
type operation struct {
	operator    string
	left, right node
}

func (o operation) operands(scope Scope) (left, right float64, ok bool) {
	left, ok = o.left.eval(scope)
	if ok {
		right, ok = o.right.eval(scope)
	}
	return left, right, ok
}

type calculateNode operation

func (calculateNode) isCondition() bool { return false }

// eval has no result for a division by zero.
func (n calculateNode) eval(scope Scope) (float64, bool) {
	left, right, ok := operation(n).operands(scope)
	if !ok {
		return 0, false
	}
	value := calculations[n.operator](left, right)
	return value, !math.IsInf(value, 0) && !math.IsNaN(value)
}

var calculations = map[string]func(a, b float64) float64{
	"+": func(a, b float64) float64 { return a + b },
	"-": func(a, b float64) float64 { return a - b },
	"*": func(a, b float64) float64 { return a * b },
	"/": func(a, b float64) float64 { return a / b },
	"%": math.Mod,
}

func calculate(operator string, left, right node) (node, error) {
	return calculateNode{operator, left, right}, checkNumbers(operator, left, right)
}

func checkNumbers(operator string, left, right node) error {
	if left.isCondition() || right.isCondition() {
		return fmt.Errorf("%q needs numbers", operator)
	}
	return nil
}

type compareNode operation

func (compareNode) isCondition() bool { return true }

func (n compareNode) eval(scope Scope) (float64, bool) {
	left, right, ok := operation(n).operands(scope)
	return truth(comparisons[n.operator](left, right)), ok
}

var comparisons = map[string]func(a, b float64) bool{
	"<":  func(a, b float64) bool { return a < b },
	"<=": func(a, b float64) bool { return a <= b },
	">":  func(a, b float64) bool { return a > b },
	">=": func(a, b float64) bool { return a >= b },
	"==": func(a, b float64) bool { return a == b },
	"!=": func(a, b float64) bool { return a != b },
}

func compare(operator string, left, right node) (node, error) {
	return compareNode{operator, left, right}, checkNumbers(operator, left, right)
}

type logicNode operation

func (logicNode) isCondition() bool { return true }

// eval doesn't need the right side if the left one decides.
func (n logicNode) eval(scope Scope) (float64, bool) {
	left, ok := n.left.eval(scope)
	if !ok || left == truth(n.operator == "or") {
		return left, ok
	}
	return n.right.eval(scope)
}

func logic(operator string, left, right node) (node, error) {
	if !left.isCondition() || !right.isCondition() {
		return nil, fmt.Errorf("%q needs comparisons", operator)
	}
	return logicNode{operator, left, right}, nil
}

type notNode struct{ operand node }

func (notNode) isCondition() bool { return true }

func (n notNode) eval(scope Scope) (float64, bool) {
	value, ok := n.operand.eval(scope)
	return 1 - value, ok
}

type ifNode struct{ condition, then, otherwise node }

func (ifNode) isCondition() bool { return false }

func (n ifNode) eval(scope Scope) (float64, bool) {
	value, ok := n.condition.eval(scope)
	switch {
	case !ok:
		return 0, false
	case value != 0:
		return n.then.eval(scope)
	}
	return n.otherwise.eval(scope)
}

// aggregateNode sums up the values that a formula has for each item.
type aggregateNode struct {
	function  string
	aggregate func([]float64) float64 // Of at least one number
	kind      Kind
	of        node
}

func (aggregateNode) isCondition() bool { return false }

// eval leaves out the items without a value. If that is all of them, there is
// no result. Without any items, only sums and counts have one, which is 0.
func (n aggregateNode) eval(scope Scope) (float64, bool) {
	items := scope.Items(n.kind)
	var values []float64
	for _, item := range items {
		value, ok := n.of.eval(itemScope{item})
		if !ok {
			continue
		}
		if !n.of.isCondition() && n.function == countWord {
			value = 1
		}
		values = append(values, value)
	}
	if len(values) > 0 {
		return n.aggregate(values), true
	}
	adds := n.function == countWord || n.function == "sum"
	return 0, adds && len(items) == 0 && n.kind != Coverages
}

// itemScope is one item of an aggregation.
type itemScope struct{ values Values }

func (s itemScope) Value(name string) (float64, bool) { return s.values(name) }

// Items is never used: the parser rejects an aggregation inside another one.
func (s itemScope) Items(Kind) []Values { return nil }

var aggregations = map[string]func([]float64) float64{
	"avg":     func(values []float64) float64 { return total(values) / float64(len(values)) },
	"min":     slices.Min[[]float64],
	"max":     slices.Max[[]float64],
	"sum":     total,
	countWord: total,
}

func total(values []float64) float64 {
	sum := 0.0
	for _, value := range values {
		sum += value
	}
	return sum
}

// examples show how to use the functions, for error messages.
var examples = map[string]string{
	ifWord:    "if(loc > 0, 1, 0)",
	"avg":     "avg(complexity)",
	"min":     "min(complexity)",
	"max":     "max(complexity)",
	"sum":     "sum(complexity)",
	countWord: "count(complexity > 10)",
}
