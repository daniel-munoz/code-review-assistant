// Package suggest finds refactorings for functions that are too long, too
// complex or too deeply nested, or that take too many parameters.
//
// It works on the syntax tree of a function, in every language that has a
// grammar in astquery. For code to extract it reads which variables each
// statement uses and which jumps leave it, so that it only suggests lines that
// can move without changing what the code does, as far as the syntax shows. If
// nothing fits, there is no suggestion.
package suggest

import (
	"fmt"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// The types of suggestions.
const (
	extractMethod   = "extract_method"
	splitFunction   = "split_function"
	parameterObject = "introduce_parameter_object"
	guardClauses    = "guard_clauses"
)

// Extract suggests which lines of a long or complex function to move into
// others. It returns nil if there are none.
func (s *Source) Extract(f Function, limits Limits) *detectors.Suggestion {
	parts, lines, complexity := s.parts(f, limits)
	isComplex := limits.Complexity > 0 && f.Complexity > limits.Complexity
	if len(parts) == 0 || isComplex && complexity >= f.Complexity && !limits.ForLength {
		return nil
	}
	suggestion := &detectors.Suggestion{Type: extractMethod, Name: "Extract Method", Message: "The new function " + parts[0].describe()}
	if len(parts) > 1 {
		suggestion.Type, suggestion.Name = splitFunction, "Split Function"
		suggestion.Message = fmt.Sprintf("Extract %d new functions.", len(parts))
	}
	for _, r := range parts {
		region := detectors.Region{Line: r.first, EndLine: r.last, Inputs: r.inputs, Outputs: r.outputs}
		if len(parts) > 1 {
			suggestion.Message += fmt.Sprintf(" The one with %s %s", Lines(region), r.describe())
		}
		suggestion.Regions = append(suggestion.Regions, region)
	}
	suggestion.Reason = fmt.Sprintf("It leaves %s with %s and a complexity of %d.", f.Name, count(lines, "line"), complexity)
	return suggestion
}

// Lines names the lines of a region.
func Lines(r detectors.Region) string {
	if r.Line == r.EndLine {
		return fmt.Sprintf("line %d", r.Line)
	}
	return fmt.Sprintf("lines %d-%d", r.Line, r.EndLine)
}

// describe says what the new function takes and returns, in sentences that go
// on after its name.
func (r run) describe() string {
	text := "needs no variables"
	if len(r.inputs) > 0 {
		text = "takes " + list(r.inputs)
	}
	results := r.outputs
	if r.returnsError {
		results = append(results[:len(results):len(results)], "an error")
	}
	if len(results) > 0 {
		text += " and returns " + list(results)
	}
	text += "."
	switch {
	case r.returnsValue:
		text += " The caller can return its result."
	case r.returnsAfter:
		text += " The caller has to return right after it."
	case r.continues:
		text += " Each continue in it becomes a return."
	}
	return text
}

// Flatten suggests which conditions to invert in a deeply nested function. It
// returns nil if that doesn't help.
func (s *Source) Flatten(f Function, limit int) *detectors.Suggestion {
	guards, before, after := s.guards(f, limit)
	if len(guards) == 0 {
		return nil
	}
	suggestion := &detectors.Suggestion{Type: guardClauses, Name: "Replace Nested Conditional with Guard Clauses"}
	var steps []string
	for _, g := range guards {
		line := firstLine(g.node)
		steps = append(steps, fmt.Sprintf("on line %d and %s early", line, g.jump))
		suggestion.Regions = append(suggestion.Regions, detectors.Region{Line: line, EndLine: lastLine(g.node)})
	}
	suggestion.Message = "Invert the condition " + list(steps) + ". The code in it moves one level out."
	if len(steps) > 1 {
		suggestion.Message = "Invert the conditions " + strings.Join(steps, ", ") + ". The code in each moves one level out."
	}
	suggestion.Reason = fmt.Sprintf("It reduces the nesting of %s from %d to %s.", f.Name, before, count(after, "level"))
	return suggestion
}

// Group suggests which parameters of a function to put in one object. others
// are the functions to compare it with, and can have the function itself. It
// returns nil if no parameters belong together.
func Group(of Signature, others []Signature) *detectors.Suggestion {
	g := groupOf(of, others)
	if g == nil {
		return nil
	}
	suggestion := &detectors.Suggestion{
		Type: parameterObject, Name: "Introduce Parameter Object",
		Message:    fmt.Sprintf("Put %s in one object.", list(g.names)),
		Reason:     fmt.Sprintf("Their names all have %q in them.", g.word),
		Regions:    []detectors.Region{{Line: of.firstParameter, EndLine: of.lastParameter}},
		Parameters: g.names,
	}
	for _, user := range g.users {
		suggestion.Related = append(suggestion.Related, detectors.Place{File: user.Path, Line: user.Line, EndLine: user.EndLine, Function: user.Name})
	}
	if len(g.users) > 0 {
		suggestion.Reason = "They also go together to " + g.users[0].Name
		if more := len(g.users) - 1; more > 0 {
			suggestion.Reason += " and " + count(more, "other function")
		}
		suggestion.Reason += "."
	}
	left := of.Parameters - len(g.names) + 1
	suggestion.Reason += fmt.Sprintf(" It leaves %s with %s.", of.Name, count(left, "parameter"))
	return suggestion
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// list joins the items as in "a, b and c".
func list(items []string) string { return problem.Join(items, "and") }
