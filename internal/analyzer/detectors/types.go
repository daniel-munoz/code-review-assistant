package detectors

import "time"

// Issue represents a code quality issue found during analysis
type Issue struct {
	Severity  string   `json:"severity"`           // "warning", "info", "error"
	Type      string   `json:"type"`               // "large_file", "long_function", etc.
	File      string   `json:"file"`               // File path
	Line      int      `json:"line"`               // Line number (0 if not applicable)
	EndLine   int      `json:"end_line,omitempty"` // Last line, for issues about a whole function or a match over several lines
	Function  string   `json:"function"`           // Function name (empty if not applicable)
	Message   string   `json:"message"`            // Human-readable message
	Value     int      `json:"value"`              // Actual value (e.g., line count)
	Threshold int      `json:"threshold"`          // Threshold value
	Language  string   `json:"language,omitempty"` // Set only with --language all or --project all
	Projects  []string `json:"projects,omitempty"` // Set only with --project all; an issue in a shared file can have several

	// Blame is nil, and absent from JSON, without --include-blame, for an issue
	// without a file, and when the history doesn't tell.
	Blame *Blame `json:"blame,omitempty"`

	// Related are the other places that the issue is about. Only duplicate_code
	// has them.
	Related []Place `json:"related,omitempty"`
}

// Place is a range of lines in a file.
type Place struct {
	File     string   `json:"file"`
	Line     int      `json:"line"`
	EndLine  int      `json:"end_line"`
	Function string   `json:"function,omitempty"` // The one that has all the lines, if any
	Projects []string `json:"projects,omitempty"` // Set only with --project all
}

// Blame says who wrote the lines that an issue is about.
type Blame struct {
	// Introduced is the commit that wrote most of the lines. This is the best
	// guess for the commit that caused the issue. Nil if the commit is older
	// than a shallow clone.
	Introduced *LineChange `json:"introduced,omitempty"`

	LastChanged *LineChange `json:"last_changed,omitempty"` // The latest change to any of the lines
}

// LineChange is a commit that changed lines, or an edit that isn't committed.
type LineChange struct {
	Commit      string    `json:"commit,omitempty"` // Full hash, empty if authors are anonymous
	Author      string    `json:"author,omitempty"`
	Email       string    `json:"-"` // Only to find out who the author is, never to show
	Date        time.Time `json:"date,omitzero"`
	Uncommitted bool      `json:"uncommitted,omitempty"` // Then there is nothing else
}
