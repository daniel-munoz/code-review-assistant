package suggest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stays = "stays"

func parse(t *testing.T, language, code string) *Source {
	t.Helper()
	extension := map[string]string{"go": ".go", "python": ".py", "javascript": ".ts", "kotlin": ".kt", "java": ".java"}[language]
	s, err := Parse(language, "file"+extension, []byte(code))
	require.NoError(t, err)
	t.Cleanup(s.Close)
	return s
}

// move says what a function with the lines between the comments [ and ] would
// take and return, or that they can't move. They are in the function that
// starts on the last line with "F(" and ends with the file.
func move(t *testing.T, language, code string) string {
	t.Helper()
	code = strings.Trim(code, "\n")
	s := parse(t, language, code)
	f := Function{Name: "F"}
	first, last := 0, 0
	lines := strings.Split(code, "\n")
	for i, line := range lines {
		switch strings.Trim(line, "\t /#") {
		case "[":
			first = i + 2
		case "]":
			last = i
		}
		if strings.Contains(line, "F(") {
			f.Line = i + 1
		}
	}
	for f.EndLine = len(lines); f.EndLine > last && s.find(f.Line, f.EndLine) == nil; f.EndLine-- { // Java has a class around it
	}
	node := s.find(f.Line, f.EndLine)
	require.NotNil(t, node, "the code of the test has an error")
	for _, r := range s.runs(node, f, Limits{}) {
		if r.first == first && r.last == last {
			return r.describe()
		}
	}
	return stays
}

type moveCase struct{ name, code, want string }

func runMoves(t *testing.T, language string, cases []moveCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { assert.Equal(t, c.want, move(t, language, c.code)) })
	}
}

