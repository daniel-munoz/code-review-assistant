package analyzer

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// FileChurn is how much the commits in the measured period changed a file.
type FileChurn struct {
	Commits      int `json:"commits"`
	LinesAdded   int `json:"lines_added"`
	LinesRemoved int `json:"lines_removed"`

	// Percent is the added and removed lines as a percentage of the lines that
	// the file has now, so that large and small files compare.
	Percent float64 `json:"churn_percent"`
}

// ChurnedFile is a file in the list of those with the highest churn.
type ChurnedFile struct {
	Path string `json:"path"`
	FileChurn
}

// ChurnReport adds up the churn of the analyzed files. It is nil, and absent
// from JSON, for runs that didn't measure churn.
type ChurnReport struct {
	Days         int            `json:"days"`                    // Length of the period; 0 for the whole history
	MaxCommits   int            `json:"max_commits,omitempty"`   // Latest commits looked at; 0 for no limit
	Commits      int            `json:"commits"`                 // In the period, whichever files they touch
	ShallowClone bool           `json:"shallow_clone,omitempty"` // The clone doesn't reach back over the whole period
	FilesChanged int            `json:"files_changed"`
	LinesAdded   int            `json:"lines_added"`
	LinesRemoved int            `json:"lines_removed"`
	TopFiles     []*ChurnedFile `json:"top_files"` // Top 10 by percentage
}

// AddChurn measures the churn of the files in result and reports those above
// the threshold. The history and the exclude patterns are relative to rootPath.
func AddChurn(result *AnalysisResult, rootPath string, cfg *config.AnalysisConfig, history *git.History) {
	for _, file := range result.Files {
		if parser.ShouldExclude(file.Path, rootPath, cfg.ChurnExcludePatterns) {
			continue
		}
		rel, err := filepath.Rel(rootPath, file.Path)
		if err != nil {
			continue
		}
		file.Churn = newFileChurn(history.Files[rel], file.Metrics.TotalLines)
		if issue := churnIssue(file, cfg.ChurnThreshold); issue != nil {
			result.Issues = append(result.Issues, issue)
		}
	}
	period := &ChurnReport{Days: cfg.ChurnDays, MaxCommits: cfg.ChurnMaxCommits, Commits: history.Commits, ShallowClone: history.Shallow}
	result.Churn = period.over(result.Files)
}

func newFileChurn(changes git.FileChanges, lines int) *FileChurn {
	const decimals = 10 // Round to one
	percent := float64(changes.Added+changes.Removed) * constants.PercentageMultiplier / float64(max(lines, 1))
	return &FileChurn{
		Commits:      changes.Commits,
		LinesAdded:   changes.Added,
		LinesRemoved: changes.Removed,
		Percent:      math.Round(percent*decimals) / decimals,
	}
}

// churnIssue returns nil for a file within the threshold, or changed too few
// times to call it often. A threshold of 0 turns the check off.
func churnIssue(file *FileAnalysis, threshold int) *Issue {
	churn := file.Churn
	percent := int(churn.Percent)
	if threshold <= 0 || percent <= threshold || churn.Commits < constants.MinHighChurnCommits {
		return nil
	}
	return &Issue{
		Severity:  "info",
		Type:      "high_churn",
		File:      file.Path,
		Message:   fmt.Sprintf("File has high churn for its size: %d commits changed it", churn.Commits),
		Value:     percent,
		Threshold: threshold,
	}
}

// over returns a report on the same period for the given files. It returns nil
// for a run that didn't measure churn.
func (r *ChurnReport) over(files []*FileAnalysis) *ChurnReport {
	if r == nil {
		return nil
	}
	report := &ChurnReport{Days: r.Days, MaxCommits: r.MaxCommits, Commits: r.Commits, ShallowClone: r.ShallowClone, TopFiles: []*ChurnedFile{}}
	for _, file := range files {
		if file.Churn == nil || file.Churn.Commits == 0 {
			continue
		}
		report.FilesChanged++
		report.LinesAdded += file.Churn.LinesAdded
		report.LinesRemoved += file.Churn.LinesRemoved
		report.TopFiles = append(report.TopFiles, &ChurnedFile{Path: file.Path, FileChurn: *file.Churn})
	}
	slices.SortFunc(report.TopFiles, func(a, b *ChurnedFile) int {
		return cmp.Or(cmp.Compare(b.Percent, a.Percent), cmp.Compare(b.Commits, a.Commits), cmp.Compare(a.Path, b.Path))
	})
	report.TopFiles = report.TopFiles[:min(len(report.TopFiles), constants.TopFilesLimit)]
	return report
}

// combineChurn returns the churn of the merged files. All parts have the same
// period.
func combineChurn(parts []part, files []*FileAnalysis) *ChurnReport {
	for _, p := range parts {
		if p.result.Churn != nil {
			return p.result.Churn.over(files)
		}
	}
	return nil
}
