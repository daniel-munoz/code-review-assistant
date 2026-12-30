package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// longGo returns a Go function that is too long, and too complex with at least
// 11 branches.
func longGo(name string, branches int) string {
	return "func " + name + "(a int) {\n" + strings.Repeat("\tif a > 1 {\n\t\tprintln(a)\n\t}\n", branches) +
		strings.Repeat("\tprintln(a)\n", 70-3*branches) + "}\n"
}

const goHints = `
func Connect(host string, port int, user string, a, b, c int) { println(host, port, user, a, b, c) }

func Close(user, host string, port int) { println(user, host, port) }

func Nested(list []int) {
	for _, x := range list {
		if x > 1 {
			for x > 2 {
				if x > 3 {
					for x > 4 {
						println(x)
					}
				}
			}
		}
	}
}

func Fine(a int) { println(a) }
`

const pythonHints = `def connect(host: string, port: int, user: string, a, b, c):
    return host


def close(host: string, port: int, user: string):
    return host


def long(items):
    total = 0
` + "%s    return total\n"

type suggestionsDoc struct {
	Result struct {
		Issues []struct {
			Type        string `json:"type"`
			Severity    string `json:"severity"`
			File        string `json:"file"`
			Line        int    `json:"line"`
			Function    string `json:"function"`
			Message     string `json:"message"`
			Suggestions []struct {
				Type    string `json:"type"`
				Related []struct {
					Function string `json:"function"`
				} `json:"related"`
			} `json:"suggestions"`
		} `json:"issues"`
	} `json:"result"`
}

// hints returns the types of the suggestions, by the function and type of the
// issue.
func (d suggestionsDoc) hints() map[string]string {
	found := map[string]string{}
	for _, issue := range d.Result.Issues {
		for _, s := range issue.Suggestions {
			key := issue.Function + " " + issue.Type
			found[key] = strings.TrimSpace(found[key] + " " + s.Type)
		}
	}
	return found
}

func suggestionsJSON(t *testing.T, dir string, args ...string) suggestionsDoc {
	t.Helper()
	res := runCRA(t, dir, append([]string{"--enable-coverage=false", "-f", "json"}, args...)...)
	require.Zero(t, res.exitCode, res.stderr)
	var doc suggestionsDoc
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	return doc
}

func suggestionsRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module example.com/sample\n")
	write(t, dir, "a.go", "package sample\n\n"+longGo("Both", 12)+"\n"+longGo("Long", 1)+goHints)
	return dir
}

var goSuggestions = map[string]string{
	"Both high_complexity":        "extract_method",
	"Long long_function":          "extract_method",
	"Connect too_many_parameters": "introduce_parameter_object",
	"Nested deep_nesting":         "guard_clauses",
}

func TestSuggestionsCLI_IsOptIn(t *testing.T) {
	dir := suggestionsRepo(t)
	without := suggestionsJSON(t, dir)
	assert.Empty(t, without.hints())

	with := suggestionsJSON(t, dir, "--suggestions")
	assert.Equal(t, goSuggestions, with.hints(), "a function that is both long and complex gets it once")
	assert.Contains(t, issueList(with), "Both long_function")

	write(t, dir, "config.yaml", "analysis:\n  suggestions: true\n")
	assert.Equal(t, goSuggestions, suggestionsJSON(t, dir, "--config=config.yaml").hints())
	assert.Empty(t, suggestionsJSON(t, dir, "--config=config.yaml", "--suggestions=false").hints(), "the flag wins")

	assert.ElementsMatch(t, issueList(without), issueList(with), "the issues are the same")
	for _, args := range [][]string{{"--fail-on=warning"}, {"--fail-on=error"}} {
		assert.Equal(t, runCRA(t, dir, args...).exitCode, runCRA(t, dir, append(args, "--suggestions")...).exitCode, args)
	}
}

func issueList(d suggestionsDoc) []string {
	var issues []string
	for _, i := range d.Result.Issues {
		issues = append(issues, strings.TrimSpace(fmt.Sprintf("%s %s", i.Function, i.Type)))
	}
	return issues
}

func TestSuggestionsCLI_EveryFormat(t *testing.T) {
	dir := suggestionsRepo(t)
	for _, format := range []string{"console", "markdown", "html", "json", "sarif"} {
		out := runCRA(t, dir, "--enable-coverage=false", "--suggestions", "-f", format).stdout
		for _, name := range []string{"Extract Method", "Introduce Parameter Object", "Replace Nested Conditional with Guard Clauses"} {
			assert.Contains(t, out, name, format)
		}
	}
	res := runCRA(t, dir, "--suggestions", "--dep-graph-format", "dot")
	assert.Zero(t, res.exitCode, res.stderr)
}

// The hints follow the limits of the run, not the default ones.
func TestSuggestionsCLI_Thresholds(t *testing.T) {
	dir := suggestionsRepo(t)
	hints := suggestionsJSON(t, dir, "--suggestions", "--long-function-threshold=20", "--complexity-threshold=20").hints()
	assert.Equal(t, "split_function", hints["Long long_function"])
	assert.Equal(t, "split_function", hints["Both long_function"])
}

