package suggest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cases in this file are from hints for public projects that broke the
// code when someone followed them.

func TestExtract_CapturedVariables(t *testing.T) {
	runMoves(t, "python", []moveCase{
		{"a function uses a variable that is declared after it", `
def F(self):
    # [
    def get(name):
        try:
            return getattr(obj, name)
        except AttributeError:
            return None
    # ]
    obj = self.obj
    return get("a")`, stays},
		{"lines of a function that uses a variable that is declared after it", `
def F(self):
    def get(name):
        # [
        value = obj.get(name)
        if value:
            value = value + 1
        else:
            value = 2
        # ]
        return value
    obj = self.obj
    return get("a")`, "takes name and obj and returns value."},
		{"a function calls itself", `
def F(items):
    def walk(item):
        # [
        total = 0
        for child in item:
            total += walk(child)
        print(total)
        print(item)
        # ]
        return total
    return walk(items)`, "takes walk and item and returns total."},
	})
	runMoves(t, "javascript", []moveCase{
		{"a function uses a constant that is declared after it", `
function F(list) {
  const each = (x) => {
    // [
    let total = 0;
    for (const y of x) {
      total += y * factor;
    }
    console.log(total);
    // ]
    return total;
  };
  const factor = 2;
  return list.map(each);
}`, "takes x and factor and returns total."},
		{"a constant refers to itself", `
function F(emitter) {
  const listener = (event) => {
    // [
    if (event.done) {
      emitter.off(listener);
      emitter.log(event);
    }
    emitter.log(1);
    // ]
    emitter.log(2);
  };
  emitter.on(listener);
}`, "takes emitter, event and listener."},
		{"calls a function that is declared at the end", `
function F(a) {
  // [
  let b = helper(a);
  if (b) {
    b = b + 1;
  }
  console.log(b);
  // ]
  return b;
  function helper(x) { return x; }
}`, "takes a and helper and returns b."},
		{"uses a class of the function", `
function F(a) {
  class Request {}
  // [
  let b = new Request(a);
  if (b.ok) {
    b = null;
  }
  console.log(b);
  // ]
  return b;
}`, "takes a and Request and returns b."},
		{"the only assignment is to a variable around the function", `
function F(target, req) {
  let onSocket;
  target.once = function (event, listener) {
    log(event);
    // [
    if (event === 'socket') {
      onSocket = listener;
      return this;
    }
    log(req);
    return req.once(event, listener);
    // ]
  };
  target.run();
  return onSocket;
}`, stays},
	})
}

func TestExtract_NestedFunction(t *testing.T) {
	const code = `
function outer(handler, response) {
  let calls = 0;
  const limit = 3;
  return function F(c) {
    calls++;
    // [
    let result = handler(c);
    if (response && result > limit) {
      result = response(result);
    }
    console.log(result);
    // ]
    return result + calls;
  };
}`
	s := parse(t, "javascript", code)
	f := Function{Name: "F", Line: 5, EndLine: 15}
	node := s.find(f.Line, f.EndLine)
	require.NotNil(t, node)
	runs := s.runs(node, f, Limits{})
	require.NotEmpty(t, runs)
	for _, r := range runs {
		assert.Greater(t, r.first, f.Line, "only lines of the function itself")
		assert.Less(t, r.last, f.EndLine, "only lines of the function itself")
		if r.first == 8 && r.last == 12 {
			assert.Equal(t, "takes handler, response, limit and c and returns result.", r.describe())
			return
		}
	}
	t.Error("no hint for the lines 8-12")
}

func TestExtract_ReturnsOfTheCaller(t *testing.T) {
	runMoves(t, "javascript", []moveCase{
		{"without a value, before the end", `
function F(v, key) {
  if (v) {
    // [
    if (!key) {
      throw new Error(v);
    }
    console.log(v);
    return;
    // ]
  }
  console.log(key);
}`, "takes v and key. The caller has to return right after it."},
		{"without a value, at the end", `
function F(v) {
  console.log(1);
  // [
  if (!v) {
    return;
  }
  console.log(v);
  console.log(v);
  // ]
}`, "takes v."},
		{"with and without a value", `
function F(v) {
  console.log(1);
  // [
  if (!v) {
    return;
  }
  console.log(v);
  return v + 1;
  // ]
}`, "takes v. The caller can return its result."},
	})
}

