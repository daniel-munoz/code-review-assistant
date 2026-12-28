package python

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadManifest(t *testing.T) {
	tests := []struct {
		name     string
		files    project
		wantName string
		want     []string
	}{
		{name: "no manifest", files: project{}, want: []string{}},
		{
			name: "project tables",
			files: project{"pyproject.toml": `
[project]
name = "My.App"
dependencies = ["Flask>=3", "my-app[db]", "typing_extensions; python_version < '3.11'", "tool @ https://example.com/tool.whl"]
[project.optional-dependencies]
db = ["psycopg2-binary[pool]~=2.9"]
[dependency-groups]
test = ["pytest>8", {include-group = "lint"}]
lint = ["ruff"]
`},
			wantName: "my-app",
			want:     []string{"flask", "psycopg2-binary", "pytest", "ruff", "tool", "typing-extensions"},
		},
		{
			name: "poetry tables",
			files: project{"pyproject.toml": `
[tool.poetry]
name = "poems"
[tool.poetry.dependencies]
python = "^3.11"
requests = "^2.31"
celery = {version = "^5", extras = ["redis"]}
[tool.poetry.dev-dependencies]
black = "*"
[tool.poetry.group.test.dependencies]
pytest = "*"
`},
			wantName: "poems",
			want:     []string{"black", "celery", "pytest", "requests"},
		},
		{
			name: "requirements syntax",
			files: project{
				"requirements.txt": "\ufeff# comment\nDjango==5.0  # pinned\n\n--index-url https://example.com/simple\n" +
					"-r requirements/base.txt\n-c constraints.txt\n-e .\n./vendor/local.whl\nvendor/other.whl\n" +
					"-e git+https://example.com/x.git#egg=Egg_Name&subdirectory=y\nredis \\\n  >=5 \\\n  --hash=sha256:abc\n",
				"requirements/base.txt": "--requirement=../requirements.txt\ncelery[redis]>=5\n",
				"constraints.txt":       "unused==1\n",
			},
			want: []string{"celery", "django", "egg-name", "redis"},
		},
		{
			name: "both files are merged",
			files: project{
				"pyproject.toml":   "[project]\nname = \"x\"\ndependencies = [\"flask\"]\n",
				"requirements.txt": "Flask==3.0\ngunicorn\n",
			},
			wantName: "x",
			want:     []string{"flask", "gunicorn"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := readManifest(tt.files.write(t))
			require.NoError(t, err)
			assert.Equal(t, tt.wantName, m.name)
			assert.Equal(t, tt.want, m.declaredNames())
		})
	}
}

func TestReadManifest_InvalidTOMLKeepsRequirements(t *testing.T) {
	root := project{"pyproject.toml": "[project\n", "requirements.txt": "flask\n", "main.py": "import flask\n"}.write(t)

	m, err := readManifest(root)
	require.ErrorContains(t, err, "pyproject.toml")
	assert.Equal(t, []string{"flask"}, m.declaredNames())

	assert.Equal(t, []string{"flask"}, analyzeDir(t, root)["main"].ExternalImports, "a broken manifest doesn't stop the analysis")
}

func TestDeclaredDependencies(t *testing.T) {
	da, err := NewDependencyAnalyzer(depsFixture)
	require.NoError(t, err)
	assert.Equal(t, []string{"google-cloud-storage", "pytest", "pyyaml", "requests"}, da.DeclaredDependencies())
}