func TestExtract_Go(t *testing.T) {
	runMoves(t, "go", []moveCase{
		{"inputs and an output", `
package p
func F(names []string, sep string) string {
	prefix := "a"
	// [
	total := ""
	for _, n := range names {
		total += prefix + n
	}
	total += sep
	// ]
	return total
}`, "takes names, sep and prefix and returns total."},
		{"a variable that is only declared before", `
package p
func F(names []string) int {
	var n int
	// [
	n = len(names)
	if n > 3 {
		n = 3
	}
	println(n)
	// ]
	return n
}`, "takes names and returns n."},
		{"a variable without a value that a branch sets", `
package p
func F(ok bool) int {
	var n int
	// [
	if ok {
		n = 2
	}
	println()
	println()
	// ]
	return n
}`, "takes ok and returns n."},
		{"an old value that is used when a branch doesn't run", `
package p
func F(ok bool) int {
	n := 1
	// [
	if ok {
		n = 2
	}
	println()
	println()
	// ]
	return n
}`, "takes ok and n and returns n."},
		{"a value that nothing uses later", `
package p
func F(ok bool) {
	n := 1
	println(n)
	// [
	n = 2
	if ok {
		n++
	}
	println(n)
	// ]
	println()
}`, "takes ok."},
		{"two outputs", `
package p
func F(ok bool) int {
	println()
	// [
	a, b := 1, 2
	if ok {
		a = b
	}
	println()
	// ]
	return a + b
}`, "takes ok and returns a and b."},
		{"three outputs", `
package p
func F(ok bool) int {
	println()
	// [
	a, b, c := 1, 2, 3
	if ok {
		a = b
	}
	println()
	// ]
	return a + b + c
}`, stays},
		{"five inputs", `
package p
func F(a, b, c, d, e int) {
	println()
	// [
	println(a)
	println(b)
	println(c)
	println(d)
	println(e)
	// ]
	println()
}`, stays},
		{"only four lines", `
package p
func F() {
	println()
	// [
	println(1)
	println(2)
	println(3)
	println(4)
	// ]
	println()
}`, stays},
		{"nearly the whole function", `
package p
func F() {
	// [
	println(1)
	println(2)
	println(3)
	println(4)
	println(5)
	println(6)
	println(7)
	println(8)
	println(9)
	println(10)
	println(11)
	println(12)
	println(13)
	println(14)
	println(15)
	println(16)
	println(17)
	println(18)
	println(19)
	println(20)
	println(21)
	println(22)
	println(23)
	println(24)
	println(25)
	println(26)
	println(27)
	println(28)
	println(29)
	println(30)
	println(31)
	println(32)
	println(33)
	println(34)
	println(35)
	println(36)
	println(37)
	println(38)
	println(39)
	println(40)
	// ]
}`, stays},
		{"returns only errors", `
package p
func F(f func() (int, error)) (int, error) {
	println()
	// [
	n, err := f()
	if err != nil {
		return 0, err
	}
	n++
	// ]
	return n, nil
}`, "takes f and returns n and an error."},
		{"returns another value with the error", `
package p
func F(f func() (int, error)) (int, error) {
	println()
	// [
	n, err := f()
	if err != nil {
		return 7, err
	}
	n++
	// ]
	return n, nil
}`, stays},
		{"returns in the middle", `
package p
func F(ok bool) int {
	println()
	// [
	if ok {
		return 1
	}
	println()
	println()
	// ]
	return 2
}`, stays},
		{"returns at the end", `
package p
func F(ok bool) int {
	println()
	// [
	if ok {
		return 1
	}
	println()
	return 2
	// ]
}`, "takes ok. The caller can return its result."},
		{"returns without a value at the end", `
package p
func F(ok bool) {
	println()
	// [
	if ok {
		return
	}
	println()
	println()
	// ]
}`, "takes ok."},
		{"continues at the end of a loop", `
package p
func F(list []int) {
	for _, x := range list {
		println()
		// [
		if x > 1 {
			continue
		}
		println()
		println()
		// ]
	}
}`, "takes x. Each continue in it becomes a return."},
		{"continues before the end of a loop", `
package p
func F(list []int) {
	for _, x := range list {
		// [
		if x > 1 {
			continue
		}
		println()
		println()
		// ]
		println()
	}
}`, stays},
		{"has the loop that it continues", `
package p
func F(list []int) {
	println()
	// [
	for _, x := range list {
		if x > 1 {
			continue
		}
	}
	// ]
	println()
}`, "takes list."},
		{"breaks the loop around it", `
package p
func F(list []int) {
	for _, x := range list {
		println()
		// [
		if x > 1 {
			break
		}
		println()
		println()
		// ]
	}
}`, stays},
		{"breaks its own switch", `
package p
func F(x int) {
	println()
	// [
	switch x {
	case 1:
		break
	}
	println()
	// ]
	println()
}`, "takes x."},
		{"jumps to a label", `
package p
func F(list []int) {
outer:
	for _, x := range list {
		for {
			println()
			// [
			if x > 1 {
				continue outer
			}
			println()
			println()
			// ]
		}
	}
}`, stays},
		{"defers in the middle", `
package p
func F(f func()) {
	println()
	// [
	defer f()
	println()
	println()
	println()
	println()
	// ]
	println()
}`, stays},
		{"defers at the end", `
package p
func F(f func()) {
	println()
	// [
	defer f()
	println()
	println()
	println()
	println()
	// ]
}`, "takes f."},
		{"defers in a function of its own", `
package p
func F(f func()) {
	println()
	// [
	func() {
		defer f()
	}()
	println()
	println()
	// ]
	println()
}`, "takes f."},
		{"changes a variable that a closure uses", `
package p
func F(run func(func())) {
	n := 0
	run(func() { println(n) })
	// [
	n++
	println(1)
	println(2)
	println(3)
	println(4)
	// ]
	run(func() { println(n) })
}`, stays},
		{"reads a variable that a closure uses", `
package p
func F(run func(func())) {
	n := 0
	run(func() { println(n) })
	// [
	println(n)
	println(1)
	println(2)
	println(3)
	println(4)
	// ]
	println()
}`, "takes n."},
		{"writes a named result", `
package p
func F() (n int) {
	println()
	// [
	n = 1
	println(1)
	println(2)
	println(3)
	println(4)
	// ]
	return
}`, stays},
		{"counts for the next round of the loop", `
package p
func F(list []int) {
	n := 0
	for _, x := range list {
		println(x)
		// [
		n++
		println(n)
		println(2)
		println(3)
		println(4)
		// ]
	}
}`, "takes n and returns n."},
		{"leaves the receiver out", `
package p
func (s *S) F(a int) {
	println()
	// [
	s.x = a
	println(1)
	println(2)
	println(3)
	println(4)
	// ]
	println()
}`, "takes a."},
		{"fills a variable through its address", `
package p
func F(read func(*int)) {
	var v int
	// [
	read(&v)
	println(1)
	println(2)
	println(3)
	println(4)
	// ]
	println(v)
}`, "takes read and v."},
		{"names of fields and members are no variables", `
package p
func F(a int, x T) {
	println(a)
	// [
	x.a = 1
	x.b = T{a: 2}
	x.c = map[string]int{"a": 3}
	println(4)
	println(5)
	// ]
	println()
}`, "takes x."},
		{"shadows a variable", `
package p
func F(a int) {
	println(a)
	// [
	if a := 2; a > 1 {
		println(a)
	}
	println(4)
	println(5)
	// ]
	println(a)
}`, "needs no variables."},
		{"the variable of a type switch", `
package p
func F(x any) {
	switch v := x.(type) {
	case int:
		println()
		// [
		println(v)
		println(1)
		println(2)
		println(3)
		println(4)
		// ]
	}
}`, "takes v."},
		{"receives from a channel", `
package p
func F(c chan int) {
	select {
	case v, ok := <-c:
		println()
		// [
		println(v)
		println(ok)
		println(2)
		println(3)
		println(4)
		// ]
	}
}`, "takes v and ok."},
	})
}

