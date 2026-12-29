package review

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/logging"
)

// OpenEditor opens the file at the line in the editor that git uses, and
// returns when it is closed.
func OpenEditor(file string, line int) error {
	path, err := filepath.Abs(file) // Also so that no name looks like an option
	if err != nil {
		return err
	}
	editor := gitEditor(filepath.Dir(path))
	if editor == "" {
		return errors.New("no editor found: set $EDITOR, or core.editor in git")
	}
	cmd := editorCommand(editor, editorArgs(editor, path, max(line, 1)))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	done := logging.Command("review", cmd)
	err = cmd.Run()
	done(err)
	if err != nil {
		return fmt.Errorf("the editor (%s) failed: %w", editor, err)
	}
	return nil
}

// gitEditor returns the command of the editor, which git takes from
// $GIT_EDITOR, core.editor, $VISUAL or $EDITOR, in this order.
func gitEditor(dir string) string {
	cmd := exec.Command("git", "var", "GIT_EDITOR")
	cmd.Dir = dir
	done := logging.Command("review", cmd)
	out, err := cmd.Output()
	done(err)
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if editor := os.Getenv(name); editor != "" {
			return editor
		}
	}
	return ""
}

// editorCommand runs the editor like git does: its command is for a shell, and
// can have arguments of its own.
func editorCommand(editor string, args []string) *exec.Cmd {
	if _, err := exec.LookPath("sh"); err != nil && runtime.GOOS == "windows" {
		if _, err := exec.LookPath(editor); err != nil {
			if words := strings.Fields(editor); len(words) > 0 {
				return exec.Command(words[0], append(words[1:], args...)...)
			}
		}
		return exec.Command(editor, args...)
	}
	return exec.Command("sh", append([]string{"-c", editor + ` "$@"`, editor}, args...)...)
}

// editorArgs returns the arguments that open path at the line. An editor that
// isn't known here only gets the path.
func editorArgs(editor, path string, line int) []string {
	at := strconv.Itoa(line)
	var args []string
	switch programOf(editor) {
	case "vi", "vim", "nvim", "gvim", "nano", "pico", "emacs", "emacsclient", "micro", "kak", "joe", "ne", "mg":
		return []string{"+" + at, path}
	case "hx", "helix":
		return []string{path + ":" + at}
	case "code", "code-insiders", "codium", "cursor", "windsurf":
		args = []string{"--goto", path + ":" + at}
	case "subl", "zed":
		args = []string{path + ":" + at}
	default:
		return []string{path}
	}
	// These return at once unless told to wait
	if !strings.Contains(editor, "--wait") && !strings.Contains(editor, " -w") {
		args = append([]string{"--wait"}, args...)
	}
	return args
}

// programOf returns the name of the program that an editor command runs.
func programOf(editor string) string {
	editor = strings.TrimSpace(editor)
	program, _, _ := strings.Cut(editor, " ")
	if editor != "" && (editor[0] == '"' || editor[0] == '\'') {
		program, _, _ = strings.Cut(editor[1:], editor[:1])
	}
	program = program[strings.LastIndexAny(program, `/\`)+1:]
	return strings.TrimSuffix(strings.ToLower(program), ".exe")
}