func TestExtract_Loops(t *testing.T) {
	const want = "takes text and i and returns i."
	runMoves(t, "javascript", []moveCase{{"changes the counter", `
function F(text) {
  for (let i = 0; i < text.length; i++) {
    console.log(i);
    // [
    if (text[i] === '%') {
      i += 2;
    }
    console.log(text);
    console.log(text);
    // ]
  }
}`, want}, {"only reads the counter", `
function F(text) {
  for (let i = 0; i < text.length; i++) {
    console.log(i);
    // [
    if (text[i] === '%') {
      console.log(i);
    }
    console.log(text);
    console.log(text);
    // ]
  }
}`, "takes text and i."}})
	runMoves(t, "go", []moveCase{{"changes the counter", `
package p
func F(text string) {
	for i := 0; i < len(text); i++ {
		println(i)
		// [
		if text[i] == '%' {
			i += 2
		}
		println(text)
		println(text)
		// ]
	}
}`, want}})
	runMoves(t, "java", []moveCase{{"changes the counter", `
class A {
  void F(String text) {
    for (int i = 0; i < text.length(); i++) {
      log(i);
      // [
      if (text.charAt(i) == '%') {
        i += 2;
      }
      log(text);
      log(text);
      // ]
    }
  }
}`, want}})
	runMoves(t, "python", []moveCase{{"breaks the outer loop in the else of the inner one", `
def F(edges):
    while edges:
        print(1)
        # [
        for edge in edges:
            if edge:
                break
        else:
            print(edges)
            break
        # ]
        print(2)`, stays}, {"breaks the inner loop, which has an else", `
def F(edges):
    while edges:
        print(1)
        # [
        for edge in edges:
            if edge:
                break
        else:
            print(edges)
        # ]
        print(2)`, "takes edges."}, {"continues the outer loop in the else of the inner one", `
def F(edges):
    while edges:
        print(1)
        # [
        for edge in edges:
            print(edge)
        else:
            print(edges)
            continue
        # ]
        print(2)`, stays}})
}

func TestExtract_BranchesWithoutAValue(t *testing.T) {
	runMoves(t, "python", []moveCase{
		{"the other branch sets it", `
def F(ctx):
    if ctx.request:
        adapter = ctx.adapter
        print(1)
    else:
        print(2)
        # [
        if ctx:
            adapter = ctx.other
        else:
            adapter = None
        if adapter is None:
            raise RuntimeError()
        # ]
    return adapter`, "takes ctx and returns adapter."},
		{"the other branch sets it for the next round of a loop", `
def F(ctx):
    for c in ctx:
        if c.request:
            adapter = c.adapter
            print(1)
        else:
            print(2)
            # [
            if c:
                print(3)
            print(4)
            if adapter is None:
                raise RuntimeError()
            # ]
    return 1`, "takes c and adapter."},
	})
}

// A hint for a function that is too complex has to make it less complex. The
// first block here is only long, and nothing else can move.
func TestExtract_LowersTheComplexity(t *testing.T) {
	const code = `def f(a):
    print(1)
    print(2)
    print(3)
    print(4)
    print(5)
    print(6)
    print(7)
    print(8)
    while a:
        if a > 1:
            yield 1
        if a > 2:
            yield 2
        if a > 3:
            yield 3
    return
`
	s := parse(t, "python", code)
	f := Function{Name: "f", Line: 1, EndLine: 17, Complexity: 5}
	assert.Nil(t, s.Extract(f, Limits{Lines: 12, Complexity: 3}))
	f.Complexity = 3
	assert.NotNil(t, s.Extract(f, Limits{Lines: 12, Complexity: 3}), "the function is only too long")
}

func TestExtract_LeavesTheDocstring(t *testing.T) {
	runMoves(t, "python", []moveCase{{"documentation", `
def F(a):
    # [
    """Return a.

    It has more
    than one line.
    """
    # ]
    print(a)
    return a`, stays}})
}

// A type of the function itself can't be passed around, and a function that the
// code before uses can't leave.
func TestExtract_LocalDeclarations(t *testing.T) {
	runMoves(t, "go", []moveCase{{"a type", `
package p
func F(a int) {
	type pair struct{ a, b int }
	// [
	x := pair{a, 1}
	if a > 1 {
		x.b = 2
	}
	println(x.b)
	// ]
	println(a)
}`, stays}})
	runMoves(t, "java", []moveCase{{"a type", `
class A {
  void F(int a) {
    record Pair(int a, int b) {}
    // [
    var x = new Pair(a, 1);
    if (a > 1) {
      log(2);
    }
    log(x);
    // ]
    log(a);
  }
}`, stays}})
	runMoves(t, "kotlin", []moveCase{{"a type", `
fun F(a: Int) {
    class Pair(val a: Int, val b: Int)
    // [
    val x = Pair(a, 1)
    if (a > 1) {
        println(2)
    }
    println(x)
    // ]
    println(a)
}`, stays}})
	runMoves(t, "javascript", []moveCase{{"a function that the code before it uses", `
function F(a) {
  helper(a);
  // [
  function helper(x) {
    console.log(x);
    console.log(x);
    return x;
  }
  // ]
  return helper(2);
}`, stays}})
}

// The complexity stays too high here, which is no reason to extract more than
// the length needs.
func TestExtract_StopsWhenShortEnough(t *testing.T) {
	code := "package p\nfunc F(a int) int {\n\tswitch a {\n" + strings.Repeat("\tcase a + 1:\n\t\treturn 1\n", 8) + "\t}\n" +
		strings.Repeat(strings.Repeat("\tprintln(a)\n", 8)+"\n", 3) + "\treturn 2\n}\n"
	f := Function{Name: "F", Line: 2, EndLine: strings.Count(code, "\n"), Complexity: 9}
	hint := parse(t, "go", code).Extract(f, Limits{Lines: f.lines() - 5, Complexity: 8, ForLength: true})
	require.NotNil(t, hint)
	assert.Len(t, hint.Regions, 1)
}
