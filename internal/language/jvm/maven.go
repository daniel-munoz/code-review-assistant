package jvm

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
)

const (
	mavenManifest = "pom.xml"
	jacocoMaven   = "jacoco-maven-plugin"
)

// The report goal of the JaCoCo plugin always writes mavenReportName. By default
// that's in mavenReportDir of each module.
const mavenReportName = "jacoco.xml"

var mavenReportDir = filepath.Join("target", "site", "jacoco")

// failedProjectRe matches Maven's report of a failed module and captures its
// artifact ID.
var failedProjectRe = regexp.MustCompile(`Failed to execute goal .* on project ([\w.-]+):`)

// mavenBuild implements buildTool for Maven, with JaCoCo.
type mavenBuild struct {
	projectPath string
	executable  string
	modules     []mavenModule
}

func newMavenBuild(projectPath string) (*mavenBuild, error) {
	executable, err := findExecutable(projectPath, "Maven", "mvn", "mvnw", "mvnw.cmd")
	if err != nil {
		return nil, err
	}
	b := &mavenBuild{projectPath: projectPath, executable: executable, modules: mavenModules(projectPath)}
	for _, module := range b.modules {
		if module.pom.usesJacoco {
			return b, nil
		}
	}
	if b.hasOtherParent() {
		inherits, err := b.inheritsJacoco()
		if err != nil {
			return nil, &coverage.UnavailableError{Reason: fmt.Sprintf("no %s in pom.xml, and Maven couldn't say if a parent has it: %v", jacocoMaven, err)}
		}
		if inherits {
			return b, nil
		}
	}
	return nil, &coverage.UnavailableError{Reason: "no coverage plugin detected in the Maven build; add " + jacocoMaven + " to pom.xml to enable coverage"}
}

// hasOtherParent reports whether a module has a parent that isn't in the project.
func (b *mavenBuild) hasOtherParent() bool {
	own := map[string]bool{"": true}
	for _, module := range b.modules {
		own[module.pom.artifactID] = true
	}
	return slices.ContainsFunc(b.modules, func(m mavenModule) bool { return !own[m.pom.parentID] })
}

// effectivePomTimeout leaves time to download the parents and the help plugin.
const effectivePomTimeout = 2 * time.Minute

// inheritsJacoco asks Maven for the poms with everything that their parents add,
// and reports whether one of them runs the JaCoCo plugin.
func (b *mavenBuild) inheritsJacoco() (bool, error) {
	dir, err := os.MkdirTemp("", "cra-maven-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "effective-pom.xml")

	ctx, cancel := context.WithTimeout(context.Background(), effectivePomTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.executable, "--batch-mode", "org.apache.maven.plugins:maven-help-plugin:effective-pom", "-Doutput="+path)
	cmd.Dir = b.projectPath
	cmd.WaitDelay = pipeDrainDelay
	done := logging.Command("coverage", cmd)
	output, err := cmd.CombinedOutput()
	done(err)
	if err != nil {
		return false, fmt.Errorf("%w\n%s", err, outputTail(string(output)))
	}
	effective, err := readPom(path)
	return effective.runsJacoco, err
}

func (b *mavenBuild) name() string { return "Maven" }
func (b *mavenBuild) goal() string { return "jacoco:report" }

func (b *mavenBuild) prepare(string) error { return nil }

// command runs the tests and then the report goal, by its full name so that it
// also works where only a module has the plugin. --fail-at-end lets the modules
// that don't depend on a failed one finish.
func (b *mavenBuild) command() (string, []string) {
	return b.executable, []string{"--batch-mode", "--fail-at-end", "test", "org.jacoco:" + jacocoMaven + ":report"}
}

// findReports returns the reports in the directories of all modules. A build can
// choose another directory for them, and can write more of its own during the
// tests. The goal that CRA runs comes last, so of the reports with the same name
// in a module, only the newest counts.
func (b *mavenBuild) findReports() []string {
	directories := map[string]bool{}
	for _, module := range b.modules {
		directories[filepath.Join(b.projectPath, module.name)] = true
	}
	var reports []string
	for dir := range directories {
		newest := map[string]moduleReport{}
		for _, report := range reportsOfModule(dir, directories) {
			last, found := newest[report.name]
			if !found || report.written.After(last.written) || report.written.Equal(last.written) && report.inDefaultPlace(dir) {
				newest[report.name] = report
			}
		}
		for _, report := range newest {
			reports = append(reports, report.path)
		}
	}
	slices.Sort(reports)
	return reports
}

// moduleReport is a file that JaCoCo wrote. Its name is that of the module.
type moduleReport struct {
	path, name string
	written    time.Time
}

func (r moduleReport) inDefaultPlace(module string) bool {
	return filepath.Dir(r.path) == filepath.Join(module, mavenReportDir)
}

// noMavenReports are the directories without a module's own report. The
// report-aggregate goal writes one for all modules together.
var noMavenReports = map[string]bool{"src": true, "node_modules": true, ".git": true, "jacoco-aggregate": true}

// reportsOfModule returns the reports in dir, but not those in the directories of
// other modules.
func reportsOfModule(dir string, modules map[string]bool) []moduleReport {
	var reports []moduleReport
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil: // Without access there is no report
		case entry.IsDir() && path != dir && (modules[path] || noMavenReports[entry.Name()]):
			return filepath.SkipDir
		case entry.Name() == mavenReportName:
			if info, err := entry.Info(); err == nil {
				reports = append(reports, moduleReport{path: path, name: reportName(path), written: info.ModTime()})
			}
		}
		return nil
	})
	return reports
}

