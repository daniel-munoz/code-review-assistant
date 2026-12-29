package parser

import (
	"go/scanner"
	"go/token"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
)

// Score sets the Halstead volume and the maintainability index from what was
// counted in the function. It needs Lines and Complexity. Documentation inside
// the function doesn't count as part of its length.
func (fm *FunctionMetrics) Score(counted *maintainability.Counter) {
	fm.HalsteadVolume = counted.Volume()
	index := maintainability.Index(fm.HalsteadVolume, fm.Complexity, fm.Lines-counted.DocumentationLines(), counted.CommentLines())
	fm.Maintainability = &index
}

// scoreGoFunction scores a function from its source code.
func scoreGoFunction(fm *FunctionMetrics, code []byte) {
	file := token.NewFileSet().AddFile("", -1, len(code))
	var tokens scanner.Scanner
	tokens.Init(file, code, nil, scanner.ScanComments)
	counter := maintainability.NewCounter()
	for {
		pos, tok, text := tokens.Scan()
		switch {
		case tok == token.EOF:
			fm.Score(counter)
			return
		case tok == token.COMMENT:
			first := file.Line(pos)
			counter.Comment(first, first+strings.Count(text, "\n"))
		case tok == token.SEMICOLON && text == "\n": // Not written, the scanner adds it
		case tok == token.RPAREN || tok == token.RBRACK || tok == token.RBRACE: // A pair of brackets counts once
		case tok.IsLiteral():
			counter.Operand(text)
		default:
			counter.Operator(tok.String())
		}
	}
}
