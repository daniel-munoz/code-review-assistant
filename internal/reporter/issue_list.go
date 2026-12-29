package reporter

import (
	"fmt"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

// issueDetail returns the line with the numbers of an issue, such as "Lines"
// and "61 (threshold: 50)". The label is empty if there is nothing to add to
// the message.
func issueDetail(issue *analyzer.Issue) (label, value string) {
	switch issue.Type {
	case "magic_number":
		return "", "" // Already in the message
	case "duplicate_error_handling":
		label = "Error checks"
	case "low_comment_ratio":
		return "Current", fmt.Sprintf("%d%% (recommended: >%d%%)", issue.Value, issue.Threshold)
	default:
		if !hasValue(issue) {
			return "", ""
		}
		label = formatIssueType(issue.Type)
	}
	return label, fmt.Sprintf("%d (threshold: %d)", issue.Value, issue.Threshold)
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

		if label, value := issueDetail(issue); label != "" {
			fmt.Fprintf(mr.output, "  - **%s:** %s\n", label, value)
		}

		fmt.Fprintf(mr.output, "\n")
	}
}
