package comparison

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/git"
)

const (
	day  = 24 * time.Hour
	week = 7 * day

	maxPeriods = 10000 // More days or weeks than any repository has
)

var intervalPattern = regexp.MustCompile(`^([0-9]+)([dw]?)$`)

// Interval says which commits of a history to analyze. The zero value means
// all of them.
type Interval struct {
	Commits int           // One in this many, or
	Period  time.Duration // the last one of each period
}

// ParseInterval reads a number of commits ("10"), days ("7d") or weeks ("4w").
func ParseInterval(text string) (Interval, error) {
	match := intervalPattern.FindStringSubmatch(text)
	if match == nil {
		return Interval{}, invalidInterval(text)
	}
	n, err := strconv.Atoi(match[1])
	if err != nil || n < 1 || match[2] != "" && n > maxPeriods {
		return Interval{}, invalidInterval(text)
	}
	switch match[2] {
	case "d":
		return Interval{Period: time.Duration(n) * day}, nil
	case "w":
		return Interval{Period: time.Duration(n) * week}, nil
	}
	return Interval{Commits: n}, nil
}

func invalidInterval(text string) error {
	return fmt.Errorf("invalid interval %q: use a number of commits, days or weeks, such as 10, 7d or 4w", text)
}

func (i Interval) String() string {
	switch {
	case i.Period > 0 && i.Period%week == 0:
		return plural(int(i.Period/week), "week")
	case i.Period > 0:
		return plural(int(i.Period/day), "day")
	}
	return plural(max(i.Commits, 1), "commit")
}

func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// sample returns the positions of the commits to analyze, in rising order.
// commits are oldest first, and the newest one is always included.
func (i Interval) sample(commits []git.Commit) []int {
	var picked []int
	last := len(commits) - 1
	lastPeriod := time.Duration(-1)
	for pos := last; pos >= 0; pos-- {
		if i.Period > 0 {
			// Dates can be out of order, so only an older period counts as new
			period := commits[last].Time.Sub(commits[pos].Time) / i.Period
			if period <= lastPeriod {
				continue
			}
			lastPeriod = period
		} else if (last-pos)%max(i.Commits, 1) != 0 {
			continue
		}
		picked = append(picked, pos)
	}
	slices.Reverse(picked)
	return picked
}
