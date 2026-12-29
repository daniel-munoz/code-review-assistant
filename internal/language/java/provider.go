package java

import (
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/language/jvm"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

func init() {
	language.Register(&JavaLanguage{})
}

// JavaLanguage implements language.Language for Java source code.
type JavaLanguage struct{}

// Name returns "java".
func (j *JavaLanguage) Name() string { return "java" }

// DisplayName returns "Java".
func (j *JavaLanguage) DisplayName() string { return "Java" }

// Extensions returns [".java"].
func (j *JavaLanguage) Extensions() []string { return []string{".java"} }

// DefaultExcludePatterns returns the build output, generated code and tests of
// Gradle and Maven projects. "build" and "target" are also names of packages, so
// they are only excluded where a module has its build output.
func (j *JavaLanguage) DefaultExcludePatterns() []string {
	return []string{
		"build/**", "*/build/**", "*/*/build/**",
		"target/**", "*/target/**", "*/*/target/**",
		"**/build/generated/**",
		"**/target/generated-sources/**",
		"**/target/generated-test-sources/**",
		"**/.gradle/**",
		"**/generated/**",
		"**/src/test/**",
		"**/src/testFixtures/**",
		"**/src/*Test/**",
		"**/*Test.java",
		"**/*Tests.java",
	}
}

// Parser returns a tree-sitter based Java parser with the specified number of workers.
func (j *JavaLanguage) Parser(workers int) parser.Parser {
	return NewParser(workers)
}

// DetectorRunner returns a Java-specific detector runner.
func (j *JavaLanguage) DetectorRunner(cfg *config.AnalysisConfig) language.DetectorRunner {
	return NewDetectorRunner(cfg)
}

// CoverageRunner returns a coverage runner for Gradle and Maven.
func (j *JavaLanguage) CoverageRunner(cfg *config.AnalysisConfig, statusReporter status.Reporter) language.CoverageRunner {
	return jvm.NewCoverageRunner(".java", cfg.CoverageTimeout, statusReporter)
}

// DependencyAnalyzer returns an analyzer that groups files by declared package.
// All of javax counts as the standard library, as in Kotlin.
func (j *JavaLanguage) DependencyAnalyzer(projectPath string) (language.DependencyAnalyzer, error) {
	return jvm.NewDependencyAnalyzer("java.", "javax.", "jdk.", "org.w3c.dom.", "org.xml.sax."), nil
}

// CoverageName implements language.CoverageLocator.
func (j *JavaLanguage) CoverageName(file *parser.FileMetrics) string { return jvm.PackageName(file) }
