package python

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// project is a set of files, by slash-separated path.
type project map[string]string

// write creates the project in a temporary directory and returns its path.
func (p project) write(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range p {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return root
}

// parseProject parses dir as an analysis does, with the default excludes.
func parseProject(t *testing.T, dir string) (*DependencyAnalyzer, []*parser.FileMetrics) {
	t.Helper()
	lang := &PythonLanguage{}
	files, errs := lang.Parser(1).ParseDirectory(dir, lang.DefaultExcludePatterns(), lang.Extensions(), status.NewSilentReporter())
	require.Empty(t, errs)
	da, err := lang.DependencyAnalyzer(dir)
	require.NoError(t, err)
	require.IsType(t, &DependencyAnalyzer{}, da)
	return da.(*DependencyAnalyzer), files
}

// analyzeDir returns the dependencies of dir by module name.
func analyzeDir(t *testing.T, dir string) map[string]*dependencies.PackageDependencies {
	t.Helper()
	da, files := parseProject(t, dir)
	results, err := da.Analyze(files)
	require.NoError(t, err)

	modules := make(map[string]*dependencies.PackageDependencies)
	for _, r := range results {
		require.NotContains(t, modules, r.PackageName, "module names are unique")
		modules[r.PackageName] = r
	}
	return modules
}

func cyclesIn(t *testing.T, dir string) []*dependencies.CircularDependency {
	t.Helper()
	da, files := parseProject(t, dir)
	cycles, err := da.DetectCircularDependencies(files)
	require.NoError(t, err)
	return cycles
}

const depsFixture = "../../../testdata/python-deps"

func TestDependencies_SrcLayoutFixture(t *testing.T) {
	modules := analyzeDir(t, depsFixture)
	require.Len(t, modules, 4)

	assert.Equal(t, []string{"shop.catalog"}, modules["shop"].InternalImports)

	catalog := modules["shop.catalog"]
	assert.Equal(t, []string{"json", "os.path"}, catalog.StdlibImports)
	assert.Equal(t, []string{"shop.orders"}, catalog.InternalImports)
	assert.Equal(t, []string{"pyyaml"}, catalog.ExternalImports)
	assert.Equal(t, 4, catalog.TotalImports)
	assert.Equal(t, 1, catalog.ExternalImportCount)

	assert.Equal(t, []string{"shop.catalog", "shop.report"}, modules["shop.orders"].InternalImports)
	assert.Equal(t, []string{"google-cloud-storage", "requests"}, modules["shop.report"].ExternalImports)
}

func TestDependencies_FixtureCycle(t *testing.T) {
	cycles := cyclesIn(t, depsFixture)
	require.Len(t, cycles, 1, "imports in functions and under TYPE_CHECKING don't close a cycle")
	assert.ElementsMatch(t, []string{"shop.catalog", "shop.orders"}, cycles[0].Cycle[:2])
}

func TestDependencies_Classification(t *testing.T) {
	tests := []struct {
		name                       string
		files                      project
		module                     string
		stdlib, internal, external []string
	}{
		{
			name: "flat layout",
			files: project{
				"app/__init__.py": "", "app/db.py": "",
				"app/main.py": "import os, app.db\nfrom app import db as d\nimport flask.views, flask\n",
			},
			module: "app.main", stdlib: []string{"os"}, internal: []string{"app.db"}, external: []string{"flask"},
		},
		{
			name: "namespace packages without __init__.py",
			files: project{
				"app/core/db.py": "", "app/main.py": "from app.core import db\nfrom .core.db import x\n",
			},
			module: "app.main", internal: []string{"app.core.db"},
		},
		{
			name: "relative imports climb packages",
			files: project{
				"app/__init__.py": "", "app/util.py": "", "app/a/__init__.py": "", "app/a/x.py": "",
				"app/a/y.py": "from .. import util\nfrom ..util import f\nfrom . import x\nfrom .x import g\nfrom . import *\n",
			},
			module: "app.a.y", internal: []string{"app.a", "app.a.x", "app.util"},
		},
		{
			name: "names from a package that are not modules",
			files: project{
				"app/__init__.py": "VERSION = 1", "app/x.py": "", "app/main.py": "from app import VERSION, x\n",
			},
			module: "app.main", internal: []string{"app", "app.x"},
		},
		{
			name: "excluded modules are still internal",
			files: project{
				"app/__init__.py": "", "tests/helpers.py": "",
				"app/main.py": "from app import _speed\nfrom tests.helpers import h\n",
			},
			module: "app.main", internal: []string{"app", "tests.helpers"},
		},
		{
			name: "a local module shadows the standard library, a plain directory does not",
			files: project{
				"queue.py": "", "platform/deploy.py": "", "main.py": "import queue\nimport platform\n",
			},
			module: "main", stdlib: []string{"platform"}, internal: []string{"queue"},
		},
		{
			name: "a module inside a package does not shadow the standard library",
			files: project{
				"app/__init__.py": "", "app/types.py": "", "app/main.py": "import types\n",
			},
			module: "app.main", stdlib: []string{"types"},
		},
		{
			name: "a directory named like a library is not that library",
			files: project{
				"alembic/env.py": "from alembic import context\n", "docker/build.py": "import docker\n",
				"app.py": "import docker\nfrom alembic import op\n",
			},
			module: "app", external: []string{"alembic", "docker"},
		},
		{
			name:   "scripts import their neighbors",
			files:  project{"scripts/helpers.py": "", "scripts/run.py": "import helpers\n"},
			module: "scripts.run", internal: []string{"scripts.helpers"},
		},
		{
			name:   "a script in a package imports its neighbor",
			files:  project{"scripts/__init__.py": "", "scripts/helpers.py": "", "scripts/run.py": "from helpers import x\n"},
			module: "scripts.run", internal: []string{"scripts.helpers"},
		},
		{
			name: "declared packages with the usual prefixes and suffixes",
			files: project{
				"requirements.txt": "markdown-it-py\npython-frontmatter\npyfoo\n",
				"main.py":          "import __main__, markdown_it, frontmatter, foo\n",
			},
			module: "main", stdlib: []string{"__main__"}, external: []string{"markdown-it-py", "pyfoo", "python-frontmatter"},
		},
		{
			name: "undeclared packages use known names",
			files: project{
				"main.py": "import yaml\nfrom PIL import Image\nimport numpy as np\nimport cv2\n",
			},
			module: "main", external: []string{"numpy", "opencv-python", "pillow", "pyyaml"},
		},
		{
			name: "declared variants win over the usual package",
			files: project{
				"requirements.txt": "psycopg2-binary==2.9\nopencv_python.headless\n",
				"main.py":          "import psycopg2, cv2\n",
			},
			module: "main", external: []string{"opencv-python-headless", "psycopg2-binary"},
		},
		{
			name: "namespace libraries count per declared package",
			files: project{
				"requirements.txt": "google-cloud-storage\ngoogle-cloud-bigquery\nflask\nflask-cors\n",
				"main.py":          "from google.cloud import storage, bigquery\nimport google.cloud.storage.blob\nfrom flask import cors\n",
			},
			module: "main", external: []string{"flask", "google-cloud-bigquery", "google-cloud-storage"},
		},
		{
			name: "monorepo with two projects that share a package name",
			files: project{
				"a/pyproject.toml": "", "a/src/app/__init__.py": "", "a/src/app/m.py": "import app.n\nimport common\n", "a/src/app/n.py": "",
				"b/pyproject.toml": "", "b/src/app/__init__.py": "", "b/src/app/n.py": "", "b/src/common/__init__.py": "",
			},
			module: "a.src.app.m", internal: []string{"a.src.app.n", "b.src.common"},
		},
		{
			name: "a package with its own requirements is still a package",
			files: project{
				"app/__init__.py": "", "app/requirements.txt": "", "app/types.py": "", "app/x.py": "",
				"app/main.py": "import types\nimport app.x\n",
			},
			module: "app.main", stdlib: []string{"types"}, internal: []string{"app.x"},
		},
		{
			name: "src and root modules with the same name stay apart",
			files: project{
				"src/tool.py": "import json\n", "tool.py": "import os\n",
			},
			module: "tool.py", stdlib: []string{"os"},
		},
		{
			name:   "nothing imported",
			files:  project{"main.py": "from __future__ import annotations\n"},
			module: "main",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			modules := analyzeDir(t, tt.files.write(t))
			got := modules[tt.module]
			require.NotNil(t, got, "modules: %v", modules)
			assert.Equal(t, tt.stdlib, got.StdlibImports, "stdlib")
			assert.Equal(t, tt.internal, got.InternalImports, "internal")
			assert.Equal(t, tt.external, got.ExternalImports, "external")
			assert.Equal(t, len(tt.stdlib)+len(tt.internal)+len(tt.external), got.TotalImports)
			assert.Equal(t, len(tt.external), got.ExternalImportCount)
		})
	}
}

