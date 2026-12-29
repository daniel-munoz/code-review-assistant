package suggest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlatten(t *testing.T) {
	for _, c := range []struct {
		name, language, code string
		line                 int    // Of the condition, below the start of the function
		jump                 string // Empty for no hint
	}{
		{"go, the last if of a function", "go", `func F(a, b, c bool) {
	if a {
		if b {
			if c {
				println()
			}
		}
	}
}`, 1, "return"},
		{"go, with a return after the if", "go", `func F(a, b, c bool) int {
	if a {
		if b {
			if c {
				return 1
			}
		}
	}
	return 0
}`, 1, "return"},
		{"go, in a loop", "go", `func F(list []int, b bool) {
	for _, x := range list {
		if x > 1 {
			if b {
				println()
			}
		}
	}
	println()
}`, 2, "continue"},
		{"go, code after the if", "go", `func F(a, b, c bool) {
	if a {
		if b {
			if c {
				println()
			}
		}
	}
	println()
}`, 0, ""},
		{"go, an else", "go", `func F(a, b, c bool) {
	if a {
		for b {
			for c {
				println()
			}
		}
	} else {
		println()
	}
}`, 0, ""},
		{"go, another part is as deep", "go", `func F(a, b, c bool) {
	for a {
		for b {
			for c {
			}
		}
	}
	if a {
		for b {
			for c {
			}
		}
	}
}`, 0, ""},
		{"python", "python", `def F(items):
    for x in items:
        if x:
            with x:
                print(x)`, 2, "continue"},
		{"python, an elif", "python", `def F(items):
    for x in items:
        if x:
            with x:
                print(x)
        elif y:
            print(y)`, 0, ""},
		{"javascript", "javascript", `function F(items) {
  for (const x of items) {
    if (x) {
      while (x.next()) {
        f(x);
      }
    }
  }
}`, 2, "continue"},
		{"javascript, a callback", "javascript", `const F = (items) => {
  items.forEach((x) => {
    if (x) {
      while (x.next()) {
        if (x.ok) {
          f(x);
        }
      }
    }
  });
};`, 2, "return"},
		{"kotlin", "kotlin", `fun F(items: List<Int>) {
    for (x in items) {
        if (x > 1) {
            while (true) {
                f(x)
            }
        }
    }
}`, 2, "continue"},
		{"kotlin, the value of a lambda", "kotlin", `fun F(items: List<Int>) {
    items.map {
        if (it > 1) {
            while (true) {
                while (true) {
                    f(it)
                }
            }
        }
    }
}`, 0, ""},
		{"java", "java", `class A {
  void F(List<Integer> items) {
    for (int x : items) {
      if (x > 1) {
        while (true) {
          f(x);
        }
      }
    }
  }
}`, 2, "continue"},
	} {
		t.Run(c.name, func(t *testing.T) {
			prefix := map[string]string{"go": "package p\n"}[c.language]
			start := strings.Count(prefix+c.code[:strings.Index(c.code, "F")], "\n") + 1
			end := strings.Count(prefix+c.code, "\n") + 1
			if c.language == "java" {
				end--
			}
			got := parse(t, c.language, prefix+c.code).Flatten(Function{Name: "F", Line: start, EndLine: end}, 2)
			if c.jump == "" {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			want := fmt.Sprintf("Invert the condition on line %d and %s early. The code in it moves one level out.", start+c.line, c.jump)
			assert.Equal(t, want, got.Message)
			assert.Equal(t, "It reduces the nesting of F from 3 to 2 levels.", got.Reason)
			assert.Equal(t, guardClauses, got.Type)
		})
	}
}

func TestFlatten_SeveralConditions(t *testing.T) {
	code := "package p\nfunc F(a, b, c, d bool) {\n\tif a {\n\t\tif b {\n\t\t\tif c {\n\t\t\t\tfor d {\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t}\n}\n"
	f := Function{Name: "F", Line: 2, EndLine: 11}
	got := parse(t, "go", code).Flatten(f, 2)
	require.NotNil(t, got)
	assert.Equal(t, "Invert the conditions on line 3 and return early, on line 4 and return early. The code in each moves one level out.", got.Message)
	assert.Len(t, got.Regions, 2, "no more than it takes")
	assert.Equal(t, "It reduces the nesting of F from 4 to 2 levels.", got.Reason)

	assert.Nil(t, parse(t, "go", code).Flatten(f, 4), "it is within the limit")
}

// The detector for Go doesn't count what is in an else, so the hint can't
// either.
func TestFlatten_GoElse(t *testing.T) {
	code := "package p\nfunc F(a, b bool) {\n\tif a {\n\t} else {\n\t\tfor b {\n\t\t\tfor b {\n\t\t\t}\n\t\t}\n\t}\n}\n"
	_, depth, _ := parse(t, "go", code).guards(Function{Name: "F", Line: 2, EndLine: 10}, 1)
	assert.Equal(t, 1, depth)
}
