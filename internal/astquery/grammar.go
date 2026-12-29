package astquery

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unsafe"

	kotlinlang "github.com/tree-sitter-grammars/tree-sitter-kotlin/bindings/go"
	sitter "github.com/tree-sitter/go-tree-sitter"
	golang "github.com/tree-sitter/tree-sitter-go/bindings/go"
	javalang "github.com/tree-sitter/tree-sitter-java/bindings/go"
	pythonlang "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tslang "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// grammar is one of the tree-sitter grammars of a language.
type grammar struct {
	extensions []string // files it parses, or none for all others
	load       func() *sitter.Language
}

func newGrammar(language func() unsafe.Pointer, extensions ...string) *grammar {
	return &grammar{
		extensions: extensions,
		load:       sync.OnceValue(func() *sitter.Language { return sitter.NewLanguage(language()) }),
	}
}

// grammars holds the grammars of each language, by the name that --language
// takes. The last one of a language has no extensions.
var grammars = map[string][]*grammar{
	"go":     {newGrammar(golang.Language)},
	"python": {newGrammar(pythonlang.Language)},
	"javascript": {
		newGrammar(tslang.LanguageTSX, ".jsx", ".tsx"),
		newGrammar(tslang.LanguageTypescript),
	},
	"kotlin": {newGrammar(kotlinlang.Language)},
	"java":   {newGrammar(javalang.Language)},
}

// Languages returns the languages that queries can be written for.
func Languages() []string {
	return []string{"go", "python", "javascript", "kotlin", "java"}
}

func grammarsOf(language string) ([]*grammar, error) {
	found, ok := grammars[language]
	if !ok {
		return nil, fmt.Errorf("unknown language %q (valid: %s)", language, strings.Join(Languages(), ", "))
	}
	return found, nil
}

// grammarFor returns the grammar that parses the file at path.
func grammarFor(language, path string) (*grammar, error) {
	all, err := grammarsOf(language)
	if err != nil {
		return nil, err
	}
	for _, g := range all {
		if slices.Contains(g.extensions, filepath.Ext(path)) {
			return g, nil
		}
	}
	return all[len(all)-1], nil
}

// nodeTypes lists what a query can call a node: its type, or the text of a
// token such as "==".
func (g *grammar) nodeTypes() []string {
	language := g.load()
	var names []string
	for id := uint32(0); id < language.NodeKindCount(); id++ {
		if kind := uint16(id); language.NodeKindIsVisible(kind) || language.NodeKindIsSupertype(kind) {
			names = append(names, language.NodeKindForId(kind))
		}
	}
	return names
}

func (g *grammar) fields() []string {
	language := g.load()
	var names []string
	for id := uint32(1); id <= language.FieldCount(); id++ { // 0 means no field
		names = append(names, language.FieldNameForId(uint16(id)))
	}
	return names
}
