package formula

import (
	"maps"
	"slices"
)

// The levels that a formula can be calculated for.
const (
	File    Level = "file"
	Package Level = "package" // A directory, without those inside it
	Project Level = "project"
)

// Level is what a formula gives a number for.
type Level string

// Levels returns the names of all levels.
func Levels() []string { return []string{string(File), string(Package), string(Project)} }

// Kind is what a name is measured for, and so what an aggregation goes over.
type Kind int

// The kinds, from the coarsest to the finest. An item has the values of the
// coarser ones too: a function has the lines of code and the coverage of its file.
const (
	Coverages Kind = iota // Each package in some languages, and each file in others
	Files
	Functions
)

// name is a number that formulas can use.
type name struct {
	kind Kind
	// levels are those with one number for it. On the others, it needs an
	// aggregation.
	levels []Level
}

var (
	everyLevel = []Level{File, Package, Project}

	names = map[string]name{
		"complexity":       {kind: Functions},
		"parameters":       {kind: Functions},
		"return_values":    {kind: Functions},
		"function_lines":   {kind: Functions},
		"halstead_volume":  {kind: Functions},
		"maintainability":  {kind: Functions, levels: everyLevel},
		"lines":            {kind: Files, levels: everyLevel},
		"loc":              {kind: Files, levels: everyLevel},
		"comment_lines":    {kind: Files, levels: everyLevel},
		"blank_lines":      {kind: Files, levels: everyLevel},
		"functions":        {kind: Files, levels: everyLevel},
		"imports":          {kind: Files, levels: everyLevel},
		"duplicated_lines": {kind: Files, levels: everyLevel},
		"changed_lines":    {kind: Files, levels: everyLevel},
		"commits":          {kind: Files, levels: []Level{File}},
		"churn":            {kind: Files, levels: []Level{File}},
		"hotspot":          {kind: Files, levels: []Level{File}},
		"coverage":         {kind: Coverages, levels: everyLevel},
	}
)

// Names returns the names of all numbers that formulas can use, sorted.
func Names() []string { return slices.Sorted(maps.Keys(names)) }

// knownWords are all words that can be in a formula.
func knownWords() []string {
	words := slices.Concat(Names(), []string{ifWord, "and", "or", "not"})
	return append(words, slices.Sorted(maps.Keys(aggregations))...)
}
