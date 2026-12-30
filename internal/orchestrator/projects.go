package orchestrator

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/language"
	"github.com/daniel-munoz/code-review-assistant/internal/monorepo"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// sourceDir is a directory to look for files in, with the exclude patterns
// relative to it.
type sourceDir struct {
	path    string
	exclude []string
}

// allProjects reports whether this is a run over every project.
func (o *Orchestrator) allProjects() bool { return o.config.Project == config.AllProjects }

// setUpProjects prepares the project that --project names, or all of them.
func (o *Orchestrator) setUpProjects(targetPath string) error {
	if o.allProjects() && o.config.Output.DepGraphFormat != "" {
		return problem.New(problem.FlagConflict, "--dep-graph-format needs a single project", "choose one with --project")
	}
	root := *o.config
	layout, err := monorepo.Find(&root, targetPath)
	if err != nil {
		return err
	}
	projects, err := layout.Select(root.Project)
	if err != nil {
		return err
	}
	o.layout = layout

	var units []unit
	for _, p := range projects {
		for _, lang := range p.Languages {
			units = append(units, unit{project: p, lang: lang})
		}
	}
	if o.allProjects() {
		return o.newRuns(&root, targetPath, units)
	}

	o.project = projects[0]
	*o.config = projectConfig(&root, o.project)
	if len(units) > 1 {
		return o.newRuns(&root, targetPath, units)
	}
	return o.setUpUnit(&root, units[0], targetPath)
}

// projectConfig returns the configuration for one project. Its exclude patterns
// are relative to the project's directory.
func projectConfig(root *config.Config, p *monorepo.Project) config.Config {
	cfg := *root
	cfg.Analysis = root.ProjectAnalysis(p.Config)
	if partialRun(root) != "" {
		cfg.Analysis.EnableCoverage = cfg.Analysis.Diff.WithCoverage
	}
	cfg.Analysis.ExcludePatterns = mergeExcludePatterns(p.Excludes(root.Analysis.ExcludePatterns), language.InstalledPackages)
	return cfg
}

// setUpUnit prepares the language of the unit, and the directories to read when
// it belongs to a project. root is the configuration for the whole run.
func (o *Orchestrator) setUpUnit(root *config.Config, u unit, targetPath string) error {
	if err := o.setUpLanguage(u.lang, targetPath); err != nil {
		return err
	}
	if u.project == nil {
		return nil
	}
	o.dirs = []sourceDir{{path: u.project.Dir(targetPath), exclude: o.config.Analysis.ExcludePatterns}}
	for _, shared := range u.project.Config.Shared {
		patterns := slices.Concat(monorepo.Rebase(root.Analysis.ExcludePatterns, shared), language.InstalledPackages)
		o.dirs = append(o.dirs, sourceDir{
			path:    filepath.Join(targetPath, filepath.FromSlash(shared)),
			exclude: mergeExcludePatterns(patterns, u.lang.DefaultExcludePatterns()),
		})
	}
	return nil
}

// projectDir returns the directory whose manifest, tests and history count: the
// project's own, or the target when the run isn't over a project of it.
func (o *Orchestrator) projectDir(targetPath string) string {
	if o.project == nil {
		return targetPath
	}
	return o.project.Dir(targetPath)
}

// sourceDirs returns the directories that this run reads files from.
func (o *Orchestrator) sourceDirs(targetPath string) []sourceDir {
	if o.dirs == nil {
		return []sourceDir{{path: targetPath, exclude: o.config.Analysis.ExcludePatterns}}
	}
	return o.dirs
}

// parseDirs parses the files in the directories of this run. A file that is in
// two of them counts once.
func (o *Orchestrator) parseDirs(targetPath string) ([]*parser.FileMetrics, []error) {
	var files []*parser.FileMetrics
	var errs []error
	seen := map[string]bool{}
	for _, dir := range o.sourceDirs(targetPath) {
		o.logExcluded(dir)
		found, foundErrs := o.parser.ParseDirectory(dir.path, dir.exclude, o.lang.Extensions(), o.status)
		errs = append(errs, foundErrs...)
		for _, file := range found {
			if !seen[file.FilePath] {
				seen[file.FilePath] = true
				files = append(files, file)
			}
		}
	}
	return files, errs
}

// covers reports whether the file is in a directory of this run and not
// excluded there.
func (o *Orchestrator) covers(targetPath, file string) bool {
	return slices.ContainsFunc(o.sourceDirs(targetPath), func(dir sourceDir) bool {
		return isInside(dir.path, file) && !parser.ShouldExclude(file, dir.path, dir.exclude)
	})
}

func isInside(dir, file string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && filepath.IsLocal(rel)
}

// combineProjects merges the results of a run over all projects. A project
// without results is left out.
func (o *Orchestrator) combineProjects(targetPath string, results []*analyzer.AnalysisResult) *analyzer.AnalysisResult {
	var projects []analyzer.ProjectResult
	for i, run := range o.runs {
		if results[i] == nil {
			continue
		}
		if last := len(projects) - 1; last < 0 || projects[last].Name != run.project.Name {
			projects = append(projects, analyzer.ProjectResult{Name: run.project.Name, Path: run.project.Path})
		}
		p := &projects[len(projects)-1]
		p.Languages = append(p.Languages, languageResult(run, results[i]))
	}
	if len(projects) == 0 {
		return nil
	}
	return analyzer.CombineProjects(targetPath, projects)
}

// noteScope says what a full run leaves out, and how to include it.
func (o *Orchestrator) noteScope(targetPath string) {
	o.noteOtherLanguages(targetPath)
	o.noteProjects(nil)
	o.noteProjectsBelow(targetPath)
}

