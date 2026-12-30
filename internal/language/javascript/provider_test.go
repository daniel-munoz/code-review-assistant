package javascript

import (
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/stretchr/testify/assert"
)

func TestDefaultExcludePatterns(t *testing.T) {
	lang := &JavaScriptLanguage{}
	patterns := lang.DefaultExcludePatterns()
	excluded := func(path string) bool { return parser.ShouldExclude("/p/"+path, "/p", patterns) }

	for path, want := range map[string]bool{
		"test/app.router.js":               true,
		"test/support/utils.js":            true,
		"tests/unit/headers.js":            true,
		"packages/core/test/index.ts":      true,
		"packages/core/tests/index.ts":     true,
		"src/__tests__/a.js":               true,
		"lib/response.js":                  false,
		"src/test.js":                      false,
		"src/tests.ts":                     false,
		"src/testing/render.js":            false,
		"src/latest/index.js":              false,
		"packages/test-utils/src/index.ts": false,
	} {
		assert.Equal(t, want, excluded(path), path)
	}
	for _, extension := range lang.Extensions() {
		assert.True(t, excluded("src/a.test"+extension), extension)
		assert.True(t, excluded("src/a.spec"+extension), extension)
		assert.False(t, excluded("src/test"+extension), extension)
	}
}
