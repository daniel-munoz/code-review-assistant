package config

import (
	"fmt"
	"path"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/spf13/viper"
)

// AllProjects is the value of Config.Project that analyzes every project.
const AllProjects = "all"

// ProjectConfig describes one project of a repository that holds several.
// Paths are relative to the analyzed directory and use slashes.
type ProjectConfig struct {
	Name            string         `mapstructure:"name" yaml:"name"` // Path when the file has no name
	Path            string         `mapstructure:"path" yaml:"path"`
	Language        string         `mapstructure:"language" yaml:"language,omitempty"` // "" uses Config.Language
	Shared          []string       `mapstructure:"shared" yaml:"shared,omitempty"`     // directories analyzed along with the project
	ExcludePatterns []string       `mapstructure:"exclude_patterns" yaml:"exclude_patterns,omitempty"`
	Analysis        map[string]any `mapstructure:"analysis" yaml:"analysis,omitempty"` // as in the file, see ProjectAnalysis

	// The main analysis section with Analysis on top. Nil without Analysis.
	settings *AnalysisConfig
}

// ProjectAnalysis returns the analysis settings of one project: its own ones
// where it has them, and the main analysis section for the rest. It leaves out
// the project's own exclude patterns, which are relative to its path.
func (c *Config) ProjectAnalysis(p ProjectConfig) AnalysisConfig {
	if p.settings == nil {
		return c.Analysis
	}
	return *p.settings
}

// mergeProjectSettings applies the overrides to every project's own settings,
// so that a flag wins over them too.
func (c *Config) mergeProjectSettings(overrides map[string]interface{}) {
	mergeStringIfNonEmpty(&c.Project, overrides, "project")
	language, _ := overrides["language"].(string)
	for i := range c.Projects {
		p := &c.Projects[i]
		if language != "" {
			p.Language = ""
		}
		if p.settings != nil {
			merged := Config{Analysis: *p.settings}
			merged.mergeAnalysisSettings(overrides)
			p.settings = &merged.Analysis
		}
	}
}

// resolveProjects completes the projects of cfg, which was loaded from file.
func resolveProjects(cfg *Config, file *viper.Viper, explicitPreset string) error {
	for i := range cfg.Projects {
		p := &cfg.Projects[i]
		p.Path = cleanPath(p.Path)
		if p.Name == "" {
			p.Name = p.Path
		}
		for j := range p.Shared {
			p.Shared[j] = cleanPath(p.Shared[j])
		}
		if len(p.Analysis) == 0 {
			continue
		}
		own, _, err := resolveConfig(withAnalysis(file, p.Analysis), explicitPreset)
		if err != nil {
			return err
		}
		p.settings = &own.Analysis
	}
	return nil
}

// withAnalysis returns a copy of file whose analysis section also holds values.
func withAnalysis(file *viper.Viper, values map[string]any) *viper.Viper {
	merged := viper.New()
	merged.SetConfigFile(file.ConfigFileUsed())
	for key, value := range file.AllSettings() {
		merged.Set(key, value)
	}
	for key, value := range values {
		if value != nil {
			merged.Set("analysis."+key, value)
		}
	}
	return merged
}

func cleanPath(p string) string { return path.Clean(filepath.ToSlash(p)) }

const wholeRunOnly = "applies to the whole run; set it in the main analysis section"

var (
	projectKeys = []string{"name", "path", "language", "shared", "exclude_patterns", "analysis"}

	// notPerProject says what to do instead of setting these under a project.
	notPerProject = map[string]string{
		"exclude_patterns": "set the project's own exclude_patterns instead",
		"workers":          wholeRunOnly,

		"enable_duplicates":    wholeRunOnly,
		"duplicate_min_lines":  wholeRunOnly,
		"duplicate_min_tokens": wholeRunOnly,

		"enable_churn":           wholeRunOnly,
		"churn_days":             wholeRunOnly,
		"churn_max_commits":      wholeRunOnly,
		"churn_exclude_patterns": wholeRunOnly,

		"hotspot_count":             wholeRunOnly,
		"hotspot_churn_weight":      wholeRunOnly,
		"hotspot_complexity_weight": wholeRunOnly,

		"suggestions":       wholeRunOnly,
		"include_blame":     wholeRunOnly,
		"include_authors":   wholeRunOnly,
		"anonymize_authors": wholeRunOnly,
	}
)