func TestExtract_Python(t *testing.T) {
	runMoves(t, "python", []moveCase{
		{"inputs and an output", `
def F(names, sep):
    prefix = "a"
    # [
    total = ""
    for n in names:
        total += prefix + n
    total += sep
    print(f"{total}")
    # ]
    return total`, "takes names, sep and prefix and returns total."},
		{"two outputs", `
def F(ok):
    print()
    # [
    a, b = 1, 2
    if ok:
        a = b
    print(1)
    print(2)
    # ]
    return a + b`, stays},
		{"loops over pairs", `
def F(pairs, v):
    print(v)
    # [
    for k, (v, w) in pairs:
        print(k, v, w)
    print(1)
    print(2)
    print(3)
    # ]
    print()`, "takes pairs."},
		{"leaves self out", `
def F(self, a):
    print()
    # [
    self.x = a
    print(1)
    print(2)
    print(3)
    print(4)
    # ]
    print()`, "takes a."},
		{"names of arguments and members are no variables", `
def F(a, x):
    print(a)
    # [
    x.a(a=1)
    print(1)
    print(2)
    print(3)
    print(4)
    # ]
    print()`, "takes x."},
		{"variables of a comprehension", `
def F(a, items):
    print(a)
    # [
    print([a for a in items])
    print({a: 1 for a in items})
    print(2)
    print(3)
    print(4)
    # ]
    print()`, "takes items."},
		{"yields", `
def F():
    print()
    # [
    yield 1
    print(1)
    print(2)
    print(3)
    print(4)
    # ]
    print()`, stays},
		{"breaks the loop around it", `
def F(items):
    for x in items:
        print()
        # [
        if x:
            break
        print(1)
        print(2)
        print(3)
        # ]`, stays},
		{"a name that global changes", `
def F():
    global total
    print()
    # [
    total = 1
    print(1)
    print(2)
    print(3)
    print(4)
    # ]
    print()`, stays},
		{"with and except", `
def F(path):
    print()
    # [
    try:
        with open(path) as f:
            print(f)
    except OSError as e:
        print(e)
    # ]
    print()`, "takes path."},
		{"an elif chain that always returns", `
def F(x):
    print()
    # [
    if x == 1:
        return 1
    elif x == 2:
        return 2
    else:
        return 3
    # ]`, "takes x. The caller can return its result."},
		{"an elif chain that may go on", `
def F(x):
    print()
    # [
    if x == 1:
        return 1
    elif x == 2:
        return 2
    print()
    # ]
    return 3`, stays},
		{"variables of a pattern", `
def F(x):
    match x:
        case Point(px, y=py) | [px, *py]:
            print()
            # [
            print(px)
            print(py)
            print(2)
            print(3)
            print(4)
            # ]`, "takes px and py."},
	})
}

