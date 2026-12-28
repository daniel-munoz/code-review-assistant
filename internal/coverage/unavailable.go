package coverage

// UnavailableError means that coverage can't be measured because of how the
// project or machine is set up, for example when a tool isn't installed.
// Nothing went wrong, so it is shown as a hint and not as a failure.
type UnavailableError struct {
	Reason string // What is missing and how to add it
}

func (e *UnavailableError) Error() string { return e.Reason }
