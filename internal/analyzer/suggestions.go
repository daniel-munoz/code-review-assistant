package analyzer

import (
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer/detectors"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
	"github.com/daniel-munoz/code-review-assistant/internal/suggest"
)

// Suggestion is how to refactor the code that an issue is about.
type Suggestion = detectors.Suggestion

const (
	highComplexity    = "high_complexity"
	longFunction      = "long_function"
	tooManyParameters = "too_many_parameters"
	deepNesting       = "deep_nesting"
)

// SuggestionOptions is what AddSuggestions needs to know about a run.
type SuggestionOptions struct {
	Files   []SourceFile // Those of the result, with their languages
	Limits  func(*Issue) suggest.Limits
	Workers int
}

// AddSuggestions adds how to refactor a function to the issues about its
// length, complexity, nesting and parameters. An issue gets nothing if nothing
// fits. A function that is too long and too complex gets it once.
func AddSuggestions(result *AnalysisResult, opts SuggestionOptions) {
	s := &suggester{SuggestionOptions: opts, functions: map[string]map[int]suggest.Function{}, issues: map[string][]*Issue{}}
	for _, file := range result.Files {
		s.addFile(file)
	}
	for _, issue := range result.Issues {
		s.issues[issue.File] = append(s.issues[issue.File], issue)
	}
	compare := map[string]bool{} // The languages with functions that take too many parameters
	for _, file := range opts.Files {
		if slices.ContainsFunc(s.issues[file.Path], func(i *Issue) bool { return i.Type == tooManyParameters }) {
			compare[file.Language] = true
		}
	}

	found := make([][]suggest.Signature, len(opts.Files))
	processFiles(opts.Workers, len(opts.Files), nil, func(i int) error {
		found[i] = s.readFile(opts.Files[i], compare[opts.Files[i].Language])
		return nil
	})
	signatures := map[string][]suggest.Signature{}
	for i, file := range opts.Files {
		signatures[file.Language] = append(signatures[file.Language], found[i]...)
	}
	for _, file := range opts.Files {
		s.groupParameters(file, signatures[file.Language])
	}
}

type suggester struct {
	SuggestionOptions
	functions map[string]map[int]suggest.Function // By file and line
	issues    map[string][]*Issue                 // By file
}

func (s *suggester) addFile(file *FileAnalysis) {
	functions := map[int]suggest.Function{}
	for _, fn := range file.Metrics.Functions {
		functions[fn.StartLine] = suggest.Function{
			Name: fn.FullName(), Line: fn.StartLine, EndLine: fn.EndLine, Complexity: fn.Complexity, Parameters: fn.Parameters,
		}
	}
	s.functions[file.Path] = functions
}

// readFile adds the suggestions that only need the file. With compare, it also
// returns the signatures of the functions. The rest of the run reports a file
// that can't be read.
func (s *suggester) readFile(file SourceFile, compare bool) (signatures []suggest.Signature) {
	if !compare && !slices.ContainsFunc(s.issues[file.Path], hasSuggestions) {
		return nil
	}
	code, err := parseSource(file)
	if err != nil {
		return nil
	}
	defer code.Close()
	for _, issue := range s.issues[file.Path] {
		if suggestion := s.suggest(code, issue); suggestion != nil {
			issue.Suggestions = []*Suggestion{suggestion}
		}
	}
	if compare {
		for _, fn := range s.functions[file.Path] {
			signatures = append(signatures, code.Signature(file.Path, fn))
		}
		slices.SortFunc(signatures, func(a, b suggest.Signature) int { return a.Line - b.Line })
	}
	return signatures
}

func parseSource(file SourceFile) (*suggest.Source, error) {
	content, err := source.ReadFile(file.Path)
	if err != nil {
		return nil, err
	}
	return suggest.Parse(file.Language, file.Path, content)
}

func hasSuggestions(issue *Issue) bool {
	return issue.Type == highComplexity || issue.Type == longFunction || issue.Type == deepNesting
}

func (s *suggester) suggest(code *suggest.Source, issue *Issue) *Suggestion {
	fn, ok := s.functions[issue.File][issue.Line]
	switch {
	case !ok:
	case issue.Type == highComplexity:
		return code.Extract(fn, s.Limits(issue))
	case issue.Type == longFunction:
		limits := s.Limits(issue)
		if s.isComplex(issue) { // That issue has the hint, unless it only helps with the length
			if code.Extract(fn, limits) != nil {
				return nil
			}
			limits.ForLength = true
		}
		return code.Extract(fn, limits)
	case issue.Type == deepNesting:
		return code.Flatten(fn, issue.Threshold)
	}
	return nil
}

// isComplex reports whether there is an issue about the complexity of the same
// function.
func (s *suggester) isComplex(issue *Issue) bool {
	return slices.ContainsFunc(s.issues[issue.File], func(other *Issue) bool {
		return other.Type == highComplexity && other.Line == issue.Line
	})
}

// groupParameters compares the functions of a file that take too many
// parameters with all others in its language.
func (s *suggester) groupParameters(file SourceFile, signatures []suggest.Signature) {
	for _, issue := range s.issues[file.Path] {
		if issue.Type != tooManyParameters {
			continue
		}
		of := slices.IndexFunc(signatures, func(f suggest.Signature) bool { return f.Path == file.Path && f.Line == issue.Line })
		if of < 0 {
			continue
		}
		if suggestion := suggest.Group(signatures[of], signatures); suggestion != nil {
			issue.Suggestions = []*Suggestion{suggestion}
		}
	}
}
