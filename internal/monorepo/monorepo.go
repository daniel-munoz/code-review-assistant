package monorepo

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// Project is one project of a repository. Paths use slashes.
type Project struct {
	Name      string
	Path      string               // relative to the root, "." for the root itself
	Nested    []string             // the projects inside this one, relative to Path
	Languages []language.Language  // to analyze
	Others    []language.Language  // that have a manifest file too, when the language was detected
	Config    config.ProjectConfig // the entry in the config file; only name and path when detected
}

// Layout holds the projects of a repository.
type Layout struct {
	Projects []*Project
	Outside  []string // source files that belong to no project, relative to the root
}

// Errors of Select; match with errors.Is.
var (
	ErrNoProjects     = errors.New("no projects found")
	ErrUnknownProject = errors.New("no project named")
)

// Find lists the projects below root: the configured ones, or else the ones
// that have a manifest file and source files. Excluded directories and those of
// third-party code are skipped.
func Find(cfg *config.Config, root string) (*Layout, error) {
	f, err := newFinder(cfg, root)
	if err != nil {
		return nil, err
	}
	f.walk()

	var projects []*Project
	if len(cfg.Projects) > 0 {
		projects, err = f.configured()
	} else {
		projects = f.detected()
	}
	if err != nil {
		return nil, err
	}
	return &Layout{Projects: projects, Outside: f.outside(projects)}, nil
}

// Select returns every project for config.AllProjects, or the one with the
// given name.
func (l *Layout) Select(name string) ([]*Project, error) {
	if len(l.Projects) == 0 {
		return nil, problem.New(problem.NoProjects, ErrNoProjects.Error(),
			`a project needs source files and a manifest file, such as go.mod or package.json, or an entry under "projects" in the config file`).Because(ErrNoProjects)
	}
	if name == config.AllProjects {
		return l.Projects, nil
	}
	names := make([]string, 0, len(l.Projects))
	for _, p := range l.Projects {
		if p.Name == name {
			return []*Project{p}, nil
		}
		names = append(names, p.Name)
	}
	return nil, problem.New(problem.UnknownProject, fmt.Sprintf("%v %q%s", ErrUnknownProject, name, problem.DidYouMean(name, names)), "use all, or one of "+strings.Join(names, ", ")).Because(ErrUnknownProject)
}

// Dir returns the directory of the project.
func (p *Project) Dir(root string) string { return filepath.Join(root, filepath.FromSlash(p.Path)) }

// configured resolves the projects of the config file, in its order.
func (f *finder) configured() ([]*Project, error) {
	var projects []*Project
	for _, entry := range f.cfg.Projects {
		p := &Project{Name: entry.Name, Path: entry.Path, Config: entry}
		if err := f.checkDirs(entry); err != nil {
			return nil, problem.Within(fmt.Sprintf("project %q", p.Name), err)
		}
		projects = append(projects, p)
	}
	for _, p := range projects {
		p.Nested = nestedIn(p.Path, projects)
		name := p.Config.Language
		if name == "" {
			name = f.cfg.Language
		}
		if err := f.setLanguages(p, name); err != nil {
			return nil, problem.Within(fmt.Sprintf("project %q", p.Name), err)
		}
		if len(p.Languages) == 0 {
			return nil, problem.New(problem.ConfigSetting, fmt.Sprintf("project %q: no manifest file tells its language", p.Name), `set "language" for it in the config file`)
		}
	}
	return projects, nil
}

func (f *finder) checkDirs(entry config.ProjectConfig) error {
	for _, dir := range append([]string{entry.Path}, entry.Shared...) {
		if info, err := os.Stat(filepath.Join(f.root, dir)); err != nil || !info.IsDir() {
			return problem.New(problem.ConfigSetting, fmt.Sprintf("%s is not a directory in %s", dir, f.root), "correct the path or shared directories of the project in the config file")
		}
	}
	return nil
}

// detected returns the directories with a manifest that have source files, by
// path. Without source files, a directory is part of the project around it.
func (f *finder) detected() []*Project {
	candidates := f.candidates()
	// The deepest first, so that the projects inside each one are known.
	sort.Slice(candidates, func(i, j int) bool { return depth(candidates[i]) > depth(candidates[j]) })

	var projects []*Project
	for _, dir := range candidates {
		p := &Project{Name: dir, Path: dir, Config: config.ProjectConfig{Name: dir, Path: dir}, Nested: nestedIn(dir, projects)}
		if f.setLanguages(p, f.cfg.Language) == nil && f.hasSources(p) {
			projects = append(projects, p)
		}
	}
	sort.Slice(projects, func(i, j int) bool {
		a, b := projects[i].Path, projects[j].Path
		return a == "." || b != "." && a < b
	})
	return projects
}

// setLanguages sets the languages to analyze in p for a --language value.
func (f *finder) setLanguages(p *Project, name string) error {
	switch name {
	case "", "auto":
		found := language.DetectLanguages(p.Dir(f.root), p.nestedPatterns()...)
		if len(found) > 0 {
			p.Languages, p.Others = found[:1], found[1:]
		}
	case "all":
		p.Languages = f.languages
	default:
		lang, ok := language.Get(name)
		if !ok {
			return fmt.Errorf("unsupported language: %s", name)
		}
		p.Languages = []language.Language{lang}
	}
	return nil
}

// nestedIn returns the paths of the projects inside dir, relative to it.
func nestedIn(dir string, projects []*Project) []string {
	var nested []string
	for _, p := range projects {
		if rel, ok := below(dir, p.Path); ok && rel != "." {
			nested = append(nested, rel)
		}
	}
	return nested
}

// below returns file relative to dir, and whether it is dir or inside it.
func below(dir, file string) (string, bool) {
	switch {
	case dir == ".":
		return file, true
	case file == dir:
		return ".", true
	}
	return strings.CutPrefix(file, dir+"/")
}

func depth(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(path.Clean(dir), "/") + 1
}
