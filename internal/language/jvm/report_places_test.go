package jvm

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeListingGradle creates a build with JaCoCo and a fake Gradle that, like
// the init script, lists the reports: their paths in the project, by module.
// It writes those in written, and exits with code.
func writeListingGradle(t *testing.T, listed map[string]string, written []string, code int) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    -PcraReportList=*) list="${arg#*=}" ;;
  esac
done
`
	for module, report := range listed {
		writeGradleFile(t, filepath.Join(dir, module, "build.gradle"), "plugins { id 'jacoco' }\n")
		script += fmt.Sprintf("printf '%%s\\t%%s\\n' '%s' '%s' >> \"$list\"\n", filepath.Join(dir, module), filepath.Join(dir, report))
	}
	for _, report := range written {
		path := filepath.Join(dir, report)
		script += fmt.Sprintf("mkdir -p '%s'\ncat > '%s' <<'EOF'\n%s\nEOF\n", filepath.Dir(path), path, fmt.Sprintf(jacocoReportXML, "alpha"))
	}
	writeGradleFile(t, filepath.Join(dir, "gradlew"), script+fmt.Sprintf("exit %d\n", code))
	require.NoError(t, os.Chmod(filepath.Join(dir, "gradlew"), 0o755))
	return dir
}

func makeOld(t *testing.T, path string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
}

func TestGradle_ReportInACustomPlace(t *testing.T) {
	place := filepath.Join("build", "reports", "jacoco", "jacocoTestReport.xml")
	dir := writeListingGradle(t, map[string]string{"": place}, []string{place}, 0)
	// From before the build got its custom place
	writeGradleFile(t, filepath.Join(dir, jacocoReportPath("")), fmt.Sprintf(jacocoReportXML, "old"))

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Equal(t, []string{"com.example.alpha"}, packagePaths(results))
}

// Gradle leaves a report alone if nothing changed since the last run.
func TestGradle_UpToDateReportInACustomPlace(t *testing.T) {
	place := filepath.Join("coverage", "server.xml")
	dir := writeListingGradle(t, map[string]string{"server": place}, nil, 0)
	writeGradleFile(t, filepath.Join(dir, place), fmt.Sprintf(jacocoReportXML, "alpha"))
	makeOld(t, filepath.Join(dir, place))

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Equal(t, []string{"com.example.alpha"}, packagePaths(results))
}

// A report outside its module still counts for that module.
func TestGradle_FailedRunWithCustomPlaces(t *testing.T) {
	server, client := filepath.Join("coverage", "server.xml"), filepath.Join("coverage", "client.xml")
	dir := writeListingGradle(t, map[string]string{"server": server, "client": client}, []string{server}, 1)
	for _, module := range []string{"server", "client"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, module, "src", "test"), 0o755))
	}

	_, incomplete := runIncomplete(t, dir)

	assert.Equal(t, 1, incomplete.ModulesReported)
	require.Len(t, incomplete.MissingModules, 1)
	assert.Equal(t, "client", incomplete.MissingModules[0].Name)
}

func TestFirstDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "real", "server", "api"), 0o755))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(filepath.Join(dir, "real"), link))
	t.Chdir(filepath.Join(dir, "real"))

	for _, tt := range []struct{ project, path, want string }{
		{link, filepath.Join(dir, "real", "server", "api"), "server"},
		{".", filepath.Join(dir, "real", "server"), "server"},
		{".", "server", "server"},
		{".", filepath.Join(dir, "real"), rootModule},
		{"server", dir, rootModule},
	} {
		assert.Equal(t, tt.want, firstDirectory(tt.project, tt.path), "%s in %s", tt.path, tt.project)
	}
}

func TestGradle_ListedReportIsMissing(t *testing.T) {
	place := filepath.Join("build", "cov", "all.xml")
	_, err := runJava(writeListingGradle(t, map[string]string{"": place}, nil, 0))
	assert.ErrorContains(t, err, "no coverage report found")
	assert.ErrorContains(t, err, place)
	assert.NotContains(t, err.Error(), "xml.required")
}

func TestMaven_ReportInACustomPlace(t *testing.T) {
	for name, place := range map[string]string{
		"in target":            filepath.Join("api", "target", "cov", "jacoco.xml"),
		"elsewhere in modules": filepath.Join("api", "reports", "coverage", "jacoco.xml"),
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeMavenProject(t, []string{"api"}, nil, "", 0)
			addToMaven(t, dir, place, "custom")
			// From before the build got its custom place
			old := filepath.Join(dir, mavenReport("api"))
			writeGradleFile(t, old, fmt.Sprintf(jacocoReportXML, "old"))
			makeOld(t, old)

			results, err := runJava(dir)

			require.NoError(t, err)
			assert.Equal(t, []string{"com.example.custom"}, packagePaths(results))
		})
	}
}

// The build can write reports of its own, such as one for all modules together.
func TestMaven_CountsEachModuleOnce(t *testing.T) {
	dir := writeMavenProject(t, []string{"api", "all"}, []string{"api"}, "", 0)
	addToMaven(t, dir, filepath.Join("all", "target", "site", "jacoco-aggregate", "jacoco.xml"), "aggregate")
	addToMaven(t, dir, filepath.Join("api", "target", "cov", "jacoco.xml"), "copy")

	results, err := runJava(dir)

	require.NoError(t, err)
	assert.Equal(t, []string{"com.example.api"}, packagePaths(results))
}

// addToMaven makes the fake Maven write one more report, before the others.
func addToMaven(t *testing.T, dir, report, pkg string) {
	t.Helper()
	path := filepath.Join(dir, "mvnw")
	script, err := os.ReadFile(path)
	require.NoError(t, err)
	const shebang = "#!/bin/sh\n"
	write := fmt.Sprintf("mkdir -p '%s'\ncat > '%s' <<'EOF'\n%s\nEOF\n", filepath.Dir(report), report, fmt.Sprintf(jacocoReportXML, pkg))
	require.NoError(t, os.WriteFile(path, []byte(shebang+write+string(script[len(shebang):])), 0o755))
}
