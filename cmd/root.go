package cmd

import (
	"github.com/spf13/cobra"
)

var (
	cfgFile string
	verbose bool
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "code-review-assistant",
	Short: "Analyze codebases for code quality insights",
	Long: `Code Review Assistant is a CLI tool that analyzes codebases
to provide actionable insights about code quality, complexity, and maintainability.

It helps developers identify technical debt, track metrics, and maintain
high code quality standards.`,
	Version: "1.7.0-beta",

	// Execute prints the errors. The help for every flag would only bury them.
	SilenceErrors: true,
	SilenceUsage:  true,
}

// Execute runs the command that the arguments ask for, and prints its error.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() error {
	ran, err := rootCmd.ExecuteC()
	err = explainUsage(ran, err)
	printError(rootCmd.ErrOrStderr(), err)
	finishLog(err)
	return err
}

func init() {
	// Global flags
	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "", "config file (default is ./.cra.yaml, ./config.yaml or ~/.cra/config.yaml)")
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose output with detailed per-file metrics")

	addLogFlags(rootCmd)

	completeFlag(rootCmd, "config", completeConfigFile)
}

// GetConfigFile returns the configured config file path
func GetConfigFile() string {
	return cfgFile
}

// SetConfigFile sets the config file path (primarily for testing)
func SetConfigFile(path string) {
	cfgFile = path
}

// IsVerbose returns whether verbose mode is enabled
func IsVerbose() bool {
	return verbose
}
