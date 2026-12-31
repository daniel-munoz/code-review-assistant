package jvm

import (
	"encoding/xml"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

// jacocoReport models the subset of the JaCoCo XML format we need. Kover's
// XML report uses the same format, so one parser serves both tools.
// Counters that are DIRECT children of <package> are package totals, over the
// files of every language. <class> children carry their own and are ignored.
//
// The XMLName tag pins the expected root element so that non-JaCoCo XML
// (e.g. accidentally swept up by a future glob) fails loudly instead of
// silently parsing to zero packages.
type jacocoReport struct {
	XMLName  xml.Name        `xml:"report"`
	Groups   []jacocoGroup   `xml:"group"`
	Packages []jacocoPackage `xml:"package"`
}

// jacocoGroup nests arbitrarily in aggregate reports
// (jacoco-report-aggregation, multi-project Kover builds).
type jacocoGroup struct {
	Groups   []jacocoGroup   `xml:"group"`
	Packages []jacocoPackage `xml:"package"`
}

type jacocoPackage struct {
	Name     string          `xml:"name,attr"`
	Files    []jacocoFile    `xml:"sourcefile"`
	Counters []jacocoCounter `xml:"counter"`
}

// countersFor returns the counters of the source files with the extension. ok is
// false if the package has none. A package that doesn't list its files is
// counted as a whole.
func (p *jacocoPackage) countersFor(extension string) (counters []jacocoCounter, ok bool) {
	if len(p.Files) == 0 {
		return p.Counters, true
	}
	for _, file := range p.Files {
		if strings.HasSuffix(file.Name, extension) {
			counters = append(counters, file.Counters...)
			ok = true
		}
	}
	return counters, ok
}

type jacocoFile struct {
	Name     string          `xml:"name,attr"`
	Counters []jacocoCounter `xml:"counter"`
}

type jacocoCounter struct {
	Type    string `xml:"type,attr"`
	Missed  int    `xml:"missed,attr"`
	Covered int    `xml:"covered,attr"`
}

// lineTally accumulates LINE counters for one package across reports
// (multi-module builds produce one report per module).
type lineTally struct {
	covered int
	missed  int
	hasLine bool
}

// collectPackages flattens a report's package list, descending into
// arbitrarily nested <group> elements.
func collectPackages(groups []jacocoGroup, packages []jacocoPackage) []jacocoPackage {
	all := append([]jacocoPackage{}, packages...)
	for _, g := range groups {
		all = append(all, collectPackages(g.Groups, g.Packages)...)
	}
	return all
}

// packageTallies holds the lines of each package, by name.
type packageTallies map[string]*lineTally

// add counts the lines of pkg in files with the extension, and reports whether
// the package has any.
func (t packageTallies) add(pkg jacocoPackage, extension string) bool {
	counters, ok := pkg.countersFor(extension)
	if !ok {
		return false
	}
	// JaCoCo names packages with slashes: com/example/alpha
	name := strings.ReplaceAll(pkg.Name, "/", ".")
	if name == "" {
		name = RootPackage
	}
	tally := t[name]
	if tally == nil {
		tally = &lineTally{}
		t[name] = tally
	}
	for _, counter := range counters {
		if counter.Type == "LINE" {
			tally.covered += counter.Covered
			tally.missed += counter.Missed
			tally.hasLine = true
		}
	}
	return true
}

// coverage returns the percentage of covered lines. A package without lines to
// measure is skipped.
func (t packageTallies) coverage() []*coverage.PackageCoverage {
	var results []*coverage.PackageCoverage
	for name, tally := range t {
		result := &coverage.PackageCoverage{PackagePath: name}
		if total := tally.covered + tally.missed; tally.hasLine && total > 0 {
			result.Coverage = float64(tally.covered) / float64(total) * constants.PercentageMultiplier
		} else {
			result.Skipped = true
		}
		results = append(results, result)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].PackagePath < results[j].PackagePath })
	return results
}

// parseReports reads JaCoCo/Kover XML reports and produces per-package
// coverage of the source files with the given extension. Duplicate packages
// across reports are merged by summing their LINE counters before computing the
// percentage.
func parseReports(extension string, paths []string) ([]*coverage.PackageCoverage, error) {
	tallies := packageTallies{}
	missing := "packages found"
	for _, path := range paths {
		packages, err := readReport(path)
		if err != nil {
			return nil, err
		}
		for _, pkg := range packages {
			if !tallies.add(pkg, extension) {
				missing = "of " + extension + " files"
			}
		}
	}
	if len(tallies) == 0 {
		return nil, fmt.Errorf("no coverage %s in reports: %s", missing, strings.Join(paths, ", "))
	}
	return tallies.coverage(), nil
}

// reportName returns the name that a report has inside, or "".
func reportName(path string) string {
	var report struct {
		Name string `xml:"name,attr"`
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = xml.Unmarshal(data, &report) // What isn't a report has no name
	}
	return report.Name
}

// readReport returns the packages of a JaCoCo/Kover XML report.
func readReport(path string) ([]jacocoPackage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read coverage report %s: %w", path, err)
	}
	var report jacocoReport
	if err := xml.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("failed to parse coverage report %s: %w", path, err)
	}
	return collectPackages(report.Groups, report.Packages), nil
}
