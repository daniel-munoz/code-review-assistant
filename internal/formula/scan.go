package formula

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokenKind int

const (
	endToken tokenKind = iota
	numberToken
	wordToken
	symbolToken
)

type token struct {
	kind     tokenKind
	text     string
	position int // Of its first character, from 1
	number   float64
}

var (
	tokenPattern = regexp.MustCompile(`^(?:([0-9.]+)|([A-Za-z_][A-Za-z0-9_]*)|(<=|>=|==|!=|[-+*/%()<>,]))`)

	// otherSpelling has what people may write in place of what formulas have.
	otherSpelling = map[string]string{"&&": "and", "||": "or", "=": "==", "!": "not"}
)

// scan splits a formula into tokens. The last one marks the end.
func scan(source string) ([]token, error) {
	const (
		numberGroup, wordGroup = 1, 2 // In tokenPattern
		bits                   = 64
	)
	var tokens []token
	position := 1
	for source != "" {
		first, size := utf8.DecodeRuneInString(source)
		if unicode.IsSpace(first) {
			source = source[size:]
			position++
			continue
		}
		match := tokenPattern.FindStringSubmatch(source)
		if match == nil {
			return nil, unexpected(source, position)
		}
		t := token{kind: symbolToken, text: match[0], position: position}
		switch {
		case match[numberGroup] != "":
			number, err := strconv.ParseFloat(t.text, bits)
			if err != nil {
				return nil, fmt.Errorf("%q is not a number", t.text)
			}
			t.kind, t.number = numberToken, number
		case match[wordGroup] != "":
			t.kind = wordToken
		}
		tokens = append(tokens, t)
		source = source[len(t.text):]
		position += len(t.text)
	}
	return append(tokens, token{kind: endToken, position: position}), nil
}

// unexpected describes the start of source, which no token has.
func unexpected(source string, position int) error {
	for text, use := range otherSpelling {
		if strings.HasPrefix(source, text) {
			return fmt.Errorf("unexpected %q at position %d; use %s", text, position, use)
		}
	}
	first, _ := utf8.DecodeRuneInString(source)
	return fmt.Errorf("unexpected %q at position %d", string(first), position)
}
