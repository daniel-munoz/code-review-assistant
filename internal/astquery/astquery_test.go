package astquery

import (
	"bytes"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// matches compiles query and runs it on content, saved as path.
func matches(t *testing.T, language, query, path, content string) []Match {
	t.Helper()
	q, err := Compile(language, query)
	require.NoError(t, err)
	file, err := Parse(language, path, []byte(content))
	require.NoError(t, err)
	defer file.Close()
	set, err := NewSet([]*Query{q})
	require.NoError(t, err)
	return set.Matches(file)[0]
}

func TestMatches_EveryLanguage(t *testing.T) {
	tests := []struct{ language, query, path, content, capture, want string }{
		{"go", `(call_expression function: (identifier) @fn)`, "a.go", "package a\n\nfunc f() { panic(1) }\n", "fn", "panic"},
		{"python", `(call function: (identifier) @fn)`, "a.py", "\n\nprint(1)\n", "fn", "print"},
		{"javascript", `(call_expression function: (identifier) @fn)`, "a.js", "\n\neval(1)\n", "fn", "eval"},
		{"javascript", `(as_expression) @cast`, "a.ts", "\n\nlet x = y as any\n", "cast", "y as any"},
		{"javascript", `(jsx_attribute (property_identifier) @attr)`, "a.tsx", "\n\nconst x = <a href='b' />\n", "attr", "href"},
		{"javascript", `(jsx_attribute (property_identifier) @attr)`, "a.jsx", "\n\nconst x = <a href='b' />\n", "attr", "href"},
		{"kotlin", `(call_expression (identifier) @fn)`, "a.kt", "\n\nval x = println(1)\n", "fn", "println"},
		{"java", `(method_invocation name: (identifier) @fn)`, "A.java", "class A {\n int x =\n  f(1); }\n", "fn", "f"},
	}
	for _, tt := range tests {
		t.Run(tt.language+" "+tt.path, func(t *testing.T) {
			got := matches(t, tt.language, tt.query, tt.path, tt.content)
			require.Len(t, got, 1)
			assert.Equal(t, 3, got[0].Line)
			assert.Equal(t, 3, got[0].EndLine)
			assert.Equal(t, tt.want, got[0].Text(tt.capture))
			assert.Empty(t, got[0].Text("other"))
		})
	}
}

// The TypeScript grammar has no JSX nodes, so such a query can't match there.
func TestMatches_QueryForAnotherGrammarOfTheLanguage(t *testing.T) {
	assert.Empty(t, matches(t, "javascript", `(jsx_attribute) @attr`, "a.ts", "let x = 1\n"))
}

func TestMatches_Predicates(t *testing.T) {
	const code = "print(1)\nexec(2)\nlog(3)\n"
	for query, want := range map[string][]string{
		`((call function: (identifier) @fn) (#eq? @fn "exec"))`:            {"exec"},
		`((call function: (identifier) @fn) (#not-eq? @fn "exec"))`:        {"print", "log"},
		`((call function: (identifier) @fn) (#match? @fn "^p"))`:           {"print"},
		`((call function: (identifier) @fn) (#any-of? @fn "log" "print"))`: {"print", "log"},
	} {
		t.Run(query, func(t *testing.T) {
			var got []string
			for _, m := range matches(t, "python", query, "a.py", code) {
				got = append(got, m.Text("fn"))
			}
			assert.Equal(t, want, got)
		})
	}
}

func TestMatches_Lines(t *testing.T) {
	const code = "class A:\n    def f(self):\n        pass\n\n    def g(self):\n        pass\n"
	tests := []struct {
		name, query string
		want        [][2]int
	}{
		{"one capture", `(function_definition) @fn`, [][2]int{{2, 3}, {5, 6}}},
		{"all captures", `(class_definition name: (_) @class body: (block (function_definition name: (_) @fn)))`, [][2]int{{1, 2}, {1, 5}}},
		{"@issue wins", `(class_definition name: (_) @class body: (block (function_definition name: (_) @fn) @issue))`, [][2]int{{2, 3}, {5, 6}}},
		{"no capture took part", `(module (import_statement)? @i (class_definition))`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got [][2]int
			for _, m := range matches(t, "python", tt.query, "a.py", code) {
				got = append(got, [2]int{m.Line, m.EndLine})
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

// A node can end at the start of the line after its last one.
func TestMatches_EndLineLeavesOutTheLineBreak(t *testing.T) {
	got := matches(t, "go", `(source_file) @file`, "a.go", "package a\n\nvar x = 1\n")
	require.Len(t, got, 1)
	assert.Equal(t, 3, got[0].EndLine)
}

func TestMatches_RepeatedCaptureJoinsItsTexts(t *testing.T) {
	got := matches(t, "python", `(module (comment)+ @arg)`, "a.py", "# a\n# b\n")
	require.NotEmpty(t, got)
	assert.Equal(t, "# a, # b", got[0].Text("arg"))
}

func TestMatches_FileWithSyntaxError(t *testing.T) {
	got := matches(t, "python", `(call function: (identifier) @fn)`, "a.py", "def (:\n\nprint(1)\n")
	require.Len(t, got, 1)
	assert.Equal(t, 3, got[0].Line)
}

func TestMatches_ConcurrentUse(t *testing.T) {
	q, err := Compile("go", `((call_expression function: (identifier) @fn) (#match? @fn "^p"))`)
	require.NoError(t, err)
	set, err := NewSet([]*Query{q})
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				file, err := Parse("go", "a.go", []byte("package a\n\nfunc f() { panic(1); g() }\n"))
				if assert.NoError(t, err) {
					assert.Len(t, set.Matches(file)[0], 1)
					file.Close()
				}
			}
		}()
	}
	wg.Wait()
}

func TestSet_KeepsTheQueriesApart(t *testing.T) {
	var queries []*Query
	for _, source := range []string{
		`((call_expression function: (identifier) @x) (#eq? @x "eval")) ; a comment`,
		`(jsx_attribute (property_identifier) @y)`, // not in the grammar for .ts files
		"(number) @x\n(string) @y",
		`(as_expression) @x`,
	} {
		q, err := Compile("javascript", source)
		require.NoError(t, err)
		queries = append(queries, q)
	}
	set, err := NewSet(queries)
	require.NoError(t, err)

	for path, want := range map[string][][]string{
		"a.ts":  {{"eval"}, nil, {"1", "'s'"}, {"b as any"}},
		"a.tsx": {{"eval"}, {"href"}, {"1", "'s'"}, {"b as any"}},
	} {
		code := "eval(1); f('s'); b as any\n"
		if path == "a.tsx" {
			code += "let x = <a href />\n"
		}
		file, err := Parse("javascript", path, []byte(code))
		require.NoError(t, err)
		got := make([][]string, len(queries))
		for i, found := range set.Matches(file) {
			for _, m := range found {
				got[i] = append(got[i], m.Text("x")+m.Text("y"))
			}
		}
		file.Close()
		assert.Equal(t, want, got, path)
	}
}

func TestCompile_Errors(t *testing.T) {
	tests := []struct{ name, language, query, want, unknown, known string }{
		{"node type", "python", "\n(functon_definition) @f", `line 2: no node type "functon_definition" in this language`, "functon_definition", "function_definition"},
		{"token", "go", `("fnc") @f`, `line 1: no node type "fnc" in this language`, "fnc", "func"},
		{"field", "python", `(call functio: (_) @f)`, `line 1: no field "functio" in this language`, "functio", "function"},
		{"capture in predicate", "python", `((call) @c (#eq? @d "x"))`, `line 1: @d is used but not captured`, "", ""},
		{"never matches", "python", "(call) @a\n(call (module)) @c", `line 2: a pattern that can't match at column 7, since this language has no such structure`, "", ""},
		{"syntax", "python", "(call) @c)", `line 1: syntax error at column 10: )`, "", ""},
		{"not closed", "python", `(call (identifier) @c`, `line 1: syntax error, is a closing parenthesis missing?`, "", ""},
		{"predicate arguments", "python", `((call) @c (#eq? @c))`, `line 1: Wrong number of arguments to #eq? predicate. Expected 2, got 1.`, "", ""},
		{"regex", "python", `((call) @c (#match? @c "("))`, `line 1: Invalid regex: '('`, "", ""},
		{"unknown predicate", "python", `((call) @c (#gt? @c 5))`, `#gt? is not supported (valid: #eq?, #not-eq?, #any-eq?, #any-not-eq?, #match?, #not-match?, #any-match?, #any-not-match?, #any-of?, #not-any-of?)`, "", ""},
		{"directive", "python", `((call) @c (#set! a b))`, `#set! is not supported`, "", ""},
		{"property", "python", `((call) @c (#is? local))`, `#is? is not supported`, "", ""},
		{"negated property", "python", `((call) @c (#is-not? local))`, `#is-not? is not supported`, "", ""},
		{"empty", "python", "; only a comment", `has no pattern`, "", ""},
		{"no capture", "python", `(call)`, `the pattern on line 1 needs a capture, such as @issue, to say where the issue is`, "", ""},
		{"second pattern has no capture", "python", "(call) @c\n(module)", `the pattern on line 2 needs a capture`, "", ""},
		{"JSX typo", "javascript", `(jsx_element (jsx_atribute)) @x`, `no node type "jsx_atribute"`, "jsx_atribute", "jsx_attribute"},
		{"language", "ruby", `(call) @c`, `unknown language "ruby"`, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compile(tt.language, tt.query)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			assert.NotContains(t, err.Error(), "\n", "a problem takes one line")

			var nameErr *UnknownNameError
			if tt.unknown == "" {
				assert.NotErrorAs(t, err, &nameErr)
				return
			}
			require.ErrorAs(t, err, &nameErr)
			assert.Equal(t, tt.unknown, nameErr.Name)
			assert.Contains(t, nameErr.Known, tt.known)
		})
	}
}

func TestQuery_HasCapture(t *testing.T) {
	q, err := Compile("python", `(call function: (_) @fn.name)`)
	require.NoError(t, err)
	assert.True(t, q.HasCapture("fn.name"))
	assert.False(t, q.HasCapture("fn"))
}

func TestWriteTree(t *testing.T) {
	file, err := Parse("python", "a.py", []byte("x = f(1 + 2)\n\ny = 'a\\tb'\n"))
	require.NoError(t, err)
	defer file.Close()
	var out bytes.Buffer
	require.NoError(t, file.WriteTree(&out))
	assert.Equal(t, `1:1  (module)
1:1    (expression_statement)
1:1      (assignment)
1:1        left: (identifier) "x"
1:3        "="
1:5        right: (call)
1:5          function: (identifier) "f"
1:6          arguments: (argument_list)
1:7            (binary_operator)
1:7              left: (integer) "1"
1:9              operator: "+"
1:11             right: (integer) "2"
3:1    (expression_statement)
3:1      (assignment)
3:1        left: (identifier) "y"
3:3        "="
3:5        right: (string)
3:5          (string_start) "'"
3:6          (string_content)
3:7            (escape_sequence) "\\t"
3:10         (string_end) "'"
`, out.String())
}

func TestWriteTree_ShowsSyntaxErrors(t *testing.T) {
	file, err := Parse("go", "a.go", []byte("package a\nfunc f() { g( }\n"))
	require.NoError(t, err)
	defer file.Close()
	var out bytes.Buffer
	require.NoError(t, file.WriteTree(&out))
	assert.Regexp(t, `\((ERROR|MISSING .*)\)`, out.String())
}
