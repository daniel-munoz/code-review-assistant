package reporter

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
)

const floatBits = 64

// writeTrendsCSV writes one row for each run, oldest first. The columns have
// the names of the JSON fields. A metric that wasn't measured is empty.
func writeTrendsCSV(w io.Writer, h *comparison.History) error {
	columns := []string{"timestamp", "git_commit", "git_branch", "preset", "coverage_incomplete"}
	about := func(run comparison.Run) []string {
		return []string{csvText(run.GitBranch), csvText(run.Preset), strconv.FormatBool(run.CoverageIncomplete)}
	}
	if h.Source == comparison.SourceCommits {
		columns = []string{"timestamp", "git_commit", "author", "subject"}
		about = func(run comparison.Run) []string { return []string{csvText(run.Author), csvText(run.Subject)} }
	}

	rows := [][]string{append(columns, comparison.MetricKeys()...)}
	for _, run := range h.Runs {
		row := append([]string{run.Timestamp.Format(time.RFC3339), run.GitCommit}, about(run)...)
		for _, key := range comparison.MetricKeys() {
			value := ""
			if v := run.Metrics.Get(key); v != nil {
				value = strconv.FormatFloat(*v, 'f', -1, floatBits)
			}
			row = append(row, value)
		}
		rows = append(rows, row)
	}
	if err := csv.NewWriter(w).WriteAll(rows); err != nil {
		return fmt.Errorf("failed to write CSV: %w", err)
	}
	return nil
}

// csvText puts an apostrophe in front of text that a spreadsheet would run as
// a formula.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
