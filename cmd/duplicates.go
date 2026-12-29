package cmd

import (
	"github.com/spf13/cobra"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// Duplicate code flags of the analyze command
var (
	enableDuplicates   bool
	duplicateMinLines  int
	duplicateMinTokens int
	withDuplicates     bool // With a diff flag
)

// duplicateNumbers are the flags for the size of a copy, with their settings.
var duplicateNumbers = []numberFlag{
	{"duplicate-min-lines", "duplicate_min_lines", &duplicateMinLines},
	{"duplicate-min-tokens", "duplicate_min_tokens", &duplicateMinTokens},
}

func addDuplicateFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&enableDuplicates, "enable-duplicates", constants.DefaultEnableDuplicates, "look for duplicate code (full runs only; see --with-duplicates)")
	cmd.Flags().IntVar(&duplicateMinLines, "duplicate-min-lines", constants.DefaultDuplicateMinLines, "lines that a duplicate has at least")
	cmd.Flags().IntVar(&duplicateMinTokens, "duplicate-min-tokens", constants.DefaultDuplicateMinTokens, "tokens (names, operators, brackets and so on) that a duplicate has at least")
}

func validateDuplicateFlags() error {
	return checkNumbers(duplicateNumbers, 1, "must be at least 1")
}

func addDuplicateOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("enable-duplicates") {
		overrides["enable_duplicates"] = enableDuplicates
	}
	addNumberOverrides(overrides, cmd, duplicateNumbers)
}
