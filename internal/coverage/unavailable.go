package coverage

import (
	"errors"
	"fmt"
	"os/exec"
)

// UnavailableError means that coverage can't be measured because of how the
// project or machine is set up, for example when a tool isn't installed.
// Nothing went wrong, so it is shown as a hint and not as a failure.
type UnavailableError struct {
	Reason string // What is missing and how to add it
}

func (e *UnavailableError) Error() string { return e.Reason }

// ToolError returns an UnavailableError if err means that the command of a tool
// isn't installed, and otherwise err.
func ToolError(err error, command, tool, url string) error {
	if !errors.Is(err, exec.ErrNotFound) {
		return err
	}
	return &UnavailableError{Reason: fmt.Sprintf("%s was not found in PATH; install %s from %s", command, tool, url)}
}
