package detectors

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Timing is the work of one detector over all files. Files are checked at the
// same time, so the times of all detectors can add up to more than the run took.
type Timing struct {
	Name     string
	Duration time.Duration
	Calls    int // For each function, or for each file in a custom rule
	Issues   int
}

// Timings measures detectors, for the debug log. A nil *Timings measures
// nothing.
type Timings struct {
	mu     sync.Mutex
	byName map[string]*Timing
}

// Run returns the issues that detect finds, and adds the time to that of the
// detector.
func (t *Timings) Run(name string, detect func() []*Issue) []*Issue {
	if t == nil {
		return detect()
	}
	start := time.Now()
	issues := detect()
	took := time.Since(start)

	t.mu.Lock()
	defer t.mu.Unlock()
	timing := t.byName[name]
	if timing == nil {
		if t.byName == nil {
			t.byName = map[string]*Timing{}
		}
		timing = &Timing{Name: name}
		t.byName[name] = timing
	}
	timing.Duration += took
	timing.Calls++
	timing.Issues += len(issues)
	return issues
}

// Take returns the timings by name, and starts again from zero.
func (t *Timings) Take() []*Timing {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	taken := slices.SortedFunc(maps.Values(t.byName), func(a, b *Timing) int { return strings.Compare(a.Name, b.Name) })
	t.byName = nil
	return taken
}

// RunOne is Run for a detector that finds one issue at most, or nil.
func (t *Timings) RunOne(name string, detect func() *Issue) []*Issue {
	return t.Run(name, func() []*Issue {
		if issue := detect(); issue != nil {
			return []*Issue{issue}
		}
		return nil
	})
}
