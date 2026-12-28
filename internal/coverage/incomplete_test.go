package coverage

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIncomplete_Summary(t *testing.T) {
	missing := Incomplete{
		Reason: "the Gradle run failed", ModulesReported: 1, ModulesExpected: 2,
		MissingModules: []MissingModule{{Name: "server", Reason: "no new report"}},
	}
	assert.Equal(t, "1 of 2 modules reported", missing.Summary())

	allReported := Incomplete{Reason: "the Gradle run failed", ModulesReported: 2, ModulesExpected: 2}
	assert.Equal(t, "the Gradle run failed", allReported.Summary(), "a count would read as if nothing were wrong")

	noModules := Incomplete{Reason: "pytest failed"}
	assert.Equal(t, "pytest failed", noModules.Summary())
}

func TestIncompleteError_NamesMissingModulesBeforeTheCause(t *testing.T) {
	cause := errors.New("gradle test failed\n...long output...")
	err := &IncompleteError{
		Details: Incomplete{
			ModulesReported: 1, ModulesExpected: 2,
			MissingModules: []MissingModule{{Name: "server", Reason: "no new report"}},
		},
		Err: cause,
	}

	assert.Equal(t, "coverage may be incomplete — 1 of 2 modules reported\n"+
		"  server: no new report\n"+
		"gradle test failed\n...long output...", err.Error())
	assert.ErrorIs(t, err, cause)
}
