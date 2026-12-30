// Package notify shows desktop notifications with the program that each system
// has for them.
package notify

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

const currentOS = runtime.GOOS

// command is how to show a notification. The text can hold anything, such as
// a file name, so it is never part of a script.
type command struct {
	name    string
	args    []string
	env     []string
	scripts []string // The args that are code
}

const appleScript = `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`

// The icon has to stay until Windows has shown the balloon.
const powerShellScript = `Add-Type -AssemblyName System.Windows.Forms
$icon = New-Object System.Windows.Forms.NotifyIcon
$icon.Icon = [System.Drawing.SystemIcons]::Information
$icon.Visible = $true
$icon.ShowBalloonTip(5000, $env:CRA_NOTIFY_TITLE, $env:CRA_NOTIFY_TEXT, 'Info')
Start-Sleep -Seconds 5
$icon.Dispose()`

func commandFor(goos, title, text string) command {
	switch goos {
	case "darwin":
		return command{name: "osascript", args: []string{"-e", appleScript, title, text}, scripts: []string{appleScript}}
	case "windows":
		return command{
			name:    "powershell",
			args:    []string{"-NoProfile", "-NonInteractive", "-Command", powerShellScript},
			env:     []string{"CRA_NOTIFY_TITLE=" + title, "CRA_NOTIFY_TEXT=" + text},
			scripts: []string{powerShellScript},
		}
	default:
		return command{name: "notify-send", args: []string{"--app-name=" + title, "--", title, text}}
	}
}

// Available returns an error if this system can't show notifications.
func Available() error {
	name := commandFor(currentOS, "", "").name
	if _, err := exec.LookPath(name); err != nil {
		return problem.New(problem.MissingTool, "desktop notifications need "+name+", which was not found in PATH",
			"install it (on Debian and Ubuntu, notify-send is in libnotify-bin), or leave --notify out").Because(err)
	}
	return nil
}

// Send shows a notification. It returns once the system's program has ended.
func Send(title, text string) error {
	c := commandFor(currentOS, title, text)
	cmd := exec.Command(c.name, c.args...)
	cmd.Env = append(os.Environ(), c.env...)
	done := logging.Command("notify", cmd)
	out, err := cmd.CombinedOutput()
	done(err)
	if err != nil {
		return fmt.Errorf("%s: %w: %s", c.name, err, out)
	}
	return nil
}
