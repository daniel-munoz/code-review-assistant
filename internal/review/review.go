// Package review steps through the issues of an analysis in a terminal, to fix,
// skip or ignore each one.
package review

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
	"github.com/daniel-munoz/code-review-assistant/internal/reporter"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// Analysis is an analysis of the project, without the ignored issues.
type Analysis struct {
	Result      *analyzer.AnalysisResult
	Ignore      *ignore.List
	Origin      ignore.Origin
	ParseErrors []error
}

func (a *Analysis) entries() entryFunc { return a.Ignore.Entries(a.Origin) }

// Keys is where the choices come from.
type Keys interface {
	// ReadKey returns ErrInterrupted when the person wants to stop.
	ReadKey() (byte, error)
	// Wait runs work, and returns ErrInterrupted if it is stopped.
	Wait(work func()) error
	// Lend runs a program that uses the terminal itself.
	Lend(program func() error) error
}

// Reviewer is one review.
type Reviewer struct {
	Analyze func() (*Analysis, error)
	Edit    func(file string, line int) error
	Keys    Keys
	Out     io.Writer
	Width   func() int // Columns of the terminal
	Color   bool

	analysis *Analysis
	session  *session
}

// New returns a Reviewer for the terminal that in and out are.
func New(analyze func() (*Analysis, error), in *Terminal, out *os.File) *Reviewer {
	return &Reviewer{
		Analyze: analyze, Edit: OpenEditor, Keys: in, Out: out,
		Width: func() int { return widthOf(out) },
		Color: os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
	}
}

const keyHelp = "[f]ix  [s]kip  [i]gnore  [I]gnore all of this type  [g]o to  [q]uit "

// Run analyzes the project and reviews its issues until none is left or the
// person stops.
func (r *Reviewer) Run() error {
	analysis, err := r.analyze()
	if errors.Is(err, ErrInterrupted) {
		return nil
	}
	if err != nil {
		return err
	}
	r.analysis = analysis
	analyzer.SortIssuesBySeverity(analysis.Result.Issues)
	r.session = newSession(analysis.Result.Issues, analysis.entries())
	if r.session.total() == 0 {
		r.printf("No issues to review.")
		if n := analysis.Result.IgnoredIssues; n > 0 {
			r.printf(" %s covers %d.", ignore.FileName, n)
		}
		r.printf("\n")
		return nil
	}

	r.show()
	for err == nil {
		err = r.handleKey()
	}
	if errors.Is(err, errDone) || errors.Is(err, ErrInterrupted) {
		err = nil
	}
	r.summarize()
	return err
}

// errDone ends the review.
var errDone = errors.New("done")

// analyze returns ErrInterrupted if the person stops it.
func (r *Reviewer) analyze() (*Analysis, error) {
	var analysis *Analysis
	var err error
	if waitErr := r.Keys.Wait(func() { analysis, err = r.Analyze() }); waitErr != nil {
		return nil, waitErr
	}
	return analysis, err
}

func (r *Reviewer) printf(format string, args ...any) { fmt.Fprintf(r.Out, format, args...) }

func (r *Reviewer) paint(code, text string) string { return painter(r.Color).paint(code, text) }

// say prints a message between two issues.
func (r *Reviewer) say(format string, args ...any) {
	r.printf("%s\n", printable(fmt.Sprintf(format, args...)))
}

func (r *Reviewer) handleKey() error {
	key, err := r.Keys.ReadKey()
	if err != nil {
		r.printf("\n")
		return err
	}
	action := map[byte]func() error{
		'f': r.fix, 's': r.skip, 'i': r.ignore, 'I': r.ignoreType, 'g': r.goTo,
		'q': func() error { return errDone },
	}[key]
	if action == nil {
		return nil
	}
	r.printf("\n")
	return action()
}

var severityColors = map[string]string{"error": "31", "warning": "33", "info": "34"}

var stateNames = map[state]string{skipped: "skipped", ignored: "ignored", fixed: "fixed"}

