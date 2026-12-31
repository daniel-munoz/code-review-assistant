package cmd

import "github.com/spf13/cobra"

// addQuickFlag registers --quick. validateQuickFlag checks what it excludes.
func addQuickFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&quickMode, "quick", false, "per-file checks only: skip coverage, dependency analysis, duplicates and churn")
}

// validateQuickFlag rejects --quick with a flag that turns on what it leaves
// out. MarkFlagsMutuallyExclusive would reject --with-deps=false too, because it
// checks only whether a flag is given.
func validateQuickFlag() error {
	if !quickMode {
		return nil
	}
	for _, other := range []struct {
		name string
		on   bool
	}{{"with-coverage", withCoverage}, {"with-deps", withDeps}, {"with-duplicates", withDuplicates}} {
		if other.on {
			return exclusiveFlags(nil, []string{"quick " + other.name})
		}
	}
	return nil
}
