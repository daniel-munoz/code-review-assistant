package python

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// manifestFiles mark a directory as the root of a Python project.
var manifestFiles = []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt"}

// manifest is what pyproject.toml and requirements.txt say about a project.
// All names are normalized.
type manifest struct {
	name     string          // Name of the project, "" if unknown
	declared map[string]bool // Packages it depends on, development ones included
}

// pyproject holds the parts of pyproject.toml that name packages: the standard
// tables and those of Poetry.
type pyproject struct {
	Project struct {
		Name                 string              `toml:"name"`
		Dependencies         []string            `toml:"dependencies"`
		OptionalDependencies map[string][]string `toml:"optional-dependencies"`
	} `toml:"project"`
	// An entry is a requirement, or a table that includes another group.
	DependencyGroups map[string][]any `toml:"dependency-groups"`
	Tool             struct {
		Poetry struct {
			Name            string         `toml:"name"`
			Dependencies    map[string]any `toml:"dependencies"`
			DevDependencies map[string]any `toml:"dev-dependencies"`
			Group           map[string]struct {
				Dependencies map[string]any `toml:"dependencies"`
			} `toml:"group"`
		} `toml:"poetry"`
	} `toml:"tool"`
}

// hasManifest reports whether dir is the root of a Python project.
func hasManifest(dir string) bool {
	for _, name := range manifestFiles {
		if source.IsFile(filepath.Join(dir, name)) {
			return true
		}
	}
	return false
}

// readManifest reads the manifest files in dir, which are all optional. If one
// is invalid, it returns what the others say along with the error.
func readManifest(dir string) (*manifest, error) {
	m := &manifest{declared: make(map[string]bool)}
	return m, errors.Join(
		m.readPyproject(filepath.Join(dir, "pyproject.toml")),
		m.readRequirements(filepath.Join(dir, "requirements.txt"), make(map[string]bool)),
	)
}

func (m *manifest) declaredNames() []string {
	return append([]string{}, sortedKeys(m.declared)...)
}

// declare adds the package that a requirement such as "flask[async]>=3" names.
func (m *manifest) declare(requirement string) {
	if name := requirementName(requirement); name != "" {
		m.declared[name] = true
	}
}

func (m *manifest) readPyproject(path string) error {
	data, err := readOptional(path)
	if err != nil {
		return err
	}
	var doc pyproject
	if err := toml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	m.name = normalizeName(doc.Project.Name)
	if m.name == "" {
		m.name = normalizeName(doc.Tool.Poetry.Name)
	}
	m.declareStandard(&doc)
	m.declarePoetry(&doc)
	delete(m.declared, m.name) // An extra can include others: "app[db]"
	return nil
}

func (m *manifest) declareStandard(doc *pyproject) {
	requirements := doc.Project.Dependencies
	for _, extra := range doc.Project.OptionalDependencies {
		requirements = append(requirements, extra...)
	}
	for _, group := range doc.DependencyGroups {
		for _, entry := range group {
			if requirement, ok := entry.(string); ok {
				requirements = append(requirements, requirement)
			}
		}
	}
	for _, requirement := range requirements {
		m.declare(requirement)
	}
}

func (m *manifest) declarePoetry(doc *pyproject) {
	poetry := doc.Tool.Poetry
	tables := []map[string]any{poetry.Dependencies, poetry.DevDependencies}
	for _, group := range poetry.Group {
		tables = append(tables, group.Dependencies)
	}
	for _, table := range tables {
		for name := range table {
			if name != "python" { // The Python version, not a package
				m.declare(name)
			}
		}
	}
}

// readRequirements reads a file in pip's format and the files it includes.
func (m *manifest) readRequirements(path string, visited map[string]bool) error {
	path = filepath.Clean(path)
	if visited[path] {
		return nil
	}
	visited[path] = true

	data, err := readOptional(path)
	if err != nil {
		return err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\\\n", " ") // Continued lines

	var errs []error
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(requirementComment.ReplaceAllString(line, ""))
		if include := requirementInclude.FindStringSubmatch(line); include != nil {
			errs = append(errs, m.readRequirements(filepath.Join(filepath.Dir(path), include[1]), visited))
			continue
		}
		m.declare(line)
	}
	return errors.Join(errs...)
}

// readOptional is source.ReadFile, but a missing file is empty.
func readOptional(path string) ([]byte, error) {
	data, err := source.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

var (
	requirementComment = regexp.MustCompile(`(^|\s)#.*$`)
	requirementInclude = regexp.MustCompile(`^(?:-r|--requirement)[\s=]*(\S+)`)
	requirementEgg     = regexp.MustCompile(`#egg=([A-Za-z0-9._-]+)`)
	requirementStart   = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)(?:[\s\[(<>=!~;@,]|$)`)
	archiveFile        = regexp.MustCompile(`\.(whl|zip|tar\.gz)$`)
	nameSeparators     = regexp.MustCompile(`[-_.]+`)
)

// requirementName returns the package that a requirement names, or "" for an
// option, a path or a URL without a name.
func requirementName(requirement string) string {
	requirement = strings.TrimSpace(requirement)
	if egg := requirementEgg.FindStringSubmatch(requirement); egg != nil {
		return normalizeName(egg[1])
	}
	match := requirementStart.FindStringSubmatch(requirement)
	if match == nil || archiveFile.MatchString(match[1]) {
		return ""
	}
	return normalizeName(match[1])
}

// normalizeName returns the form in which package names are compared (PEP 503).
func normalizeName(name string) string {
	return strings.ToLower(nameSeparators.ReplaceAllString(name, "-"))
}
