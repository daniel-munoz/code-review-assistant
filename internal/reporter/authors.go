package reporter

import (
	"fmt"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// maxOwners is how many owners of a file are listed.
const maxOwners = 5

// contributorNote says how to read the table with the authors.
const contributorNote = "Commits, lines and files are over the whole history of the files in this report. " +
	"The days are commits in that period. Owns is the share of the current lines that the author last changed. " +
	"Average complexity is over the functions where the author wrote most of the lines."

func contributorTitle(report *analyzer.AuthorReport) string {
	return fmt.Sprintf("Authors (%s)", formatNumber(len(report.Authors)))
}

func contributorColumns() []string {
	columns := []string{"Author", "Commits"}
	for _, days := range constants.AuthorPeriods {
		columns = append(columns, fmt.Sprintf("%dd", days))
	}
	return append(columns, "Added", "Removed", "Files", "Owns", "Avg Complexity")
}

// contributorRows returns a row for each author, at most limit of them, and how
// many authors it left out. A limit of 0 is no limit.
func contributorRows(report *analyzer.AuthorReport, limit int) (rows [][]string, more int) {
	if report == nil {
		return nil, 0
	}
	authors := report.Authors
	if limit > 0 && len(authors) > limit {
		authors, more = authors[:limit], len(authors)-limit
	}
	for _, a := range authors {
		row := []string{a.Author, formatNumber(a.Commits)}
		for _, days := range constants.AuthorPeriods {
			row = append(row, formatNumber(a.Periods[days].Commits))
		}
		complexity := notMeasured
		if a.Functions > 0 {
			complexity = formatFloat(a.AverageComplexity)
		}
		rows = append(rows, append(row, formatNumber(a.LinesAdded), formatNumber(a.LinesRemoved), formatNumber(a.FilesTouched),
			formatFloat(a.OwnershipPercent)+"%", complexity))
	}
	return rows, more
}

// contributorFacts returns what the table doesn't show, one sentence each.
func contributorFacts(report *analyzer.AuthorReport) []string {
	var active, missing []string
	for i, days := range constants.AuthorPeriods {
		format := "%s in %d"
		if i == 0 {
			format = "%s in the last %d days"
		}
		active = append(active, fmt.Sprintf(format, formatNumber(report.Active[days]), days))
	}
	facts := []string{"Active authors: " + strings.Join(active, ", ")}
	if report.UncommittedLines > 0 {
		missing = append(missing, formatNumber(report.UncommittedLines)+" not committed yet")
	}
	if report.UnknownLines > 0 {
		missing = append(missing, formatNumber(report.UnknownLines)+" older than this clone")
	}
	if len(missing) > 0 {
		facts = append(facts, "Lines without an owner: "+strings.Join(missing, ", "))
	}
	return facts
}

// describeOwners lists who owns the most lines of a file. It is empty if nobody
// does.
func describeOwners(file *analyzer.FileAnalysis) string {
	var owners []string
	for _, owner := range file.Owners[:min(len(file.Owners), maxOwners)] {
		owners = append(owners, fmt.Sprintf("%s %s%%", owner.Author, formatFloat(owner.Percent)))
	}
	text := strings.Join(owners, ", ")
	if more := len(file.Owners) - maxOwners; more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// printPeople prints the sections that name authors.
func (cr *ConsoleReporter) printPeople(result *analyzer.AnalysisResult) {
	cr.printAuthors(result.Blame)
	cr.printContributors(result.Authors)
}

func (mr *MarkdownReporter) writePeople(result *analyzer.AnalysisResult) {
	mr.writeAuthors(result.Blame)
	mr.writeContributors(result.Authors)
}

func (cr *ConsoleReporter) printContributors(report *analyzer.AuthorReport) {
	rows, more := contributorRows(report, constants.TopFilesLimit)
	if len(rows) == 0 {
		return
	}
	cr.printBreakdown(breakdown{Title: contributorTitle(report), Columns: contributorColumns(), Rows: rows})
	if more > 0 {
		fmt.Fprintln(cr.output, moreAuthors(more))
	}
	fmt.Fprintln(cr.output)
	for _, fact := range contributorFacts(report) {
		fmt.Fprintln(cr.output, fact)
	}
	fmt.Fprintln(cr.output)
}

func (mr *MarkdownReporter) writeContributors(report *analyzer.AuthorReport) {
	rows, more := contributorRows(report, constants.TopFilesLimit)
	if len(rows) == 0 {
		return
	}
	columns := contributorColumns()
	fmt.Fprintf(mr.output, "## %s\n\n%s\n\n", contributorTitle(report), contributorNote)
	fmt.Fprintf(mr.output, "| %s |\n|%s\n", strings.Join(columns, " | "), strings.Repeat("---|", len(columns)))
	for _, row := range rows {
		fmt.Fprintf(mr.output, "| %s | %s |\n", escapeMarkdown(row[0]), strings.Join(row[1:], " | "))
	}
	if more > 0 {
		fmt.Fprintf(mr.output, "\n%s\n", moreAuthors(more))
	}
	fmt.Fprintf(mr.output, "\n%s\n\n", strings.Join(contributorFacts(report), "  \n"))
}