func TestSuggestionsCLI_Diff(t *testing.T) {
	dir := suggestionsRepo(t)
	write(t, dir, "b.go", "package sample\n\nfunc Dial(user, host string, port, d, e, f int) { println(user, host, port, d, e, f) }\n")
	gitCLI(t, dir, "init", "-q")
	gitCLI(t, dir, "add", "-A")
	gitCLI(t, dir, "commit", "-q", "-m", "first")

	appendTo(t, filepath.Join(dir, "b.go"), "// edit\n")
	assert.Empty(t, suggestionsJSON(t, dir, "--suggestions", "--since=HEAD").hints(), "the other functions are in files that didn't change")
	assert.Contains(t, suggestionsJSON(t, dir, "--suggestions").hints(), "Dial too_many_parameters")

	appendTo(t, filepath.Join(dir, "a.go"), "// edit\n")
	hints := suggestionsJSON(t, dir, "--suggestions", "--since=HEAD").hints()
	assert.Contains(t, hints, "Dial too_many_parameters")
	assert.Contains(t, hints, "Both high_complexity")

	// The hint has to be about the staged content, which has other line numbers
	content, err := os.ReadFile(filepath.Join(dir, "a.go"))
	require.NoError(t, err)
	write(t, dir, "a.go", strings.Replace(string(content), "\n", "\n\n\n\n", 1))
	gitCLI(t, dir, "add", "-A")
	write(t, dir, "a.go", "package sample\n")
	assert.Contains(t, suggestionsJSON(t, dir, "--suggestions", "--staged").hints(), "Both high_complexity")
}

func TestSuggestionsCLI_SeveralLanguages(t *testing.T) {
	dir := suggestionsRepo(t)
	write(t, dir, "pyproject.toml", "[project]\nname = \"a\"\n")
	write(t, dir, "a.py", fmt.Sprintf(pythonHints, strings.Repeat("    for x in items:\n        total += x\n", 30)))
	want := map[string]string{"connect too_many_parameters": "introduce_parameter_object", "long high_complexity": "extract_method"}
	for name, hint := range goSuggestions {
		want[name] = hint
	}
	// The Python function is so long that two new ones are fine too
	for _, args := range [][]string{{"--language=all"}, {"--language=all", "--project=all"}} {
		doc := suggestionsJSON(t, dir, append(args, "--suggestions")...)
		hints := doc.hints()
		if hints["long high_complexity"] == "split_function" {
			hints["long high_complexity"] = "extract_method"
		}
		assert.Equal(t, want, hints, args)
		for _, issue := range doc.Result.Issues {
			for _, s := range issue.Suggestions {
				for _, r := range s.Related {
					assert.Equal(t, map[string]string{"connect": "close", "Connect": "Close"}[issue.Function], r.Function, "a function in the same language")
				}
			}
		}
	}
}

// Each project's functions have to fit its own limits.
func TestSuggestionsCLI_LimitsOfAProject(t *testing.T) {
	dir := t.TempDir()
	for _, project := range []string{"one", "two"} {
		write(t, dir, project+"/go.mod", "module example.com/"+project+"\n")
		write(t, dir, project+"/a.go", "package sample\n\n"+longGo("In_"+project, 1))
	}
	write(t, dir, "config.yaml", "projects:\n  - path: one\n  - path: two\n    analysis:\n      long_function_threshold: 25\n")
	assert.Equal(t, map[string]string{"In_one long_function": "extract_method", "In_two long_function": "split_function"},
		suggestionsJSON(t, dir, "--project=all", "--suggestions").hints())
}

func TestSuggestionsCLI_Watch(t *testing.T) {
	skipWithoutInterrupt(t)
	dir := suggestionsRepo(t)
	report := filepath.Join(t.TempDir(), "report.json")
	p := startWatch(t, dir, "--suggestions", "--format=json", "--output-file="+report)
	p.waitForRuns(t, 1)
	read := func() map[string]string {
		data, err := os.ReadFile(report)
		require.NoError(t, err)
		var doc suggestionsDoc
		require.NoError(t, json.Unmarshal(data, &doc))
		return doc.hints()
	}
	assert.Equal(t, goSuggestions, read())

	write(t, dir, "b.go", "package sample\n\n"+longGo("Added", 12))
	p.waitForRuns(t, 2)
	assert.Equal(t, "extract_method", read()["Added high_complexity"])
	assert.Equal(t, "extract_method", read()["Both high_complexity"], "in a file that didn't change")
	p.interrupt(t)
}

func TestSuggestionsCLI_NoHintIfNothingFits(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module example.com/sample\n")
	write(t, dir, "a.go", "package sample\n\nfunc F(x int) int {\n\tswitch x {\n"+
		strings.Repeat("\tcase x + 1:\n\t\treturn x\n", 30)+"\t}\n\treturn 0\n}\n")
	doc := suggestionsJSON(t, dir, "--suggestions")
	assert.Contains(t, issueList(doc), "F high_complexity")
	assert.Empty(t, doc.hints())
}

// The cases stay where they are, so a function without the other lines is
// shorter and not less complex.
func TestSuggestionsCLI_HintThatOnlyHelpsWithTheLength(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module example.com/sample\n")
	write(t, dir, "a.go", "package sample\n\nfunc F(x int) int {\n\tswitch x {\n"+
		strings.Repeat("\tcase x + 1:\n\t\treturn x\n", 12)+"\t}\n"+strings.Repeat("\tprintln(x)\n", 30)+"\treturn 0\n}\n")
	doc := suggestionsJSON(t, dir, "--suggestions")
	assert.Contains(t, issueList(doc), "F high_complexity")
	assert.Equal(t, map[string]string{"F long_function": "extract_method"}, doc.hints())
}