func TestExtract_JavaScript(t *testing.T) {
	runMoves(t, "javascript", []moveCase{
		{"inputs and an output", `
function F(names: string[], sep: string) {
  const prefix = "a";
  // [
  let total = "";
  for (const n of names) {
    total += prefix + n;
  }
  total += sep;
  // ]
  return total;
}`, "takes names, sep and prefix and returns total."},
		{"var belongs to the function", `
function F(ok) {
  if (ok) {
    f();
    // [
    var n = 1;
    f(1);
    f(2);
    f(3);
    f(4);
    // ]
  }
  return n;
}`, "needs no variables and returns n."},
		{"patterns and templates", `
function F(options, x) {
  f();
  // [
  const { a, b: [c], ...rest } = options;
  f(a, c, rest);
  f({ x, y: 1 });
  f(` + "`${x}`" + `);
  f(4);
  // ]
  f();
}`, "takes options and x."},
		{"a closure that changes a variable", `
function F(items) {
  let n = 0;
  items.forEach(() => { n++; });
  // [
  f(n);
  f(1);
  f(2);
  f(3);
  f(4);
  // ]
  f(n);
}`, stays},
		{"a return of a function in it", `
function F(items) {
  f();
  // [
  items.map((x) => {
    return x;
  });
  f(1);
  f(2);
  // ]
  f();
}`, "takes items."},
		{"calls super", `
class A extends B {
  constructor(a) { // F(
    f();
    // [
    super(a);
    f(1);
    f(2);
    f(3);
    f(4);
    // ]
    f();
  }
}`, stays},
		{"lines that share a line with other code", `
function F(x) {
  f();
  // [
  if (x) {
    f(1);
    f(2);
    f(3);
  } f(4);
  // ]
  f();
}`, "takes x."},
		{"statements of a case that break", `
function F(x) {
  switch (x) {
    case 1:
      f();
      // [
      f(1);
      f(2);
      f(3);
      f(4);
      break;
      // ]
  }
}`, stays},
		{"variables of a loop and a catch", `
function F(o) {
  for (const [k, v] of o) {
    try {
      f(k);
    } catch (e) {
      f();
      // [
      f(k);
      f(v);
      f(e);
      f(3);
      f(4);
      // ]
    }
  }
}`, "takes k, v and e."},
	})
}

