package jvm

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

const jacocoPlugin = `<build><plugins><plugin><groupId>org.jacoco</groupId><artifactId>jacoco-maven-plugin</artifactId></plugin></plugins></build>`

func pomXML(artifact, body string) string {
	return fmt.Sprintf("<?xml version=\"1.0\"?>\n<project><modelVersion>4.0.0</modelVersion><artifactId>%s</artifactId>%s</project>\n", artifact, body)
}

func mavenReport(module string) string {
	return filepath.Join(module, "target", "site", "jacoco", "jacoco.xml")
}

// writeMavenProject creates a build with the given modules, which have tests. The
// fake Maven records its arguments, writes a report for each module in reports,
// prints output and exits with code.
func writeMavenProject(t *testing.T, modules, reports []string, output string, code int) string {
	t.Helper()
	dir := t.TempDir()
	list := ""
	for _, m := range modules {
		list += "<module>" + m + "</module>"
		writeGradleFile(t, filepath.Join(dir, m, "pom.xml"), pomXML("shop-"+filepath.Base(m), ""))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, m, "src", "test", "java"), 0o755))
	}
	writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("shop", "<modules>"+list+"</modules>"+jacocoPlugin))
	script := "#!/bin/sh\necho \"$@\" > args.txt\n"
	for _, m := range reports {
		path := mavenReport(m)
		script += fmt.Sprintf("mkdir -p '%s'\ncat > '%s' <<'EOF'\n%s\nEOF\n", filepath.Dir(path), path, fmt.Sprintf(jacocoReportXML, filepath.Base(m)))
	}
	script += fmt.Sprintf("cat <<'EOF'\n%s\nEOF\nexit %d\n", output, code)
	writeGradleFile(t, filepath.Join(dir, "mvnw"), script)
	require.NoError(t, os.Chmod(filepath.Join(dir, "mvnw"), 0o755))
	return dir
}

func runJava(dir string) ([]*coverage.PackageCoverage, error) {
	return NewCoverageRunner(".java", 60, &status.SilentReporter{}).RunCoverage(dir, nil)
}

func packagePaths(packages []*coverage.PackageCoverage) []string {
	var paths []string
	for _, pkg := range packages {
		paths = append(paths, pkg.PackagePath)
	}
	return paths
}

func TestMaven_SingleModule(t *testing.T) {
	dir := writeMavenProject(t, nil, []string{"."}, "", 0)

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Len(t, results, 1)
	args, err := os.ReadFile(filepath.Join(dir, "args.txt"))
	require.NoError(t, err)
	assert.Equal(t, "--batch-mode --fail-at-end test org.jacoco:jacoco-maven-plugin:report\n", string(args))
}

func TestMaven_NestedModules(t *testing.T) {
	dir := writeMavenProject(t, []string{"api", "libs/core"}, []string{"api", "libs/core"}, "", 0)

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Equal(t, []string{"com.example.api", "com.example.core"}, packagePaths(results))
}

// Maven leaves the report of an earlier run in place when it skips a module.
func TestMaven_IgnoresOldReports(t *testing.T) {
	dir := writeMavenProject(t, []string{"api", "core"}, []string{"api"}, "", 0)
	path := filepath.Join(dir, mavenReport("core"))
	writeGradleFile(t, path, fmt.Sprintf(jacocoReportXML, "core"))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Equal(t, []string{"com.example.api"}, packagePaths(results))
}

func TestMaven_NamesModulesWithoutAReport(t *testing.T) {
	dir := writeMavenProject(t, []string{"api", "core", "web"}, []string{"api"},
		"[ERROR] Failed to execute goal org.apache.maven.plugins:maven-surefire-plugin:3.2.5:test (default-test) on project shop-core: There are test failures.", 1)
	writeGradleFile(t, filepath.Join(dir, "docs", "pom.xml"), pomXML("shop-docs", "")) // Not listed as a module

	results, err := runJava(dir)

	assert.Equal(t, []string{"com.example.api"}, packagePaths(results))
	var incomplete *coverage.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	assert.Equal(t, coverage.Incomplete{
		Reason: "the Maven run failed", ModulesReported: 1, ModulesExpected: 3,
		MissingModules: []coverage.MissingModule{
			{Name: "core", Reason: "no new report (its Maven build failed)"},
			{Name: "web", Reason: "no new report"},
		},
	}, incomplete.Details)
}

func TestMaven_FailureWithoutReports(t *testing.T) {
	_, err := runJava(writeMavenProject(t, nil, nil, "[ERROR] COMPILATION ERROR", 1))
	assert.ErrorContains(t, err, "maven jacoco:report failed")
	assert.ErrorContains(t, err, "COMPILATION ERROR")
}

