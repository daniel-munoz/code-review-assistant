package cmd

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// printError prints why a command failed.
func printError(w io.Writer, err error) {
	var found *ExitError
	switch {
	case err == nil:
	case errors.As(err, &found): // The analysis worked
		fmt.Fprintf(w, "Error: %v\n", err)
	default:
		problem.Print(w, err)
	}
}

// usageErrors are the errors that cobra and pflag return for a wrong command
// line. They have no types, so their text has to do.
var usageErrors = []struct {
	pattern *regexp.Regexp
	explain func(cmd *cobra.Command, groups []string) *problem.Error
}{
	{regexp.MustCompile(`^unknown command "(.*?)" for "`), unknownCommand},
	{regexp.MustCompile(`^unknown flag: --(.*)$`), unknownFlag},
	{regexp.MustCompile(`^unknown shorthand flag: '(.*)' in -`), unknownShortFlag},
	{regexp.MustCompile(`^bad flag syntax: (.*)$`), badFlagSyntax},
	{regexp.MustCompile(`^flag needs an argument: (?:'(.)' in )?(-.*)$`), missingValue},
	{regexp.MustCompile(`^invalid argument (".*") for "(?:-., )?--([\w-]+)" flag: `), badFlagValue},
	{regexp.MustCompile(`^(?:accepts|requires) (at most|at least|between)? ?(\d+)(?: and (\d+))? arg\(s\),(?: only)? received (\d+)$`), wrongCount},
	{regexp.MustCompile(`^if any flags in the group \[.*\] are set none of the others can be; \[(.*)\] were all set$`), exclusiveFlags},
}

// explainUsage turns an error about the command line into a problem with a fix.
// It returns other errors as they are.
func explainUsage(cmd *cobra.Command, err error) error {
	if err == nil {
		return nil
	}
	for _, known := range usageErrors {
		if match := known.pattern.FindStringSubmatch(err.Error()); match != nil {
			return known.explain(cmd, match[1:]).Because(err)
		}
	}
	return err
}

func seeHelp(cmd *cobra.Command, what string) string {
	return fmt.Sprintf("run %s --help to see %s", cmd.CommandPath(), what)
}

// nameOf returns the name of a command as the user types it after the binary.
func nameOf(cmd *cobra.Command) string {
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

func unknownCommand(cmd *cobra.Command, groups []string) *problem.Error {
	if !cmd.HasAvailableSubCommands() {
		return problem.New(problem.BadArguments, nameOf(cmd)+" takes no arguments", seeHelp(cmd, "what it does"))
	}
	var names []string
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() {
			names = append(names, sub.Name())
		}
	}
	return problem.New(problem.UnknownName, fmt.Sprintf("unknown command %q%s", groups[0], problem.DidYouMean(groups[0], names)), seeHelp(cmd, "every command"))
}

func unknownFlag(cmd *cobra.Command, groups []string) *problem.Error {
	var names []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if !f.Hidden {
			names = append(names, f.Name)
		}
	})
	hint := ""
	if name := problem.Closest(groups[0], names); name != "" {
		hint = fmt.Sprintf(" (did you mean --%s?)", name)
	}
	return problem.New(problem.UnknownName, "unknown flag --"+groups[0]+hint, seeHelp(cmd, "every flag"))
}

func unknownShortFlag(cmd *cobra.Command, groups []string) *problem.Error {
	return problem.New(problem.UnknownName, "unknown flag -"+groups[0], seeHelp(cmd, "every flag"))
}

func badFlagSyntax(cmd *cobra.Command, groups []string) *problem.Error {
	return problem.New(problem.UnknownName, groups[0]+" is not a flag", seeHelp(cmd, "every flag"))
}

func missingValue(_ *cobra.Command, groups []string) *problem.Error {
	flag := groups[1]
	if groups[0] != "" {
		flag = "-" + groups[0]
	}
	return problem.New(problem.BadValue, flag+" needs a value", "write it after the flag: "+flag+" <value>")
}

// valuesOf says what a flag of each type takes.
var valuesOf = map[string]string{
	"int":      "a whole number",
	"float64":  "a number, such as 80 or 72.5",
	"bool":     "true or false",
	"duration": "a duration, such as 500ms or 2s",
}

func badFlagValue(cmd *cobra.Command, groups []string) *problem.Error {
	want := "a valid value"
	if flag := cmd.Flags().Lookup(groups[1]); flag != nil && valuesOf[flag.Value.Type()] != "" {
		want = valuesOf[flag.Value.Type()]
	}
	return problem.New(problem.BadValue, fmt.Sprintf("invalid --%s value %s", groups[1], groups[0]), "use "+want)
}

func wrongCount(cmd *cobra.Command, groups []string) *problem.Error {
	bound, count, upper, got := groups[0], groups[1], groups[2], groups[3]
	noun := "arguments"
	if count == "1" && upper == "" {
		noun = "argument"
	}
	want := count
	if upper != "" {
		want += " and " + upper
	}
	if bound != "" {
		want = bound + " " + want
	}
	return problem.New(problem.BadArguments, fmt.Sprintf("%s takes %s %s, got %s", nameOf(cmd), want, noun, got), seeHelp(cmd, "how to use it"))
}

func exclusiveFlags(_ *cobra.Command, groups []string) *problem.Error {
	names := strings.Fields(groups[0])
	for i, name := range names {
		names[i] = "--" + name
	}
	last := len(names) - 1
	fix := "leave one of them out"
	if last > 1 {
		fix = "leave out all but one of them"
	}
	return problem.New(problem.FlagConflict, strings.Join(names[:last], ", ")+" and "+names[last]+" can't be used together", fix)
}

// needs is the problem of a flag that only works with another.
func needs(flag, other string) *problem.Error {
	return problem.New(problem.FlagConflict, flag+" needs "+other, fmt.Sprintf("add %s, or leave %s out", other, flag))
}

// outOfRange is the problem of a number that a flag doesn't take. rule says
// which it does.
func outOfRange(flag, rule, want string) *problem.Error {
	return problem.New(problem.BadValue, flag+" "+rule, "use "+want)
}
