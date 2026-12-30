package dependencies

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectCircularDependencies(t *testing.T) {
	analyzer, err := NewAnalyzer("../..")
	require.NoError(t, err)

	t.Run("detects no cycles in acyclic graph", func(t *testing.T) {
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../main.go",
				PackageName: "main",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/config",
				},
			},
			{
				FilePath:    "../../internal/config/config.go",
				PackageName: "config",
				Imports:     []string{"fmt"}, // stdlib only
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		assert.Empty(t, cycles, "should find no circular dependencies")
	})

	t.Run("detects simple 2-package cycle", func(t *testing.T) {
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../internal/pkg1/file.go",
				PackageName: "pkg1",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg2",
				},
			},
			{
				FilePath:    "../../internal/pkg2/file.go",
				PackageName: "pkg2",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg1",
				},
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		require.Len(t, cycles, 1, "should detect one cycle")
		// Now checks for full import paths instead of just package names, ensuring packages are
		// identified by their full import path to prevent false positives when multiple directories
		// share the same package name.
		assert.Contains(t, cycles[0].Cycle, "github.com/daniel-munoz/code-review-assistant/internal/pkg1")
		assert.Contains(t, cycles[0].Cycle, "github.com/daniel-munoz/code-review-assistant/internal/pkg2")
	})

	t.Run("detects 3-package cycle", func(t *testing.T) {
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../internal/pkg1/file.go",
				PackageName: "pkg1",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg2",
				},
			},
			{
				FilePath:    "../../internal/pkg2/file.go",
				PackageName: "pkg2",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg3",
				},
			},
			{
				FilePath:    "../../internal/pkg3/file.go",
				PackageName: "pkg3",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg1",
				},
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		require.Len(t, cycles, 1, "should detect one cycle")
		assert.Len(t, cycles[0].Cycle, 4, "cycle should have 4 elements (including closing)")
		assert.Contains(t, cycles[0].Cycle, "github.com/daniel-munoz/code-review-assistant/internal/pkg1")
		assert.Contains(t, cycles[0].Cycle, "github.com/daniel-munoz/code-review-assistant/internal/pkg2")
		assert.Contains(t, cycles[0].Cycle, "github.com/daniel-munoz/code-review-assistant/internal/pkg3")
	})

	t.Run("handles self-cycle", func(t *testing.T) {
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../internal/pkg1/file.go",
				PackageName: "pkg1",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg1",
				},
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		// A self-cycle should be detected
		require.Len(t, cycles, 1, "should detect self-cycle")
	})

	t.Run("ignores stdlib and external dependencies", func(t *testing.T) {
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../internal/pkg1/file.go",
				PackageName: "pkg1",
				Imports: []string{
					"fmt",                    // stdlib - ignored
					"github.com/spf13/cobra", // external - ignored
					"github.com/daniel-munoz/code-review-assistant/internal/pkg2", // internal
				},
			},
			{
				FilePath:    "../../internal/pkg2/file.go",
				PackageName: "pkg2",
				Imports: []string{
					"os",                     // stdlib - ignored
					"github.com/spf13/viper", // external - ignored
				},
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		assert.Empty(t, cycles, "should not detect cycles from stdlib/external imports")
	})

	t.Run("handles empty file list", func(t *testing.T) {
		files := []*parser.FileMetrics{}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		assert.Empty(t, cycles, "should handle empty file list")
	})

	t.Run("handles package with no imports", func(t *testing.T) {
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../standalone/file.go",
				PackageName: "standalone",
				Imports:     []string{},
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		assert.Empty(t, cycles, "should handle package with no imports")
	})

	t.Run("deduplicates identical cycles", func(t *testing.T) {
		// Two files in pkg1, both importing pkg2
		files := []*parser.FileMetrics{
			{
				FilePath:    "../../internal/pkg1/file1.go",
				PackageName: "pkg1",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg2",
				},
			},
			{
				FilePath:    "../../internal/pkg1/file2.go",
				PackageName: "pkg1", // Same package, different file
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg2",
				},
			},
			{
				FilePath:    "../../internal/pkg2/file.go",
				PackageName: "pkg2",
				Imports: []string{
					"github.com/daniel-munoz/code-review-assistant/internal/pkg1",
				},
			},
		}

		cycles, err := analyzer.DetectCircularDependencies(files)

		require.NoError(t, err)
		// Should detect the cycle only once, not twice
		assert.LessOrEqual(t, len(cycles), 1, "should not report duplicate cycles")
	})
}

