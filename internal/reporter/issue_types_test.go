package reporter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// A type that is missing there could also be the name of a custom rule.
func TestBuiltinIssueTypes_CoverEveryReportedType(t *testing.T) {
	for issueType := range sarifRuleCatalog {
		assert.Contains(t, constants.BuiltinIssueTypes, issueType)
	}
	for issueType := range issueTypeLabels {
		assert.Contains(t, constants.BuiltinIssueTypes, issueType)
	}
	for _, issueType := range constants.BuiltinIssueTypes {
		assert.NotEqual(t, issueType, formatIssueTypeForChart(issueType), "no label")
	}
}
