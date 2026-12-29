package notify

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The text can hold file names, so it must never become part of a script.
func TestCommand_KeepsTheTextOutOfScripts(t *testing.T) {
	const title, text = "CRA", `2 new "issues" $(rm -rf); '`
	for _, goos := range []string{"linux", "darwin", "windows"} {
		t.Run(goos, func(t *testing.T) {
			c := commandFor(goos, title, text)
			for _, script := range c.scripts {
				assert.NotContains(t, script, "2 new")
			}
			if goos == "windows" {
				assert.Contains(t, c.env, "CRA_NOTIFY_TEXT="+text)
			} else {
				assert.Contains(t, c.args, text)
				assert.Contains(t, c.args, title)
			}
		})
	}
}

func TestAvailable_NamesTheMissingProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	assert.ErrorContains(t, Available(), commandFor(currentOS, "", "").name)
}
