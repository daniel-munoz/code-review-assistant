package reporter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
)

func TestReporters_ListDeclaredDependencies(t *testing.T) {
	res := emptyDiffResult()
	res.Dependencies = &analyzer.DependencyReport{
		Packages:             []*analyzer.PackageDependencies{},
		DeclaredDependencies: []string{"flask", "pyyaml"},
	}
	for _, format := range []string{"console", "markdown", "html"} {
		t.Run(format, func(t *testing.T) {
			res.Dependencies.DeclaredDependencies = []string{"flask", "pyyaml"}
			out := render(t, format, res, nil)
			assert.Contains(t, out, "Declared Dependencies")
			assert.Contains(t, out, "flask, pyyaml")

			res.Dependencies.DeclaredDependencies = nil
			assert.NotContains(t, render(t, format, res, nil), "Declared Dependencies", "languages without a list don't show it")
		})
	}
	t.Run("json", func(t *testing.T) {
		assert.NotContains(t, render(t, "json", res, nil), "declared_dependencies")
		res.Dependencies.DeclaredDependencies = []string{"flask"}
		assert.Contains(t, render(t, "json", res, nil), "declared_dependencies")
	})
}
