package review

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWithoutSequences(t *testing.T) {
	for typed, want := range map[string]string{
		"s":                 "s",
		"\x1b":              "\x1b",
		"\x1b[A":            "",
		"\x1b[Ai":           "i",
		"s\x1b[1;5Cg\x1bOP": "sg",
		"\x1bi":             "", // Alt+i
		"\x1b[":             "",
	} {
		assert.Equal(t, want, string(withoutSequences([]byte(typed))), "%q", typed)
	}
}
