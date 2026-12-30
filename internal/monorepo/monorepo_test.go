package monorepo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/golang"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/java"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/javascript"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/kotlin"
	_ "github.com/daniel-munoz/code-review-assistant/internal/language/python"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// repo creates a directory with the given files and returns its path.
func repo(t *testing.T, files ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, file := range files {
		write(t, root, file, "")
	}
	return root
}

func write(t *testing.T, root, file, content string) {
	t.Helper()
	path := filepath.Join(root, file)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// find returns the projects as "name: languages" and the number of files
// outside all of them.
func find(t *testing.T, root string, cfg *config.Config) (projects []string, outside int) {
	t.Helper()
	layout, err := Find(cfg, root)
	require.NoError(t, err)
	projects = []string{}
	for _, p := range layout.Projects {
		text := p.Name + ":"
		for _, lang := range p.Languages {
			text += " " + lang.Name()
		}
		projects = append(projects, text)
	}
	return projects, len(layout.Outside)
}

func TestFind_Manifests(t *testing.T) {
	tests := []struct {
		name    string
		files   []string
		want    []string
		outside int
	}{
		{"one per manifest", []string{
			"services/api/go.mod", "services/api/main.go",
			"services/worker/pyproject.toml", "services/worker/app.py",
			"services/old/setup.py", "services/old/old.py",
			"scripts/requirements.txt", "scripts/run.py",
			"web/package.json", "web/index.ts",
			"android/build.gradle.kts", "android/App.kt",
			"shop/pom.xml", "shop/src/main/java/Shop.java",
		}, []string{"android: kotlin", "scripts: python", "services/api: go", "services/old: python", "services/worker: python", "shop: java", "web: javascript"}, 0},
		{"root and nested", []string{"go.mod", "main.go", "tools/go.mod", "tools/gen.go"}, []string{".: go", "tools: go"}, 0},
		{"files outside", []string{"api/go.mod", "api/main.go", "common/util.go", "deploy.py", "README.md", "common/util_test.go"}, []string{"api: go"}, 2},
		{"tsconfig alone", []string{"web/package.json", "web/src/a.ts", "web/src/tsconfig.json", "lib/tsconfig.json", "lib/b.ts"}, []string{"web: javascript"}, 1},
		{"first manifest wins", []string{"app/go.mod", "app/package.json", "app/main.go", "app/a.js"}, []string{"app: go"}, 0},
		{"excluded directories", []string{
			"a/package.json", "a/index.js", "a/node_modules/x/package.json", "a/node_modules/x/x.js", "a/dist/package.json", "a/dist/a.js",
			"testdata/m/go.mod", "testdata/m/m.go", ".hidden/go.mod", ".hidden/h.go",
		}, []string{"a: javascript"}, 1},
		{"without source files", []string{"package.json", "docs/requirements.txt", "docs/a.md", "api/go.mod", "api/main.go", "api/empty/go.mod", "api/empty/x.py"}, []string{"api: go"}, 0},
		{"gradle modules", []string{
			"settings.gradle", "build.gradle", "src/main/java/A.java",
			"core/build.gradle", "core/src/main/java/B.java",
			"frontend/build.gradle", "frontend/package.json", "frontend/index.js",
			"included/settings.gradle.kts", "included/build.gradle.kts", "included/C.kt",
		}, []string{".: java", "frontend: javascript", "included: kotlin"}, 0},
		{"gradle without settings", []string{"a/build.gradle", "a/A.java", "b/build.gradle.kts", "b/B.kt"}, []string{"a: java", "b: kotlin"}, 0},
		{"none", []string{"a/main.go"}, []string{}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projects, outside := find(t, repo(t, tt.files...), config.Default())
			assert.Equal(t, tt.want, projects)
			assert.Equal(t, tt.outside, outside)
		})
	}
}

func TestFind_MavenModules(t *testing.T) {
	root := repo(t, "shop/core/src/main/java/A.java", "shop/core/deep/src/main/java/B.java", "shop/other/pom.xml", "shop/other/src/main/java/C.java")
	module := func(name string) string {
		return "<project><artifactId>x</artifactId><modules><module>" + name + "</module></modules></project>"
	}
	write(t, root, "shop/pom.xml", module("core"))
	write(t, root, "shop/core/pom.xml", module("deep"))
	write(t, root, "shop/core/deep/pom.xml", "<project/>")

	projects, _ := find(t, root, config.Default())
	assert.Equal(t, []string{"shop: java", "shop/other: java"}, projects)
}

func TestFind_JVMLanguageIgnoresNestedProjects(t *testing.T) {
	root := repo(t, "build.gradle", "src/main/java/A.java", "app/settings.gradle", "app/A.kt", "app/B.kt")
	projects, _ := find(t, root, config.Default())
	assert.Equal(t, []string{".: java", "app: kotlin"}, projects)
}

func TestFind_Languages(t *testing.T) {
	root := repo(t, "app/go.mod", "app/main.go", "app/package.json", "app/a.js", "web/package.json", "web/w.js", "x.py", "y.js")

	cfg := config.Default()
	cfg.Language = "javascript"
	projects, outside := find(t, root, cfg)
	assert.Equal(t, []string{"app: javascript", "web: javascript"}, projects)
	assert.Equal(t, 1, outside, "only files of the language count")

	cfg.Language = "all"
	projects, outside = find(t, root, cfg)
	all := " go java javascript kotlin python"
	assert.Equal(t, []string{"app:" + all, "web:" + all}, projects)
	assert.Equal(t, 2, outside)

	cfg.Language = "ruby"
	_, err := Find(cfg, root)
	assert.ErrorContains(t, err, `invalid --language value "ruby"`)
}

