// Package hooks holds the git hook scripts and installs them in a repository.
package hooks

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// The hooks that can be installed.
const (
	PreCommit = "pre-commit"
	PrePush   = "pre-push"
)

const (
	dirMode  = 0o755
	hookMode = 0o755
)

// Names lists the available hooks.
var Names = []string{PreCommit, PrePush}

//go:embed pre-commit pre-push
var scripts embed.FS

// Options selects what Install writes.
type Options struct {
	Path   string   // Directory the hooks analyze, inside a git work tree
	Hooks  []string // Names of the hooks to install
	FailOn string   // Severity that blocks: error, warning or none
	Force  bool     // Overwrite other hooks, and write to a shared hooks directory
}

// Install writes the hooks to the repository's hooks directory and returns
// their paths. It writes nothing if any of them can't be installed.
func Install(opts Options) ([]string, error) {
	repo, err := locate(opts)
	if err != nil {
		return nil, err
	}

	paths := make([]string, len(opts.Hooks))
	contents := make([]string, len(opts.Hooks))
	for i, name := range opts.Hooks {
		paths[i] = filepath.Join(repo.Dir, name)
		if contents[i], err = prepare(paths[i], repo.Target, opts); err != nil {
			return nil, err
		}
	}
	for i, path := range paths {
		if err = write(path, contents[i]); err != nil {
			break
		}
	}
	return paths, err
}

// locate finds the hooks directory to write to.
func locate(opts Options) (git.HooksInfo, error) {
	repo, err := git.Hooks(opts.Path)
	if err == nil && repo.Shared && !opts.Force {
		err = problem.New(problem.SharedHooks, fmt.Sprintf("core.hooksPath is %s, which is outside this repository, so the hooks would run in every repository that uses it", repo.Dir), "use --force to install them there")
	}
	return repo, err
}

// prepare returns the script for the hook at path, or an error if it can't be
// installed there.
func prepare(path, target string, opts Options) (string, error) {
	script, err := render(filepath.Base(path), target, opts.FailOn)
	if err == nil {
		err = checkReplaceable(path, script, opts.Force)
	}
	return script, err
}

// render returns the hook script with its settings filled in.
func render(name, target, failOn string) (string, error) {
	if !slices.Contains(Names, name) {
		return "", problem.UnknownValue("--hook", name, Names)
	}
	script, err := scripts.ReadFile(name)
	if err != nil {
		return "", err
	}
	quoted := "'" + strings.ReplaceAll(filepath.ToSlash(target), "'", `'\''`) + "'"
	return strings.NewReplacer(
		"\ntarget='.'\n", "\ntarget="+quoted+"\n",
		"\nfail_on=error\n", "\nfail_on="+failOn+"\n",
	).Replace(string(script)), nil
}

// checkReplaceable returns an error if path has a hook other than script.
func checkReplaceable(path, script string, force bool) error {
	existing, err := os.ReadFile(path)
	if force || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil && string(existing) != script {
		err = problem.New(problem.FileExists, "a different hook already exists at "+path, "use --force to overwrite it")
	}
	return err
}

func write(path, script string) error {
	err := os.MkdirAll(filepath.Dir(path), dirMode)
	if err == nil {
		err = os.WriteFile(path, []byte(script), hookMode)
	}
	if err == nil {
		// WriteFile keeps the mode of a file that already exists.
		err = os.Chmod(path, hookMode)
	}
	if err != nil {
		err = problem.Unwritable(path, "check the directory, or choose another with git config core.hooksPath", err)
	}
	return err
}