// moduleOf returns the innermost module that the report is in.
func (b *mavenBuild) moduleOf(report string) string {
	rel, err := filepath.Rel(b.projectPath, report)
	if err != nil {
		return rootModule
	}
	innermost := rootModule
	for _, module := range b.modules {
		if len(module.name) > len(innermost) && strings.HasPrefix(rel, module.name+string(filepath.Separator)) {
			innermost = module.name
		}
	}
	return innermost
}

// keepsReports is false: the goal writes each report again, and leaves an old
// one in place only when it skips a module without test data.
func (b *mavenBuild) keepsReports() bool { return false }

func (b *mavenBuild) upToDateModules(string) moduleSet { return nil }

// missingModules lists the modules that failed, that had a report before, or
// that have tests.
func (b *mavenBuild) missingModules(reported, known moduleSet, output string) []coverage.MissingModule {
	failed := map[string]bool{}
	for _, m := range failedProjectRe.FindAllStringSubmatch(output, -1) {
		failed[m[1]] = true
	}

	missing := []coverage.MissingModule{}
	for _, module := range b.modules {
		hasFailed := failed[module.pom.artifactID]
		if reported[module.name] || !hasFailed && !known[module.name] && !hasTests(filepath.Join(b.projectPath, module.name)) {
			continue
		}
		m := newMissingModule(module.name, "")
		if hasFailed {
			m.Reason += " (its Maven build failed)"
		}
		missing = append(missing, m)
	}
	return missing
}

func (b *mavenBuild) setupHint() string { return "" }

func (b *mavenBuild) explain(string) string { return "" }

func (b *mavenBuild) noReportHint() string {
	return "check that " + jacocoMaven + " runs its prepare-agent goal and that the project has tests"
}

// mavenModule is a directory with a pom.xml. Its name is the path of the
// directory in the project, or rootModule.
type mavenModule struct {
	name string
	pom  pom
}

// mavenModules lists the project and its modules, at any depth. Modules that
// only a profile adds are left out.
func mavenModules(projectPath string) []mavenModule {
	var modules []mavenModule
	seen := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		name = filepath.Clean(name)
		if strings.HasSuffix(name, ".xml") { // A module can also name its pom file
			name = filepath.Dir(name)
		}
		if name == "." {
			name = rootModule
		}
		if seen[name] {
			return
		}
		seen[name] = true
		p, err := readPom(filepath.Join(projectPath, name, mavenManifest))
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		modules = append(modules, mavenModule{name: name, pom: p})
		for _, child := range p.modules {
			add(filepath.Join(name, filepath.FromSlash(child)))
		}
	}
	add(rootModule)
	return modules
}

// MavenModules returns the directories of a Maven project's modules, at any
// depth and relative to the project. The project itself isn't one of them.
func MavenModules(projectPath string) []string {
	var dirs []string
	for _, module := range mavenModules(projectPath) {
		if module.name != rootModule {
			dirs = append(dirs, filepath.ToSlash(module.name))
		}
	}
	return dirs
}

// pom holds what coverage needs to know of a pom.xml.
type pom struct {
	artifactID string
	parentID   string // The artifact ID of its parent, or ""
	modules    []string
	usesJacoco bool // Names the JaCoCo plugin anywhere, also in a profile
	runsJacoco bool // Has the JaCoCo plugin in its build
}

// readPom reads a pom.xml. With an error it returns what comes before it.
func readPom(path string) (pom, error) {
	var p pom
	data, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	decoder := xml.NewDecoder(bytes.NewReader(toUTF8(data)))
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }

	var elements []string
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return p, nil
		}
		if err != nil {
			return p, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			elements = append(elements, token.Name.Local)
		case xml.EndElement:
			elements = elements[:len(elements)-1]
		case xml.CharData:
			p.setValue(strings.Join(elements, "/"), strings.TrimSpace(string(token)))
		}
	}
}

// setValue takes the text of the element at path, such as "project/artifactId".
func (p *pom) setValue(path, value string) {
	switch {
	case value == "":
	case path == "project/artifactId":
		p.artifactID = value
	case path == "project/parent/artifactId":
		p.parentID = value
	case path == "project/modules/module":
		p.modules = append(p.modules, value)
	case strings.HasSuffix(path, "/plugin/artifactId") && value == jacocoMaven:
		p.usesJacoco = true
		p.runsJacoco = p.runsJacoco || strings.HasSuffix(path, "project/build/plugins/plugin/artifactId")
	}
}

// toUTF8 converts text that isn't UTF-8 as if it were Latin-1. The names that
// matter here are ASCII in both.
func toUTF8(data []byte) []byte {
	if utf8.Valid(data) {
		return data
	}
	runes := make([]rune, len(data))
	for i, b := range data {
		runes[i] = rune(b)
	}
	return []byte(string(runes))
}
