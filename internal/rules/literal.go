package rules

import (
	"bytes"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Searching a file for plain text is much faster than running a regular
// expression over it. So a rule first looks for text that every match of its
// pattern contains, and skips the files that have none of it.

// literal is a piece of text in a pattern.
type literal struct {
	text string // in lower case when fold is set
	fold bool   // ignore case
}

// requiredLiterals returns texts of which every match contains at least one,
// or nil when there is no such list.
func requiredLiterals(re *regexp.Regexp) []literal {
	parsed, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return nil
	}
	return literalsOf(parsed)
}

func literalsOf(re *syntax.Regexp) (literals []literal) {
	switch re.Op {
	case syntax.OpLiteral:
		literals = literalOf(re)
	case syntax.OpCapture, syntax.OpPlus:
		literals = literalsOf(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min > 0 {
			literals = literalsOf(re.Sub[0])
		}
	case syntax.OpConcat:
		literals = longestOf(re.Sub)
	case syntax.OpAlternate:
		literals = allOf(re.Sub)
	}
	return literals
}

func literalOf(re *syntax.Regexp) []literal {
	text := string(re.Rune)
	fold := re.Flags&syntax.FoldCase != 0
	switch {
	case strings.ContainsRune(text, utf8.RuneError):
		return nil // also matches invalid UTF-8
	case fold && strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII }):
		return nil // more ways to fold than lowered covers
	case fold:
		text = strings.ToLower(text)
	}
	return []literal{{text: text, fold: fold}}
}

// longestOf returns the literals of the part that is likely the rarest: the one
// whose shortest text is longest.
func longestOf(parts []*syntax.Regexp) []literal {
	var best []literal
	bestLength := 0
	for _, part := range parts {
		literals := literalsOf(part)
		if length := shortest(literals); length > bestLength {
			best, bestLength = literals, length
		}
	}
	return best
}

func shortest(literals []literal) int {
	length := 0
	for i, l := range literals {
		if i == 0 || len(l.text) < length {
			length = len(l.text)
		}
	}
	return length
}

// allOf returns the literals of every alternative, or nil when one has none.
func allOf(alternatives []*syntax.Regexp) []literal {
	var all []literal
	for _, alternative := range alternatives {
		literals := literalsOf(alternative)
		if literals == nil {
			return nil
		}
		all = append(all, literals...)
	}
	return all
}

// content is the text of one file.
type content struct {
	data  []byte
	lower []byte // set by lowered
}

// newContent returns data with \n line endings, so that $ and . treat Windows
// files like any other.
func newContent(data []byte) *content {
	return &content{data: bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))}
}

// lowered returns the text in lower case. The long s also becomes an s, since
// a pattern that ignores case matches it.
func (c *content) lowered() []byte {
	if c.lower == nil {
		c.lower = bytes.ReplaceAll(bytes.ToLower(c.data), []byte("ſ"), []byte("s"))
	}
	return c.lower
}

// couldMatch reports whether the text has any of the literals. It is true for
// an empty list.
func (c *content) couldMatch(literals []literal) bool {
	for _, l := range literals {
		data := c.data
		if l.fold {
			data = c.lowered()
		}
		if bytes.Contains(data, []byte(l.text)) {
			return true
		}
	}
	return len(literals) == 0
}