func TestMaven_NoReport(t *testing.T) {
	_, err := runJava(writeMavenProject(t, nil, nil, "", 0))
	assert.ErrorContains(t, err, "no coverage report found")
	assert.ErrorContains(t, err, "prepare-agent")
}

func TestMaven_UnavailableWithoutThePlugin(t *testing.T) {
	for name, body := range map[string]string{
		"not used":      "",
		"commented out": "<!-- " + jacocoPlugin + " -->",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeMavenProject(t, nil, []string{"."}, "", 0)
			writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("shop", body))

			_, err := runJava(dir)

			var unavailable *coverage.UnavailableError
			require.ErrorAs(t, err, &unavailable)
			assert.Contains(t, unavailable.Reason, "jacoco-maven-plugin")
			assert.NoFileExists(t, filepath.Join(dir, "args.txt"))
		})
	}
}

func TestMaven_PluginInAModule(t *testing.T) {
	dir := writeMavenProject(t, []string{"api"}, []string{"api"}, "", 0)
	writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("shop", "<modules><module>api</module></modules>"))
	writeGradleFile(t, filepath.Join(dir, "api", "pom.xml"), pomXML("shop-api", jacocoPlugin))

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Len(t, results, 1)
}

func TestMaven_NotInstalled(t *testing.T) {
	dir := writeMavenProject(t, nil, nil, "", 0)
	require.NoError(t, os.Remove(filepath.Join(dir, "mvnw")))
	t.Setenv("PATH", t.TempDir())

	_, err := runJava(dir)

	var unavailable *coverage.UnavailableError
	require.ErrorAs(t, err, &unavailable)
	assert.Contains(t, unavailable.Reason, "mvnw")
}

// Some projects build with both. Gradle stays the first choice, but only where
// it can measure coverage.
func TestRunCoverage_GradleAndMaven(t *testing.T) {
	dir := writeMavenProject(t, nil, []string{"."}, "", 0)
	writeGradleFile(t, filepath.Join(dir, "gradlew"), "#!/bin/sh\necho 'gradle ran'\nexit 1\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))
	writeGradleFile(t, filepath.Join(dir, "build.gradle"), "plugins { id 'java' }\n")

	results, err := runJava(dir)
	require.NoError(t, err, "only Maven has JaCoCo")
	assert.Len(t, results, 1)

	writeGradleFile(t, filepath.Join(dir, "build.gradle"), "plugins { id 'jacoco' }\n")
	_, err = runJava(dir)
	assert.ErrorContains(t, err, "gradle ran")
}

func TestReadPom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pom.xml")
	latin1 := []byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n<project xmlns=\"http://maven.apache.org/POM/4.0.0\"><parent><artifactId>parent</artifactId></parent>" +
		"<artifactId> tienda </artifactId><name>Espa\xf1a</name><modules><module>a</module></modules>" + jacocoPlugin + "</project>")
	require.NoError(t, os.WriteFile(path, latin1, 0o644))

	p, err := readPom(path)

	require.NoError(t, err)
	assert.Equal(t, "tienda", p.artifactID)
	assert.Equal(t, []string{"a"}, p.modules)
	assert.True(t, p.usesJacoco)
}

func TestMavenModules_SurvivesLoopsAndBrokenPoms(t *testing.T) {
	dir := t.TempDir()
	writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("root", "<modules><module>a</module><module>b/pom.xml</module><module>gone</module></modules>"))
	writeGradleFile(t, filepath.Join(dir, "a", "pom.xml"), pomXML("a", "<modules><module>..</module></modules>"))
	writeGradleFile(t, filepath.Join(dir, "b", "pom.xml"), "<project><artifactId>b</artifactId>")

	var dirs []string
	for _, m := range mavenModules(dir) {
		dirs = append(dirs, m.name)
	}
	assert.Equal(t, []string{"", "a", "b"}, dirs)
}

// "cra analyze ." gives a project path that filepath.Join leaves out.
func TestMaven_RootReportOfTheCurrentDirectory(t *testing.T) {
	dir := writeMavenProject(t, []string{"api"}, []string{".", "api"}, "", 1)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src", "test", "java"), 0o755))
	t.Chdir(dir)

	_, err := runJava(".")

	var incomplete *coverage.IncompleteError
	require.ErrorAs(t, err, &incomplete)
	assert.Equal(t, 2, incomplete.Details.ModulesExpected)
	assert.Empty(t, incomplete.Details.MissingModules)
}
