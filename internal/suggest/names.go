package suggest

import "slices"

// binding is a local variable or parameter.
type binding struct {
	name     string
	closure  int  // The function or lambda that declares it
	receiver bool // Go's receiver, or Python's self: a method has it anyway
	result   bool // A named result of a Go function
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
	function bool // The scope of a function, not of a block in it
}

func (r *reader) inScope(function bool, visit func()) {
	r.scopes = append(r.scopes, scope{names: map[string]*binding{}, function: function})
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
	}
}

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
		b = &binding{name: name, closure: r.closures[len(r.closures)-1]}
		s.names[name] = b
		r.bindings = append(r.bindings, b)
	}
	r.use(b, use{write: true, unset: unset})
	return b
}

func (r *reader) functionScope() scope {
	for _, s := range slices.Backward(r.scopes) {
		if s.function {
			return s
		}
	}
	return r.scopes[0]
}

func (r *reader) use(b *binding, u use) {
	u.at, u.guard, u.closure = r.tick(), r.guards[len(r.guards)-1], r.closures[len(r.closures)-1]
	b.uses = append(b.uses, u)
}

// shared reports whether a function or lambda inside the one that declares the
// variable uses it, while it can still change. Its value can't be passed around
// then.
func (b *binding) shared() bool {
	captured, writes := false, 0
	for _, u := range b.uses {
		captured = captured || u.closure != b.closure
		if u.write && !u.unset {
			writes++
		}
	}
	return captured && writes > 1
}
