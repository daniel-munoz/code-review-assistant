package orchestrator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsInChangedLines(t *testing.T) {
	changed := map[string][]git.LineRange{"a.go": {{Start: 20, End: 22}}, "deleted_only.go": {}}
	fn := func(start, end int) *analyzer.Issue {
		return &analyzer.Issue{File: "a.go", Line: start, EndLine: end}
	}
	line := func(n int) *analyzer.Issue { return &analyzer.Issue{File: "a.go", Line: n} }

	tests := []struct {
		name  string
		issue *analyzer.Issue
		want  bool
	}{
		{"line in the change", line(21), true},
		{"line at the edge of the context", line(17), true},
		{"line just outside the context", line(16), false},
		{"line after, at the edge", line(25), true},
		{"line after, outside", line(26), false},
		{"function changed far below its first line", fn(1, 20), true},
		{"function that starts on the last changed line", fn(22, 40), true},
		{"function next to the change gets no context", fn(1, 19), false},
		{"function right after the change", fn(23, 40), false},
		{"file issue", &analyzer.Issue{File: "a.go"}, true},
		{"file issue, lines only deleted", &analyzer.Issue{File: "deleted_only.go"}, false},
		{"line issue, lines only deleted", &analyzer.Issue{File: "deleted_only.go", Line: 1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isInChangedLines(tt.issue, changed, 3))
		})
	}
}

// goFile returns a file with one magic number per function, on lines 4, 8 and
// 12, plus a seven-parameter function on lines 14-22.
func goFile(edits map[int]string) string {
	var b strings.Builder
	b.WriteString("package a\n\n")
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&b, "func f%d() int {\n\treturn %d\n}\n\n", i, 100+i)
	}
	b.WriteString("func Long(a, b, c, d, e, f, g int) {\n" + strings.Repeat("\t_ = a\n", 7) + "}\n")
	lines := strings.SplitAfter(b.String(), "\n")
	for n, s := range edits {
		lines[n-1] = s + "\n"
	}
	return strings.Join(lines, "")
}

func issueLines(r *analyzer.AnalysisResult) map[string][]int {
	out := map[string][]int{}
	for _, i := range r.Issues {
		if i.File != "" {
			out[i.Type] = append(out[i.Type], i.Line)
		}
	}
	return out
}

func newLinesRepo(t *testing.T) (dir, file string) {
	t.Helper()
	dir = newGoRepo(t)
	file = filepath.Join(dir, "a", "a.go")
	require.NoError(t, os.WriteFile(file, []byte(goFile(nil)), 0o644))
	gitT(t, dir, "commit", "-qam", "numbers")
	return dir, file
}

func TestRunDiff_ChangedLines(t *testing.T) {
	dir, file := newLinesRepo(t)
	require.NoError(t, os.WriteFile(file, []byte(goFile(map[int]string{8: "\treturn 999", 20: "\t_ = b"})), 0o644))
	diff := config.DiffConfig{Mode: "since", Ref: "HEAD", ChangedLines: true}

	run := runDiffJSON(t, dir, diff, nil)
	assert.Equal(t, map[string][]int{"magic_number": {8}, "too_many_parameters": {15}}, issueLines(run.result))
	lines := run.result.Scope.Lines
	require.NotNil(t, lines)
	assert.Equal(t, 0, lines.Context)
	assert.Equal(t, 2, lines.Issues)
	assert.Equal(t, 4, lines.TotalIssues)
	assert.Equal(t, map[string][]git.LineRange{file: {{Start: 8, End: 8}, {Start: 20, End: 20}}}, lines.Changed)

	diff.Context = 4
	run = runDiffJSON(t, dir, diff, nil)
	assert.ElementsMatch(t, []int{4, 8, 12}, issueLines(run.result)["magic_number"])

	diff.ChangedLines = false
	run = runDiffJSON(t, dir, diff, nil)
	assert.Nil(t, run.result.Scope.Lines)
	assert.Len(t, issueFiles(run.result), 4, "file-level mode is unchanged")
}

func TestRunDiff_ChangedLinesFollowsRename(t *testing.T) {
	dir, _ := newLinesRepo(t)
	gitT(t, dir, "mv", "a/a.go", "a/z.go")
	file := filepath.Join(dir, "a", "z.go")
	require.NoError(t, os.WriteFile(file, []byte(goFile(map[int]string{8: "\treturn 999"})), 0o644))
	gitT(t, dir, "add", "-A")

	run := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged", ChangedLines: true}, nil)
	assert.Equal(t, map[string][]int{"magic_number": {8}}, issueLines(run.result))
	assert.Equal(t, []string{file}, issueFiles(run.result))
}

