package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/cobra"
)

// logOptions holds the flags of the debug log, and when it started.
var logOptions struct {
	logging.Options
	started time.Time
}

// addLogFlags registers the log flags for a command and those below it, and
// starts the log before they run.
func addLogFlags(cmd *cobra.Command) {
	flags := cmd.PersistentFlags()
	flags.StringVar(&logOptions.Level, "log-level", "debug", "log what happens and how long it takes: error, warn, info, debug, trace (default: no log, or debug with --log-file)")
	flags.StringVar(&logOptions.File, "log-file", "", "write the log to this file, which is replaced (default: stderr)")
	flags.StringVar(&logOptions.Format, "log-format", "text", "format of the log: text, json")
	flags.Lookup("log-level").DefValue = "" // The help would show it as if there was a log
	completeFlag(cmd, "log-level", completeValues(logging.Levels...))
	completeFlag(cmd, "log-format", completeValues(logging.Formats...))
	cmd.PersistentPreRunE = startLog
}

// startLog starts the log if a flag asks for it.
func startLog(cmd *cobra.Command, _ []string) error {
	wanted := cmd.Flags().Changed("log-level") || cmd.Flags().Changed("log-file")
	if err := validateLogFlags(cmd); err != nil || !wanted {
		return err
	}
	log, err := logging.Open(logOptions.Options)
	if err != nil {
		return err
	}
	logging.SetDefault(log)
	logOptions.started = time.Now()
	log.Info("cra", "started", "version", rootCmd.Version, "command", cmd.CommandPath(), "args", os.Args[1:], "go", runtime.Version(), "os", runtime.GOOS, "arch", runtime.GOARCH)
	return nil
}

// validateLogFlags checks what logging.Open can't: how the flags go together.
func validateLogFlags(cmd *cobra.Command) error {
	level, file := cmd.Flags().Changed("log-level"), cmd.Flags().Changed("log-file")
	output := cmd.Flags().Lookup("output-file")
	var err error
	switch {
	case !level && !file && cmd.Flags().Changed("log-format"):
		err = problem.New(problem.FlagConflict, "--log-format needs --log-level or --log-file", "add --log-file with a path, or leave --log-format out")
	case file && logOptions.File == "":
		err = problem.New(problem.BadValue, "--log-file needs a path", "give one, such as --log-file cra.log")
	case file && output != nil && samePath(output.Value.String(), logOptions.File):
		err = problem.New(problem.FlagConflict, "--log-file and --output-file are the same file", "choose another path for one of them")
	}
	return err
}

func samePath(a, b string) bool { return a != "" && filepath.Clean(a) == filepath.Clean(b) }

// finishLog logs how the command ended, if there is a log, and closes it.
func finishLog(err error) {
	log := logging.Default()
	if log == nil {
		return
	}
	var found *ExitError
	if err != nil && !errors.As(err, &found) {
		logProblems(log, err)
	}
	log.Info("cra", "finished", "duration", time.Since(logOptions.started), "exit_code", ExitCode(err))
	logging.SetDefault(nil)
	if err := log.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: the log is incomplete: %v\n", err)
	}
}

// logProblems logs what was printed about an error, with its cause, which wasn't.
func logProblems(log *logging.Logger, err error) {
	for _, p := range problem.All(err) {
		var attrs []any
		if p.Code != "" {
			attrs = append(attrs, "code", string(p.Code))
		}
		if p.Cause != nil {
			attrs = append(attrs, "cause", p.Cause.Error())
		}
		log.Error("cra", p.Message, attrs...)
	}
}
