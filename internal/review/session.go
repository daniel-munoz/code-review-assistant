package review

import (
	"fmt"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

// state is what happened to an issue in this review.
type state int

const (
	pending state = iota
	skipped
	ignored
	fixed
)

// item is an issue of the review. It keeps its number when others are fixed or
// ignored.
type item struct {
	issue *analyzer.Issue
	entry ignore.Entry // Identifies the issue after edits
	state state
}

// counts has the number of issues in each state.
type counts struct{ fixed, skipped, ignored, pending int }

// session is the list of issues and the place in it.
type session struct {
	items []*item
	pos   int
}

type entryFunc func(*analyzer.Issue) ignore.Entry

func newSession(issues []*analyzer.Issue, entryFor entryFunc) *session {
	s := &session{}
	for _, issue := range issues {
		s.items = append(s.items, &item{issue: issue, entry: entryFor(issue)})
	}
	return s
}

func (s *session) current() *item { return s.items[s.pos] }

func (s *session) number() int { return s.pos + 1 }

func (s *session) total() int { return len(s.items) }

func (s *session) mark(to state) { s.current().state = to }

// next moves to the next pending issue, from the start again after the last
// one. It returns false if there are none.
func (s *session) next() bool {
	for step := 1; step <= len(s.items); step++ {
		if i := (s.pos + step) % len(s.items); s.items[i].state == pending {
			s.pos = i
			return true
		}
	}
	return false
}

func (s *session) goTo(number int) error {
	if number < 1 || number > len(s.items) {
		return fmt.Errorf("there is no issue %d: the last one is %d", number, len(s.items))
	}
	s.pos = number - 1
	return nil
}

func (s *session) counts() counts {
	var c counts
	for _, it := range s.items {
		switch it.state {
		case fixed:
			c.fixed++
		case skipped:
			c.skipped++
		case ignored:
			c.ignored++
		default:
			c.pending++
		}
	}
	return c
}

// update takes over the issues of an analysis after edits. Those that are gone
// count as fixed, unless their file could not be analyzed. New ones go to the
// end, and it returns how many.
func (s *session) update(now []*analyzer.Issue, entryFor entryFunc, analyzed func(file string) bool) (added int) {
	var open []*item
	for _, it := range s.items {
		if it.state == pending || it.state == skipped {
			open = append(open, it)
		}
	}
	found := make([]*item, 0, len(now))
	for _, issue := range now {
		found = append(found, &item{issue: issue, entry: entryFor(issue)})
	}

	// The same issue, or else one whose line changed, or else one whose function
	// was renamed
	for _, identity := range []func(ignore.Entry) ignore.Entry{
		func(e ignore.Entry) ignore.Entry { return e },
		func(e ignore.Entry) ignore.Entry {
			return ignore.Entry{Type: e.Type, File: e.File, Function: e.Function}
		},
		func(e ignore.Entry) ignore.Entry { return ignore.Entry{Type: e.Type, File: e.File} },
	} {
		open, found = pair(open, found, identity)
	}

	for _, it := range open {
		if it.issue.File == "" || analyzed(it.issue.File) {
			it.state = fixed
		}
	}
	s.items = append(s.items, found...)
	return len(found)
}

// pair moves the found issues to the open items with the same identity, in
// order, and returns the rest of both. An issue without a file has only its
// message to tell it apart, so no less than that counts.
func pair(open, found []*item, identity func(ignore.Entry) ignore.Entry) (openLeft, foundLeft []*item) {
	byIdentity := map[ignore.Entry][]*item{}
	for _, it := range open {
		if id := identity(it.entry); it.entry.File != "" || id == it.entry {
			byIdentity[id] = append(byIdentity[id], it)
		}
	}
	paired := map[*item]bool{}
	for _, new := range found {
		id := identity(new.entry)
		same := byIdentity[id]
		if len(same) == 0 || (new.entry.File == "" && id != new.entry) {
			foundLeft = append(foundLeft, new)
			continue
		}
		same[0].issue, same[0].entry = new.issue, new.entry
		paired[same[0]] = true
		byIdentity[id] = same[1:]
	}
	for _, it := range open {
		if !paired[it] {
			openLeft = append(openLeft, it)
		}
	}
	return openLeft, foundLeft
}
