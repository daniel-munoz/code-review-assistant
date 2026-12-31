package javascript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

// The reports of Istanbul, which Jest and Vitest use, that have coverage per
// file: the json-summary reporter writes percentages, and the json reporter
// writes how often each statement ran.
const (
	summaryReport  = "coverage-summary.json"
	detailedReport = "coverage-final.json"
)

// report is a coverage report on the disk.
type report struct {
	path string
	info os.FileInfo
}

// reports are the coverage reports of a project, the preferred ones first.
type reports []report

func findReports(projectPath string) reports {
	var found reports
	for _, path := range []string{
		filepath.Join(projectPath, "coverage", summaryReport),
		filepath.Join(projectPath, "coverage", detailedReport),
		filepath.Join(projectPath, ".coverage", summaryReport),
	} {
		if info, err := os.Stat(path); err == nil {
			found = append(found, report{path, info})
		}
	}
	return found
}

// newSince returns the path of the first report that was written after before
// was taken, or "". Any other report has the numbers of an earlier run. It
// compares files and not the clock, which can differ from that of the disk.
func (r reports) newSince(before reports) string {
	for _, now := range r {
		if !before.has(now) {
			return now.path
		}
	}
	return ""
}

func (r reports) has(other report) bool {
	for _, known := range r {
		if known.path == other.path {
			return known.info.ModTime().Equal(other.info.ModTime()) && known.info.Size() == other.info.Size()
		}
	}
	return false
}

// readReport reads the coverage of each file, and the total, from a report.
func readReport(path, projectPath string) ([]*coverage.PackageCoverage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read coverage file: %w", err)
	}
	read := readSummary
	if filepath.Base(path) == detailedReport {
		read = readDetails
	}
	percentages, err := read(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse coverage JSON: %w", err)
	}

	inProject, err := pathInProject(projectPath)
	if err != nil {
		return nil, err
	}

	var results []*coverage.PackageCoverage
	if total, ok := percentages[totalKey]; ok {
		results = append(results, &coverage.PackageCoverage{PackagePath: coverage.Total, Coverage: total})
	}
	for file, percentage := range percentages {
		if file == totalKey {
			continue
		}
		results = append(results, &coverage.PackageCoverage{PackagePath: inProject(file), Coverage: percentage})
	}
	return results, nil
}

// pathInProject returns a function that makes the paths in a report relative
// to the project. They are absolute, also when projectPath isn't, and Jest
// resolves the links in them.
func pathInProject(projectPath string) (func(file string) string, error) {
	root, err := filepath.Abs(projectPath)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve project path %s: %w", projectPath, err)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	return func(file string) string {
		if relative, err := filepath.Rel(realRoot, file); err == nil && filepath.IsLocal(relative) {
			return relative
		}
		if relative, err := filepath.Rel(root, file); err == nil {
			return relative
		}
		return file
	}, nil
}

// totalKey is the entry of a summary that is for all files together.
const totalKey = "total"

// readSummary returns the percentages in a coverage-summary.json by file.
func readSummary(data []byte) (map[string]float64, error) {
	type count struct {
		Pct float64 `json:"pct"`
	}
	var files map[string]struct {
		Statements count `json:"statements"`
		Lines      count `json:"lines"`
	}
	if err := json.Unmarshal(data, &files); err != nil {
		return nil, err
	}
	percentages := make(map[string]float64, len(files))
	for file, covered := range files {
		percentages[file] = covered.Statements.Pct
		if covered.Statements.Pct == 0 && file != totalKey {
			percentages[file] = covered.Lines.Pct
		}
	}
	return percentages, nil
}

// readDetails calculates what readSummary reads, from a coverage-final.json.
func readDetails(data []byte) (map[string]float64, error) {
	var files map[string]struct {
		Statements map[string]int `json:"s"` // how often each one ran
	}
	if err := json.Unmarshal(data, &files); err != nil {
		return nil, err
	}
	percentages := make(map[string]float64, len(files)+1)
	var allCovered, all int
	for file, details := range files {
		covered := 0
		for _, runs := range details.Statements {
			if runs > 0 {
				covered++
			}
		}
		percentages[file] = percentage(covered, len(details.Statements))
		allCovered += covered
		all += len(details.Statements)
	}
	if len(files) > 0 {
		percentages[totalKey] = percentage(allCovered, all)
	}
	return percentages, nil
}

// percentage rounds like Istanbul, so that both reports give the same number:
// down to two decimals, and 100 if there is nothing to cover.
func percentage(covered, total int) float64 {
	const (
		all        = 100
		hundredths = 100
	)
	if total == 0 {
		return all
	}
	return float64(covered*all*hundredths/total) / hundredths
}
