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
var churnNumbers = []numberFlag{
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
	return checkNumbers(churnNumbers, 0, "can't be negative")
}

func addChurnOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("enable-churn") {
		overrides["enable_churn"] = enableChurn
	}
	addNumberOverrides(overrides, cmd, churnNumbers)
}

// numberFlag is a flag that takes a number, with the setting that it overrides.
type numberFlag struct {
	flag, setting string
	value         *int
}

// checkNumbers returns an error for the first number below the minimum.
func checkNumbers(flags []numberFlag, minimum int, rule string) error {
	for _, n := range flags {
		if *n.value < minimum {
			return outOfRange("--"+n.flag, rule, fmt.Sprintf("%d or more", minimum))
		}
	}
	return nil
}

// addNumberOverrides adds the flags that were given.
func addNumberOverrides(overrides map[string]interface{}, cmd *cobra.Command, flags []numberFlag) {
	for _, n := range flags {
		if cmd.Flags().Changed(n.flag) {
			overrides[n.setting] = *n.value
		}
	}
}
