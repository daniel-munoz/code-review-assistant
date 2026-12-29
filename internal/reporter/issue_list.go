package reporter

import (
	"fmt"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// IssueDetail returns the line with the numbers of an issue, such as "Lines"
// and "61 (threshold: 50)". The label is empty if there is nothing to add to
// the message.
func IssueDetail(issue *analyzer.Issue) (label, value string) {
	value = compareWithThreshold(issue)
	switch {
	case issue.Type == "magic_number":
		// Already in the message
	case issue.Type == "duplicate_error_handling":
		label = "Error checks"
	case issue.Type == "low_comment_ratio":
		label = "Current"
		value = fmt.Sprintf("%d%% (recommended: >%d%%)", issue.Value, issue.Threshold)
	case issue.Type == highChurn:
		label = formatIssueType(issue.Type)
		value = fmt.Sprintf("%d%% (threshold: %d%%)", issue.Value, issue.Threshold)
	case issue.Type == constants.DuplicateCode:
		label = formatIssueType(issue.Type)
		value = fmt.Sprintf("%d (minimum: %d)", issue.Value, issue.Threshold)
	case hasValue(issue):
		label = formatIssueType(issue.Type)
	}
	return label, value
}

// compareWithThreshold returns the numbers of an issue, such as "61 (threshold: 50)".
func compareWithThreshold(issue *analyzer.Issue) string {
	value, threshold := issueNumbers(issue)
	return fmt.Sprintf("%s (threshold: %s)", value, threshold)
}

// writeIssues writes the issues, grouped by language if there are several.
func (mr *MarkdownReporter) writeIssues(result *analyzer.AnalysisResult) {
	if len(result.Issues) == 0 {
		return
	}

	fmt.Fprintf(mr.output, "## Issues Found (%d)\n\n", len(result.Issues))
	for _, group := range groupIssues(result) {
		if group.Title != "" {
			fmt.Fprintf(mr.output, "### %s\n\n", group.Title)
		}
		mr.writeIssueList(group.Issues)
	}
}

func (mr *MarkdownReporter) writeIssueList(issues []*analyzer.Issue) {
	for _, issue := range issues {
		// Icon based on severity
		icon := ""
		switch issue.Severity {
		case "error":
			icon = "❌"
		case "warning":
			icon = "⚠️"
		case "info":
			icon = "ℹ️"
		}

		fmt.Fprintf(mr.output, "%s **[%s]** %s\n",
			icon, strings.ToUpper(issue.Severity), issue.Message)

		if issue.File != "" {
			location := fmt.Sprintf("`%s`", issue.File)
			if issue.Line > 0 {
				location = fmt.Sprintf("`%s:%d`", issue.File, issue.Line)
			}
			fmt.Fprintf(mr.output, "  - **File:** %s\n", location)
		}

		if issue.Function != "" {
			fmt.Fprintf(mr.output, "  - **Function:** `%s`\n", issue.Function)
		}

		if label, value := IssueDetail(issue); label != "" {
			fmt.Fprintf(mr.output, "  - **%s:** %s\n", label, value)
		}
		mr.writeSuggestions(issue)
		for _, d := range BlameDetails(issue) {
			fmt.Fprintf(mr.output, "  - **%s:** %s\n", d.Label, d.markdown())
		}

		fmt.Fprintf(mr.output, "\n")
	}
}