// show prints the current issue and the keys.
func (r *Reviewer) show() {
	it := r.session.current()
	issue := it.issue
	note := ""
	if name := stateNames[it.state]; name != "" {
		note = " (" + name + ")"
	}
	r.printf("\n%s   %s   %s%s\n",
		r.paint(bold, fmt.Sprintf("Issue %d of %d", r.session.number(), r.session.total())),
		r.paint(severityColors[issue.Severity], issue.Severity), issue.Type, note)

	if place := placeOf(issue); place != "" {
		r.printf("%s\n", printable(place))
	}
	message := issue.Message
	if label, value := reporter.IssueDetail(issue); label != "" {
		message += " · " + label + ": " + value
	}
	r.printf("%s\n", printable(message))
	for _, s := range issue.Suggestions {
		r.printf("%s\n", printable("Suggestion: "+reporter.SuggestionTitle(s)))
		for _, line := range reporter.SuggestionDetails(s) {
			r.printf("  %s\n", printable(line))
		}
	}
	for _, d := range reporter.BlameDetails(issue) {
		r.printf("%s\n", printable(d.Label+": "+d.String()))
	}
	r.printf("\n")
	if issue.File != "" && it.state != fixed {
		r.printf("%s\n", codeAt(issue, r.Width(), painter(r.Color)))
	}
	r.prompt()
}

func (r *Reviewer) prompt() { r.printf("%s", keyHelp) }

// placeOf says where the issue is: its file and function, or its project and
// language if the run is over several.
func placeOf(issue *analyzer.Issue) string {
	if issue.File == "" {
		return strings.TrimSpace(strings.Join(issue.Projects, ", ") + "   " + issue.Language)
	}
	place := issue.File
	if issue.Line > 0 {
		place += ":" + strconv.Itoa(issue.Line)
	}
	if issue.Function != "" {
		place += "   " + issue.Function
	}
	return place
}

// advance shows the next pending issue, or ends the review if there is none.
func (r *Reviewer) advance() error {
	from := r.session.number()
	if !r.session.next() {
		return errDone
	}
	if r.session.number() < from {
		r.say("Back to the issues before this one that are still open.")
	}
	r.show()
	return nil
}

func (r *Reviewer) skip() error {
	if r.session.current().state == pending {
		r.session.mark(skipped)
	}
	return r.advance()
}

// handled says so if the current issue is fixed or ignored already.
func (r *Reviewer) handled() bool {
	state := r.session.current().state
	if state != fixed && state != ignored {
		return false
	}
	r.say("This issue is already %s.", stateNames[state])
	r.prompt()
	return true
}

func (r *Reviewer) ignore() error {
	if r.handled() {
		return nil
	}
	return r.addToList(r.session.current().entry)
}

func (r *Reviewer) ignoreType() error {
	if r.handled() {
		return nil
	}
	kind := r.session.current().issue.Type
	count := 0
	for _, it := range r.session.items {
		if it.issue.Type == kind && (it.state == pending || it.state == skipped) {
			count++
		}
	}
	r.printf("Ignore every %s issue in the project, also future ones? There are %d in this review. [y/N] ", kind, count)
	key, err := r.Keys.ReadKey()
	r.printf("\n")
	if err != nil {
		return err
	}
	if key != 'y' && key != 'Y' {
		r.prompt()
		return nil
	}
	return r.addToList(ignore.Entry{Type: kind})
}

// addToList saves the entry and marks what it covers.
func (r *Reviewer) addToList(entry ignore.Entry) error {
	list := r.analysis.Ignore
	if err := list.Add(entry); err != nil {
		r.say("Not ignored: %v", err)
		r.prompt()
		return nil
	}
	var open []*analyzer.Issue
	for _, it := range r.session.items {
		if it.state == pending || it.state == skipped {
			open = append(open, it.issue)
		}
	}
	_, covered := list.Filter(open, r.analysis.Origin)
	isCovered := map[*analyzer.Issue]bool{}
	for _, issue := range covered {
		isCovered[issue] = true
	}
	for _, it := range r.session.items {
		if isCovered[it.issue] {
			it.state = ignored
		}
	}
	r.session.mark(ignored)
	if len(covered) > 1 {
		r.say("Ignored %d issues.", len(covered))
	} else {
		r.say("Ignored.")
	}
	return r.advance()
}

