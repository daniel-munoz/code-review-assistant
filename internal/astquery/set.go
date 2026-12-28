package astquery

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Set runs several queries in one pass over a file, which takes about as long
// as one query. It can be used by several goroutines at once.
type Set struct {
	size     int
	combined map[*grammar]*combinedQuery
}

// combinedQuery holds the patterns of all the queries for one grammar.
type combinedQuery struct {
	query *sitter.Query
	owner []int // the index of the query that each pattern comes from
}

// NewSet returns a set of queries for the same language.
func NewSet(queries []*Query) (*Set, error) {
	set := &Set{size: len(queries), combined: map[*grammar]*combinedQuery{}}
	sources := map[*grammar][]string{}
	for i, query := range queries {
		for _, g := range query.grammars {
			if set.combined[g] == nil {
				set.combined[g] = &combinedQuery{}
			}
			owner := slices.Repeat([]int{i}, int(query.patterns))
			set.combined[g].owner = append(set.combined[g].owner, owner...)
			sources[g] = append(sources[g], query.source)
		}
	}
	for g, combined := range set.combined {
		source := strings.Join(sources[g], "\n")
		compiled, err := sitter.NewQuery(g.load(), source)
		if err != nil {
			return nil, describe(err, g, source)
		}
		combined.query = compiled
	}
	return set, nil
}

// Matches returns the matches of each query in a file, in the order of the
// queries.
func (s *Set) Matches(file *File) [][]Match {
	found := make([][]Match, s.size)
	combined := s.combined[file.grammar]
	if combined == nil {
		return found
	}
	cursor := sitter.NewQueryCursor()
	defer cursor.Close()

	names := combined.query.CaptureNames()
	matches := cursor.Matches(combined.query, file.tree.RootNode(), file.content)
	for m := matches.Next(); m != nil; m = matches.Next() {
		if len(m.Captures) > 0 {
			i := combined.owner[m.PatternIndex]
			found[i] = append(found[i], newMatch(m.Captures, names, file.content))
		}
	}
	return found
}

// Match is a place in a file that a query matched.
type Match struct {
	Line, EndLine int
	Start, End    uint // byte offsets

	texts map[string][]string // by capture
}

// Text returns the code of a capture, or "" when it took no part in the match.
// The texts of a capture that matched several nodes are separated by commas.
func (m Match) Text(capture string) string {
	return strings.Join(m.texts[capture], ", ")
}

func newMatch(captures []sitter.QueryCapture, names []string, content []byte) Match {
	texts := map[string][]string{}
	var all, issue []sitter.Node
	for _, capture := range captures {
		name := names[capture.Index]
		texts[name] = append(texts[name], capture.Node.Utf8Text(content))
		all = append(all, capture.Node)
		if name == issueCapture {
			issue = append(issue, capture.Node)
		}
	}
	if len(issue) > 0 {
		all = issue
	}
	first, last := all[0], all[0]
	for _, node := range all {
		if node.StartByte() < first.StartByte() {
			first = node
		}
		if node.EndByte() > last.EndByte() {
			last = node
		}
	}
	return Match{
		Line: int(first.StartPosition().Row) + 1, EndLine: endLine(last),
		Start: first.StartByte(), End: last.EndByte(),
		texts: texts,
	}
}

// endLine returns the last line that has code of the node. A node can also
// contain the line break after that line.
func endLine(node sitter.Node) int {
	end := node.EndPosition()
	if end.Column == 0 && end.Row > node.StartPosition().Row {
		return int(end.Row)
	}
	return int(end.Row) + 1
}
