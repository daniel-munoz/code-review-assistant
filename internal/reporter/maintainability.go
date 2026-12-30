package reporter

import (
	"fmt"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
)

const (
	lowMaintainability = "low_maintainability"
	allMaintainable    = "Every function has a high maintainability index."

	// maintainabilityNote says how to read the scores in the HTML report.
	maintainabilityNote = "The maintainability index of a function combines its size, complexity and comments, from 0 to 100. " +
		"Higher is easier to maintain: above 85 is high, and below 65 is low. " +
		"A file has the average of its functions, a package the average of its files, and the project the average of all files."
)

// describeScore adds the category to an index, as in "68.5 (medium)".
func describeScore(score float64) string {
	return fmt.Sprintf("%s (%s)", formatFloat(score), maintainability.CategoryOf(score))
}

// categoryIcon marks an index in Markdown, which has no colors.
func categoryIcon(category maintainability.Category) string {
	switch category {
	case maintainability.High:
		return "🟢"
	case maintainability.Medium:
		return "🟡"
	default:
		return "🔴"
	}
}

func countFiles(count int) string {
	if count == 1 {
		return "1 file"
	}
	return formatNumber(count) + " files"
}

// printMaintainability prints the functions that are hardest to maintain, and
// with --verbose the packages.
func (cr *ConsoleReporter) printMaintainability(report *analyzer.MaintainabilityReport) {
	if report == nil {
		return
	}
	defer fmt.Fprintln(cr.output)
	fmt.Fprintln(cr.output, "MAINTAINABILITY")
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
	fmt.Fprintf(cr.output, "Overall: %s\n", describeScore(report.Score))
	fmt.Fprintf(cr.output, "Functions: %s high, %s medium, %s low\n",
		formatNumber(report.Functions.High), formatNumber(report.Functions.Medium), formatNumber(report.Functions.Low))

	fmt.Fprintln(cr.output)
	if len(report.LowestFunctions) == 0 {
		fmt.Fprintln(cr.output, allMaintainable)
	} else {
		fmt.Fprintln(cr.output, "Lowest functions:")
		rows := make([][]string, 0, len(report.LowestFunctions))
		for i, fn := range report.LowestFunctions {
			rows = append(rows, []string{fmt.Sprintf("%d.", i+1), fn.Function, describeScore(fn.Score), fmt.Sprintf("CC=%d", fn.Complexity),
				fmt.Sprintf("%d lines", fn.Lines), fmt.Sprintf("%s:%d", formatPath(fn.File), fn.Line)})
		}
		cr.printPlainTable(rows)
	}

	if cr.config.Verbose {
		fmt.Fprintln(cr.output, "\nPackages:")
		rows := make([][]string, 0, len(report.Packages))
		for _, pkg := range report.Packages {
			rows = append(rows, []string{formatPath(pkg.Path), describeScore(pkg.Score), countFiles(pkg.Files)})
		}
		cr.printPlainTable(rows)
	}
}

func (mr *MarkdownReporter) writeMaintainability(report *analyzer.MaintainabilityReport) {
	if report == nil {
		return
	}
	fmt.Fprintf(mr.output, "## Maintainability\n\n")
	fmt.Fprintf(mr.output, "| Category | Functions |\n|----------|-----------|\n")
	fmt.Fprintf(mr.output, "| High (above 85) | %s |\n", formatNumber(report.Functions.High))
	fmt.Fprintf(mr.output, "| Medium (65 to 85) | %s |\n", formatNumber(report.Functions.Medium))
	fmt.Fprintf(mr.output, "| Low (below 65) | %s |\n\n", formatNumber(report.Functions.Low))

	if len(report.LowestFunctions) == 0 {
		fmt.Fprintf(mr.output, "%s\n\n", allMaintainable)
	} else {
		fmt.Fprintf(mr.output, "| Rank | Function | Index | Complexity | Lines | Location |\n|------|----------|-------|------------|-------|----------|\n")
		for i, fn := range report.LowestFunctions {
			fmt.Fprintf(mr.output, "| %d | `%s` | %s %s | %d | %d | `%s:%d` |\n",
				i+1, fn.Function, categoryIcon(fn.Category), describeScore(fn.Score), fn.Complexity, fn.Lines, fn.File, fn.Line)
		}
		fmt.Fprintf(mr.output, "\n")
	}

	if mr.config.Verbose {
		fmt.Fprintf(mr.output, "<details>\n<summary>Maintainability of each package</summary>\n\n")
		fmt.Fprintf(mr.output, "| Package | Index | Files |\n|---------|-------|-------|\n")
		for _, pkg := range report.Packages {
			fmt.Fprintf(mr.output, "| `%s` | %s | %d |\n", pkg.Path, describeScore(pkg.Score), pkg.Files)
		}
		fmt.Fprintf(mr.output, "\n</details>\n\n")
	}
}

// maintainabilityTone is the color of a stat card, which is none for a high index.
func maintainabilityTone(category maintainability.Category) string {
	switch category {
	case maintainability.Low:
		return "danger"
	case maintainability.Medium:
		return "warning"
	default:
		return ""
	}
}

// maintainabilityCards are the numbers at the top of the section in the HTML report.
func maintainabilityCards(data *TemplateData) []StatCard {
	report := data.Maintainability
	if report == nil {
		return nil
	}
	functions := func(label, secondary string, count int) StatCard {
		return StatCard{Label: label, Value: formatNumber(count), Secondary: secondary}
	}
	return []StatCard{
		{Label: "Maintainability Index", Value: formatFloat(report.Score), Secondary: string(report.Category), Tone: maintainabilityTone(report.Category)},
		functions("High Functions", "above 85", report.Functions.High),
		functions("Medium Functions", "65 to 85", report.Functions.Medium),
		detectorCard(data, functions("Low Functions", "below 65", report.Functions.Low), lowMaintainability),
	}
}

// maintainabilityCard sums the section up at the top of the page, where there is one.
func maintainabilityCard(data *TemplateData) []StatCard {
	report := data.Maintainability
	if report == nil {
		return nil
	}
	return []StatCard{{
		Label: "Maintainability Index", Value: formatFloat(report.Score), Secondary: string(report.Category),
		Tone: maintainabilityTone(report.Category), Target: anchorMaintainability,
	}}
}
