// Package formula reads and calculates the formulas of custom metrics, such as
// "sum(complexity) * (100 - coverage) / 100".
//
// Parse finds every mistake that doesn't depend on the code: unknown names,
// comparisons in place of numbers, and names that need an aggregation. Eval
// then only fails where a number is missing.
package formula

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
)

// Formula is a formula that can be calculated.
type Formula struct {
	root  node
	names []string
}

// Values returns the number that a name has for something, or false if it was
// not measured.
type Values func(name string) (float64, bool)

// Scope is what a formula is calculated for: a file, a package or the project.
type Scope interface {
	// Value returns the one number that the name has for all of it.
	Value(name string) (float64, bool)
	// Items returns the parts that aggregations go over.
	Items(kind Kind) []Values
}

// UnknownNameError is about a word that formulas don't have.
type UnknownNameError struct {
	Name  string
	Known []string
}

func (e *UnknownNameError) Error() string { return fmt.Sprintf("unknown name %q", e.Name) }

// Parse reads a formula for the given level.
func Parse(source string, level Level) (*Formula, error) {
	tokens, err := scan(source)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 1 { // Only the end
		return nil, errors.New("is empty")
	}
	p := &parser{tokens: tokens, level: level, names: map[string]bool{}}
	root, err := p.parse()
	if err != nil {
		return nil, err
	}
	return &Formula{root: root, names: slices.Sorted(maps.Keys(p.names))}, nil
}

// Names returns the numbers that the formula uses, sorted.
func (f *Formula) Names() []string { return f.names }

// Eval calculates the formula. It returns false if a number that it needs was
// not measured, or if it divides by zero.
func (f *Formula) Eval(scope Scope) (float64, bool) {
	value, ok := f.root.eval(scope)
	if math.IsInf(value, 0) || math.IsNaN(value) {
		return 0, false
	}
	return value, ok
}