// describe completes a result with what is the same for the whole run, with
// duplicates, custom metrics and authors, and the issues with suggestions and their blame.
func (o *Orchestrator) describe(result *analyzer.AnalysisResult, targetPath string) {
	result.Preset = o.config.Preset
	if o.project != nil {
		result.RootPath = targetPath
	}
	o.addDuplicates(result, targetPath) // First, so that these issues get blame too
	o.addCustomMetrics(result, targetPath)
	o.addSuggestions(result)
	people, err := o.findPeople(targetPath)
	o.addAuthors(result, targetPath, people, err)
	o.addBlame(result, targetPath, people, err)
	if !o.config.Analysis.Diff.Enabled() {
		o.noteEmptyProjects(result)
	}
}

// noteProjects says what a run over projects leaves out. files are the changed
// files in a diff-based run, relative to the target, and nil in others.
func (o *Orchestrator) noteProjects(files []string) {
	if o.layout == nil {
		return
	}
	if partialRun(o.config) == "" {
		o.noteOtherProjectLanguages()
	}
	if !o.allProjects() {
		return
	}
	outside, kind := len(o.layout.Outside), "source"
	if o.config.Analysis.Diff.Enabled() {
		kind = "changed source"
		outside = 0
		for _, file := range files {
			if slices.Contains(o.layout.Outside, filepath.ToSlash(file)) {
				outside++
			}
		}
	}
	switch {
	case outside == 1:
		fmt.Fprintf(o.errOut(), "Note: 1 %s file is in no project and was left out\n", kind)
	case outside > 1:
		fmt.Fprintf(o.errOut(), "Note: %d %s files are in no project and were left out\n", outside, kind)
	}
}

// noteOtherProjectLanguages says when auto-detection chose one of several
// languages in a project.
func (o *Orchestrator) noteOtherProjectLanguages() {
	for _, p := range o.layout.Projects {
		if len(p.Others) == 0 || o.project != nil && o.project != p {
			continue
		}
		var others []string
		for _, lang := range p.Others {
			others = append(others, lang.DisplayName())
		}
		fmt.Fprintf(o.errOut(), "Note: analyzing only %s in %s, but it also has %s; use --language all to analyze every language\n",
			p.Languages[0].DisplayName(), p.Name, strings.Join(others, " and "))
	}
}

// noteEmptyProjects names the listed projects that have no files to analyze.
func (o *Orchestrator) noteEmptyProjects(result *analyzer.AnalysisResult) {
	if o.layout == nil || !o.allProjects() {
		return
	}
	for _, p := range o.layout.Projects {
		if !slices.ContainsFunc(result.Projects, func(s *analyzer.ProjectSummary) bool { return s.Name == p.Name }) {
			fmt.Fprintf(o.errOut(), "Note: project %s has no source files to analyze\n", p.Name)
		}
	}
}

// noteProjectsBelow suggests --project to users who analyze a repository with
// several projects as one.
func (o *Orchestrator) noteProjectsBelow(targetPath string) {
	if partialRun(o.config) != "" {
		return
	}
	if below := projectsBelow(o.config, targetPath); below != "" {
		fmt.Fprintf(o.errOut(), "Note: this directory has %s; use --project all to analyze each one from its own directory\n", below)
	}
}

// maxListedProjects is how many projects a suggestion names.
const maxListedProjects = 5

// projectsBelow describes the projects below the target and how to analyze
// them. It is empty if there are none, or if the user chose a project or a
// language.
func projectsBelow(cfg *config.Config, targetPath string) string {
	if cfg.Project != "" || !isAuto(cfg.Language) && cfg.Language != AllLanguages {
		return ""
	}
	layout, err := monorepo.Find(cfg, targetPath)
	if err != nil {
		return ""
	}
	var names []string
	for _, p := range layout.Projects {
		if p.Path != "." {
			names = append(names, p.Name)
		}
	}
	count := fmt.Sprintf("%d projects", len(names))
	switch {
	case len(names) == 0:
		return ""
	case len(names) == 1:
		count = "1 project"
	case len(names) > maxListedProjects:
		names = append(names[:maxListedProjects], fmt.Sprintf("and %d more", len(names)-maxListedProjects))
	}
	return fmt.Sprintf("%s below it (%s)", count, strings.Join(names, ", "))
}

// ownDeps limits dependency analysis to the files in the project's directory,
// since those in shared directories have no package there. Errors name the run.
type ownDeps struct {
	inner analyzer.DependencyAnalyzer
	dir   string
	label string
}

func (d *ownDeps) own(files []*parser.FileMetrics) []*parser.FileMetrics {
	return slices.DeleteFunc(slices.Clone(files), func(f *parser.FileMetrics) bool { return !isInside(d.dir, f.FilePath) })
}

func (d *ownDeps) wrap(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", d.label, err)
}

func (d *ownDeps) Analyze(files []*parser.FileMetrics) ([]*dependencies.PackageDependencies, error) {
	packages, err := d.inner.Analyze(d.own(files))
	return packages, d.wrap(err)
}

func (d *ownDeps) DetectCircularDependencies(files []*parser.FileMetrics) ([]*dependencies.CircularDependency, error) {
	cycles, err := d.inner.DetectCircularDependencies(d.own(files))
	return cycles, d.wrap(err)
}

func (d *ownDeps) DependencyGraph(files []*parser.FileMetrics) (*dependencies.Graph, error) {
	graph, err := d.inner.DependencyGraph(d.own(files))
	return graph, d.wrap(err)
}

// DeclaredDependencies implements analyzer.DeclaredDependencyLister.
func (d *ownDeps) DeclaredDependencies() []string { return declaredDependencies(d.inner) }
