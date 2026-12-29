package cmd

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
)

const minMaintainabilityFlag = "min-maintainability"

var minMaintainability int

func addMaintainabilityFlags(cmd *cobra.Command) {
	cmd.Flags().IntVar(&minMaintainability, minMaintainabilityFlag, constants.DefaultMinMaintainability,
		"lowest maintainability index of a function that is not reported, up to 100 (0 = off)")
}

func validateMaintainabilityFlags() error {
	if minMaintainability < 0 || minMaintainability > maintainability.MaxScore {
		return errors.New("--min-maintainability must be between 0 and 100")
	}
	return nil
}

func addMaintainabilityOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed(minMaintainabilityFlag) {
		overrides["min_maintainability"] = minMaintainability
	}
}
