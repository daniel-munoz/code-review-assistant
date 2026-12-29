package cmd

import (
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/spf13/cobra"
)

// Values of the author flags of the analyze command
var includeAuthors, anonymizeAuthors bool

func addAuthorFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&includeAuthors, "include-authors", constants.DefaultIncludeAuthors, "show what each author changed and owns, from the git history")
	cmd.Flags().BoolVar(&anonymizeAuthors, "anonymize-authors", constants.DefaultAnonymizeAuthors, "with --include-authors or --include-blame: show numbers instead of names")
}

func addAuthorOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("include-authors") {
		overrides["include_authors"] = includeAuthors
	}
	if cmd.Flags().Changed("anonymize-authors") {
		overrides["anonymize_authors"] = anonymizeAuthors
	}
}
