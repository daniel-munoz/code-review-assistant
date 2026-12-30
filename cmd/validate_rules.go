package cmd

import (
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/daniel-munoz/code-review-assistant/internal/astquery"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/daniel-munoz/code-review-assistant/internal/rules"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
	"github.com/spf13/cobra"
)

// validateRulesOptions holds the flags of the validate-rules command.
var validateRulesOptions struct {
	preset string
	tree   bool
}

var validateRulesCmd = &cobra.Command{
	Use:   "validate-rules [file]...",
	Short: "Check the custom rules, or try them on files",
	Long: `Check the custom rules in the config file and list them. A rule that can't be
used is an error, and the command exits with 3. The other settings in the file
are checked too, as analyze does.

With files, also run the enabled rules on them and print the matches. The file
patterns of a rule are relative to the current directory. Files that analyze
would skip are not skipped here.

With --tree, print the syntax tree of the files instead, to see which node types
and fields a query can use. This doesn't read the config file.

Example usage:
  code-review-assistant validate-rules
  code-review-assistant validate-rules src/app.py
  code-review-assistant validate-rules --tree src/app.py`,
	Args: func(_ *cobra.Command, files []string) error {
		if validateRulesOptions.tree && len(files) == 0 {
			return problem.New(problem.BadArguments, "--tree needs a file", "name one, as in validate-rules --tree src/app.py")
		}
		return nil
	},
	RunE: runValidateRules,
}

func init() {
	rootCmd.AddCommand(validateRulesCmd)
	opts, flags := &validateRulesOptions, validateRulesCmd.Flags()
	flags.StringVar(&opts.preset, "preset", "", "analysis preset: strict, standard, relaxed, or path to a preset YAML file")
	flags.BoolVar(&opts.tree, "tree", false, "print the syntax tree of the files")
	completeFlag(validateRulesCmd, "preset", completePreset)
}

func runValidateRules(cmd *cobra.Command, files []string) error {
	if validateRulesOptions.tree {
		return printTrees(cmd.OutOrStdout(), files)
	}

	loaded, err := loadConfig(cmd, validateRulesOptions.preset)
	if err != nil {
		return err
	}
	err = listRules(cmd.OutOrStdout(), loaded)
	if err == nil && len(files) > 0 {
		err = tryRules(cmd.OutOrStdout(), loaded.Config.CustomRules, files)
	}
	return err
}

// listRules prints a line for each custom rule.
func listRules(w io.Writer, loaded *config.Loaded) error {
	custom := loaded.Config.CustomRules
	count := len(custom.Regex) + len(custom.AST)
	switch {
	case loaded.File == "":
		_, err := fmt.Fprintln(w, "No config file found, so there are no custom rules")
		return err
	case count == 0:
		_, err := fmt.Fprintf(w, "%s has no custom rules\n", loaded.File)
		return err
	}

	fmt.Fprintf(w, "%s: %d custom rule(s) are valid\n", loaded.File, count)
	table := tabwriter.NewWriter(w, 0, 0, columnGap, ' ', 0)
	for _, rule := range custom.Regex {
		listRule(table, rule.IsEnabled(), rule.Name, "regex", rule.Severity)
	}
	for _, rule := range custom.AST {
		listRule(table, rule.IsEnabled(), rule.Name, "ast", rule.Severity, rule.Language)
	}
	return table.Flush()
}

// columnGap is how many spaces separate the columns of the list.
const columnGap = 2

func listRule(w io.Writer, enabled bool, name string, details ...string) {
	fmt.Fprintf(w, "  %s", name)
	for _, detail := range details {
		fmt.Fprintf(w, "\t%s", detail)
	}
	if !enabled {
		fmt.Fprint(w, "\t(disabled)")
	}
	fmt.Fprintln(w)
}

// tryRules runs the enabled rules on files and prints the matches.
func tryRules(w io.Writer, custom config.CustomRulesConfig, files []string) error {
	fmt.Fprintln(w)
	matches := 0
	for _, path := range files {
		languageName, _, err := readSource(path)
		if err != nil {
			return err
		}
		runner, err := rules.NewRunner(nil, custom, languageName, ".")
		if err != nil {
			return err
		}
		if runner == nil {
			continue // no rule for this language
		}
		for _, issue := range runner.RunDetectors(nil, &parser.FileMetrics{FilePath: path}) {
			fmt.Fprintf(w, "%s:%d: %s: %s (%s)\n", path, issue.Line, issue.Severity, issue.Message, issue.Type)
			matches++
		}
	}
	_, err := fmt.Fprintf(w, "%d match(es) in %d file(s)\n", matches, len(files))
	return err
}

func printTrees(w io.Writer, files []string) error {
	for _, path := range files {
		if err := printTree(w, path); err != nil {
			return err
		}
	}
	return nil
}

func printTree(w io.Writer, path string) error {
	languageName, content, err := readSource(path)
	if err != nil {
		return err
	}
	file, err := astquery.Parse(languageName, path, content)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.WriteTree(w)
}

// readSource returns the language of a file, by its extension, and its content.
func readSource(path string) (languageName string, content []byte, err error) {
	for _, lang := range language.All() {
		if parser.HasMatchingExtension(path, lang.Extensions()) {
			content, err = source.ReadFile(path)
			if err != nil {
				err = problem.Unreadable(problem.CantRead, path, path, "check the path", err)
			}
			return lang.Name(), content, err
		}
	}
	return "", nil, problem.New(problem.UnsupportedFile, path+": not a file of a supported language", "use a file that ends with "+problem.Or(supportedExtensions()))
}

func supportedExtensions() []string {
	var extensions []string
	for _, lang := range language.All() {
		extensions = append(extensions, lang.Extensions()...)
	}
	slices.Sort(extensions)
	return extensions
}