func TestFind_OtherLanguages(t *testing.T) {
	layout, err := Find(config.Default(), repo(t, "app/go.mod", "app/package.json", "app/main.go"))
	require.NoError(t, err)
	require.Len(t, layout.Projects[0].Others, 1)
	assert.Equal(t, "javascript", layout.Projects[0].Others[0].Name())
}

func TestFind_ConfigExcludes(t *testing.T) {
	cfg := config.Default()
	cfg.Analysis.ExcludePatterns = append(cfg.Analysis.ExcludePatterns, "examples/**")
	projects, outside := find(t, repo(t, "examples/a/go.mod", "examples/a/main.go", "b/go.mod", "b/main.go"), cfg)
	assert.Equal(t, []string{"b: go"}, projects)
	assert.Zero(t, outside)
}

func TestFind_ConfiguredProjects(t *testing.T) {
	root := repo(t, "billing/go.mod", "billing/main.go", "billing/sub/a.py", "common/c.go", "ignored/go.mod", "ignored/i.go", "empty/x.md")
	cfg := config.Default()
	cfg.Projects = []config.ProjectConfig{
		{Name: "bill", Path: "billing", Shared: []string{"common"}},
		{Name: "sub", Path: "billing/sub", Language: "python"},
		{Name: "empty", Path: "empty", Language: "go"},
	}
	layout, err := Find(cfg, root)
	require.NoError(t, err)
	require.Len(t, layout.Projects, 3, "in the order of the file")
	assert.Equal(t, "bill", layout.Projects[0].Name)
	assert.Equal(t, []string{"sub"}, layout.Projects[0].Nested)
	assert.Equal(t, []string{"common"}, layout.Projects[0].Config.Shared)
	assert.Equal(t, "python", layout.Projects[1].Languages[0].Name())
	assert.Equal(t, []string{"ignored/i.go"}, layout.Outside)
}

func TestFind_ConfiguredProjectProblems(t *testing.T) {
	root := repo(t, "a/x.go", "file.go")
	for name, tt := range map[string]struct {
		project config.ProjectConfig
		want    string
	}{
		"missing directory": {config.ProjectConfig{Name: "n", Path: "nope"}, `project "n": nope is not a directory in ` + root},
		"file":              {config.ProjectConfig{Name: "n", Path: "file.go"}, `project "n": file.go is not a directory`},
		"missing shared":    {config.ProjectConfig{Name: "n", Path: "a", Language: "go", Shared: []string{"lib"}}, `project "n": lib is not a directory`},
		"unknown language":  {config.ProjectConfig{Name: "n", Path: "a"}, `project "n": no manifest file tells its language`},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config.Default()
			cfg.Projects = []config.ProjectConfig{tt.project}
			_, err := Find(cfg, root)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestSelect(t *testing.T) {
	layout, err := Find(config.Default(), repo(t, "a/go.mod", "a/a.go", "b/go.mod", "b/b.go"))
	require.NoError(t, err)

	all, err := layout.Select("all")
	require.NoError(t, err)
	assert.Len(t, all, 2)
	one, err := layout.Select("b")
	require.NoError(t, err)
	require.Len(t, one, 1)
	assert.Equal(t, "b", one[0].Name)

	_, err = layout.Select("c")
	assert.Equal(t, `no project named "c"; use all, or one of a, b`, problem.Line(err))
	_, err = (&Layout{}).Select("all")
	assert.ErrorContains(t, err, "no projects found")
}

func TestExcludesFor(t *testing.T) {
	p := &Project{Path: "services/api", Nested: []string{"tools [old]"}}
	p.Config.ExcludePatterns = []string{"gen/**"}
	patterns := p.Excludes([]string{"*.pb.go", "**/testdata/**", "services/*/legacy/**", "services/api/one.go", "other/**", "services/**/deep/x.go"})

	for file, excluded := range map[string]bool{
		"a.pb.go":            true,
		"x/testdata/a.go":    true,
		"legacy/a.go":        true,
		"x/legacy/a.go":      false,
		"one.go":             true,
		"x/one.go":           false,
		"other/a.go":         false,
		"deep/x.go":          true,
		"a/deep/x.go":        true,
		"gen/a.go":           true,
		"x/gen/a.go":         false,
		"tools [old]/a.go":   true,
		"x/tools [old]/a.go": false,
		"main.go":            false,
	} {
		assert.Equal(t, excluded, parser.ShouldExclude("/p/"+file, "/p", patterns), file)
	}
}

func TestRebase_WholeDirectoryExcluded(t *testing.T) {
	for _, pattern := range []string{"services/**", "services", "**/api/**", "api"} {
		patterns := Rebase([]string{pattern}, "services/api")
		assert.True(t, parser.ShouldExclude("/p/main.go", "/p", patterns), pattern)
	}
	assert.Equal(t, []string{"a/b"}, Rebase([]string{"a/b"}, "."))
}
