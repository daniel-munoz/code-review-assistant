package duplicates

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var limits = Limits{Lines: 5, Tokens: 20}

// find reads the sources as files a, b, c... of a language, and describes the
// groups in them: "exact a:1-9 b:3-11".
func find(t *testing.T, language, extension string, limits Limits, sources ...string) []string {
	t.Helper()
	var files []File
	for i, source := range sources {
		path := string(rune('a'+i)) + extension
		code, err := Read(language, path, []byte(source))
		require.NoError(t, err)
		files = append(files, File{Path: path, Code: code})
	}
	found := []string{}
	for _, group := range Find(files, limits) {
		text := "similar"
		if group.Exact {
			text = "exact"
		}
		for _, p := range group.Places {
			text += fmt.Sprintf(" %s:%d-%d", strings.TrimSuffix(p.Path, extension), p.Line, p.EndLine)
		}
		found = append(found, text)
	}
	return found
}

func findGo(t *testing.T, sources ...string) []string {
	t.Helper()
	return find(t, "go", ".go", limits, sources...)
}

// sample is a function in one language, and what changes it into a copy with
// other names and into one with another structure.
type sample struct {
	language, extension, source string
	renames                     []string // Old and new, in turn
	edit                        [2]string
}

var samples = []sample{
	{"go", ".go", `package a

import "fmt"

func total(items []item, limit int) int {
	sum := 0
	// Skip what is too large
	for _, it := range items {
		if it.size > limit {
			continue
		}
		sum += it.size * 2
	}
	fmt.Println("total", sum)
	return sum
}
`, []string{"total", "count", "items", "rows", "sum", "n", "* 2", "* 3"}, [2]string{"it.size > limit", "it.size >= limit"}},

	{"python", ".py", `import os

def total(items, limit):
    """Add the sizes."""
    sum = 0
    for it in items:
        # Skip what is too large
        if it.size > limit:
            continue
        sum += it.size * 2
    print("total", sum)
    return sum
`, []string{"total", "count", "items", "rows", "sum", "n", "Add the sizes", "Something else"}, [2]string{"it.size > limit", "it.size >= limit"}},

	{"javascript", ".ts", `import { a } from 'b';

export function total(items: Item[], limit: number): number {
  let sum = 0;
  for (const it of items) {
    // Skip what is too large
    if (it.size > limit) {
      continue;
    }
    sum += it.size * 2;
  }
  console.log('total', sum);
  return sum;
}
`, []string{"total", "count", "items", "rows", "sum", "n"}, [2]string{"it.size > limit", "it.size >= limit"}},

	{"kotlin", ".kt", `package a

import b.C

fun total(items: List<Item>, limit: Int): Int {
    var sum = 0
    for (it in items) {
        // Skip what is too large
        if (it.size > limit) {
            continue
        }
        sum += it.size * 2
    }
    println("total" + sum)
    return sum
}
`, []string{"total", "count", "items", "rows", "sum", "n"}, [2]string{"it.size > limit", "it.size >= limit"}},

	{"java", ".java", `package a;

import b.C;

class A {
    int total(List<Item> items, int limit) {
        int sum = 0;
        for (Item it : items) {
            // Skip what is too large
            if (it.size > limit) {
                continue;
            }
            sum += it.size * 2;
        }
        System.out.println("total" + sum);
        return sum;
    }
}
`, []string{"total", "count", "items", "rows", "sum", "n"}, [2]string{"it.size > limit", "it.size >= limit"}},
}

func TestFind_EveryLanguage(t *testing.T) {
	for _, s := range samples {
		t.Run(s.language, func(t *testing.T) {
			require.Contains(t, s.source, s.edit[0])
			whole := func(source string) string {
				lines := strings.Split(strings.TrimSpace(source), "\n")
				for i, line := range lines {
					if strings.Contains(line, "total") || strings.HasPrefix(line, "class") {
						return fmt.Sprintf("%d-%d", i+1, len(lines))
					}
				}
				return ""
			}
			lines := whole(s.source)

			assert.Equal(t, []string{"exact a:" + lines + " b:" + lines}, find(t, s.language, s.extension, limits, s.source, s.source))

			renamed := strings.NewReplacer(s.renames...).Replace(s.source)
			require.NotEqual(t, s.source, renamed)
			assert.Equal(t, []string{"similar a:" + lines + " b:" + lines}, find(t, s.language, s.extension, limits, s.source, renamed))

			edited := strings.Replace(s.source, s.edit[0], s.edit[1], 1)
			assert.Empty(t, find(t, s.language, s.extension, limits, s.source, edited), "another operator is another structure")
		})
	}
}

// goFunc returns a file with one function.
func goFunc(statements string) string {
	return "package a\n\nfunc f() {\n" + statements + "\n}\n"
}

const body = `	a := load(1, 2)
	b := a.next()
	if b == nil {
		return
	}
	a.save(b, a)
	b.close()`

func TestFind_PartOfAFunction(t *testing.T) {
	first := goFunc("\tstart()\n\tbegin(1)\n" + body + "\n\tgo done()")
	second := goFunc(body + "\n\tif x {\n\t\ty()\n\t}")
	assert.Equal(t, []string{"exact a:6-12 b:4-10"}, findGo(t, first, second))
}

func TestFind_CommentsAndBlankLines(t *testing.T) {
	spaced := strings.Replace(body, "\n\ta.save", "\n\n\t// Keep it\n\n\ta.save", 1)
	assert.Equal(t, []string{"exact a:3-11 b:3-14"}, findGo(t, goFunc(body), goFunc(spaced)))
}

