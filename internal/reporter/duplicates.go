package reporter

import (
	"fmt"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// maxListedPlaces is how many places of a group the console and Markdown list.
const maxListedPlaces = 5

// describeDuplicates sums the report up in one line.
func describeDuplicates(report *analyzer.DuplicateReport) string {
	if report.DuplicatedLines == 0 {
		return fmt.Sprintf("No duplicates with at least %d lines and %d tokens.", report.MinLines, report.MinTokens)
	}
	text := fmt.Sprintf("%s%% of the code lines are duplicated (%s of %s)",
		formatFloat(report.Percent), formatNumber(report.DuplicatedLines), formatNumber(report.CodeLines))
	switch groups := len(report.Groups); groups {
	case 0: // The percentage has them all the same
		text += ", but every group is ignored or outside the changed lines"
	case 1:
		text += ", in 1 group"
	default:
		text += fmt.Sprintf(", in %s groups", formatNumber(groups))
	}
	return text
}

func largestDuplicates(report *analyzer.DuplicateReport) []*analyzer.DuplicateGroup {
	return report.Groups[:min(len(report.Groups), constants.TopDuplicatesLimit)]
}

func formatPlace(place analyzer.Place) string {
	return fmt.Sprintf("%s:%d-%d", place.File, place.Line, place.EndLine)
}

// listedPlaces returns the first places of a group, each formatted, and how many
// there are after them.
func listedPlaces(group *analyzer.DuplicateGroup, format func(analyzer.Place) string) []string {
	var lines []string
	for _, place := range group.Places[:min(len(group.Places), maxListedPlaces)] {
		lines = append(lines, format(place))
	}
	if more := len(group.Places) - maxListedPlaces; more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	return lines
}

// printDuplicates prints the largest groups of duplicates with their places.
func (cr *ConsoleReporter) printDuplicates(report *analyzer.DuplicateReport) {
	if report == nil {
		return
	}
	defer fmt.Fprintln(cr.output)
	fmt.Fprintln(cr.output, "DUPLICATE CODE")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
	fmt.Fprintln(cr.output, describeDuplicates(report))
	for i, group := range largestDuplicates(report) {
		rank := fmt.Sprintf("%d. ", i+1)
		fmt.Fprintf(cr.output, "\n%s%s, %d lines, %d places\n", rank, group.Kind, group.Lines, len(group.Places))
		for _, line := range listedPlaces(group, func(p analyzer.Place) string {
			p.File = formatPath(p.File)
			return formatPlace(p)
		}) {
			fmt.Fprintf(cr.output, "%s%s\n", strings.Repeat(" ", len(rank)), line)
		}
	}
}

func (mr *MarkdownReporter) writeDuplicates(report *analyzer.DuplicateReport) {
	if report == nil {
		return
	}
	fmt.Fprintf(mr.output, "## Duplicate Code\n\n%s\n\n", describeDuplicates(report))
	if len(report.Groups) == 0 {
		return
	}
	fmt.Fprintf(mr.output, "| Rank | Kind | Lines | Places |\n|------|------|-------|--------|\n")
	for i, group := range largestDuplicates(report) {
		places := listedPlaces(group, func(p analyzer.Place) string { return "`" + formatPlace(p) + "`" })
		fmt.Fprintf(mr.output, "| %d | %s | %d | %s |\n", i+1, group.Kind, group.Lines, strings.Join(places, "<br>"))
	}
	fmt.Fprintf(mr.output, "\n")
}

// duplicateCards are the numbers at the top of the section in the HTML report.
func duplicateCards(data *TemplateData) []StatCard {
	report := data.Duplicates
	if report == nil {
		return nil
	}
	return []StatCard{
		{
			Label: "Duplicated Code", Value: formatFloat(report.Percent) + "%",
			Secondary: fmt.Sprintf("%s of %s code lines", formatNumber(report.DuplicatedLines), formatNumber(report.CodeLines)),
		},
		detectorCard(data, StatCard{Label: "Groups", Value: formatNumber(len(report.Groups))}, constants.DuplicateCode),
	}
}
