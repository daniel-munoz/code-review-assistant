package analyzer

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Issues about the whole project have no file, so they keep the order in which
// they were found.
func TestSortIssuesBySeverity_KeepsTheOrder(t *testing.T) {
	var issues []*Issue
	for i := range 50 {
		issues = append(issues, &Issue{Severity: "error", Message: fmt.Sprintf("%02d", i)}, &Issue{Severity: "info", File: "a.go", Line: 50 - i})
	}
	SortIssuesBySeverity(issues)
	for i, issue := range issues[:50] {
		assert.Equal(t, fmt.Sprintf("%02d", i), issue.Message)
		assert.Equal(t, i+1, issues[50+i].Line)
	}
}