func TestDependencies_AnalyzeInsidePackage(t *testing.T) {
	root := project{
		"app/__init__.py": "", "app/core/__init__.py": "", "app/core/db.py": "",
		"app/core/main.py": "import app.core.db\nimport app.other\n", "app/other.py": "",
	}.write(t)

	modules := analyzeDir(t, filepath.Join(root, "app", "core"))
	require.Contains(t, modules, "app.core.main")
	assert.Equal(t, []string{"app.core.db", "app.other"}, modules["app.core.main"].InternalImports)
}

func TestDependencies_RelativeProjectPath(t *testing.T) {
	root := project{"app/__init__.py": "", "app/a.py": "from . import b\n", "app/b.py": ""}.write(t)
	t.Chdir(root)
	assert.Equal(t, []string{"app.b"}, analyzeDir(t, ".")["app.a"].InternalImports)
}

func TestDependencies_Cycles(t *testing.T) {
	tests := []struct {
		name  string
		files project
		want  []string // Modules of the only cycle, or nil for none
	}{
		{
			name:  "absolute and relative",
			files: project{"p/__init__.py": "", "p/a.py": "import p.b", "p/b.py": "from .c import x", "p/c.py": "from . import a"},
			want:  []string{"p.a", "p.b", "p.c"},
		},
		{
			name:  "package that re-exports a module using it",
			files: project{"p/__init__.py": "from .a import x\nV = 1", "p/a.py": "from p import V\nx = V"},
			want:  []string{"p", "p.a"},
		},
		{
			name:  "module that imports a sibling through its package",
			files: project{"p/__init__.py": "from .a import x", "p/a.py": "from . import b", "p/b.py": ""},
		},
		{
			name:  "class body and try run at import",
			files: project{"a.py": "class A:\n    import b\n", "b.py": "try:\n    import a\nexcept ImportError:\n    a = None\n"},
			want:  []string{"a", "b"},
		},
		{
			name:  "function, lambda-free method and async function",
			files: project{"a.py": "class A:\n    async def f(self):\n        import b\n", "b.py": "import a"},
		},
		{
			name:  "typing.TYPE_CHECKING",
			files: project{"a.py": "import typing\nif typing.TYPE_CHECKING:\n    import b\n", "b.py": "import a"},
		},
		{
			name:  "else of TYPE_CHECKING runs",
			files: project{"a.py": "if TYPE_CHECKING:\n    pass\nelse:\n    import b\n", "b.py": "import a"},
			want:  []string{"a", "b"},
		},
		{
			name:  "main guard",
			files: project{"a.py": "if __name__ == \"__main__\":\n    import b\n", "b.py": "import a"},
		},
		{
			name:  "imported both lazily and at the top",
			files: project{"a.py": "def f():\n    import b\nimport b\n", "b.py": "import a"},
			want:  []string{"a", "b"},
		},
		{
			name:  "module that names itself",
			files: project{"p/__init__.py": "from p import V", "p/a.py": "import p.a"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cycles := cyclesIn(t, tt.files.write(t))
			if tt.want == nil {
				assert.Empty(t, cycles)
				return
			}
			require.Len(t, cycles, 1)
			assert.ElementsMatch(t, tt.want, cycles[0].Cycle[:len(cycles[0].Cycle)-1])
		})
	}
}

func TestDependencies_Graph(t *testing.T) {
	a, files := parseProject(t, filepath.Join("..", "..", "..", "testdata", "python-deps"))
	graph, err := a.DependencyGraph(files)
	require.NoError(t, err)

	assert.Equal(t, []dependencies.GraphEdge{
		{From: "shop", To: "shop.catalog"},
		{From: "shop.catalog", To: "shop.orders", Cyclic: true},
		{From: "shop.orders", To: "shop.catalog", Cyclic: true},
		{From: "shop.orders", To: "shop.report"},
		{From: "shop.report", To: "shop.orders"}, // deferred, so it is not a cycle
	}, graph.Filter([]string{dependencies.KindInternal}).Edges)
	assert.Contains(t, graph.Edges, dependencies.GraphEdge{From: "shop.report", To: "external:requests"})
}
