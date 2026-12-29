package reporter

import (
	"fmt"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

// formatIgnored says how many issues .cra-ignore keeps out of the report. It
// returns "" if there are none.
func formatIgnored(result *analyzer.AnalysisResult) string {
	switch n := result.IgnoredIssues; n {
	case 0:
		return ""
	case 1:
		return "1 issue (" + ignore.FileName + ")"
	default:
		return fmt.Sprintf("%s issues (%s)", formatNumber(n), ignore.FileName)
	}
}

// formatScope renders a one-line description of a diff-based run's scope,
// e.g. "--branch=main (merge-base a1b2c3d) · 4 files analyzed".
// It returns "" for full-project runs.
func formatScope(s *analyzer.Scope) string {
	if s == nil {
		return ""
	}
	line := "--" + s.Mode
	if s.Ref != "" {
		line += "=" + s.Ref
	}
	if s.Base != "" {
		base := s.Base
		if len(base) > 7 {
			base = base[:7]
		}
		if s.Mode == "branch" {
			line += fmt.Sprintf(" (merge-base %s)", base)
		} else {
			line += fmt.Sprintf(" (%s)", base)
		}
	}
	switch n := len(s.Files); n {
	case 0:
		return line + " · no matching files changed"
	case 1:
		line += " · 1 file analyzed"
	default:
		line += fmt.Sprintf(" · %d files analyzed", n)
	}
	if s.Lines != nil {
		noun := "issues"
		if s.Lines.Issues == 1 {
			noun = "issue"
		}
		line += fmt.Sprintf(" · %s %s in changed code (%s total in changed files)",
			formatNumber(s.Lines.Issues), noun, formatNumber(s.Lines.TotalIssues))
	}
	return line
}
