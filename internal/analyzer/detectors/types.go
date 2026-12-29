package detectors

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
}
