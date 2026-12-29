# Writing AST rules

An AST rule finds code by its structure instead of its text. It never matches inside a comment or a string by accident, and it doesn't care about spacing or line breaks. This guide shows how to write one.

Rules go under `custom_rules.ast` in the config file. See [Custom Rules](../README.md#custom-rules) for the keys, and [examples/ast-rules.yaml](../examples/ast-rules.yaml) for ready-made rules in every language.

## Your first rule

Say you want to report `except:` without an exception type in Python.

**1. Write a small file with the code to find**, and similar code that is fine:

```python
try:
    connect()
except:
    pass

try:
    connect()
except TimeoutError:
    pass
```

**2. Look at its syntax tree:**

```bash
code-review-assistant validate-rules --tree example.py
```

Each line has the position, then the node the way a query spells it. These are the two `except` clauses:

```
3:1      (except_clause)
3:1        "except"
4:5        (block)
4:5          (pass_statement)
4:5            "pass"
```

```
8:1      (except_clause)
8:1        "except"
8:8        value: (identifier) "TimeoutError"
9:5        (block)
9:5          (pass_statement)
9:5            "pass"
```

The second one has a node in its `value` field, and the first one doesn't have that field.

**3. Write the query.** `!value` matches a node without the field. `@issue` names the node to report:

```yaml
custom_rules:
  ast:
    - name: bare_except
      language: python
      query: (except_clause !value) @issue
      severity: warning
      message: Catch a specific exception
```

**4. Try it.** This checks the rules and runs them on the file:

```bash
code-review-assistant validate-rules example.py
```

```
config.yaml: 1 custom rule(s) are valid
  bare_except  ast  warning  python

example.py:3: warning: Catch a specific exception (bare_except)
1 match(es) in 1 file(s)
```

## Query syntax

The examples use Python nodes. Node types and fields differ per language, so look them up with `--tree`.

| Query | Matches |
|---|---|
| `(call) @c` | Every call |
| `(call (identifier)) @c` | A call with an identifier directly inside it |
| `(call function: (identifier)) @c` | The same, but only when the identifier is the `function` field |
| `(function_definition !return_type) @f` | A function without the field `return_type` |
| `(call function: (_)) @c` | `(_)` is any named node, and `_` any node |
| `(comparison_operator "==") @c` | A token, in double quotes |
| `[(list) (dictionary)] @value` | Any of these |
| `(argument_list (string)+) @a` | `+` is one or more, `*` any number, `?` optional |
| `(block . (pass_statement) .) @b` | `.` ties a node to the start, the end or its neighbor. Here, a block with only `pass`. A comment in between counts as a node too |

A node in a query matches also when the code has more children than the query lists.

### Conditions on the text

A predicate compares the text of a capture. It goes inside the parentheses around the pattern:

```yaml
custom_rules:
  ast:
    - name: debug_output
      language: python
      query: |
        ((call function: (identifier) @fn) @issue
          (#any-of? @fn "print" "pprint"))
      severity: info
      message: "Use the logger instead of {fn}"
```

| Predicate | True when the text |
|---|---|
| `(#eq? @a "text")` | is exactly this. `(#eq? @a @b)` compares two captures |
| `(#match? @a "^get_")` | matches a regular expression in [Go's syntax](https://pkg.go.dev/regexp/syntax). Use `^` and `$` to match all of it |
| `(#any-of? @a "x" "y")` | is one of these |
| `#not-eq?`, `#not-match?`, `#not-any-of?` | The opposite |

Inside a query's string, write a backslash twice: `(#match? @a "\\.tmp$")`. Other predicates and directives, such as `#set!`, are errors, because CRA would have to ignore them.

### Captures and the reported lines

- `@name` after a node captures it. `{name}` in the message is replaced by its code, on one line and cut after 200 characters.
- Every pattern needs a capture, because it says where the issue is.
- An issue covers the lines of `@issue`. Without a capture of that name, it covers all captures, and starts at the first one.

`@issue` matters when a query also captures something around the problem. Here the issue is on the method's line, not on the line of the class:

```yaml
custom_rules:
  ast:
    - name: private_method
      language: python
      query: |
        ((class_definition
          name: (identifier) @class
          body: (block
            (function_definition name: (identifier) @method) @issue))
          (#match? @method "^__[a-z]+$"))
      severity: info
      message: "{class}.{method} is name-mangled"
```

A query can hold several patterns, one after the other. A capture that isn't part of the one that matched is empty in the message.

## Languages

| `language` | Grammar | Files |
|---|---|---|
| `go` | [tree-sitter-go](https://github.com/tree-sitter/tree-sitter-go) | `.go` |
| `python` | [tree-sitter-python](https://github.com/tree-sitter/tree-sitter-python) | `.py` |
| `javascript` | [tree-sitter-typescript](https://github.com/tree-sitter/tree-sitter-typescript) | JavaScript and TypeScript |
| `kotlin` | [tree-sitter-kotlin](https://github.com/tree-sitter-grammars/tree-sitter-kotlin) | `.kt` |
| `java` | [tree-sitter-java](https://github.com/tree-sitter/tree-sitter-java) | `.java` |

- A rule runs only when its language is analyzed, so a shared config file can hold rules for several.
- JSX nodes, such as `jsx_attribute`, exist only in `.jsx` and `.tsx` files. A rule that uses them skips the others, also `.js` files with JSX.
- A file with a syntax error is still searched. The part that can't be parsed is an `(ERROR)` node.

## When a rule doesn't work

| Message | What to do |
|---|---|
| `no node type "..." in this language` | Look up the name with `--tree`. Another language often has another name for the same thing |
| `no field "..." in this language` | The same, for the word before a `:` |
| `a pattern that can't match` | The node never appears in that place. Compare the nesting with `--tree` |
| `syntax error, is a closing parenthesis missing?` | Count the parentheses, including those of a predicate |
| `the pattern on line N needs a capture` | Add `@issue` after the node to report |

If a rule is valid but finds nothing, remove parts of the query until it matches, then add them back. Also check that `file_patterns` selects the file, and that CRA analyzes it: files that `analysis.exclude_patterns` skips are never searched, though `validate-rules` does search the files you name.

For everything a query can do, see [tree-sitter's documentation](https://tree-sitter.github.io/tree-sitter/using-parsers/queries/).
