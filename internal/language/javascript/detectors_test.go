package javascript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
)

// magicNumbersIn runs the detectors on source and returns the text of each magic number found.
func magicNumbersIn(t *testing.T, fileName, source string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), fileName)
	require.NoError(t, os.WriteFile(path, []byte(source), 0o644))

	metrics, err := NewParser(1).ParseFile(path)
	require.NoError(t, err)
	require.NotEmpty(t, metrics.Functions)

	cfg := &config.AnalysisConfig{DetectMagicNumbers: true}
	var found []string
	for _, issue := range NewDetectorRunner(cfg).RunDetectors(cfg, metrics) {
		require.Equal(t, "magic_number", issue.Type)
		found = append(found, issue.Message[strings.LastIndex(issue.Message, " ")+1:])
	}
	return found
}

func TestRunDetectors_MagicNumbers_NumberType(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"nested arrow function", "const keep = (items: string[], max: number): string[] => items.slice(-max);", nil},
		{"nested generic arrow function", "const keep = <T,>(items: T[], max: number): T[] => items.slice(-max);", nil},
		{"nested function declaration", "function keep(items: string[], max: number): string[] { return items.slice(-max); }", nil},
		{"local variable type", "let total: number = 0;", nil},
		{"type assertion", "const total = input as number;", nil},
		{"literal beside a number type", "const keep = (max: number): number => max * 42;", []string{"42"}},
		{"literal as a default value", "const keep = (max: number = 37): number => max;", []string{"37"}},
	}

	for _, tt := range tests {
		for _, fileName := range []string{"repro.ts", "repro.tsx"} {
			t.Run(tt.name+" in "+fileName, func(t *testing.T) {
				source := "export function outer(input: unknown) {\n  " + tt.body + "\n}\n"
				assert.Equal(t, tt.want, magicNumbersIn(t, fileName, source))
			})
		}
	}
}
