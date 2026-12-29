package java

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

func TestJavaLanguage(t *testing.T) {
	lang, ok := language.Get("java")
	require.True(t, ok, "the package registers the language")

	assert.Equal(t, "Java", lang.DisplayName())
	assert.Equal(t, []string{".java"}, lang.Extensions())
	cfg := &config.AnalysisConfig{}
	assert.NotNil(t, lang.Parser(1))
	assert.NotNil(t, lang.DetectorRunner(cfg))
	assert.NotNil(t, lang.CoverageRunner(cfg, &status.SilentReporter{}))
	deps, err := lang.DependencyAnalyzer(".")
	require.NoError(t, err)
	assert.NotNil(t, deps)
}

func TestDefaultExcludePatterns(t *testing.T) {
	patterns := (&JavaLanguage{}).DefaultExcludePatterns()
	for path, excluded := range map[string]bool{
		"src/test/java/com/a/Helper.java":                         true,
		"core/src/integrationTest/java/com/a/Flow.java":           true,
		"core/src/testFixtures/java/com/a/Fake.java":              true,
		"src/main/java/com/a/ShopTest.java":                       true,
		"src/main/java/com/a/ShopTests.java":                      true,
		"build/tmp/A.java":                                        true,
		"core/build/generated/sources/A.java":                     true,
		"libs/a/b/target/generated-sources/A.java":                true,
		"target/classes/A.java":                                   true,
		"src/main/java/com/a/generated/A.java":                    true,
		"src/main/java/com/a/Shop.java":                           false,
		"src/main/java/com/a/Testing.java":                        false,
		"src/main/java/com/a/build/Plan.java":                     false,
		"core/src/main/java/com/a/target/Aim.java":                false,
		"module/core/src/main/java/org/example/build/Gradle.java": false,
	} {
		assert.Equal(t, excluded, parser.ShouldExclude("/p/"+path, "/p", patterns), path)
	}
}
