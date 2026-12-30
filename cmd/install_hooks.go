package cmd

import (
	"fmt"

	"github.com/daniel-munoz/code-review-assistant/internal/hooks"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/cobra"
)

var (
	// Flags for install-hooks command
	hookNames  []string
	hookFailOn string
	hookForce  bool
)

// installHooksCmd represents the install-hooks command
var installHooksCmd = &cobra.Command{
	Use:   "install-hooks [path]",
	Short: "Install git hooks that check code before each commit and push",
	Long: `Install git hooks that run the analysis on what you commit and push.

The pre-commit hook checks the staged files. The pre-push hook checks the files
changed since the remote's version of the branch. Both include circular
dependencies, show warnings and errors, and block on errors.

The hooks analyze [path] (default: the current directory) and are written to the
repository's hooks directory, following core.hooksPath. Skip them once with
git commit --no-verify or git push --no-verify.

Example usage:
  code-review-assistant install-hooks                      # Both hooks
  code-review-assistant install-hooks --hook=pre-commit    # Only one
  code-review-assistant install-hooks --fail-on=warning    # Block on warnings too
  code-review-assistant install-hooks ./backend            # Analyze a subdirectory
  code-review-assistant install-hooks --force              # Overwrite existing hooks`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeDir,
	RunE:              runInstallHooks,
}

func init() {
	rootCmd.AddCommand(installHooksCmd)

	installHooksCmd.Flags().StringSliceVar(&hookNames, "hook", hooks.Names, "hooks to install: pre-commit, pre-push")
	installHooksCmd.Flags().StringVar(&hookFailOn, "fail-on", "error", "what blocks a commit or push: error, warning (and errors) or none")
	installHooksCmd.Flags().BoolVar(&hookForce, "force", false, "overwrite existing hooks, and allow a core.hooksPath outside the repository")

	completeFlag(installHooksCmd, "hook", completeValues(hooks.Names...))
	completeFlag(installHooksCmd, "fail-on", completeValues(failOnValues...))
}

func runInstallHooks(cmd *cobra.Command, args []string) error {
	opts := hooks.Options{Path: getTargetPath(args), Hooks: hookNames, FailOn: hookFailOn, Force: hookForce}
	if err := validateHookOptions(opts); err != nil {
		return err
	}

	installed, err := hooks.Install(opts)
	if err != nil {
		return err
	}
	for _, hook := range installed {
		fmt.Fprintf(cmd.OutOrStdout(), "Installed %s\n", hook)
	}
	return nil
}

func validateHookOptions(opts hooks.Options) error {
	if err := validatePath(opts.Path); err != nil {
		return err
	}
	if opts.FailOn == "" {
		return problem.New(problem.BadValue, "--fail-on requires a value", "use error, warning or none")
	}
	return validateFailOn(opts.FailOn)
}
