package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/logging"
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
		var badFile *fs.PathError
		cmd.SilenceUsage = errors.As(err, &badFile) // The flags are right then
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
		err = errors.New("--log-format needs --log-level or --log-file")
	case file && logOptions.File == "":
		err = errors.New("--log-file needs a path")
	case file && output != nil && samePath(output.Value.String(), logOptions.File):
		err = errors.New("--log-file and --output-file are the same file")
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
		// Cobra has printed the error, so only a file needs it
		fmt.Fprintf(log.Copy(io.Discard, "cra"), "Error: %v", err)
	}
	log.Info("cra", "finished", "duration", time.Since(logOptions.started), "exit_code", ExitCode(err))
	logging.SetDefault(nil)
	if err := log.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: the log is incomplete: %v\n", err)
	}
}
