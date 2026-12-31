package orchestrator

import (
	"path/filepath"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
)

// newLineScope returns the --changed-lines part of the scope, before any
// issue is counted.
func newLineScope(context int) *analyzer.LineScope {
	return &analyzer.LineScope{Context: context, Changed: map[string][]git.LineRange{}}
}

// filterToChangedLines drops the issues in result that the change didn't
// touch, and records the changed lines and issue counts in result.Scope.Lines.
// Findings without a file are kept but not counted, since they belong to no line.
// Those about a package are only there if it has a changed file.
func filterToChangedLines(result *analyzer.AnalysisResult, targetPath string, changes *git.ChangeSet) {
	scope := result.Scope.Lines
	byPath := make(map[string]git.FileLines, len(changes.Lines))
	for rel, lines := range changes.Lines {
		byPath[filepath.Join(targetPath, rel)] = lines
	}
	for _, file := range result.Files {
		lines := byPath[filepath.Clean(file.Path)]
		ranges := append([]git.LineRange{}, lines.Ranges...) // [] rather than null in JSON
		if lines.All {
			ranges = []git.LineRange{{Start: 1, End: max(file.Metrics.TotalLines, 1)}}
		}
		scope.Changed[file.Path] = ranges
	}

	kept := make([]*analyzer.Issue, 0, len(result.Issues))
	for _, issue := range result.Issues {
		if issue.File == "" {
			kept = append(kept, issue)
			continue
		}
		scope.TotalIssues++
		if isInChangedLines(issue, scope.Changed, scope.Context) {
			scope.Issues++
			kept = append(kept, issue)
		} else {
			scope.Dropped = append(scope.Dropped, issue)
		}
	}
	result.Issues = kept
	result.Ignored = slices.DeleteFunc(result.Ignored, func(issue *analyzer.Issue) bool {
		return issue.File != "" && !isInChangedLines(issue, scope.Changed, scope.Context)
	})
	result.IgnoredIssues = len(result.Ignored)
}

// isInChangedLines reports whether the change touched what the issue is about:
//   - a line: a changed line is at most context lines away
//   - a function (EndLine set): a changed line is inside it
//   - a whole file (Line 0): the file has a changed line
func isInChangedLines(issue *analyzer.Issue, changed map[string][]git.LineRange, context int) bool {
	ranges := changed[issue.File]
	if issue.Line == 0 {
		return len(ranges) > 0
	}
	start, end := issue.Line-context, issue.Line+context
	if issue.EndLine > 0 {
		start, end = issue.Line, issue.EndLine
	}
	for _, r := range ranges {
		if r.Start <= end && start <= r.End {
			return true
		}
	}
	return false
}
