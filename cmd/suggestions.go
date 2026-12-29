package cmd

import (
	"github.com/spf13/cobra"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// suggestions is the value of the --suggestions flag of the analyze command
var suggestions bool

func addSuggestionFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&suggestions, "suggestions", constants.DefaultSuggestions, "suggest how to refactor functions that are too long, complex or deeply nested, or take too many parameters")
}

func addSuggestionOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("suggestions") {
		overrides["suggestions"] = suggestions
	}
}
