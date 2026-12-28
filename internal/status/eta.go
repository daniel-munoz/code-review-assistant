package status

import (
	"strings"
	"time"
)

// minEstimateTime is how long a stage must run before its time remaining is
// shown. Short stages never show one, and long ones skip the first wild guesses.
const minEstimateTime = time.Second

// stage estimates the time remaining in one counted stage of the analysis, such
// as parsing, from the average pace since its first progress update.
type stage struct {
	prefix      string
	total       int
	start       time.Time
	first, last int
}

// remaining records a progress update and returns the estimated time left.
// It's false while there is too little to go on. A new prefix or total, or a
// lower count, begins a new stage.
func (s *stage) remaining(now time.Time, prefix string, current, total int) (time.Duration, bool) {
	if prefix != s.prefix || total != s.total || current < s.last {
		*s = stage{prefix: prefix, total: total, start: now, first: current}
	}
	s.last = current

	elapsed := now.Sub(s.start)
	done := current - s.first
	if done == 0 || elapsed < minEstimateTime {
		return 0, false
	}
	// Coverage reports a package when its tests start, so the current item
	// counts as still to do.
	left := total - current + 1
	return time.Duration(float64(elapsed) / float64(done) * float64(left)), true
}

// formatRemaining formats an estimate without more precision than it has:
// "under 1s", "about 45s", "about 3m20s" or "about 1h5m".
func formatRemaining(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Second {
		return "under 1s"
	}
	if d < time.Hour {
		return "about " + d.String()
	}
	return "about " + strings.TrimSuffix(d.Round(time.Minute).String(), "0s")
}
