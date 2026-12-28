// Package astquery finds code by its structure, with tree-sitter queries.
package astquery

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// issueCapture is the capture that sets the lines of a match. Without it, a
// match covers all its captures.
const issueCapture = "issue"

// supportedPredicates are the predicates that tree-sitter's Go bindings check.
const supportedPredicates = "#eq?, #not-eq?, #any-eq?, #any-not-eq?, #match?, #not-match?, #any-match?, #any-not-match?, #any-of?, #not-any-of?"

// UnknownNameError is a node type or field that the language doesn't have.
type UnknownNameError struct {
	Name    string
	Known   []string // the names it does have
	message string
}

func (e *UnknownNameError) Error() string { return e.message }

// Query is a valid query for the files of a language. A Set runs it.
type Query struct {
	source   string
	captures []string
	patterns uint
	grammars []*grammar // the ones it is valid for
}

// Compile checks a query for the files of a language. When the language has
// several grammars, the query has to be valid for at least one of them.
func Compile(language, source string) (*Query, error) {
	candidates, err := grammarsOf(language)
	if err != nil {
		return nil, err
	}
	return compileFor(candidates, source)
}

func compileFor(candidates []*grammar, source string) (*Query, error) {
	query := &Query{source: source}
	var failure *sitter.QueryError // the one that got furthest
	var failed *grammar
	for _, g := range candidates {
		compiled, err := sitter.NewQuery(g.load(), source)
		switch {
		case err == nil:
			defer compiled.Close()
			query.grammars = append(query.grammars, g)
			query.captures, query.patterns = compiled.CaptureNames(), compiled.PatternCount()
			if problem := unusable(compiled, source); problem != "" {
				return nil, errors.New(problem)
			}
		case failure == nil || err.Offset > failure.Offset:
			failure, failed = err, g
		}
	}
	if len(query.grammars) == 0 {
		return nil, describe(failure, failed, source)
	}
	return query, nil
}

// unusable returns why a query that compiles can't work as a rule, or "".
func unusable(query *sitter.Query, source string) string {
	if query.PatternCount() == 0 {
		return "has no pattern"
	}
	for i := uint(0); i < query.PatternCount(); i++ {
		if problem := patternProblem(query, i, source); problem != "" {
			return problem
		}
	}
	return ""
}

func patternProblem(query *sitter.Query, pattern uint, source string) string {
	if ignored := ignoredPredicates(query, pattern); len(ignored) > 0 {
		return fmt.Sprintf("#%s is not supported (valid: %s)", ignored[0], supportedPredicates)
	}
	captured := func(q sitter.CaptureQuantifier) bool { return q != sitter.CaptureQuantifierZero }
	if !slices.ContainsFunc(query.CaptureQuantifiers(pattern), captured) {
		line := 1 + strings.Count(source[:query.StartByteForPattern(pattern)], "\n")
		return fmt.Sprintf("the pattern on line %d needs a capture, such as @%s, to say where the issue is", line, issueCapture)
	}
	return ""
}

// ignoredPredicates returns the predicates of a pattern that running the query
// would ignore.
func ignoredPredicates(query *sitter.Query, pattern uint) []string {
	var ignored []string
	for _, predicate := range query.GeneralPredicates(pattern) {
		ignored = append(ignored, predicate.Operator)
	}
	for range query.PropertySettings(pattern) {
		ignored = append(ignored, "set!")
	}
	for _, property := range query.PropertyPredicates(pattern) {
		if property.Positive {
			ignored = append(ignored, "is?")
		} else {
			ignored = append(ignored, "is-not?")
		}
	}
	return ignored
}

// describe turns tree-sitter's error into one line of text.
func describe(err *sitter.QueryError, g *grammar, source string) error {
	unknown := UnknownNameError{Name: err.Message}
	message := err.Message
	switch err.Kind {
	case sitter.QueryErrorNodeType:
		unknown.Known = g.nodeTypes()
		message = fmt.Sprintf("no node type %q in this language", err.Message)
	case sitter.QueryErrorField:
		unknown.Known = g.fields()
		message = fmt.Sprintf("no field %q in this language", err.Message)
	case sitter.QueryErrorCapture:
		message = fmt.Sprintf("@%s is used but not captured", err.Message)
	case sitter.QueryErrorStructure:
		message = fmt.Sprintf("a pattern that can't match at column %d, since this language has no such structure", err.Column+1)
	case sitter.QueryErrorSyntax:
		message = "syntax error, is a closing parenthesis missing?"
		rest, _, _ := strings.Cut(source[min(int(err.Offset), len(source)):], "\n")
		if strings.TrimSpace(rest) != "" {
			message = fmt.Sprintf("syntax error at column %d: %s", err.Column+1, rest)
		}
	}
	message = fmt.Sprintf("line %d: %s", err.Row+1, message)
	if unknown.Known == nil {
		return errors.New(message)
	}
	unknown.message = message
	return &unknown
}

// HasCapture reports whether the query has a capture called @name.
func (q *Query) HasCapture(name string) bool {
	return slices.Contains(q.captures, name)
}
