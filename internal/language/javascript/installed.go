package javascript

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

// installedCommand finds a command of the project's dependencies, and returns
// its path and the environment to run it in. As with npx, the command can be in
// the node_modules of a parent directory, where a workspace has it, or in PATH,
// and it finds the other installed commands. But npx downloads the latest
// version of a package that isn't installed, or runs one that it downloaded
// before, whatever the version in package.json is.
func installedCommand(projectPath, name string, env []string) (string, []string, error) {
	if _, err := exec.LookPath("node"); err != nil {
		return "", nil, nodeMissing(err, "node")
	}
	dir, err := filepath.Abs(projectPath)
	if err != nil {
		return "", nil, fmt.Errorf("cannot resolve project path %s: %w", projectPath, err)
	}

	bins := binDirectories(dir)
	command := ""
	for _, bin := range bins {
		if path, err := exec.LookPath(filepath.Join(bin, name)); err == nil {
			command = path
			break
		}
	}
	if command == "" {
		if command, err = exec.LookPath(name); err != nil {
			return "", nil, &coverage.UnavailableError{Reason: name + " is in package.json but not installed; install the project's dependencies first, for example with npm ci"}
		}
	}
	path := strings.Join(append(bins, os.Getenv("PATH")), string(os.PathListSeparator))
	return command, append(env, "PATH="+path), nil
}

// binDirectories returns the directories with installed commands in dir and
// above it, the closest first.
func binDirectories(dir string) []string {
	var bins []string
	for {
		bin := filepath.Join(dir, "node_modules", ".bin")
		if info, err := os.Stat(bin); err == nil && info.IsDir() {
			bins = append(bins, bin)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return bins
		}
		dir = parent
	}
}

// nodeMissing says how to install Node.js if err means that one of its commands
// isn't there, and otherwise returns err.
func nodeMissing(err error, command string) error {
	return coverage.ToolError(err, command, "Node.js", "https://nodejs.org/")
}
