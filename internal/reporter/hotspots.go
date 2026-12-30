package reporter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

const (
	hotspotType = "hotspot"
	noHotspots  = "None of the files that changed have functions."
)

// hotspotBasis says what the scores are made from.
func hotspotBasis(report *analyzer.HotspotReport) string {
	noun := "files"
	if report.FilesRanked == 1 {
		noun = "file"
	}
	basis := fmt.Sprintf("%s %s ranked", formatNumber(report.FilesRanked), noun)
	if report.ChurnWeight != report.ComplexityWeight {
		basis += fmt.Sprintf(", churn weight %v, complexity weight %v", report.ChurnWeight, report.ComplexityWeight)
	}
	return basis
}

func formatChurnRank(file *analyzer.HotspotFile) string {
	return fmt.Sprintf("#%d (%s)", file.ChurnRank, formatCommits(file.Commits))
}

func formatComplexityRank(file *analyzer.HotspotFile) string {
	return fmt.Sprintf("#%d (%s)", file.ComplexityRank, formatNumber(file.Complexity))
}

// describeHotspot puts the score of a file on one line.
func describeHotspot(hotspot *analyzer.FileHotspot) string {
	return fmt.Sprintf("%s (churn #%d, complexity #%d)", formatFloat(hotspot.Score), hotspot.ChurnRank, hotspot.ComplexityRank)
}

// printHotspots prints the files with the highest scores, and what to do about them.
func (cr *ConsoleReporter) printHotspots(report *analyzer.HotspotReport) {
	if report == nil {
		return
	}
	defer fmt.Fprintln(cr.output)
	fmt.Fprintf(cr.output, "HOTSPOTS (%s)\n", hotspotBasis(report))
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
	if len(report.TopFiles) == 0 {
		fmt.Fprintln(cr.output, noHotspots)
		return
	}

	fmt.Fprintln(cr.output, "Files that change often and are complex: score, churn, total complexity")
	rows := make([][]string, 0, len(report.TopFiles))
	for i, file := range report.TopFiles {
		rows = append(rows, []string{fmt.Sprintf("%d.", i+1), formatPath(file.Path), formatFloat(file.Score), formatChurnRank(file), formatComplexityRank(file)})
	}
	cr.printPlainTable(rows)
	fmt.Fprintln(cr.output, "\nRecommendations:")
	for i, file := range report.TopFiles {
		fmt.Fprintf(cr.output, "  %d. %s\n", i+1, file.Recommendation)
	}
}

func (mr *MarkdownReporter) writeHotspots(report *analyzer.HotspotReport) {
	if report == nil {
		return
	}
	fmt.Fprintf(mr.output, "## Hotspots (%s)\n\n", hotspotBasis(report))
	if len(report.TopFiles) == 0 {
		fmt.Fprintf(mr.output, "%s\n\n", noHotspots)
		return
	}
	fmt.Fprintf(mr.output, "Files that change often and are complex:\n\n")
	fmt.Fprintf(mr.output, "| Rank | File | Score | Churn | Total Complexity | Recommendation |\n|------|------|-------|-------|------------------|----------------|\n")
	for i, file := range report.TopFiles {
		fmt.Fprintf(mr.output, "| %d | `%s` | %s | %s | %s | %s |\n", i+1, file.Path, formatFloat(file.Score),
			formatChurnRank(file), formatComplexityRank(file), file.Recommendation)
	}
	fmt.Fprintf(mr.output, "\n")
}

// hotspotCards are the numbers at the top of the hotspot section in the HTML report.
func hotspotCards(data *TemplateData) []StatCard {
	if data.Hotspots == nil || len(data.Hotspots.TopFiles) == 0 {
		return nil
	}
	top := data.Hotspots.TopFiles[0]
	cards := []StatCard{{Label: "Highest Score", Value: formatFloat(top.Score), Secondary: top.Path}}
	over := 0
	for _, issue := range data.Issues {
		if issue.Type == hotspotType {
			over++
		}
	}
	if over > 0 {
		card := StatCard{Label: "Hotspot Issues", Value: strconv.Itoa(over), Tone: "primary"}
		cards = append(cards, detectorCard(data, card, hotspotType))
	}
	return cards
}