func TestNormalizeCycle(t *testing.T) {
	for name, tc := range map[string]struct{ cycle, expected []string }{
		"already starts with the smallest": {[]string{"a", "c", "b", "a"}, []string{"a", "c", "b", "a"}},
		"rotates":                          {[]string{"c", "a", "b", "c"}, []string{"a", "b", "c", "a"}},
		"two packages":                     {[]string{"b", "a", "b"}, []string{"a", "b", "a"}},
		"imports itself":                   {[]string{"a", "a"}, []string{"a", "a"}},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.expected, normalizeCycle(tc.cycle)) })
	}
}

func TestCircularDependency_FormatCycle(t *testing.T) {
	t.Run("formats simple cycle", func(t *testing.T) {
		cd := &CircularDependency{
			Cycle: []string{"pkg1", "pkg2", "pkg1"},
		}
		formatted := cd.FormatCycle()
		assert.Equal(t, "pkg1 -> pkg2 -> pkg1", formatted)
	})

	t.Run("formats 3-package cycle", func(t *testing.T) {
		cd := &CircularDependency{
			Cycle: []string{"pkg1", "pkg2", "pkg3", "pkg1"},
		}
		formatted := cd.FormatCycle()
		assert.Equal(t, "pkg1 -> pkg2 -> pkg3 -> pkg1", formatted)
	})

	t.Run("formats empty cycle", func(t *testing.T) {
		cd := &CircularDependency{
			Cycle: []string{},
		}
		formatted := cd.FormatCycle()
		assert.Equal(t, "", formatted)
	})

	t.Run("formats single element cycle", func(t *testing.T) {
		cd := &CircularDependency{
			Cycle: []string{"pkg1"},
		}
		formatted := cd.FormatCycle()
		assert.Equal(t, "pkg1", formatted)
	})
}

func TestFindCycles_NoCycle(t *testing.T) {
	graph := map[string][]string{
		"a": {"b"},
		"b": {"c"},
		"c": {},
	}

	cycles := FindCycles(graph)

	assert.Empty(t, cycles)
}

func TestFindCycles_SingleCycle(t *testing.T) {
	graph := map[string][]string{
		"a": {"b"},
		"b": {"a"},
	}

	cycles := FindCycles(graph)

	require.Len(t, cycles, 1)
	// Cycle is closed: first element repeated at the end.
	assert.Len(t, cycles[0].Cycle, 3)
	assert.Equal(t, cycles[0].Cycle[0], cycles[0].Cycle[len(cycles[0].Cycle)-1])
	assert.ElementsMatch(t, []string{"a", "b"}, cycles[0].Cycle[:2])
}

func TestFindCycles_TwoDisjointCycles(t *testing.T) {
	graph := map[string][]string{
		"a": {"b"},
		"b": {"a"},
		"x": {"y"},
		"y": {"x"},
	}

	cycles := FindCycles(graph)

	assert.Len(t, cycles, 2)
}

// Packages that depend on each other in many ways have more cycles than the
// report. Which ones it has can't depend on the order of a map or of imports.
func TestFindCycles_SameEveryTime(t *testing.T) {
	const size = 12
	graph := func(shuffle bool) map[string][]string {
		g := map[string][]string{}
		for from := range size {
			name := fmt.Sprintf("p%02d", from)
			for _, step := range []int{1, 3, 5, 7} {
				g[name] = append(g[name], fmt.Sprintf("p%02d", (from+step)%size))
			}
			g[name] = append(g[name], g[name][0]) // Two files of it have the same import
			if shuffle {
				rand.Shuffle(len(g[name]), func(i, j int) { g[name][i], g[name][j] = g[name][j], g[name][i] })
			}
		}
		return g
	}
	format := func(cycles []*CircularDependency) []string {
		var all []string
		for _, c := range cycles {
			assert.Equal(t, slices.Min(c.Cycle), c.Cycle[0], "it starts with the first name")
			assert.Equal(t, c.Cycle[0], c.Cycle[len(c.Cycle)-1], "it is closed")
			all = append(all, c.FormatCycle())
		}
		return all
	}

	want := format(FindCycles(graph(false)))
	require.Greater(t, len(want), 10)
	assert.Len(t, slices.Compact(slices.Sorted(slices.Values(want))), len(want), "each cycle is there once")
	for range 20 {
		require.Equal(t, want, format(FindCycles(graph(true))))
	}
}

func TestFindCycles_LeavesTheGraphAlone(t *testing.T) {
	graph := map[string][]string{"a": {"c", "b", "b"}, "b": {"a"}, "c": {"a"}}
	FindCycles(graph)
	assert.Equal(t, []string{"c", "b", "b"}, graph["a"])
}
