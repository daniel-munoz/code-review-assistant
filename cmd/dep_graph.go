package cmd

import (
	"errors"
	"fmt"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/reporter"
	"github.com/spf13/cobra"
)

// Dependency graph flags of the analyze command
var (
	depGraphFormat string
	depGraphTypes  []string
)

// addDepGraphFlags registers the flags that export the dependency graph.
func addDepGraphFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&depGraphFormat, "dep-graph-format", "", "write the dependency graph instead of a report: dot, or svg (needs Graphviz)")
	cmd.Flags().StringSliceVar(&depGraphTypes, "dep-graph-types", []string{dependencies.KindInternal}, "with --dep-graph-format: packages to include, from internal, external and stdlib")
	cmd.MarkFlagsMutuallyExclusive("dep-graph-format", "format")
	cmd.MarkFlagsMutuallyExclusive("dep-graph-format", "quick")
}

// validateDepGraphFlags checks the dependency graph flags before the analysis.
func validateDepGraphFlags(cmd *cobra.Command) error {
	if cmd.Flags().Changed("dep-graph-format") {
		return errors.Join(validateDepGraphOptions(), validateDepGraphRun())
	}
	if cmd.Flags().Changed("dep-graph-types") {
		return needs("--dep-graph-types", "--dep-graph-format")
	}
	return nil
}

func validateDepGraphOptions() error {
	errs := []error{checkOption("--dep-graph-format", depGraphFormat, reporter.DepGraphFormats)}
	if len(depGraphTypes) == 0 {
		errs = append(errs, outOfRange("--dep-graph-types", "can't be empty", problem.Or(dependencies.GraphKinds)))
	}
	for _, kind := range depGraphTypes {
		errs = append(errs, checkOption("--dep-graph-types", kind, dependencies.GraphKinds))
	}
	return errors.Join(errs...)
}

// validateDepGraphRun rejects runs that have no graph, or that go to history.
func validateDepGraphRun() error {
	if mode, _ := diffMode(); mode != "" && !withDeps {
		return problem.New(problem.FlagConflict, fmt.Sprintf("--dep-graph-format needs --with-deps when combined with --%s", mode), "add --with-deps")
	}
	return validateHistoryFlags("dep-graph-format")
}

func checkOption(flag, value string, options []string) error {
	if slices.Contains(options, value) {
		return nil
	}
	return problem.UnknownValue(flag, value, options)
}

// applyDepGraphFlags passes the flags on. The graph goes to stdout unless
// --output-file says otherwise, since a configured file is meant for the report.
func applyDepGraphFlags(cfg *config.Config) {
	if depGraphFormat == "" {
		return
	}
	cfg.Output.DepGraphFormat = depGraphFormat
	cfg.Output.DepGraphTypes = depGraphTypes
	cfg.Output.OutputFile = outputFile
}
