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
	query := &Query{source: source}
	var failure *sitter.QueryError // the one that got furthest
	var failed *grammar
	for _, g := range candidates {
		compiled, err := sitter.NewQuery(g.load(), source)
		if err != nil {
			if failure == nil || err.Offset > failure.Offset {
				failure, failed = err, g
			}
			continue
		}
		defer compiled.Close()
		if err := check(compiled, source); err != nil {
			return nil, err
		}
		query.grammars = append(query.grammars, g)
		query.captures, query.patterns = compiled.CaptureNames(), compiled.PatternCount()
	}
	if len(query.grammars) == 0 {
		return nil, describe(failure, failed, source)
	}
	return query, nil
}

// check refuses queries that compile but can't work as a rule.
func check(query *sitter.Query, source string) error {
	if query.PatternCount() == 0 {
		return errors.New("has no pattern")
	}
	for i := uint(0); i < query.PatternCount(); i++ {
		if operator := unsupportedPredicate(query, i); operator != "" {
			return fmt.Errorf("#%s is not supported (valid: %s)", operator, supportedPredicates)
		}
		captured := func(q sitter.CaptureQuantifier) bool { return q != sitter.CaptureQuantifierZero }
		if !slices.ContainsFunc(query.CaptureQuantifiers(i), captured) {
			line := 1 + strings.Count(source[:query.StartByteForPattern(i)], "\n")
			return fmt.Errorf("the pattern on line %d needs a capture, such as @%s, to say where the issue is", line, issueCapture)
		}
	}
	return nil
}

// unsupportedPredicate returns the first predicate of a pattern that would be
// ignored, or "".
func unsupportedPredicate(query *sitter.Query, pattern uint) string {
	if general := query.GeneralPredicates(pattern); len(general) > 0 {
		return general[0].Operator
	}
	if len(query.PropertySettings(pattern)) > 0 {
		return "set!"
	}
	if properties := query.PropertyPredicates(pattern); len(properties) > 0 {
		if properties[0].Positive {
			return "is?"
		}
		return "is-not?"
	}
	return ""
}

// describe turns tree-sitter's error into one line of text.
func describe(err *sitter.QueryError, g *grammar, source string) error {
	line := fmt.Sprintf("line %d", err.Row+1)
	position := fmt.Sprintf("%s, column %d", line, err.Column+1)
	unknown := func(what string, known []string) error {
		return &UnknownNameError{
			Name: err.Message, Known: known,
			message: fmt.Sprintf("%s: no %s %q in this language", line, what, err.Message),
		}
	}
	switch err.Kind {
	case sitter.QueryErrorNodeType:
		return unknown("node type", g.nodeTypes())
	case sitter.QueryErrorField:
		return unknown("field", g.fields())
	case sitter.QueryErrorCapture:
		return fmt.Errorf("%s: @%s is used but not captured", line, err.Message)
	case sitter.QueryErrorStructure:
		return fmt.Errorf("%s: a pattern that can't match, since this language has no such structure", position)
	case sitter.QueryErrorSyntax:
		rest, _, _ := strings.Cut(source[min(int(err.Offset), len(source)):], "\n")
		if strings.TrimSpace(rest) == "" {
			return fmt.Errorf("%s: syntax error, is a closing parenthesis missing?", line)
		}
		return fmt.Errorf("%s: syntax error at %q", position, rest)
	default:
		return fmt.Errorf("%s: %s", line, err.Message)
	}
}

// HasCapture reports whether the query has a capture called @name.
func (q *Query) HasCapture(name string) bool {
	return slices.Contains(q.captures, name)
}
