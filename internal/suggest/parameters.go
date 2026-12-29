package suggest

import (
	"slices"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// minGroup is how many parameters are worth an object.
const minGroup = 3

// Signature is a function with its parameters.
type Signature struct {
	Path string
	Function
	parameters []parameter

	firstParameter, lastParameter int // Lines
}

type parameter struct{ name, kind string }

// Signature returns the parameters of a function. It leaves out the ones that
// belong in no object, such as Python's self and Go's context.
func (s *Source) Signature(path string, f Function) Signature {
	signature := Signature{Path: path, Function: f}
	node := findFunction(s.file.Root(), f.Line, f.EndLine)
	if node == nil {
		return signature
	}
	list := node.ChildByFieldName("parameters")
	if list == nil {
		list = childOfKind(node, "function_value_parameters")
	}
	if list == nil {
		return signature
	}
	signature.firstParameter, signature.lastParameter = firstLine(list), lastLine(list)
	for _, child := range namedChildren(list) {
		signature.parameters = append(signature.parameters, s.parametersIn(child)...)
	}
	signature.parameters = slices.DeleteFunc(signature.parameters, func(p parameter) bool {
		return p.name == "self" || p.name == "cls" || p.name == "_" || p.kind == "context.Context"
	})
	return signature
}

func childOfKind(node *sitter.Node, kind string) *sitter.Node {
	for _, child := range namedChildren(node) {
		if child.Kind() == kind {
			return child
		}
	}
	return nil
}

// parametersIn returns the parameters in a child of the list: one, or more in
// Go's "a, b int". It has none for a pattern, which is an object already.
func (s *Source) parametersIn(node *sitter.Node) []parameter {
	names := append(childrenByField(node, "name"), childrenByField(node, "pattern")...)
	kind := node.ChildByFieldName("type")
	switch node.Kind() {
	case "identifier":
		names = []*sitter.Node{node}
	case "parameter", "typed_parameter": // Kotlin, Python
		children := namedChildren(node)
		names = children[:1]
		if len(children) > 1 {
			kind = children[1]
		}
	case "spread_parameter": // Java
		if declarator := childOfKind(node, "variable_declarator"); declarator != nil {
			names = childrenByField(declarator, "name")
		}
	}
	var found []parameter
	for _, name := range names {
		if name.Kind() != "identifier" {
			continue
		}
		p := parameter{name: text(name, s.content)}
		if kind != nil {
			p.kind = strings.TrimSpace(strings.TrimPrefix(text(kind, s.content), ":"))
		}
		found = append(found, p)
	}
	return found
}

// group is a list of parameters that belong together.
type group struct {
	names []string
	word  string      // The one that all names have
	users []Signature // The other functions that take all of them
}

// groupOf finds the largest group in the parameters of a function: those that
// another function takes as well, or else those with a word in common.
func groupOf(of Signature, others []Signature) *group {
	var best group
	for _, other := range others {
		if other.Path == of.Path && other.Line == of.Line {
			continue
		}
		common := inCommon(of, other)
		switch {
		case len(common) > len(best.names):
			best = group{names: common, users: []Signature{other}}
		case len(common) > 0 && slices.Equal(common, best.names):
			best.users = append(best.users, other)
		}
	}
	if len(best.names) < minGroup {
		return groupByWord(of)
	}
	return &best
}

func inCommon(a, b Signature) []string {
	var names []string
	for _, p := range a.parameters {
		if slices.Contains(b.parameters, p) {
			names = append(names, p.name)
		}
	}
	return names
}

func groupByWord(of Signature) *group {
	byWord := map[string][]string{}
	var best *group
	for _, p := range of.parameters {
		for _, word := range slices.Compact(slices.Sorted(slices.Values(words(p.name)))) {
			byWord[word] = append(byWord[word], p.name)
			if names := byWord[word]; len(names) >= minGroup && (best == nil || len(names) > len(best.names)) {
				best = &group{names: names, word: word}
			}
		}
	}
	return best
}

// words splits a name such as "maxWidth" or "max_width".
func words(name string) []string {
	var spaced strings.Builder
	for i, c := range name {
		if i > 0 && unicode.IsUpper(c) && !unicode.IsUpper(rune(name[i-1])) {
			spaced.WriteByte(' ')
		}
		spaced.WriteRune(unicode.ToLower(c))
	}
	return strings.FieldsFunc(spaced.String(), func(c rune) bool { return c == ' ' || c == '_' })
}
