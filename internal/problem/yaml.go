package problem

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Mistake is one mistake in a YAML file.
type Mistake struct {
	Line int
	Text string
	Fix  string // Only of syntax errors
	Key  string // The unknown key, if that is the mistake
}

var (
	mistakeLine  = regexp.MustCompile(`^\s*(?:line (\d+): )?(.*)$`)
	unknownField = regexp.MustCompile(`^field (\S+) not found in type `)
	wrongType    = regexp.MustCompile("^cannot unmarshal !!(.*) into (.*)$")
	duplicateKey = regexp.MustCompile(`^mapping key (".*") already defined at line (\d+)$`)
)

// YAMLMistakes explains an error from reading content with yaml.v3, whose text
// is about Go types and the inside of the parser.
func YAMLMistakes(content []byte, err error) []Mistake {
	text := err.Error()
	_, reason, fromYAML := strings.Cut(text, "yaml: ")
	if !fromYAML {
		return []Mistake{readMistake(text)} // From an UnmarshalYAML method
	}
	list, isList := strings.CutPrefix(reason, "unmarshal errors:\n")
	if !isList {
		return []Mistake{syntaxMistake(content, reason)}
	}
	var mistakes []Mistake
	for _, line := range strings.Split(list, "\n") {
		mistakes = append(mistakes, readMistake(line))
	}
	return mistakes
}

func readMistake(text string) Mistake {
	m := Mistake{Text: text}
	if at := groups(mistakeLine, text); at != nil {
		m.Line, _ = strconv.Atoi(at[0])
		m.Text = at[1]
	}
	if field := groups(unknownField, m.Text); field != nil {
		m.Key, m.Text = field[0], fmt.Sprintf("unknown field %q", field[0])
	} else if types := groups(wrongType, m.Text); types != nil {
		m.Text = fmt.Sprintf("expected %s, got %s", describeType(types[1]), describeValue(types[0]))
	} else if key := groups(duplicateKey, m.Text); key != nil {
		m.Text = fmt.Sprintf("%s is already on line %s", key[0], key[1])
	}
	return m
}

// groups returns what the groups of the pattern match, or nil.
func groups(pattern *regexp.Regexp, text string) []string {
	if match := pattern.FindStringSubmatch(text); match != nil {
		return match[1:]
	}
	return nil
}

func describeType(name string) string {
	known := map[string]string{"int": "a whole number", "float64": "a number", "bool": "true or false", "string": "text"}
	switch {
	case known[name] != "":
		return known[name]
	case strings.HasPrefix(name, "[]"):
		return "a list"
	}
	return "a section"
}

// describeValue describes a value of a file from its tag and, unless it is a list
// or section, its text in backquotes.
func describeValue(value string) string {
	switch tag, text, _ := strings.Cut(value, " "); tag {
	case "seq":
		return "a list"
	case "map":
		return "a section"
	default:
		return strconv.Quote(strings.Trim(text, "`"))
	}
}

// syntaxFixes say what to do about the parser's complaints.
var syntaxFixes = []struct{ complaint, fix string }{
	{"character that cannot start any token", "indent with spaces instead of tabs, and put text that starts with a special character in quotes"},
	{"mapping values are not allowed", "check the indentation, and put text with a colon in quotes"},
	{"expected node content", closeBracket},
	{"expected ',' or", closeBracket},
	{"unexpected end of stream", closeBracket},
	{"could not find expected ':'", "write each setting as name: value"},
	{"expected key", "line up the settings of a section, and close every bracket"},
}

const (
	closeBracket = "close the bracket or quote that is open on or before this line"
	checkSyntax  = "check the indentation, brackets and quotes around this line"
)

func syntaxMistake(content []byte, reason string) Mistake {
	at := readMistake(reason)
	m := Mistake{Line: 1, Text: "this is not valid YAML", Fix: checkSyntax}
	if at.Line > 0 {
		m.Line = at.Line
		if strings.HasPrefix(at.Text, "did not find expected") {
			m.Line++ // The parser counts these lines from 0, unlike the others
		}
	}
	m.Line = lastText(content, m.Line)
	for _, known := range syntaxFixes {
		if strings.Contains(at.Text, known.complaint) {
			m.Fix = known.fix
			break
		}
	}
	return m
}

// lastText returns line, or the last one before it that has text: something that
// is never closed only fails at the end of the file.
func lastText(content []byte, line int) int {
	lines := strings.Split(string(content), "\n")
	line = min(line, len(lines))
	for line > 1 && strings.TrimSpace(lines[line-1]) == "" {
		line--
	}
	return line
}
