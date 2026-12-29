package logging

import (
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Command logs a command that CRA runs. Call it before the command starts, and
// the function that it returns with the result.
func Command(component string, cmd *exec.Cmd) (done func(error)) {
	log := Default()
	if !log.Enabled(slog.LevelDebug) {
		return func(error) {}
	}
	start := time.Now()
	return func(err error) {
		attrs := []any{"command", commandLine(cmd.Args), "dir", cmd.Dir, "duration", time.Since(start)}
		if err != nil {
			attrs = append(attrs, "error", err.Error())
		}
		log.Debug(component, "ran", attrs...)
	}
}

// commandLine joins the arguments, with quotes where they are needed to tell
// them apart.
func commandLine(args []string) string {
	words := make([]string, len(args))
	for i, arg := range args {
		if words[i] = arg; arg == "" || strings.ContainsAny(arg, " \t\n\"'") {
			words[i] = strconv.Quote(arg)
		}
	}
	return strings.Join(words, " ")
}
