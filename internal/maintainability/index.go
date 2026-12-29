// Package maintainability calculates the maintainability index, a score from 0
// to 100 that combines the size, complexity and comments of a function. Higher
// is easier to maintain.
package maintainability

import "math"

// The parts of the index, as published for the version with comments.
const (
	base             = 171
	volumeWeight     = 5.2
	complexityWeight = 0.23
	linesWeight      = 16.2
	commentWeight    = 50
	commentScale     = 2.4
)

// MaxScore is the highest index. The formula goes higher for small functions.
const MaxScore = 100

// The limits between the categories. They were published for the index as the
// formula gives it, so the index is cut off at 0 and 100 and not rescaled.
const (
	lowBelow  = 65
	highAbove = 85
)

// Category says how easy code is to maintain.
type Category string

// The categories.
const (
	Low    Category = "low"    // Below 65
	Medium Category = "medium" // 65 to 85
	High   Category = "high"   // Above 85
)

// CategoryOf returns the category of an index.
func CategoryOf(score float64) Category {
	switch {
	case score < lowBelow:
		return Low
	case score > highAbove:
		return High
	}
	return Medium
}

// Index calculates the maintainability index from the Halstead volume, the
// cyclomatic complexity, the number of lines, and how many of the lines have a
// comment. It is rounded to one decimal, so that a report shows the number that
// is compared with the limits.
func Index(volume float64, complexity, lines, commentLines int) float64 {
	length := math.Max(float64(lines), 1)
	comments := math.Min(float64(commentLines)/length, 1)
	index := base -
		volumeWeight*math.Log(math.Max(volume, 1)) -
		complexityWeight*float64(complexity) -
		linesWeight*math.Log(length) +
		commentWeight*math.Sin(math.Sqrt(commentScale*comments))
	return round(math.Max(0, math.Min(MaxScore, index)))
}

// Average returns the average of several scores, or 0 if there are none.
func Average(scores []float64) float64 {
	if len(scores) == 0 {
		return 0
	}
	total := 0.0
	for _, score := range scores {
		total += score
	}
	return round(total / float64(len(scores)))
}

func round(value float64) float64 {
	const decimals = 10 // Round to one
	return math.Round(value*decimals) / decimals
}