func TestExtract_Kotlin(t *testing.T) {
	runMoves(t, "kotlin", []moveCase{
		{"inputs and an output", `
fun F(names: List<String>, sep: String): String {
    val prefix = "a"
    // [
    var total = ""
    for (n in names) {
        total += prefix + n
    }
    total += sep
    // ]
    return total
}`, "takes names, sep and prefix and returns total."},
		{"names in strings", `
fun F(a: Int, b: Int, c: Int) {
    println()
    // [
    println("$a and ${b}")
    println("c")
    println(2)
    println(3)
    println(4)
    // ]
    println(c)
}`, "takes a and b."},
		{"the value of a lambda", `
fun F(items: List<Int>) {
    items.map {
        println()
        // [
        println(it)
        println(1)
        println(2)
        println(3)
        it + 1
        // ]
    }
    println()
}`, stays},
		{"returns from a lambda", `
fun F(items: List<Int>): Int {
    println()
    // [
    items.forEach {
        if (it > 1) {
            return 1
        }
    }
    // ]
    return 2
}`, stays},
		{"returns to the label of a lambda", `
fun F(items: List<Int>): Int {
    println()
    // [
    items.forEach {
        if (it > 1) {
            return@forEach
        }
    }
    // ]
    return 2
}`, "takes items."},
		{"continues at the end of a loop", `
fun F(items: List<Int>) {
    for (x in items) {
        println()
        // [
        if (x > 1) {
            continue
        }
        println()
        println()
        // ]
    }
}`, "takes x. Each continue in it becomes a return."},
		{"breaks the loop around it", `
fun F(items: List<Int>) {
    for (x in items) {
        println()
        // [
        if (x > 1) {
            break
        }
        println()
        println()
        // ]
    }
}`, stays},
		{"variables of when, a loop and a catch", `
fun F(o: Any) {
    when (val w = f(o)) {
        is Int -> {
            for ((k, v) in w) {
                try {
                    f(v)
                } catch (e: Exception) {
                    f()
                    // [
                    f(w)
                    f(k)
                    f(v)
                    f(e)
                    f(4)
                    // ]
                }
            }
        }
    }
}`, "takes w, k, v and e."},
	})
}

func TestExtract_Java(t *testing.T) {
	runMoves(t, "java", []moveCase{
		{"inputs and an output", `
class A {
  String F(List<String> names, String sep) {
    String prefix = "a";
    // [
    String total = "";
    for (String n : names) {
      total += prefix + n;
    }
    total += sep;
    // ]
    return total;
  }
}`, "takes names, sep and prefix and returns total."},
		{"names of members are no variables", `
class A {
  void F(int a, B b) {
    f(a);
    // [
    b.a = 1;
    b.a();
    f(2);
    f(3);
    f(4);
    // ]
    f();
  }
}`, "takes b."},
		{"catches and resources", `
class A {
  void F(String path) {
    f();
    // [
    try (Reader r = open(path)) {
      f(r);
    } catch (IOException e) {
      f(e);
    }
    // ]
    f();
  }
}`, "takes path."},
		{"sets a field in a constructor", `
class A {
  final int x;
  A(int a) { // F(
    f();
    // [
    this.x = a;
    f(1);
    f(2);
    f(3);
    f(4);
    // ]
    f();
  }
}`, stays},
		{"always throws at the end", `
class A {
  int F(int x) {
    f();
    // [
    if (x > 1) {
      return 1;
    }
    f(2);
    throw new E();
    // ]
  }
}`, "takes x. The caller can return its result."},
		{"variables of patterns", `
class A {
  void F(Object o) {
    switch (o) {
      case String s when s.isEmpty() -> f(1);
      case Point(int x, Line(var y, var z)) -> {
        f();
        // [
        f(x);
        f(y);
        f(z);
        f(3);
        f(4);
        // ]
      }
    }
  }
}`, "takes x, y and z."},
		{"variables of instanceof", `
class A {
  void F(Object o) {
    if (o instanceof String s || o instanceof Point(int x, int y)) {
      f();
      // [
      f(s);
      f(x);
      f(y);
      f(3);
      f(4);
      // ]
    }
  }
}`, "takes s, x and y."},
	})
}

// Only whole lines can be extracted.
func TestExtract_LinesWithOtherCode(t *testing.T) {
	code := `function F(x) {
  const y = g(x); if (y) {
    f(1);
    f(2);
    f(3);
  } f(x);
  f(5);
  f(6);
}`
	s := parse(t, "javascript", code)
	f := Function{Name: "F", Line: 1, EndLine: 9}
	runs := s.runs(s.find(1, 9), f, Limits{})
	require.NotEmpty(t, runs)
	for _, r := range runs {
		assert.Equal(t, []string{"x"}, r.inputs, "the lines %d-%d have both the first line and f(x)", r.first, r.last)
	}
	code = strings.Replace(strings.Replace(code, "const y = g(x); if (y)", "if (x)", 1), "f(x)", "f(w)", 1)
	code = strings.Replace(code, "F(x)", "F(x, w)", 1)
	s = parse(t, "javascript", code)
	for _, r := range s.runs(s.find(1, 9), f, Limits{}) {
		if r.first == 2 {
			assert.Equal(t, []string{"x", "w"}, r.inputs, "not without f(w)")
		}
	}
}

