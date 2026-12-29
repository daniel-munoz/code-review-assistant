package cmd

import (
	"fmt"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/monorepo"
	"github.com/daniel-munoz/code-review-assistant/internal/reporter"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Shell completion of flag values and arguments. Cobra's built-in "completion"
// command writes the scripts, which call back into these functions. Flags
// without a function here complete to file names.

// completionFunc suggests values for a flag or argument.
type completionFunc = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective)

// completeFlag sets how the values of a flag complete.
func completeFlag(cmd *cobra.Command, flag string, fn completionFunc) {
	if err := cmd.RegisterFlagCompletionFunc(flag, fn); err != nil {
		panic(fmt.Sprintf("completion for --%s: %v", flag, err)) // a typo in the flag name
	}
}

// addAnalyzeCompletions registers the completions of the analyze flags.
func addAnalyzeCompletions(cmd *cobra.Command) {
	// "md" is an alias, and offering it would only make "m<TAB>" ambiguous
	formats := slices.DeleteFunc(config.Options("output.format"), func(f string) bool { return f == "md" })

	completeFlag(cmd, "language", completeValues(config.Options("language")...))
	completeFlag(cmd, "project", completeProject)
	completeFlag(cmd, "format", completeValues(formats...))
	completeFlag(cmd, "storage-backend", completeValues(config.Options("storage.backend")...))
	completeFlag(cmd, "dep-graph-format", completeValues(reporter.DepGraphFormats...))
	completeFlag(cmd, "dep-graph-types", completeValues(dependencies.GraphKinds...))
	completeFlag(cmd, "fail-on", completeValues(failOnValues...))
	completeFlag(cmd, "preset", completePreset)
	completeFlag(cmd, "storage-path", completeDirs)

	// File names would be wrong for git refs and numbers
	completeFlag(cmd, "since", cobra.NoFileCompletions)
	completeFlag(cmd, "branch", cobra.NoFileCompletions)
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if kind := f.Value.Type(); kind == "int" || kind == "float64" || kind == "duration" {
			completeFlag(cmd, f.Name, cobra.NoFileCompletions)
		}
	})
}

// completeValues suggests a fixed set of values.
func completeValues(values ...string) completionFunc {
	return cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp)
}

// completeProject suggests the projects in the directory to analyze.
func completeProject(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	names := []string{config.AllProjects}
	cfg, err := config.LoadConfig(GetConfigFile())
	if err != nil {
		return names, cobra.ShellCompDirectiveNoFileComp
	}
	if layout, err := monorepo.Find(cfg, getTargetPath(args)); err == nil {
		for _, p := range layout.Projects {
			names = append(names, p.Name)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completePreset suggests the built-in presets. The shell falls back to file
// names when none of them match, for a custom preset.
func completePreset(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	var values []string
	for _, p := range config.BuiltinPresets() {
		values = append(values, p.Name+"\t"+p.Description)
	}
	return values, cobra.ShellCompDirectiveDefault
}

// completePresetArg completes the only argument of show-preset.
func completePresetArg(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return completePreset(cmd, args, toComplete)
}

// completeConfigFile suggests YAML files.
func completeConfigFile(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return []string{"yaml", "yml"}, cobra.ShellCompDirectiveFilterFileExt
}

// completeDirs suggests directories.
func completeDirs(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveFilterDirs
}

// completeDir completes the only argument of a command that takes a directory.
func completeDir(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return completeDirs(cmd, args, toComplete)
}
