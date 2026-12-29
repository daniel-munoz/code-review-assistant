package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Code for the rules in examples/ast-rules.yaml. A "want" comment names the
// rule that should report its line, and the other lines are near misses.
var astExamples = map[string]struct{ manifest, file, code string }{
	"go": {"go.mod", "a.go", `package a

func f() {
	_ = g()        // want go_ignored_result
	_, x := g()
	_, x = g()
	log.panic("no")
	// panic("no")
	for range x {
		defer g()  // want go_defer_in_loop
		func() { defer g() }()
	}
	panic("yes")   // want go_panic
}
`},
	"python": {"requirements.txt", "a.py", `
def f(a, b=None, c=()):
    try:
        g()
    except ValueError:
        pass
    except:                          # want py_bare_except
        pass
    return a is None or a == "None"

def g(a, b=[]):                      # want py_mutable_default
    return a == None                 # want py_compare_with_none
`},
	"javascript": {"package.json", "a.tsx", `
const x = y as string
const z = y as any                    // want ts_any
const any = "any"
code.eval("x")
eval("x")                             // want js_eval
const a = <p className="dangerouslySetInnerHTML" />
const b = <p dangerouslySetInnerHTML={x} />  // want react_inner_html
`},
	"kotlin": {"build.gradle.kts", "a.kt", `
fun f(x: Any) {
    try { g() } catch (e: IOException) { }
    try { g() } catch (e: Exception) { }  // want kt_broad_catch
    val a = x as? String
    val b = x as String                   // want kt_unsafe_cast
}
`},
	"java": {"pom.xml", "A.java", `
class A {
    boolean f(String s, int n) {
        try { g(); } catch (IOException e) { }
        try { g(); } catch (Exception e) { }  // want java_broad_catch
        if (s.equals("a") || n == 1) return true;
        return s == "a";                      // want java_string_identity
    }
}
`},
}

func TestASTRulesCLI_Examples(t *testing.T) {
	want := regexp.MustCompile(`want (\w+)`)
	tried := 0
	for name, example := range astExamples {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, example.manifest), nil, 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(dir, example.file), []byte(example.code), 0o644))

			var expected []string
			for i, line := range strings.Split(example.code, "\n") {
				if m := want.FindStringSubmatch(line); m != nil {
					expected = append(expected, fmt.Sprintf("%d %s", i+1, m[1]))
				}
			}
			tried += len(expected)
			assert.ElementsMatch(t, expected, exampleRuleIssues(t, dir))
		})
	}

	rules, err := os.ReadFile("examples/ast-rules.yaml")
	require.NoError(t, err)
	assert.Equal(t, strings.Count(string(rules), "- name:"), tried, "every example rule needs a line that it reports")
}

// exampleRules returns the path of the example rules, for any directory.
func exampleRules(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("examples/ast-rules.yaml")
	require.NoError(t, err)
	return path
}

// exampleRuleIssues analyzes dir with the example rules and returns the line
// and type of what they report.
func exampleRuleIssues(t *testing.T, dir string) []string {
	t.Helper()
	res := runCRA(t, dir, "--quick", "--quiet", "--format=json", "--config", exampleRules(t))
	require.Equal(t, 0, res.exitCode, res.stderr)
	var doc struct {
		Result struct {
			Issues []struct {
				Type string
				Line int
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &doc))
	var issues []string
	for _, issue := range doc.Result.Issues {
		if regexp.MustCompile(`^(go|py|js|ts|react|kt|java)_`).MatchString(issue.Type) {
			issues = append(issues, fmt.Sprintf("%d %s", issue.Line, issue.Type))
		}
	}
	return issues
}

func TestASTRulesCLI_FailOnAndSARIF(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "requirements.txt"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.py"), []byte("def f(a=[]):\n    return a\n"), 0o644))
	res := runCRA(t, dir, "--quick", "--quiet", "--format=sarif", "--fail-on=error", "--config", exampleRules(t))
	assert.Equal(t, 2, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, `"ruleId": "py-mutable-default"`)
	assert.Contains(t, res.stdout, "All calls of f share the default value of a")
}
