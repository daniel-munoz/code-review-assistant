package cmd

import (
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/spf13/cobra"
)

// Hotspot flags of the analyze command
var (
	hotspotThreshold int
	hotspotCount     int
)

const maxHotspotScore = 100

// addHistoryFlags adds the flags for what comes from the git history.
func addHistoryFlags(cmd *cobra.Command) {
	addChurnFlags(cmd)
	addHotspotFlags(cmd)
	addBlameFlags(cmd)
	addAuthorFlags(cmd)
}

func addHotspotFlags(cmd *cobra.Command) {
	cmd.Flags().IntVar(&hotspotThreshold, "hotspot-threshold", constants.DefaultHotspotThreshold, "score of churn and complexity together before a file is reported, up to 100 (0 = off)")
	cmd.Flags().IntVar(&hotspotCount, "hotspot-count", constants.DefaultHotspotCount, "how many hotspots to list")
}

func validateHotspotFlags() error {
	if hotspotThreshold < 0 || hotspotThreshold > maxHotspotScore {
		return outOfRange("--hotspot-threshold", "must be between 0 and 100", "a number from 0 to 100; 0 turns it off")
	}
	if hotspotCount < 1 {
		return outOfRange("--hotspot-count", "must be 1 or more", "how many hotspots to list, 1 or more")
	}
	return nil
}

func addHotspotOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("hotspot-threshold") {
		overrides["hotspot_threshold"] = hotspotThreshold
	}
	if cmd.Flags().Changed("hotspot-count") {
		overrides["hotspot_count"] = hotspotCount
	}
}