// Each function is too complex. It needs one or two new ones to be within the
// limits.
func TestExtract_ChoosesTheLines(t *testing.T) {
	branches := func(n int) string { return strings.Repeat("\tif a > 1 {\n\t\tprintln(a)\n\t}\n", n) }
	code := "package p\n\nfunc F(a int) {\n" + branches(4) + "\n\t// Next\n" + branches(4) + "}\n"
	f := Function{Name: "F", Line: 3, EndLine: strings.Count(code, "\n"), Complexity: 9}

	got := parse(t, "go", code).Extract(f, Limits{Complexity: 6})
	require.NotNil(t, got)
	assert.Equal(t, extractMethod, got.Type)
	require.Len(t, got.Regions, 1)
	assert.Equal(t, 18, got.Regions[0].Line, "the paragraph, and not other lines of the same size")
	assert.Equal(t, 29, got.Regions[0].EndLine)
	assert.Equal(t, []string{"a"}, got.Regions[0].Inputs)
	assert.Empty(t, got.Regions[0].Outputs)
	assert.Equal(t, "The new function takes a.", got.Message)
	assert.Equal(t, "It leaves F with 17 lines and a complexity of 5.", got.Reason)

	got = parse(t, "go", code).Extract(f, Limits{Complexity: 4})
	require.NotNil(t, got)
	assert.Equal(t, splitFunction, got.Type)
	assert.Len(t, got.Regions, 2)
	assert.Regexp(t, `^Extract 2 new functions\. The one with lines \d+-\d+ takes a\. The one with lines \d+-\d+ takes a\.$`, got.Message)
	for _, r := range got.Regions {
		assert.LessOrEqual(t, (r.EndLine-r.Line+1)/3+1, 4, "each is within the limit too")
	}

	assert.Nil(t, parse(t, "go", code).Extract(f, Limits{Complexity: 9}), "it is within the limits")
	f.EndLine--
	assert.Nil(t, parse(t, "go", code).Extract(f, Limits{Complexity: 6}), "no such function")
}

// Moving simple lines doesn't make the function less complex.
func TestExtract_LinesHaveToHelp(t *testing.T) {
	code := "package p\nfunc F(a int) int {\n\tswitch a {\n" + strings.Repeat("\tcase a + 1:\n\t\treturn 1\n", 8) + "\t}\n" + strings.Repeat("\tprintln(a)\n", 9) + "\treturn 2\n}\n"
	f := Function{Name: "F", Line: 2, EndLine: strings.Count(code, "\n"), Complexity: 9}
	assert.Nil(t, parse(t, "go", code).Extract(f, Limits{Complexity: 8}))
	assert.NotNil(t, parse(t, "go", code).Extract(f, Limits{Lines: 25, Complexity: 8, ForLength: true}), "but less long")
}

func TestExtract_LeavesOutSyntaxErrors(t *testing.T) {
	code := "package p\nfunc F(a int) {\n\tprintln(1)\n\tprintln(2)\n\tprintln(3)\n\tprintln(4)\n\tprintln(5)\n\ta + ) 2\n\tprintln(6)\n\tprintln(7)\n}\n"
	assert.Nil(t, parse(t, "go", code).Extract(Function{Name: "F", Line: 2, EndLine: 11, Complexity: 1}, Limits{Lines: 8}))
	code = strings.Replace(code, "+ )", "+=", 1)
	assert.NotNil(t, parse(t, "go", code).Extract(Function{Name: "F", Line: 2, EndLine: 11, Complexity: 1}, Limits{Lines: 8}))
}
