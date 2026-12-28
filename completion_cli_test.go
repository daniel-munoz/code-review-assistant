package main

import (
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The scripts only work if they register the command and call back into it.
func TestCompletionScripts(t *testing.T) {
	registration := map[string]string{
		"bash":       "complete -o default -F __start_code-review-assistant code-review-assistant",
		"zsh":        "#compdef code-review-assistant",
		"fish":       "complete -c code-review-assistant",
		"powershell": "Register-ArgumentCompleter -CommandName 'code-review-assistant'",
	}
	for shell, want := range registration {
		t.Run(shell, func(t *testing.T) {
			out, err := exec.Command(craBinary(t), "completion", shell).Output()
			require.NoError(t, err)
			assert.Contains(t, string(out), want)
			assert.Contains(t, string(out), "__complete")
		})
	}
}
