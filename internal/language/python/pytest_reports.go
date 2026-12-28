package python

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// coverageReport is the part of coverage.py's JSON report that CRA uses. File
// paths are relative to the project.
type coverageReport struct {
	Files map[string]struct {
		Summary struct {
			Statements int     `json:"num_statements"`
			Percent    float64 `json:"percent_covered"`
		} `json:"summary"`
	} `json:"files"`
}

// parseCoverageReport returns the coverage of each file in the report, sorted
// by path. It leaves out excluded files, such as the tests themselves, and
// files without statements, which count as 100% and would raise the average.
func parseCoverageReport(data []byte, excludePatterns []string) ([]*coverage.PackageCoverage, error) {
	var report coverageReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("cannot parse the coverage report: %w", err)
	}

	var results []*coverage.PackageCoverage
	for path, file := range report.Files {
		path = strings.ReplaceAll(path, `\`, "/")
		if file.Summary.Statements == 0 || parser.ShouldExclude(path, ".", excludePatterns) {
			continue
		}
		results = append(results, &coverage.PackageCoverage{PackagePath: path, Coverage: file.Summary.Percent})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].PackagePath < results[j].PackagePath })
	return results, nil
}

// testCounts are the totals of pytest's JUnit report. A test file that doesn't
// load counts as one test with an error.
type testCounts struct {
	Total    int `xml:"tests,attr"`
	Failures int `xml:"failures,attr"`
	Errors   int `xml:"errors,attr"`
}

// noneRan reports whether every test stopped with an error before it ran.
func (c testCounts) noneRan() bool {
	return c.Total > 0 && c.Errors >= c.Total
}

// readTestCounts reads the counts, which stay zero without a usable report.
func readTestCounts(path string) testCounts {
	var report struct {
		Suite testCounts `xml:"testsuite"`
	}
	data, err := os.ReadFile(path)
	if err != nil || xml.Unmarshal(data, &report) != nil {
		return testCounts{}
	}
	return report.Suite
}
