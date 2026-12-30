package cmd

import (
	"errors"
	"os"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/orchestrator"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/review"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// reviewCoverage is the --enable-coverage flag of review, which is off unless
// given: a review analyzes the project again after every fix.
var reviewCoverage bool

var reviewCmd = &cobra.Command{
	Use:   "review [path]",
	Short: "Step through the issues, to fix, skip or ignore each one",
	Long: `Analyze a codebase and show its issues one at a time, with their code.

Keys:
  f  open the file at that line in your git editor, and analyze again after that
  s  go to the next issue
  i  ignore this issue from now on
  I  ignore every issue of this type in the project
  g  go to an issue by its number
  q  stop (or Ctrl+C)

Ignored issues are saved in .cra-ignore, at the root of the git repository.
Commit it to share it. analyze leaves these issues out as well; to see one
again, delete its entry.

Example usage:
  code-review-assistant review
  code-review-assistant review . --branch=main
  code-review-assistant review . --since=HEAD --changed-lines
  code-review-assistant review . --language all`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeDir,
	RunE:              runReview,
}

func init() {
	rootCmd.AddCommand(reviewCmd)

	addScopeFlags(reviewCmd)
	flags := reviewCmd.Flags()
	flags.StringVar(&presetFlag, "preset", "", "analysis preset: strict, standard, relaxed, or path to a preset YAML file")
	flags.StringVar(&sinceRef, "since", "", "review only files changed since <ref> (commits and uncommitted edits)")
	flags.StringVar(&branchRef, "branch", "", "review only files changed since the merge-base with <base>")
	flags.BoolVar(&changedLines, "changed-lines", false, "with --since or --branch: only issues in changed code, not in whole changed files")
	flags.IntVar(&diffContext, "diff-context", constants.DefaultDiffContext, "with --changed-lines: lines around a change that count as changed")
	flags.BoolVar(&reviewCoverage, "enable-coverage", false, "run the tests for coverage issues too, again after every fix")
	reviewCmd.MarkFlagsMutuallyExclusive("since", "branch")

	completeFlag(reviewCmd, "language", completeValues(config.Options("language")...))
	completeFlag(reviewCmd, "project", completeProject)
	completeFlag(reviewCmd, "preset", completePreset)
	for _, name := range []string{"since", "branch", "diff-context"} {
		completeFlag(reviewCmd, name, cobra.NoFileCompletions)
	}
}

func runReview(cmd *cobra.Command, args []string) error {
	target := getTargetPath(args)
	if err := errors.Join(validatePath(target), validateDiffFlags(cmd)); err != nil {
		return err
	}
	if logging.Default().OnStderr() {
		return problem.New(problem.FlagConflict, "review draws on the terminal, so logging needs --log-file", "add --log-file with a path")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return problem.New(problem.NoTerminal, "review needs a terminal", "run it in one, without a pipe, or use analyze for a report")
	}

	cfg, err := loadAndMergeConfig(cmd)
	if err != nil {
		return err
	}
	cfg.Analysis.EnableCoverage = reviewCoverage
	cfg.Analysis.Diff.WithCoverage = reviewCoverage
	cfg.Analysis.IncludeAuthors = false // A review shows issues only
	cfg.Storage.Enabled, cfg.Comparison.Enabled = false, false
	cfg.Output = config.OutputConfig{Format: "console"} // The settings of the file are for analyze

	analyze, err := reviewAnalysis(cfg, target)
	if err != nil {
		return err
	}
	keys := review.NewTerminal(os.Stdin)
	defer keys.Close()
	return review.New(analyze, keys, os.Stdout).Run()
}

// reviewAnalysis returns a function that analyzes the project as it is now. After
// the first time it only analyzes files that changed, and prints no notes.
func reviewAnalysis(cfg *config.Config, target string) (func() (*review.Analysis, error), error) {
	orch, err := orchestrator.NewForWatch(cfg, target)
	if err != nil {
		return nil, err
	}
	return func() (*review.Analysis, error) {
		result, err := orch.Analyze(target)
		orch.Silence()
		if err != nil {
			return nil, err
		}
		return &review.Analysis{
			Result: result, Ignore: orch.IgnoreList(), Origin: orch.Origin(target), ParseErrors: orch.ParseErrors(),
		}, nil
	}, nil
}
