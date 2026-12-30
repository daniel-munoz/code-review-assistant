package suggest

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// binding is a local variable or parameter.
type binding struct {
	name     string
	closure  int  // The function or lambda that declares it
	receiver bool // Go's receiver, or Python's self: a method has it anyway
	result   bool // A named result of a Go function
	hoisted  bool // A JavaScript function, which has its value before its declaration
	wide     bool // Belongs to the function and not to a block, so it keeps its value in a loop
	fixed    bool // A type, which can't be passed around
	uses     []use
}

// use is a place that reads or writes a variable.
type use struct {
	at      int // On the clock of the reader, like the spans
	write   bool
	unset   bool  // A declaration without a value
	guard   *span // The innermost code around it that may not run, such as a branch
	closure int
}

// span is a part of the code, from one tick of the clock to another.
type span struct{ from, to int }

func (s span) contains(inner span) bool { return s.from < inner.from && s.to > inner.to }

// scope holds the names that a block declares.
type scope struct {
	names    map[string]*binding
	early    map[string][]*earlyUse
	function bool // The scope of a function, not of a block in it
}

// earlyUse is a use of a name that nothing has declared yet. A declaration that
// follows can be the one that it means, if a function around it has that.
type earlyUse struct {
	use
	found bool
}

func (r *reader) inScope(function bool, visit func()) {
	r.scopes = append(r.scopes, scope{names: map[string]*binding{}, early: map[string][]*earlyUse{}, function: function})
	visit()
	r.scopes = r.scopes[:len(r.scopes)-1]
}

func (r *reader) resolve(name string) *binding {
	for _, s := range slices.Backward(r.scopes) {
		if b := s.names[name]; b != nil {
			return b
		}
	}
	return nil
}

func (r *reader) read(name string) {
	if b := r.resolve(name); b != nil {
		r.use(b, use{})
	} else if r.hoists() {
		early := &earlyUse{use: r.placed(use{})}
		for _, s := range r.scopes {
			s.early[name] = append(s.early[name], early)
		}
	}
}

// hoists reports whether a name belongs to its whole block or function, also
// to the code before its declaration.
func (r *reader) hoists() bool { return r.language == "python" || r.language == "javascript" }

// assign writes to a variable. In Python this also declares it.
func (r *reader) assign(name string) {
	if r.language == "python" {
		r.declare(name, false)
		return
	}
	if b := r.resolve(name); b != nil {
		r.use(b, use{write: true})
	}
}

// declare adds a variable to the current scope. In Go, "a, err := f()" can
// name one that is there already, and then this only writes to it.
func (r *reader) declare(name string, unset bool) *binding {
	if name == "_" {
		return nil
	}
	s := r.scopes[len(r.scopes)-1]
	if r.hoisted || r.language == "python" {
		s = r.functionScope()
	}
	b := s.names[name]
	if b == nil {
		b = &binding{name: name, closure: r.closures[len(r.closures)-1], wide: r.hoisted || r.language == "python"}
		for _, early := range s.early[name] {
			if !early.found {
				early.found = true
				b.uses = append(b.uses, early.use)
			}
		}
		s.names[name] = b
		r.bindings = append(r.bindings, b)
	}
	r.use(b, use{write: true, unset: unset})
	return b
}

// declareFunction adds the name of a function to the current scope.
func (r *reader) declareFunction(node *sitter.Node) {
	name := node.ChildByFieldName("name")
	if name == nil || name.Kind() != "identifier" {
		return
	}
	if b := r.declare(r.text(name), false); b != nil && r.language == "javascript" {
		b.hoisted = strings.HasSuffix(node.Kind(), "_declaration")
	}
}

func (r *reader) functionScope() scope {
	for _, s := range slices.Backward(r.scopes) {
		if s.function {
			return s
		}
	}
	return r.scopes[0]
}

func (r *reader) use(b *binding, u use) { b.uses = append(b.uses, r.placed(u)) }

// placed fills in where the reader is.
func (r *reader) placed(u use) use {
	u.at, u.guard, u.closure = r.tick(), r.guards[len(r.guards)-1], r.closures[len(r.closures)-1]
	return u
}

// shared reports whether a function or lambda inside the one that declares the
// variable uses it, while it can still change, or changes it. Its value can't
// be passed around then.
func (b *binding) shared() bool {
	captured, writes := false, 0
	for _, u := range b.uses {
		captured = captured || u.closure != b.closure
		if u.write && !u.unset {
			writes++
			if u.closure != b.closure {
				return true
			}
		}
	}
	return captured && writes > 1
}

// declared returns when the variable is declared. A function can use it before
// that. If its own function does, the value is from an earlier round of a loop,
// and the declaration that counts is before that.
func (b *binding) declared() int {
	for _, u := range b.uses {
		if u.write {
			return u.at
		}
		if u.closure == b.closure && !b.hoisted {
			break
		}
	}
	return -1
}
