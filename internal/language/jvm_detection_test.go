package language_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/language"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/java" // Register Java language
)

func TestDetectLanguages_JavaAndKotlin(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  []string
	}{
		{"Gradle with Java", []string{"build.gradle", "src/main/java/a/A.java"}, []string{"java"}},
		{"Gradle with Java in modules", []string{"settings.gradle.kts", "core/src/main/java/a/A.java"}, []string{"java"}},
		{"Gradle with Kotlin", []string{"build.gradle.kts", "src/main/kotlin/A.kt"}, []string{"kotlin"}},
		{"Maven with Java", []string{"pom.xml", "src/main/java/a/A.java"}, []string{"java"}},
		{"Maven with Kotlin", []string{"pom.xml", "src/main/kotlin/A.kt"}, []string{"kotlin"}},
		{"mostly Java", []string{"pom.xml", "src/main/A.java", "src/main/B.java", "src/main/C.kt"}, []string{"java", "kotlin"}},
		{"mostly Kotlin", []string{"build.gradle", "src/main/A.java", "src/main/B.kt", "src/main/C.kt"}, []string{"kotlin", "java"}},
		{"as much of both", []string{"build.gradle", "src/main/A.java", "src/main/B.kt"}, []string{"kotlin", "java"}},
		{"tests and build output don't count", []string{"build.gradle", "src/main/A.kt", "src/test/java/ATest.java", "src/test/java/B.java", "build/generated/C.java"}, []string{"kotlin"}},
		{"Gradle without sources", []string{"build.gradle"}, []string{"kotlin"}},
		{"Maven without sources", []string{"pom.xml"}, []string{"java"}},
		{"sources without a manifest", []string{"src/main/java/a/A.java"}, nil},
		{"other languages come first", []string{"requirements.txt", "pom.xml", "src/main/A.java"}, []string{"python", "java"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range tt.files {
				path := filepath.Join(dir, file)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, nil, 0o644))
			}

			var names []string
			for _, lang := range language.DetectLanguages(dir) {
				names = append(names, lang.Name())
			}

			assert.Equal(t, tt.want, names)
		})
	}
}