// projectChecker checks the list of projects in a config file.
type projectChecker struct {
	ruleChecker
	names, paths map[string]bool
}

// checkProjects checks every project of the list at p. value is what the file
// holds.
func (f *findings) checkProjects(p Problem, value any, lines map[string]int) {
	projects, ok := value.([]any)
	if !ok {
		f.fail(p, fmt.Sprintf("expected %s, got %s", kindNames[kindProjects], describe(value)))
		return
	}
	c := projectChecker{
		ruleChecker: ruleChecker{found: f, file: p.File, lines: lines},
		names:       map[string]bool{},
		paths:       map[string]bool{},
	}
	for i, project := range projects {
		key := fmt.Sprintf("%s[%d]", p.Name, i)
		if fields, ok := c.section(key, project, projectKeys); ok {
			c.checkProject(key, fields)
		}
	}
}

func (c *projectChecker) checkProject(key string, fields map[string]any) {
	c.checkIdentity(key, fields)
	if fields["language"] != nil {
		if language, ok := c.text(key, fields, "language"); ok {
			c.checkOption(key+".language", language, settingOptions["language"])
		}
	}
	if shared := fields["shared"]; shared != nil {
		c.checkShared(key+".shared", shared)
	}
	if globs := fields["exclude_patterns"]; globs != nil {
		c.checkGlobs(key+".exclude_patterns", globs)
	}
	if analysis := fields["analysis"]; analysis != nil {
		c.checkAnalysis(key+".analysis", analysis)
	}
}

// checkIdentity checks that the path is usable and that no other project has
// the same path or name.
func (c *projectChecker) checkIdentity(key string, fields map[string]any) {
	dir, ok := c.text(key, fields, "path")
	if !ok || !c.checkBelowRoot(key+".path", dir) {
		return
	}
	name := cleanPath(dir)
	if c.paths[name] {
		c.fail(key+".path", fmt.Sprintf("%q is already the path of another project", dir))
		return
	}
	c.paths[name] = true

	if fields["name"] != nil {
		if name, ok = c.text(key, fields, "name"); !ok {
			return
		}
	}
	switch {
	case name == AllProjects:
		c.fail(key+".name", fmt.Sprintf("%q stands for every project; choose another name", name))
	case c.names[name]:
		c.fail(key+".name", fmt.Sprintf("%q is already the name of another project", name))
	}
	c.names[name] = true
}

func (c *projectChecker) checkBelowRoot(key, dir string) bool {
	if filepath.IsLocal(filepath.FromSlash(cleanPath(dir))) && !strings.HasPrefix(dir, "/") {
		return true
	}
	c.fail(key, fmt.Sprintf("%q must be a path below the analyzed directory", dir))
	return false
}

func (c *projectChecker) checkShared(key string, value any) {
	if problem := checkList(value); problem != "" {
		c.fail(key, problem)
		return
	}
	for _, dir := range listItems(value) {
		c.checkBelowRoot(key, dir)
	}
}

func (c *projectChecker) checkAnalysis(key string, value any) {
	fields, ok := c.section(key, value, analysisNames())
	if !ok {
		return
	}
	for _, name := range analysisNames() {
		value, set := fields[name]
		if !set || value == nil {
			continue
		}
		if instead := notPerProject[name]; instead != "" {
			c.fail(key+"."+name, instead)
			continue
		}
		c.found.add(c.problem(key+"."+name), findSetting("analysis."+name), value)
	}
}

// analysisNames returns the names of the settings in the analysis section.
func analysisNames() []string {
	var names []string
	for _, s := range collectSettings(reflect.TypeOf(AnalysisConfig{}), "", nil) {
		names = append(names, s.key)
	}
	return names
}