// goTo asks for a number and shows that issue.
func (r *Reviewer) goTo() error {
	r.printf("Go to issue (1-%d): ", r.session.total())
	typed, err := r.readNumber()
	r.printf("\n")
	if err != nil {
		return err
	}
	if typed == "" {
		r.prompt()
		return nil
	}
	number, err := strconv.Atoi(typed)
	if err != nil || r.session.goTo(number) != nil {
		r.say("There is no issue %s: the last one is %d.", typed, r.session.total())
		r.prompt()
		return nil
	}
	r.show()
	return nil
}

// readNumber returns the digits typed before Enter, or "" after Esc.
func (r *Reviewer) readNumber() (string, error) {
	var typed []byte
	for {
		key, err := r.Keys.ReadKey()
		if err != nil {
			return "", err
		}
		switch key {
		case '\r', '\n':
			return string(typed), nil
		case escape:
			return "", nil
		case backspace, del:
			if len(typed) > 0 {
				typed = typed[:len(typed)-1]
				r.printf("\b \b")
			}
		default:
			if key >= '0' && key <= '9' {
				typed = append(typed, key)
				r.printf("%c", key)
			}
		}
	}
}

// fix opens the file of the issue, and analyzes the project again after that.
func (r *Reviewer) fix() error {
	if r.handled() {
		return nil
	}
	issue := r.session.current().issue
	if issue.File == "" {
		r.say("This issue is about more than one file, so there is none to open.")
		r.prompt()
		return nil
	}
	analysis, err := r.editAndAnalyze(issue)
	if err == nil {
		return r.takeOver(analysis)
	}
	if errors.Is(err, ErrInterrupted) {
		return err
	}
	r.say("%v", err)
	r.prompt()
	return nil
}

func (r *Reviewer) editAndAnalyze(issue *analyzer.Issue) (*Analysis, error) {
	if err := r.Keys.Lend(func() error { return r.Edit(issue.File, issue.Line) }); err != nil {
		return nil, err
	}
	r.say("Analyzing again...")
	analysis, err := r.analyze()
	if err != nil && !errors.Is(err, ErrInterrupted) {
		err = fmt.Errorf("the analysis failed, so nothing was updated: %w", err)
	}
	return analysis, err
}

// takeOver updates the review with an analysis after an edit.
func (r *Reviewer) takeOver(analysis *Analysis) error {
	r.analysis = analysis
	analyzer.SortIssuesBySeverity(analysis.Result.Issues)
	before := r.session.counts().fixed
	added := r.session.update(analysis.Result.Issues, analysis.entries(), analysis.covers)
	r.sayOutcome(r.session.counts().fixed-before, added)
	if r.session.current().state == fixed {
		return r.advance()
	}
	r.show()
	return nil
}

// covers reports whether the file was analyzed, or left out for a good reason:
// without a parse error, it was deleted or has no changes any more.
func (a *Analysis) covers(file string) bool {
	return len(a.ParseErrors) == 0 || !source.Exists(file) ||
		slices.ContainsFunc(a.Result.Files, func(f *analyzer.FileAnalysis) bool { return f.Path == file })
}

// sayOutcome says what an edit did to the current issue and to others.
func (r *Reviewer) sayOutcome(nowFixed, added int) {
	it := r.session.current()
	switch {
	case it.state == fixed && nowFixed > 1:
		r.say("Fixed, and %d more with it.", nowFixed-1)
	case it.state == fixed:
		r.say("Fixed.")
	case !r.analysis.covers(it.issue.File):
		for _, err := range r.analysis.ParseErrors {
			r.say("The file can't be analyzed now: %v", err)
		}
	default:
		r.say("The issue is still there.")
	}
	if added > 0 {
		r.say("New since the edit: %d, at the end of the list.", added)
	}
}

func (r *Reviewer) summarize() {
	c := r.session.counts()
	r.printf("\nFixed %d, skipped %d, ignored %d", c.fixed, c.skipped, c.ignored)
	if c.pending > 0 {
		r.printf(", not reviewed %d", c.pending)
	}
	r.printf(".\n")
	if c.ignored > 0 {
		r.printf("Ignored issues are in %s\n", printable(r.analysis.Ignore.Path()))
	}
}
