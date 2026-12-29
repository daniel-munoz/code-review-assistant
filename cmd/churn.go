package cmd

import (
	"fmt"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/spf13/cobra"
)

// Code churn flags of the analyze command
var (
	enableChurn     bool
	churnDays       int
	churnMaxCommits int
	churnThreshold  int
)

// churnNumbers are the churn flags that take a number, with the setting each
// one overrides. 0 is a choice for all of them, so only a given flag counts.
var churnNumbers = []struct {
	flag, setting string
	value         *int
}{
	{"churn-days", "churn_days", &churnDays},
	{"churn-max-commits", "churn_max_commits", &churnMaxCommits},
	{"churn-threshold", "churn_threshold", &churnThreshold},
}

func addChurnFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&enableChurn, "enable-churn", constants.DefaultEnableChurn, "measure how much each file changed in the git history (full runs only)")
	cmd.Flags().IntVar(&churnDays, "churn-days", constants.DefaultChurnDays, "days of git history to measure churn over (0 = all)")
	cmd.Flags().IntVar(&churnMaxCommits, "churn-max-commits", constants.DefaultChurnMaxCommits, "measure churn over at most this many of the latest commits (0 = no limit)")
	cmd.Flags().IntVar(&churnThreshold, "churn-threshold", constants.DefaultChurnThreshold, "changed lines before a file is reported, as a percentage of its size (0 = off)")
}

func validateChurnFlags() error {
	for _, n := range churnNumbers {
		if *n.value < 0 {
			return fmt.Errorf("--%s can't be negative", n.flag)
		}
	}
	return nil
}

func addChurnOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("enable-churn") {
		overrides["enable_churn"] = enableChurn
	}
	for _, n := range churnNumbers {
		if cmd.Flags().Changed(n.flag) {
			overrides[n.setting] = *n.value
		}
	}
}
