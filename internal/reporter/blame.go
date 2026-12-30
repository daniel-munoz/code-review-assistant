package reporter

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// Names for issues without an author.
const (
	notCommitted  = "Not committed yet"
	unknownAuthor = "Unknown"
)

const shortHashLength = 7

// blameNote says how to read the numbers in the section with the authors.
const blameNote = "By the author of the commit that wrote most of the lines that an issue is about. Issues without a file are not counted."

// BlameDetail is a line about a commit in the details of an issue.
type BlameDetail struct {
	Label  string
	Commit string // Full hash, empty if the change isn't committed
	Rest   string // What follows the short hash
	author string
	date   string
}

// Short returns the start of the hash.
func (d BlameDetail) Short() string { return d.Commit[:min(len(d.Commit), shortHashLength)] }

func (d BlameDetail) String() string { return strings.TrimSpace(d.Short() + " " + d.Rest) }

// markdown is String with the author's name escaped.
func (d BlameDetail) markdown() string {
	if d.Commit == "" {
		return d.Rest
	}
	return fmt.Sprintf("%s by %s on %s", d.Short(), escapeMarkdown(d.author), d.date)
}

// BlameDetails returns one line if the same commit introduced and last changed
// the code, and none if there is no blame.
func BlameDetails(issue *analyzer.Issue) []BlameDetail {
	if issue.Blame == nil {
		return nil
	}
	introduced, last := issue.Blame.Introduced, issue.Blame.LastChanged
	if introduced != nil && last != nil && *introduced == *last {
		return []BlameDetail{newBlameDetail("Introduced and last changed", last)}
	}
	var details []BlameDetail
	if introduced != nil {
		details = append(details, newBlameDetail("Introduced", introduced))
	}
	if last != nil {
		details = append(details, newBlameDetail("Last changed", last))
	}
	return details
}

func newBlameDetail(label string, change *analyzer.LineChange) BlameDetail {
	if change.Uncommitted {
		return BlameDetail{Label: label, Rest: strings.ToLower(notCommitted[:1]) + notCommitted[1:]}
	}
	d := BlameDetail{Label: label, Commit: change.Commit, author: change.Author, date: change.Date.Format(time.DateOnly)}
	d.Rest = fmt.Sprintf("by %s on %s", d.author, d.date)
	return d
}

// introducedBy names who an issue counts for in the section with the authors.
// It is empty for an issue without a file.
func introducedBy(issue *analyzer.Issue) string {
	name := ""
	switch {
	case issue.File == "":
	case issue.Blame == nil || issue.Blame.Introduced == nil:
		name = unknownAuthor
	case issue.Blame.Introduced.Uncommitted:
		name = notCommitted
	default:
		name = issue.Blame.Introduced.Author
	}
	return name
}

var authorColumns = []string{"Author", "Issues", "Errors", "Warnings", "Info"}

// authorRows returns a row for each author, at most limit of them, followed by
// the issues without an author. A limit of 0 is no limit. It also returns how
// many authors it left out.
func authorRows(report *analyzer.BlameReport, limit int) (rows [][]string, more int) {
	if report == nil {
		return nil, 0
	}
	for i, a := range report.Authors {
		if limit > 0 && i == limit {
			more = len(report.Authors) - limit
			break
		}
		rows = append(rows, []string{a.Author, formatNumber(a.Issues), formatNumber(a.Errors), formatNumber(a.Warnings), formatNumber(a.Info)})
	}
	if report.Uncommitted > 0 {
		rows = append(rows, []string{notCommitted, formatNumber(report.Uncommitted), notMeasured, notMeasured, notMeasured})
	}
	if report.Unknown > 0 {
		rows = append(rows, []string{unknownAuthor, formatNumber(report.Unknown), notMeasured, notMeasured, notMeasured})
	}
	return rows, more
}

func moreAuthors(count int) string {
	noun := "authors"
	if count == 1 {
		noun = "author"
	}
	return fmt.Sprintf("... and %d more %s", count, noun)
}

// printAuthors prints how many issues each author introduced.
func (cr *ConsoleReporter) printAuthors(report *analyzer.BlameReport) {
	rows, more := authorRows(report, constants.TopFilesLimit)
	if len(rows) == 0 {
		return
	}
	cr.printBreakdown(breakdown{Title: "Issues by Author", Columns: authorColumns, Rows: rows})
	if more > 0 {
		fmt.Fprintln(cr.output, moreAuthors(more))
	}
	fmt.Fprintf(cr.output, "\n%s\n\n", blameNote)
}

func (mr *MarkdownReporter) writeAuthors(report *analyzer.BlameReport) {
	rows, more := authorRows(report, constants.TopFilesLimit)
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(mr.output, "## Issues by Author\n\n%s\n\n", blameNote)
	fmt.Fprintf(mr.output, "| %s |\n|%s\n", strings.Join(authorColumns, " | "), strings.Repeat("---|", len(authorColumns)))
	for _, row := range rows {
		fmt.Fprintf(mr.output, "| %s | %s |\n", escapeMarkdown(row[0]), strings.Join(row[1:], " | "))
	}
	if more > 0 {
		fmt.Fprintf(mr.output, "\n%s\n", moreAuthors(more))
	}
	fmt.Fprintln(mr.output)
}

// escapeMarkdown keeps the characters of a name from formatting the report.
var escapeMarkdown = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", `\|`, `\`, `\\`,
	"*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`).Replace

// authorOption is an entry in the author filter of the HTML report.
type authorOption struct {
	Name  string
	Count string
}

func buildAuthorOptions(report *analyzer.BlameReport) []authorOption {
	var options []authorOption
	rows, _ := authorRows(report, 0)
	for _, row := range rows {
		options = append(options, authorOption{Name: row[0], Count: row[1]})
	}
	return options
}

// authorLink returns the hash that shows only the issues of an author, in the
// same language or project.
func authorLink(data *TemplateData, author string) string {
	link := "#author=" + url.QueryEscape(author)
	switch {
	case data.Project != "":
		link += "&project=" + url.QueryEscape(data.Project)
	case data.Language != "":
		link += "&language=" + url.QueryEscape(data.Language)
	}
	return link
}
