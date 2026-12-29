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

	// ExactValue and ExactThreshold are for issues of custom metrics, whose
	// numbers can have decimals. Value and Threshold then have them cut off.
	ExactValue     *float64 `json:"exact_value,omitempty"`
	ExactThreshold *float64 `json:"exact_threshold,omitempty"`

	// Blame is nil, and absent from JSON, without --include-blame, for an issue
	// without a file, and when the history doesn't tell.
	Blame *Blame `json:"blame,omitempty"`

	// Related are the other places that the issue is about. Only duplicate_code
	// has them.
	Related []Place `json:"related,omitempty"`

	// Suggestions say how to refactor the code. Set only with --suggestions, and
	// only if something fits.
	Suggestions []*Suggestion `json:"suggestions,omitempty"`
}

// Suggestion is a refactoring that would resolve an issue, or get closer to it.
type Suggestion struct {
	Type    string   `json:"type"`    // "extract_method", "split_function", "introduce_parameter_object" or "guard_clauses"
	Name    string   `json:"name"`    // What the refactoring is called, such as "Extract Method"
	Message string   `json:"message"` // What to do
	Reason  string   `json:"reason"`  // What it is good for
	Regions []Region `json:"regions"` // The code to change, in the order of the file

	Parameters []string `json:"parameters,omitempty"` // Those that belong together
	Related    []Place  `json:"related,omitempty"`    // The other functions that take them
}

// Region is the lines that a suggestion is about. The variables are set only
// for code to extract.
type Region struct {
	Line    int      `json:"line"`
	EndLine int      `json:"end_line"`
	Inputs  []string `json:"inputs,omitempty"`  // Those that the new function takes
	Outputs []string `json:"outputs,omitempty"` // Those that it returns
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
