package jvm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/coverage"
)

const shopParent = `<parent><groupId>org.example</groupId><artifactId>example-parent</artifactId><version>1</version></parent>`

// withEffectivePom lets the fake Maven of the project answer what the parents
// of its pom.xml add. Without a body it fails.
func withEffectivePom(t *testing.T, dir, body string) {
	t.Helper()
	path := filepath.Join(dir, "mvnw")
	script, err := os.ReadFile(path)
	require.NoError(t, err)
	answer := "echo 'Non-resolvable parent POM'\nexit 1"
	if body != "" {
		answer = "cat > \"$out\" <<'EOF'\n" + body + "\nEOF\nexit 0"
	}
	help := "#!/bin/sh\ncase \"$*\" in *effective-pom*)\nfor a in \"$@\"; do case \"$a\" in -Doutput=*) out=\"${a#*=}\" ;; esac; done\necho asked > asked.txt\n" + answer + "\n;; esac\n"
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(script), "#!/bin/sh\n", help, 1)), 0o755))
}

func TestMaven_PluginInAParent(t *testing.T) {
	for name, effective := range map[string]string{
		"one project":     pomXML("shop", jacocoPlugin),
		"several modules": "<projects>" + strings.TrimPrefix(pomXML("shop", "")+pomXML("shop-api", jacocoPlugin), `<?xml version="1.0"?>`) + "</projects>",
	} {
		t.Run(name, func(t *testing.T) {
			effective = strings.ReplaceAll(effective, `<?xml version="1.0"?>`, "")
			dir := writeMavenProject(t, nil, []string{"."}, "", 0)
			writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("shop", shopParent))
			withEffectivePom(t, dir, effective)

			results, err := runJava(dir)

			require.NoError(t, err)
			assert.Len(t, results, 1)
		})
	}
}

// A parent can also only choose the version of a plugin, or use it for a site.
func TestMaven_ParentWithoutThePlugin(t *testing.T) {
	plugin := strings.TrimSuffix(strings.TrimPrefix(jacocoPlugin, "<build>"), "</build>")
	for name, effective := range map[string]string{
		"not there":           pomXML("shop", ""),
		"only its version":    pomXML("shop", "<build><pluginManagement>"+plugin+"</pluginManagement></build>"),
		"only in a report":    pomXML("shop", "<reporting>"+plugin+"</reporting>"),
		"only in a profile":   pomXML("shop", "<profiles><profile><build>"+plugin+"</build></profile></profiles>"),
		"parent not resolved": "",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeMavenProject(t, nil, []string{"."}, "", 0)
			writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("shop", shopParent))
			withEffectivePom(t, dir, effective)

			_, err := runJava(dir)

			var unavailable *coverage.UnavailableError
			require.ErrorAs(t, err, &unavailable)
			assert.Contains(t, unavailable.Reason, "jacoco-maven-plugin")
			assert.Equal(t, effective == "", strings.Contains(unavailable.Reason, "Non-resolvable parent POM"), unavailable.Reason)
			assert.NoFileExists(t, filepath.Join(dir, "args.txt"), "the tests didn't run")
		})
	}
}

// Maven takes seconds to answer, so CRA only asks if it can't know.
func TestMaven_AsksOnlyAboutOtherParents(t *testing.T) {
	dir := writeMavenProject(t, []string{"api"}, []string{"api"}, "", 0)
	withEffectivePom(t, dir, pomXML("shop", ""))
	_, err := runJava(dir)
	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(dir, "asked.txt"), "it has the plugin")

	writeGradleFile(t, filepath.Join(dir, "pom.xml"), pomXML("shop", "<modules><module>api</module></modules>"))
	writeGradleFile(t, filepath.Join(dir, "api", "pom.xml"), pomXML("shop-api", "<parent><artifactId>shop</artifactId></parent>"))
	_, err = runJava(dir)
	require.Error(t, err)
	assert.NoFileExists(t, filepath.Join(dir, "asked.txt"), "the parent is in the project")
}

func TestDetectCoverageTask_ConventionPlugins(t *testing.T) {
	const xml = "\ntasks.jacocoTestReport { reports { xml.required = true } }\n"
	const script = "build-logic/conventions/src/main/kotlin/shop.coverage.gradle.kts"
	included := map[string]string{"settings.gradle.kts": "pluginManagement {\n  includeBuild(\"build-logic\")\n}\n"}
	for name, tt := range map[string]struct {
		files map[string]string
		task  string
		wants string // In the message, if there is no task
	}{
		"script in an included build":  {map[string]string{script: "plugins {\n  jacoco\n}" + xml}, "jacocoTestReport", ""},
		"XML turned on in the project": {map[string]string{script: "plugins {\n  jacoco\n}", "build.gradle.kts": xml}, "jacocoTestReport", ""},
		"XML in a block":               {map[string]string{script: "plugins {\n  jacoco\n}\nreports {\n  xml {\n    required.set(true)\n  }\n}"}, "jacocoTestReport", ""},
		"Kover":                        {map[string]string{script: "plugins { id(\"org.jetbrains.kotlinx.kover\") }"}, "koverXmlReport", ""},
		"plugin class in Kotlin":       {map[string]string{"buildSrc/src/main/kotlin/Coverage.kt": "project.pluginManager.apply(\"jacoco\")\nreports.xml.required.set(true)"}, "jacocoTestReport", ""},
		"plugin class in Java":         {map[string]string{"buildSrc/src/main/java/Coverage.java": "project.getPlugins().apply(JacocoPlugin.class);\nr.getXml().getRequired().set(true);"}, "jacocoTestReport", ""},
		"script in Groovy":             {map[string]string{"buildSrc/src/main/groovy/shop.gradle": "apply plugin: 'jacoco'\njacocoTestReport { reports { xml.enabled true } }"}, "jacocoTestReport", ""},
		"XML is off":                   {map[string]string{script: "plugins {\n  jacoco\n}"}, "", "shop.coverage.gradle.kts"},
		"XML is turned off":            {map[string]string{script: "plugins {\n  jacoco\n}\nreports { xml.required = false }"}, "", "xml.required = true"},
		"XML of an aggregate report":   {map[string]string{script: "plugins {\n  jacoco\n}", "build-logic/a.gradle.kts": "plugins { id(\"jacoco-report-aggregation\") }\nreports { xml.required = true }"}, "", "xml.required = true"},
		"commented out":                {map[string]string{script: "plugins {\n  // jacoco\n}" + xml}, "", "no coverage plugin detected"},
		"output of the build":          {map[string]string{"buildSrc/build/tmp/a.gradle.kts": "plugins {\n  jacoco\n}" + xml}, "", "no coverage plugin detected"},
		"build that isn't included":    {map[string]string{"other/src/main/kotlin/a.gradle.kts": "plugins {\n  jacoco\n}" + xml}, "", "no coverage plugin detected"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, files := range []map[string]string{included, tt.files} {
				for path, content := range files {
					writeGradleFile(t, filepath.Join(dir, filepath.FromSlash(path)), content)
				}
			}
			task, err := detectCoverageTask(dir)
			if tt.task != "" {
				require.NoError(t, err)
				assert.Equal(t, tt.task, task.name)
				return
			}
			var unavailable *coverage.UnavailableError
			require.ErrorAs(t, err, &unavailable)
			assert.Contains(t, unavailable.Reason, tt.wants)
		})
	}
}
