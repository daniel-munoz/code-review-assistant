package problem

import (
	"fmt"
	"strings"
)

// maxTypos is how many edits may separate a name from the one suggested for it,
// and editShare which part of it they may be at most: less than one in two letters.
const (
	maxTypos  = 2
	editShare = 2
)

// Closest returns the candidate that name was probably meant to be, or "". Short
// names need a closer match, because "js" is only two edits from "go".
func Closest(name string, candidates []string) string {
	lower := strings.ToLower(name)
	best, bestDistance := "", maxTypos+1
	for _, candidate := range candidates {
		d := editDistance(lower, strings.ToLower(candidate))
		if d < bestDistance && editShare*d < len(name) {
			best, bestDistance = candidate, d
		}
	}
	return best
}

// DidYouMean returns the end of a message about an unknown name. It is empty if
// no candidate is close.
func DidYouMean(name string, candidates []string) string {
	if suggestion := Closest(name, candidates); suggestion != "" {
		return fmt.Sprintf(" (did you mean %s?)", suggestion)
	}
	return ""
}

// editDistance returns how many letters to add, remove or replace, or pairs of
// neighbors to swap, to get from a to b.
func editDistance(a, b string) int {
	const pair = 2
	rows := make([][]int, len(a)+1)
	for i := range rows {
		rows[i] = make([]int, len(b)+1)
		rows[i][0] = i
	}
	for j := range rows[0] {
		rows[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			replace := rows[i-1][j-1]
			if a[i-1] != b[j-1] {
				replace++
			}
			rows[i][j] = min(replace, rows[i-1][j]+1, rows[i][j-1]+1)
			if i >= pair && j >= pair && a[i-1] == b[j-pair] && a[i-pair] == b[j-1] {
				rows[i][j] = min(rows[i][j], rows[i-pair][j-pair]+1)
			}
		}
	}
	return rows[len(a)][len(b)]
}

// Or lists options in a sentence: "a, b or c".
func Or(options []string) string { return Join(options, "or") }

// Join lists names in a sentence, with word before the last one.
func Join(names []string, word string) string {
	last := len(names) - 1
	if last < 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:last], ", ") + " " + word + " " + names[last]
}

// UnknownValue is the problem of a flag whose value isn't one of the options.
func UnknownValue(flag, value string, options []string) *Error {
	return New(BadValue, fmt.Sprintf("invalid %s value %q%s", flag, value, DidYouMean(value, options)), "use "+Or(options))
}
