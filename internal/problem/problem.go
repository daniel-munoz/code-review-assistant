// Package problem describes the errors that people can fix: what went wrong,
// what to do about it, and a code to look up in docs/errors.md. The code that
// finds a problem returns an *Error, and cmd prints it.
package problem

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Error is a problem that the user can fix.
type Error struct {
	Code    Code     // Without one, only the message is printed
	Message string   // What went wrong and why, on one line
	Lines   []string // What to print below the message, such as the lines of a file
	Fix     string   // What to do about it, without a period
	Cause   error    // The original error. It is only logged
}

// Error returns the message.
func (e *Error) Error() string { return e.Message }

// Unwrap returns the cause, so that errors.Is finds it.
func (e *Error) Unwrap() error { return e.Cause }

// New returns a problem without a cause.
func New(code Code, message, fix string) *Error {
	return &Error{Code: code, Message: message, Fix: fix}
}

// Because returns the problem with its cause.
func (e *Error) Because(cause error) *Error {
	e.Cause = cause
	return e
}

// Within returns the problem in err with a prefix that says where it is, or err
// with the prefix if it holds none.
func Within(prefix string, err error) error {
	var found *Error
	if !errors.As(err, &found) {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	inside := *found
	inside.Message = prefix + ": " + found.Message
	return &inside
}

// All returns the problems in err, which can hold several that were joined. A type
// with a Problem method describes itself. An error without any problem is unexpected,
// and becomes one with that code.
func All(err error) []*Error {
	if err == nil {
		return nil
	}
	if found := find(err); len(found) > 0 {
		return found
	}
	return []*Error{{
		Code:    Unexpected,
		Message: "CRA ran into a problem that it didn't expect",
		Lines:   []string{"Details: " + strings.ReplaceAll(err.Error(), "\n", "\n    ")},
		Fix:     "run the command again with --log-file cra.log, and report it with that file at " + issuesURL,
		Cause:   err,
	}}
}

func find(err error) []*Error {
	var all []*Error
	switch e := err.(type) { //nolint:errorlint // The tree is walked here
	case *Error:
		all = append(all, e)
	case interface{ Problem() *Error }:
		all = append(all, e.Problem())
	case interface{ Unwrap() []error }:
		all = findJoined(e.Unwrap())
	case interface{ Unwrap() error }:
		all = find(e.Unwrap())
	}
	return all
}

// findJoined returns the problems of errors that belong together, or nil if there
// are none. Next to a problem, each error without one is unexpected, so that it
// isn't lost.
func findJoined(errs []error) []*Error {
	isProblem := func(err error) bool { return len(find(err)) > 0 }
	if !slices.ContainsFunc(errs, isProblem) {
		return nil
	}
	var all []*Error
	for _, err := range errs {
		all = append(all, All(err)...)
	}
	return all
}

// Print writes the problems in err, each with its fix and where to read more.
func Print(w io.Writer, err error) {
	for _, p := range All(err) {
		fmt.Fprint(w, p.text())
	}
}

func (e *Error) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Error: %s", e.Message)
	if e.Code != "" {
		fmt.Fprintf(&b, " [%s]", e.Code)
	}
	b.WriteString("\n")
	for _, line := range e.Lines {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	if e.Fix != "" {
		fmt.Fprintf(&b, "  Fix: %s\n", e.Fix)
	}
	if e.Code != "" {
		fmt.Fprintf(&b, "  More: %s\n", e.Code.URL())
	}
	return b.String()
}

// Line returns err for a note or warning, which has one line: the message, and
// the fix if there is one.
func Line(err error) string {
	var found *Error
	if errors.As(err, &found) && found.Fix != "" {
		return found.Message + "; " + found.Fix
	}
	return err.Error()
}
