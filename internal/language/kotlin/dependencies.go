package kotlin

import "github.com/daniel-munoz/code-review-assistant/internal/language/jvm"

// NewDependencyAnalyzer creates a dependency analyzer for Kotlin packages. The
// projectPath argument is unused: internal packages come from the files' own
// package declarations.
//
// kotlinx.* is deliberately not in the standard library: kotlinx libraries
// (coroutines, serialization, ...) are separate artifacts added via Gradle, so
// they count as external.
func NewDependencyAnalyzer(projectPath string) (*jvm.DependencyAnalyzer, error) {
	return jvm.NewDependencyAnalyzer("kotlin.", "java.", "javax."), nil
}
