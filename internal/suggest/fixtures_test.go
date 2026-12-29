package suggest

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/golang"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/java"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/javascript"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/kotlin"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/python"
)

// This package measures functions in its own way, so that it can tell what is
// left after a change. The numbers have to be those of the reports.
func TestMeasuresLikeTheReports(t *testing.T) {
	for name, dir := range map[string]string{"go": "sample", "python": "python", "javascript": "javascript", "kotlin": "kotlin", "java": "java"} {
		t.Run(name, func(t *testing.T) {
			lang, ok := language.Get(name)
			require.True(t, ok)
			functions, nested := 0, 0
			require.NoError(t, filepath.WalkDir(filepath.Join("..", "..", "testdata", dir), func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !slices.Contains(lang.Extensions(), filepath.Ext(path)) {
					return err
				}
				f, n := compareFile(t, lang, path)
				functions, nested = functions+f, nested+n
				return nil
			}))
			assert.Greater(t, functions, 5)
			assert.Positive(t, nested)
		})
	}
}

func compareFile(t *testing.T, lang language.Language, path string) (functions, nested int) {
	t.Helper()
	metrics, err := lang.Parser(1).ParseFile(path)
	require.NoError(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	s, err := Parse(lang.Name(), path, content)
	require.NoError(t, err)
	defer s.Close()

	cfg := config.Default()
	cfg.Analysis.MaxNestingDepth = 1
	depths := map[int]int{}
	for _, issue := range lang.DetectorRunner(&cfg.Analysis).RunDetectors(&cfg.Analysis, metrics) {
		if issue.Type == "deep_nesting" {
			depths[issue.Line] = issue.Value
		}
	}
	for _, fn := range metrics.Functions {
		node := s.find(fn.StartLine, fn.EndLine)
		if node == nil {
			broken := findFunction(s.file.Root(), fn.StartLine, fn.EndLine)
			assert.True(t, broken != nil && broken.HasError(), "%s:%d %s", path, fn.StartLine, fn.Name)
			continue // The grammar doesn't know the syntax
		}
		functions++
		if blocks := s.read(node).blocks; len(blocks) > 0 {
			complexity := 1
			for _, st := range blocks[0].statements {
				complexity += st.complexity
			}
			assert.Equal(t, fn.Complexity, complexity, "complexity of %s:%d %s", path, fn.StartLine, fn.Name)
		}
		if want := depths[fn.StartLine]; want > 0 {
			nested++
			_, depth, _ := s.guards(Function{Line: fn.StartLine, EndLine: fn.EndLine}, want)
			assert.Equal(t, want, depth, "nesting of %s:%d %s", path, fn.StartLine, fn.Name)
		}
	}
	return functions, nested
}
