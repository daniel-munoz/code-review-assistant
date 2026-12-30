package cmd

import (
	"errors"
	"fmt"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/spf13/cobra"
)

// configPreset is the --preset flag of the config subcommands.
var configPreset string

// configCmd groups the commands that inspect the configuration.
var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Check or show the configuration",
	Long: `Check or show the configuration that analyze would use.

Both subcommands read the config file, CRA_* environment variables and preset
the same way analyze does. Other analyze flags are not taken into account.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
}

var configValidateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Check the configuration without running an analysis",
	Long: `Check the config file, CRA_* environment variables and preset.

Values that can't be used are errors, and the command exits with 3. Unknown
settings and unusual values are warnings, and the command still exits with 0.

Example usage:
  code-review-assistant config validate
  code-review-assistant config validate --config ./ci/config.yaml`,
	Args:              cobra.NoArgs,
	ValidArgsFunction: cobra.NoFileCompletions,
	RunE:              runConfigValidate,
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show the effective configuration",
	Long: `Print every setting with the value analyze would use, after applying the
preset, config file and CRA_* environment variables. The output is itself a
valid config file.

Example usage:
  code-review-assistant config show
  code-review-assistant config show --preset strict`,
	Args:              cobra.NoArgs,
	ValidArgsFunction: cobra.NoFileCompletions,
	RunE:              runConfigShow,
}

func init() {
	rootCmd.AddCommand(configCmd)
	configCmd.AddCommand(configValidateCmd, configShowCmd)
	configCmd.PersistentFlags().StringVar(&configPreset, "preset", "", "analysis preset: strict, standard, relaxed, or path to a preset YAML file")
	completeFlag(configCmd, "preset", completePreset)
}

func runConfigValidate(cmd *cobra.Command, _ []string) error {
	loaded, err := loadConfig(cmd, configPreset)
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	if loaded.File == "" {
		fmt.Fprint(out, "No config file found; the defaults and environment variables are valid")
	} else {
		fmt.Fprintf(out, "%s is valid", loaded.File)
	}
	if n := len(loaded.Warnings); n > 0 {
		fmt.Fprintf(out, ", with %d warning(s)", n)
	}
	fmt.Fprintln(out, ".")
	return nil
}

func runConfigShow(cmd *cobra.Command, _ []string) error {
	loaded, err := loadConfig(cmd, configPreset)
	if err != nil {
		return err
	}
	data, err := loaded.Config.YAML()
	if err != nil {
		return err
	}

	file := loaded.File
	if file == "" {
		file = "none"
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "# Config file: %s\n%s", file, data)
	return err
}

// loadConfig loads the configuration and prints its warnings to stderr.
func loadConfig(cmd *cobra.Command, preset string) (*config.Loaded, error) {
	log := logging.Default()
	end := log.Phase("config")
	loaded, err := config.Load(GetConfigFile(), preset)
	end()
	for _, w := range loaded.Warnings {
		fmt.Fprintf(log.Copy(cmd.ErrOrStderr(), "config"), "Warning: %s\n", w)
	}
	if err != nil {
		var invalid *config.InvalidError
		if errors.As(err, &invalid) {
			// A usage dump would only bury the list of problems.
			cmd.SilenceUsage = true
		}
		return nil, fmt.Errorf("failed to load configuration: %w", err)
	}
	log.Debug("config", "loaded", "file", loaded.File, "preset", loaded.Config.Preset)
	return loaded, nil
}
