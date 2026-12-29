package review

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// How many lines to show around an issue
const (
	linesBefore       = 3
	linesAfter        = 3
	linesFromFunction = 8 // After the first line of a function
)

const (
	tabWidth       = 4
	maxHighlighted = 512 << 10 // Bytes. Longer files are shown without colors
)

// colors are the ANSI colors of code, which follow the theme of the terminal.
// Types that aren't here, or in a category or subcategory here, get none.
var colors = map[chroma.TokenType]string{
	chroma.Keyword:       "35", // Magenta
	chroma.LiteralString: "32", // Green
	chroma.LiteralNumber: "36", // Cyan
	chroma.Comment:       "90", // Gray
	chroma.NameFunction:  "34", // Blue
	chroma.NameClass:     "34",
	chroma.NameDecorator: "33", // Yellow
}

const (
	bold  = "1"
	faint = "2"
)

// painter adds colors, unless it is off.
type painter bool

func (on painter) paint(code, text string) string {
	if !bool(on) || code == "" || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// codeAt returns the lines around an issue, numbered, with a mark at its own.
// For an issue about a whole file it is the start of the file.
func codeAt(issue *analyzer.Issue, width int, paint painter) string {
	content, err := source.ReadFile(issue.File)
	if err != nil {
		return fmt.Sprintf("(can't show the code: %v)\n", err)
	}
	lines := tokenLines(issue.File, string(content), bool(paint))

	first, last := issue.Line-linesBefore, issue.Line+linesAfter
	if issue.Function != "" && issue.EndLine > 0 {
		last = issue.Line + linesFromFunction
	}
	first, last = max(first, 1), min(last, len(lines))

	digits := len(fmt.Sprint(last))
	var out strings.Builder
	for n := first; n <= last; n++ {
		mark, style := " ", faint
		if n == issue.Line {
			mark, style = ">", bold
		}
		gutter := fmt.Sprintf(" %s %*d | ", mark, digits, n)
		text := paintLine(lines[n-1], width-len(gutter)-1, paint)
		out.WriteString(strings.TrimRight(paint.paint(style, gutter)+text, " ") + "\n")
	}
	return out.String()
}

// tokenLines splits the content into lines of tokens.
func tokenLines(file, content string, highlight bool) [][]chroma.Token {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimSuffix(content, "\n")
	tokens := []chroma.Token{{Type: chroma.Text, Value: content}}
	if lexer := lexers.Match(file); highlight && lexer != nil && len(content) <= maxHighlighted {
		if iterator, err := lexer.Tokenise(nil, content); err == nil {
			tokens = iterator.Tokens()
		}
	}
	return chroma.SplitTokensIntoLines(tokens)
}

// paintLine returns at most width characters of the line.
func paintLine(line []chroma.Token, width int, paint painter) string {
	var out strings.Builder
	column := 0
	for _, token := range line {
		var text strings.Builder
		for _, r := range strings.TrimSuffix(token.Value, "\n") {
			if column >= width {
				break
			}
			if r == '\t' {
				spaces := tabWidth - column%tabWidth
				text.WriteString(strings.Repeat(" ", spaces))
				column += spaces
				continue
			}
			text.WriteRune(visible(r))
			column++
		}
		out.WriteString(paint.paint(colorOf(token.Type), text.String()))
	}
	return out.String()
}

func colorOf(kind chroma.TokenType) string {
	for _, k := range []chroma.TokenType{kind, kind.SubCategory(), kind.Category()} {
		if color, ok := colors[k]; ok {
			return color
		}
	}
	return ""
}

// visible replaces what could change the terminal, such as the start of an
// escape sequence.
func visible(r rune) rune {
	if unicode.IsPrint(r) {
		return r
	}
	return unicode.ReplacementChar
}

func printable(s string) string { return strings.Map(visible, s) }