func TestFind_NamesDifferTheSameWay(t *testing.T) {
	other := strings.NewReplacer("a := ", "x := ", "a.", "x.", ", a)", ", x)").Replace(body)
	assert.Equal(t, []string{"similar a:3-11 b:3-11"}, findGo(t, goFunc(body), goFunc(other)))

	swapped := strings.Replace(body, "a.save(b, a)", "a.save(a, b)", 1)
	assert.Equal(t, []string{"exact a:4-8 b:4-8"}, findGo(t, goFunc(body), goFunc(swapped)), "only up to the swapped names")
}

func TestFind_PartWhereNamesDifferTheSameWay(t *testing.T) {
	// The last statement has the same shape, but not the same use of names
	first, second := goFunc(body+"\n\ta.end(b)"), goFunc(body+"\n\tb.end(a)")
	assert.Equal(t, []string{"exact a:4-10 b:4-10"}, findGo(t, first, second))

	first, second = goFunc("\tz := g(z)\n"+body), goFunc("\tz := g(y)\n"+body)
	assert.Equal(t, []string{"exact a:5-11 b:5-11"}, findGo(t, first, second), "the first statement")
}

func TestFind_MinimumSize(t *testing.T) {
	source := goFunc(body)
	tests := map[string]struct {
		limits Limits
		found  bool
	}{
		"as long as the limits": {Limits{Lines: 7, Tokens: 35}, true},
		"too few lines":         {Limits{Lines: 8, Tokens: 1}, false},
		"too few tokens":        {Limits{Lines: 1, Tokens: 36}, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			// The rest differs, so that the functions don't match as a whole
			assert.Equal(t, tt.found, len(find(t, "go", ".go", tt.limits, source, goFunc(body+"\n\tgo z()"))) > 0)
		})
	}
}

func TestFind_SeveralPlaces(t *testing.T) {
	assert.Equal(t, []string{"exact a:3-11 b:3-11 c:3-11"}, findGo(t, goFunc(body), goFunc(body), goFunc(body)))

	twice := goFunc(body) + strings.TrimPrefix(goFunc(body), "package a\n")
	assert.Equal(t, []string{"exact a:3-11 a:13-21"}, findGo(t, twice), "in one file")
}

func TestFind_SmallerGroupInALargerOne(t *testing.T) {
	more := "\n\tif c {\n\t\tz(a, b)\n\t}"
	large := goFunc(body + more)
	assert.Equal(t, []string{"exact a:3-14 b:3-14"}, findGo(t, large, large), "without another place")
	assert.Equal(t, []string{"exact a:3-14 b:3-14", "exact a:4-10 b:4-10 c:4-10"}, findGo(t, large, large, goFunc(body+"\n\tgo z()")))
}

func TestFind_RepeatedStatements(t *testing.T) {
	calls := strings.Repeat("\tput(1, a)\n", 20)
	assert.Equal(t, []string{"exact a:4-13 a:14-23"}, findGo(t, goFunc(calls)), "places don't overlap")
}

func TestFind_LongRepetition(t *testing.T) {
	// More statements in a row than are compared at once
	calls := strings.Repeat("\tput(1, a)\n", 3000)
	groups := findGo(t, "package a\n\nfunc f() {\n\tx := 1\n"+calls+"}\n", "package a\n\nfunc g() {\n\ty()\n"+calls+"}\n")
	assert.Equal(t, "exact a:5-3004 b:5-3004", groups[0])
}

func TestFind_Imports(t *testing.T) {
	imports := "import a.b.C;\nimport a.b.D;\nimport a.b.E;\nimport a.b.F;\nimport a.b.G;\nimport a.b.H;\n"
	assert.Empty(t, find(t, "java", ".java", limits, imports, imports))
}

func TestFind_SyntaxError(t *testing.T) {
	broken := goFunc(body) + "\nfunc g() {\n\tif ) x {\n}\n"
	assert.Equal(t, []string{"exact a:3-11 b:3-11"}, findGo(t, goFunc(body), broken))
}

func TestFind_SwitchCases(t *testing.T) {
	kotlin := `fun f() {
    list.forEach { x ->
        val a = load(1, x)
        if (a == null) {
            stop()
        }
        a.save(x, a, 5)
        a.close(x)
    }
}
`
	other := strings.Replace(kotlin, "a.close(x)\n    }", "a.close(x)\n        z = 1\n    }", 1)
	assert.Equal(t, []string{"exact a:3-8 b:3-8"}, find(t, "kotlin", ".kt", limits, kotlin, other), "in a lambda")

	javascript := `function f() {
  switch (a) {
    case 1:
      b = load(1, a);
      if (b) {
        stop();
      }
      b.save(a, b, 5);
      break;
  }
}
`
	other = strings.Replace(javascript, "case 1:", "case x.y:", 1)
	assert.Equal(t, []string{"exact a:4-9 b:4-9"}, find(t, "javascript", ".ts", limits, javascript, other), "in a case")
}

func TestCode_Lines(t *testing.T) {
	code, err := Read("go", "a.go", []byte("package a\n\n// Comment\nvar q = `x\n\ny`\n\nfunc f() {}\n"))
	require.NoError(t, err)
	assert.Equal(t, []int{4, 6, 8}, code.LinesBetween(2, 9))
	assert.Equal(t, []int{1}, code.LinesBetween(1, 3))
}