func TestRunDiff_ChangedLinesKeepsProjectFindingsOutOfTheCount(t *testing.T) {
	dir, _ := newLinesRepo(t)
	touch(t, dir, "a/a.go")
	run := runDiffJSON(t, dir, config.DiffConfig{Mode: "since", Ref: "HEAD", ChangedLines: true}, func(c *config.Config) {
		c.Analysis.MinCommentRatio = 0.9
	})
	require.Len(t, run.result.Issues, 1)
	assert.Equal(t, "low_comment_ratio", run.result.Issues[0].Type)
	assert.Equal(t, 0, run.result.Scope.Lines.Issues)
	assert.Equal(t, 4, run.result.Scope.Lines.TotalIssues)
}

func TestRunDiff_ChangedLinesNothingToAnalyze(t *testing.T) {
	dir := newGoRepo(t)
	run := runDiffJSON(t, dir, config.DiffConfig{Mode: "staged", ChangedLines: true, Context: 3}, nil)
	require.NotNil(t, run.result.Scope.Lines)
	assert.Equal(t, 3, run.result.Scope.Lines.Context)
	assert.NotNil(t, run.result.Scope.Lines.Changed)
}

func TestRunDiff_PatchFile(t *testing.T) {
	dir, file := newLinesRepo(t)
	require.NoError(t, os.WriteFile(file, []byte(goFile(map[int]string{8: "\treturn 999"})), 0o644))
	cmd := exec.Command("git", "diff")
	cmd.Dir = dir
	out, err := cmd.Output()
	require.NoError(t, err)
	patch := filepath.Join(t.TempDir(), "p.diff")
	require.NoError(t, os.WriteFile(patch, out, 0o644))

	run := runDiffJSON(t, dir, config.DiffConfig{Mode: "diff-file", Ref: patch}, nil)
	assert.Equal(t, "diff-file", run.result.Scope.Mode)
	assert.Equal(t, patch, run.result.Scope.Ref)
	assert.Equal(t, []string{file}, run.result.Scope.Files)
	assert.Len(t, issueFiles(run.result), 4)

	run = runDiffJSON(t, dir, config.DiffConfig{Mode: "diff-file", Ref: patch, ChangedLines: true}, nil)
	assert.Equal(t, map[string][]int{"magic_number": {8}}, issueLines(run.result))
}

// Every function-level issue must carry EndLine: without it, --changed-lines
// treats the issue as a single line and misses edits in the function's body.
func TestFunctionIssuesHaveEndLine(t *testing.T) {
	functionTypes := map[string]bool{
		"long_function": true, "high_complexity": true, "too_many_parameters": true,
		"deep_nesting": true, "too_many_returns": true, "duplicate_error_handling": true,
		"low_maintainability": true,
	}
	for lang, target := range map[string]string{
		"go": "sample", "python": "python", "javascript": "javascript", "kotlin": "kotlin", "java": "java",
	} {
		t.Run(lang, func(t *testing.T) {
			for _, workers := range []int{1, 2} {
				cfg := config.Default()
				cfg.Language = lang
				cfg.Output.Format = "json"
				cfg.Output.OutputFile = filepath.Join(t.TempDir(), "r.json")
				cfg.Output.QuietMode = true
				cfg.Analysis.EnableCoverage = false
				cfg.Analysis.Workers = workers
				cfg.Analysis.LongFunctionThreshold = 2
				cfg.Analysis.ComplexityThreshold = 1
				cfg.Analysis.MaxParameters = 1
				cfg.Analysis.MaxNestingDepth = 1
				cfg.Analysis.MaxReturnStatements = 1
				cfg.Analysis.MinMaintainability = 100
				path := filepath.Join("..", "..", "testdata", target)
				orch, err := New(cfg, path)
				require.NoError(t, err)
				require.NoError(t, orch.Run(path))

				seen := map[string]bool{}
				for _, i := range orch.Result().Issues {
					if functionTypes[i.Type] || i.Type == constants.DuplicateCode {
						seen[i.Type] = true
						assert.GreaterOrEqual(t, i.EndLine, i.Line, "%s at %s:%d", i.Type, i.File, i.Line)
					} else {
						assert.Zero(t, i.EndLine, "%s is not about a function", i.Type)
					}
				}
				for _, typ := range []string{"long_function", "high_complexity", "too_many_parameters", "deep_nesting", "too_many_returns", "low_maintainability"} {
					assert.True(t, seen[typ], "fixture has no %s", typ)
				}
			}
		})
	}
}
