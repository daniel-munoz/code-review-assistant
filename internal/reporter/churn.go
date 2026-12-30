package reporter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/olekukonko/tablewriter"
)

const noChurn = "None of the analyzed files changed."

// churnPeriod says which commits the churn is from, such as "last 90 days".
func churnPeriod(report *analyzer.ChurnReport) string {
	var limits []string
	switch {
	case report.Days == 1:
		limits = append(limits, "last day")
	case report.Days > 1:
		limits = append(limits, fmt.Sprintf("last %d days", report.Days))
	}
	switch {
	case report.MaxCommits > 0 && report.Days > 0:
		limits = append(limits, fmt.Sprintf("at most %d commits", report.MaxCommits))
	case report.MaxCommits > 0:
		limits = append(limits, fmt.Sprintf("last %d commits", report.MaxCommits))
	}
	if len(limits) == 0 {
		limits = append(limits, "whole history")
	}
	if report.ShallowClone {
		limits = append(limits, "cut off by a shallow clone")
	}
	return strings.Join(limits, ", ")
}

// churnTotals returns the rows with the numbers over all files.
func churnTotals(report *analyzer.ChurnReport) [][]string {
	return [][]string{
		{"Commits", formatNumber(report.Commits)},
		{"Files Changed", formatNumber(report.FilesChanged)},
		{"Lines Added", formatNumber(report.LinesAdded)},
		{"Lines Removed", formatNumber(report.LinesRemoved)},
	}
}

func formatChurn(churn analyzer.FileChurn) string { return formatFloat(churn.Percent) + "%" }

func formatCommits(count int) string {
	if count == 1 {
		return "1 commit"
	}
	return formatNumber(count) + " commits"
}

// describeChurn puts the numbers of a file on one line.
func describeChurn(churn *analyzer.FileChurn) string {
	return fmt.Sprintf("%s (%s, +%s -%s lines)", formatChurn(*churn), formatCommits(churn.Commits),
		formatNumber(churn.LinesAdded), formatNumber(churn.LinesRemoved))
}

// printChurn prints the churn totals and the files with the highest churn.
func (cr *ConsoleReporter) printChurn(report *analyzer.ChurnReport) {
	if report == nil {
		return
	}
	defer fmt.Fprintln(cr.output)
	fmt.Fprintf(cr.output, "CODE CHURN (%s)\n", churnPeriod(report))
	fmt.Fprintln(cr.output, strings.Repeat("-", ruleWidth))
	cr.printPlainTable(churnTotals(report))
	fmt.Fprintln(cr.output)
	if len(report.TopFiles) == 0 {
		fmt.Fprintln(cr.output, noChurn)
		return
	}

	fmt.Fprintln(cr.output, "Highest churn for their size:")
	rows := make([][]string, 0, len(report.TopFiles))
	for i, file := range report.TopFiles {
		rows = append(rows, []string{
			fmt.Sprintf("%d.", i+1),
			formatPath(file.Path),
			formatChurn(file.FileChurn),
			formatCommits(file.Commits),
			"+" + formatNumber(file.LinesAdded),
			"-" + formatNumber(file.LinesRemoved),
		})
	}
	cr.printPlainTable(rows)
}

// printPlainTable prints rows in columns, without a header.
func (cr *ConsoleReporter) printPlainTable(rows [][]string) {
	table := tablewriter.NewWriter(cr.output)
	table.SetAutoWrapText(false)
	table.SetBorder(false)
	table.SetColumnSeparator("")
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.AppendBulk(rows)
	table.Render()
}

func (mr *MarkdownReporter) writeChurn(report *analyzer.ChurnReport) {
	if report == nil {
		return
	}
	fmt.Fprintf(mr.output, "## Code Churn (%s)\n\n", churnPeriod(report))
	fmt.Fprintf(mr.output, "| Metric | Value |\n|--------|-------|\n")
	for _, row := range churnTotals(report) {
		fmt.Fprintf(mr.output, "| %s |\n", strings.Join(row, " | "))
	}
	if len(report.TopFiles) == 0 {
		fmt.Fprintf(mr.output, "\n%s\n\n", noChurn)
		return
	}
	fmt.Fprintf(mr.output, "\nHighest churn for their size:\n\n")
	fmt.Fprintf(mr.output, "| Rank | File | Churn | Commits | Added | Removed |\n|------|------|-------|---------|-------|---------|\n")
	for i, file := range report.TopFiles {
		fmt.Fprintf(mr.output, "| %d | `%s` | %s | %s | +%s | -%s |\n", i+1, file.Path, formatChurn(file.FileChurn),
			formatNumber(file.Commits), formatNumber(file.LinesAdded), formatNumber(file.LinesRemoved))
	}
	fmt.Fprintf(mr.output, "\n")
}

// churnCards are the numbers at the top of the churn section in the HTML report.
func churnCards(data *TemplateData) []StatCard {
	if data.Churn == nil {
		return nil
	}
	cards := []StatCard{
		{Label: "Commits", Value: formatNumber(data.Churn.Commits), Secondary: churnPeriod(data.Churn)},
		{Label: "Files Changed", Value: formatNumber(data.Churn.FilesChanged), Secondary: "of " + formatNumber(data.TotalFiles)},
		{Label: "Lines Changed", Value: formatNumber(data.Churn.LinesAdded + data.Churn.LinesRemoved),
			Secondary: fmt.Sprintf("+%s -%s", formatNumber(data.Churn.LinesAdded), formatNumber(data.Churn.LinesRemoved))},
	}
	high := 0
	for _, issue := range data.Issues {
		if issue.Type == highChurn {
			high++
		}
	}
	if high > 0 {
		card := StatCard{Label: "High Churn", Value: strconv.Itoa(high), Tone: "primary"}
		cards = append(cards, detectorCard(data, card, highChurn))
	}
	return cards
}

const highChurn = "high_churn"
