package cmd

import (
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/spf13/cobra"
)

// includeBlame is the value of the --include-blame flag of the analyze command
var includeBlame bool

func addBlameFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&includeBlame, "include-blame", constants.DefaultIncludeBlame, "show who introduced and last changed each issue, from git blame")
}

func addBlameOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("include-blame") {
		overrides["include_blame"] = includeBlame
	}
}
