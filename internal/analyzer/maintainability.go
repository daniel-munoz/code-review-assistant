package analyzer

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// MaintainabilityReport has the maintainability index of everything but the
// files and functions, which have their own. It is nil, and absent from JSON,
// if there are no functions.
type MaintainabilityReport struct {
	Score           float64                    `json:"score"` // Average of the files that have functions
	Category        maintainability.Category   `json:"category"`
	Functions       CategoryCounts             `json:"functions"`
	LowestFunctions []*FunctionMaintainability `json:"lowest_functions"` // Lowest first, without the category high
	Packages        []*PackageMaintainability  `json:"packages"`         // Lowest first
}

// CategoryCounts is how many functions each category has.
type CategoryCounts struct {
	High   int `json:"high"`
	Medium int `json:"medium"`
	Low    int `json:"low"`
}

// FunctionMaintainability is a function in the list of those with the lowest index.
type FunctionMaintainability struct {
	File           string                   `json:"file"`
	Function       string                   `json:"function"`
	Line           int                      `json:"line"`
	Score          float64                  `json:"score"`
	Category       maintainability.Category `json:"category"`
	Complexity     int                      `json:"complexity"`
	Lines          int                      `json:"lines"`
	HalsteadVolume float64                  `json:"halstead_volume"`
}

// PackageMaintainability is the index of a directory, without those inside it.
type PackageMaintainability struct {
	Path     string                   `json:"path"`
	Score    float64                  `json:"score"` // Average of the files that have functions
	Category maintainability.Category `json:"category"`
	Files    int                      `json:"files"` // That have functions
}

// fileMaintainability returns the average index of the functions of a file, or
// nil if it has none.
func fileMaintainability(file *parser.FileMetrics) *float64 {
	var scores []float64
	for _, fn := range file.Functions {
		if fn.Maintainability != nil {
			scores = append(scores, *fn.Maintainability)
		}
	}
	if len(scores) == 0 {
		return nil
	}
	average := maintainability.Average(scores)
	return &average
}

// maintainabilityOf returns the report on the given files.
func maintainabilityOf(files []*FileAnalysis) *MaintainabilityReport {
	report := &MaintainabilityReport{LowestFunctions: []*FunctionMaintainability{}, Packages: []*PackageMaintainability{}}
	var all []float64
	packages := map[string][]float64{}
	for _, file := range files {
		if file.Maintainability == nil {
			continue
		}
		all = append(all, *file.Maintainability)
		dir := filepath.Dir(file.Path)
		packages[dir] = append(packages[dir], *file.Maintainability)
		report.addFunctions(file)
	}
	if len(all) == 0 {
		return nil
	}
	report.Score = maintainability.Average(all)
	report.Category = maintainability.CategoryOf(report.Score)

	for _, dir := range slices.Sorted(maps.Keys(packages)) {
		score := maintainability.Average(packages[dir])
		report.Packages = append(report.Packages, &PackageMaintainability{
			Path: dir, Score: score, Category: maintainability.CategoryOf(score), Files: len(packages[dir]),
		})
	}
	slices.SortStableFunc(report.Packages, func(a, b *PackageMaintainability) int { return cmp.Compare(a.Score, b.Score) })
	slices.SortStableFunc(report.LowestFunctions, func(a, b *FunctionMaintainability) int {
		return cmp.Or(cmp.Compare(a.Score, b.Score), cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	report.LowestFunctions = report.LowestFunctions[:min(len(report.LowestFunctions), constants.LowestFunctionsLimit)]
	return report
}

// addFunctions counts the functions of a file, and lists those that are not in
// the category high.
func (r *MaintainabilityReport) addFunctions(file *FileAnalysis) {
	for _, fn := range file.Metrics.Functions {
		if fn.Maintainability == nil {
			continue
		}
		category := maintainability.CategoryOf(*fn.Maintainability)
		switch category {
		case maintainability.High:
			r.Functions.High++
			continue
		case maintainability.Medium:
			r.Functions.Medium++
		case maintainability.Low:
			r.Functions.Low++
		}
		r.LowestFunctions = append(r.LowestFunctions, &FunctionMaintainability{
			File: file.Path, Function: fn.FullName(), Line: fn.StartLine, Score: *fn.Maintainability, Category: category,
			Complexity: fn.Complexity, Lines: fn.Lines, HalsteadVolume: fn.HalsteadVolume,
		})
	}
}

// maintainabilityIssue returns nil for a function that reaches the minimum. A
// minimum of 0 turns the check off.
func maintainabilityIssue(file *parser.FileMetrics, fn *parser.FunctionMetrics, minimum int) *Issue {
	if fn.Maintainability == nil || *fn.Maintainability >= float64(minimum) {
		return nil
	}
	return &Issue{
		Severity:  "warning",
		Type:      "low_maintainability",
		File:      file.FilePath,
		Line:      fn.StartLine,
		EndLine:   fn.EndLine,
		Function:  fn.FullName(),
		Message:   "Function has a low maintainability index",
		Value:     int(*fn.Maintainability), // Down, so that 64.6 is below 65 and the issue says so
		Threshold: minimum,
	}
}
