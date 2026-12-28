package coverage

import (
	"fmt"
	"strings"
)

// Incomplete describes a coverage result that doesn't cover the whole
// project, because the run that produced it failed part way.
//
// The module fields apply to tools that write one report per module. Other
// tools leave the counts at zero and MissingModules empty.
type Incomplete struct {
	Reason          string          `json:"reason"` // What went wrong, e.g. "the Gradle run failed"
	ModulesReported int             `json:"modules_reported,omitempty"`
	ModulesExpected int             `json:"modules_expected,omitempty"`
	MissingModules  []MissingModule `json:"missing_modules"` // [] when none are known
}

// MissingModule is a module that should have coverage but has none.
type MissingModule struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// IncompleteError is the error a runner returns alongside partial results, so
// reports can say what is missing.
type IncompleteError struct {
	Details Incomplete
	Err     error // The failure that cut the run short
}

// Summary says in a few words how much is missing.
func (i *Incomplete) Summary() string {
	if len(i.MissingModules) == 0 {
		return i.Reason
	}
	return fmt.Sprintf("%d of %d modules reported", i.ModulesReported, i.ModulesExpected)
}

func (e *IncompleteError) Error() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "coverage may be incomplete — %s\n", e.Details.Summary())
	for _, m := range e.Details.MissingModules {
		fmt.Fprintf(&sb, "  %s: %s\n", m.Name, m.Reason)
	}
	fmt.Fprintf(&sb, "%v", e.Err)
	return sb.String()
}

func (e *IncompleteError) Unwrap() error { return e.Err }
