package check

import (
	"fmt"

	"jamak/internal/ast"
	"jamak/internal/diag"
)

const parallelMap = "parallel.map"

// parallel memeriksa parallel.map(f, items). Isi f diperiksa belakangan, lihat safety.
func (c *checker) parallel(e *ast.Method, x *ast.Std) *ast.Type {
	const how = "write it like `parallel.map(f, items)`"
	c.noNames(e.Names)
	if len(e.Args) != 2 {
		c.at(e, how, "`map` takes 2 values, but %d given", len(e.Args))
		for _, a := range e.Args {
			c.funcOrValue(a)
		}
		return ast.Invalid
	}
	if r, ok := e.Args[1].(*ast.Call); ok && r.Func == "range" && c.funcs["range"] == nil {
		name := func() *ast.Name { return &ast.Name{Node: ast.Node{Pos: r.Pos, Len: r.Len}, Name: "_i"} }
		list := &ast.Comp{Node: r.Node, Kind: ast.KList, Value: name()}
		list.Loop = &ast.For{Var: name(), Pos: r.Pos, Range: r.Args, Body: []ast.Stmt{&ast.Collect{Comp: list}}}
		e.Args[1] = list
	}
	t := c.plain(e.Args[1])
	if t.Kind != ast.KList {
		if t != ast.Invalid {
			c.at(e.Args[1], "", "`map` needs a list, but this is `%s`", t)
		}
		c.funcOrValue(e.Args[0])
		return ast.Invalid
	}
	f := c.builtinFunc(e.Args[0])
	got := ast.Invalid
	if l, ok := f.(*ast.Lambda); ok {
		got = c.lambda(l, []*ast.Type{t.Elem}, nil, false)
		l.Type = got
	} else if fn := c.funcValue(f); fn != nil {
		f = c.funcRef(f, fn, c.funcType([]*ast.Type{t.Elem}, resultOf(fn)))
		got = f.Base().Type
	} else {
		if v := c.value(f); v.Kind == ast.KFunc {
			c.at(f, "write the function itself, like `parallel.map(work, items)`", "`map` cannot see what this function does")
		} else if v != ast.Invalid {
			c.at(f, how, "`map` needs a function first, but this is `%s`", v)
		}
	}
	e.Args[0] = f
	if got == ast.Invalid {
		return got
	}
	switch got.Elem {
	case ast.None:
		c.at(f, "return the result, the results become a list", "this function must return a value")
		return ast.Invalid
	case ast.Py:
		c.at(f, "", "functions from Python cannot run in parallel")
		return ast.Invalid
	}
	e.Std = x
	c.pending = append(c.pending, pending{c.errs, c.file, f})
	if got.Elem.Kind == ast.KResult { // error pertama menjadi error dari semuanya
		if got.Elem.Elem == ast.None {
			return got.Elem
		}
		return c.result(c.list(got.Elem.Elem))
	}
	return c.list(got.Elem)
}

type pending struct {
	errs *diag.List
	file *ast.File
	f    ast.Expr
}

// safety memeriksa bahwa fungsi di parallel.map tidak mengubah nilai yang juga dilihat bagian lain.
func (c *checker) safety() {
	if len(c.pending) == 0 {
		return
	}
	s := &effects{known: map[*ast.Func]*summary{}, file: map[*ast.Func]*ast.File{}}
	for _, f := range c.prog.Files {
		for _, fn := range f.Funcs {
			s.file[fn] = f
		}
		for _, st := range f.Structs {
			for _, fn := range st.Funcs {
				s.file[fn] = f
			}
		}
	}
	var fns []*ast.Func
	for _, p := range c.pending {
		var fn *ast.Func
		if l, ok := p.f.(*ast.Lambda); ok {
			fn = l.Fn
			s.file[fn] = p.file
		} else {
			fn = p.f.(*ast.FuncRef).Fn
		}
		s.of(fn)
		fns = append(fns, fn)
	}
	for s.again = true; s.again; {
		s.again = false
		for i := 0; i < len(s.order); i++ {
			s.function(s.order[i])
		}
	}
	for i, p := range c.pending {
		if why := s.of(fns[i]).problem(); why != nil {
			place := fmt.Sprintf("line %d", why.line)
			if why.file != p.file {
				place += " of " + why.file.Path
			}
			b := p.f.Base()
			p.errs.Add(b.Pos, b.Len, why.help, "this cannot run in parallel, because %s %s", place, why.text)
		}
	}
}

// ---------- pengaruh sebuah fungsi ----------
//
// Setiap nilai yang isinya bisa diubah dilacak asalnya: dibuat di dalam fungsi, atau berasal dari
// luar. own adalah asal nilai itu sendiri, in adalah asal semua yang bisa dicapai lewat isinya.
// Bit 0 berarti dari luar, bit 1+2i parameter ke-i, dan bit 2+2i isi parameter ke-i.

type origin struct {
	own, in uint64
	from    []string // variabel lokal yang isinya mungkin sama
}

type reason struct {
	file       *ast.File
	line       int
	text, help string
}

type summary struct {
	ret     origin
	stored  []uint64 // yang dimasukkan ke setiap parameter
	changed uint64
	why     map[uint64]*reason // untuk setiap bit di changed
	unsafe  *reason
}

func (s *summary) problem() *reason {
	if s.unsafe != nil {
		return s.unsafe
	}
	var first *reason
	for _, w := range s.why {
		if first == nil || w.line < first.line {
			first = w
		}
	}
	return first
}

const outside = 1

func selfBit(i int) uint64 {
	if i > 30 {
		return outside
	}
	return 1 << (1 + 2*i)
}

func contentBit(i int) uint64 {
	if i > 30 {
		return outside
	}
	return 1 << (2 + 2*i)
}

type effects struct {
	known map[*ast.Func]*summary
	order []*ast.Func
	file  map[*ast.Func]*ast.File
	again bool

	fn    *ast.Func
	sum   *summary
	own   map[string]uint64
	group map[string]string // variabel yang isinya mungkin sama, sebagai pohon
	in    map[string]uint64 // per kelompok
	comps map[*ast.Comp]origin
	moved bool
}

func (s *effects) of(fn *ast.Func) *summary {
	x := s.known[fn]
	if x == nil {
		x = &summary{stored: make([]uint64, len(fn.Params)), why: map[uint64]*reason{}}
		s.known[fn] = x
		s.order = append(s.order, fn)
		s.again = true
	}
	return x
}

func (s *effects) add(to *uint64, bits uint64) {
	if *to|bits != *to {
		*to |= bits
		s.moved = true
	}
}

func (s *effects) function(fn *ast.Func) {
	s.fn, s.sum = fn, s.of(fn)
	s.own, s.group, s.in = map[string]uint64{}, map[string]string{}, map[string]uint64{}
	s.comps = map[*ast.Comp]origin{}
	for i, p := range fn.Params {
		if shared(p.Type.Type) {
			s.own[p.Name.Name], s.in[p.Name.Name] = selfBit(i), contentBit(i)
		}
	}
	if fn.Lambda != nil {
		for _, n := range fn.Lambda.Captures {
			s.own[n.Name], s.in[n.Name] = outside, outside
		}
	}
	before := *s.sum
	before.stored = append([]uint64(nil), before.stored...)
	for s.moved = true; s.moved; {
		s.moved = false
		if fn.Lambda != nil {
			s.returned(s.value(fn.Lambda.Body))
		} else {
			s.block(fn.Body)
		}
	}
	for i, p := range fn.Params {
		if shared(p.Type.Type) {
			s.sum.stored[i] |= s.in[s.root(p.Name.Name)] &^ (selfBit(i) | contentBit(i))
		}
	}
	now := s.sum
	if now.ret.own != before.ret.own || now.ret.in != before.ret.in || now.changed != before.changed || now.unsafe != before.unsafe {
		s.again = true
	}
	for i := range now.stored {
		if now.stored[i] != before.stored[i] {
			s.again = true
		}
	}
}

func (s *effects) returned(o origin) {
	s.sum.ret.own |= o.own
	s.sum.ret.in |= o.in
}

// shared: nilai bertipe ini menunjuk ke isi yang bisa diubah lewat variabel lain.
func shared(t *ast.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case ast.KList, ast.KMap, ast.KSet, ast.KMatrix, ast.KFunc, ast.KPy:
		return true
	case ast.KOption, ast.KResult:
		return shared(t.Elem)
	case ast.KStruct: // struct tidak bisa berisi dirinya sendiri secara langsung
		for _, f := range t.Struct.Fields {
			if shared(f.Type.Type) {
				return true
			}
		}
	}
	return false
}

func (s *effects) root(name string) string {
	for s.group[name] != "" {
		name = s.group[name]
	}
	return name
}

func (s *effects) join(names []string) string {
	if len(names) == 0 {
		return ""
	}
	a := s.root(names[0])
	for _, n := range names[1:] {
		if b := s.root(n); b != a {
			s.group[b] = a
			s.in[a] |= s.in[b]
			s.moved = true
		}
	}
	return a
}

func (s *effects) unsafe(pos diag.Pos, help, format string, args ...any) {
	if s.sum.unsafe == nil {
		s.sum.unsafe = &reason{s.file[s.fn], pos.Line, fmt.Sprintf(format, args...), help}
	}
}

func (s *effects) changes(bits uint64, why reason) {
	for b := bits &^ s.sum.changed; b != 0; b &= b - 1 {
		w := why
		s.sum.why[b&-b] = &w
	}
	s.sum.changed |= bits
}

func nameOf(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.Name:
			return x.Name
		case *ast.Field:
			if x.Const != nil {
				return x.Name
			}
			e = x.X
		case *ast.Index:
			e = x.X
		default:
			return ""
		}
	}
}

// change: isi e, yaitu list, map, set, atau matrix, diubah.
func (s *effects) change(e ast.Expr, o origin) {
	text := "changes a value from outside"
	if n := nameOf(e); n != "" {
		text = "changes `" + n + "`"
	}
	s.changes(o.own, reason{s.file[s.fn], e.Base().Pos.Line, text, "change a copy, or return the new value"})
}

// put: v dimasukkan ke dalam to.
func (s *effects) put(to, v origin) {
	if v.own|v.in == 0 && len(v.from) == 0 {
		return
	}
	if g := s.join(append(append([]string(nil), to.from...), v.from...)); g != "" && len(to.from) > 0 {
		in := s.in[g]
		s.add(&in, v.own|v.in)
		s.in[g] = in
	}
}

// inside adalah asal nilai yang diambil dari dalam o.
func (o origin) inside() origin { return origin{o.in, o.in, o.from} }

func (o origin) opened() origin { return origin{o.own | o.in, o.own | o.in, o.from} }

func (o origin) and(p origin) origin {
	return origin{o.own | p.own, o.in | p.in, append(append([]string(nil), o.from...), p.from...)}
}

// held adalah wadah baru yang berisi nilai-nilai ini.
func held(list ...origin) origin {
	var o origin
	for _, x := range list {
		o.in |= x.own | x.in
		o.from = append(o.from, x.from...)
	}
	return o
}

func (s *effects) set(n *ast.Name, o origin) {
	if n == nil || !shared(n.Type) {
		return
	}
	own := s.own[n.Name]
	s.add(&own, o.own)
	s.own[n.Name] = own
	g := s.join(append([]string{n.Name}, o.from...))
	in := s.in[g]
	s.add(&in, o.in)
	s.in[g] = in
}

// assign: target = v.
func (s *effects) assign(target ast.Expr, v origin) {
	switch t := target.(type) {
	case *ast.Name:
		s.set(t, v)
	case *ast.Field:
		x := s.value(t.X)
		s.put(x, v)
		s.replaced(t.X)
	case *ast.Index:
		x := s.value(t.X)
		s.value(t.I)
		s.value(t.J)
		s.put(x, v)
		s.change(t.X, x)
	}
}

// replaced: struct di tempat e diubah. Struct di variabel adalah salinan, tetapi struct di dalam
// list atau map mengubah wadahnya.
func (s *effects) replaced(e ast.Expr) {
	switch e := e.(type) {
	case *ast.Field:
		s.replaced(e.X)
	case *ast.Index:
		if e.X.Base().Type.Kind != ast.KStruct {
			s.change(e.X, s.value(e.X))
		} else {
			s.replaced(e.X)
		}
	}
}

func (s *effects) block(body []ast.Stmt) {
	for _, x := range body {
		s.stmt(x)
	}
}

func (s *effects) stmt(x ast.Stmt) {
	switch x := x.(type) {
	case *ast.ExprStmt:
		s.value(x.X)
	case *ast.Assert:
		s.value(x.X)
		s.value(x.Y)
		s.value(x.Cond)
		s.value(x.Msg)
	case *ast.Collect:
		s.comps[x.Comp] = s.comps[x.Comp].and(held(s.value(x.Comp.Key), s.value(x.Comp.Value)))
	case *ast.Assign:
		s.assign(x.Target, s.value(x.Value))
	case *ast.MultiAssign:
		whole := s.value(x.Whole).opened()
		for i, t := range x.Targets {
			if x.Whole != nil {
				s.assign(t, whole)
			} else {
				s.assign(t, s.value(x.Values[i]))
			}
		}
	case *ast.If:
		for _, b := range x.Branches {
			s.value(b.Cond)
			s.block(b.Body)
		}
		s.block(x.Else)
	case *ast.While:
		s.value(x.Cond)
		s.block(x.Body)
	case *ast.For:
		s.value(x.Start)
		for _, r := range x.Range {
			s.value(r)
		}
		var item origin
		for _, z := range x.Zip {
			item = item.and(s.value(z).inside())
		}
		if x.Zip == nil {
			item = s.value(x.List).inside()
		}
		s.set(x.Var, item)
		s.set(x.Value, item)
		s.block(x.Body)
	case *ast.Match:
		v := s.value(x.X)
		for _, k := range x.Cases {
			s.value(k.Value)
			s.set(k.Name, v)
			s.block(k.Body)
		}
	case *ast.Return:
		s.returned(s.value(x.Value))
	}
}

func (s *effects) all(list []ast.Expr) []origin {
	out := make([]origin, len(list))
	for i, x := range list {
		out[i] = s.value(x)
	}
	return out
}

// value mencatat pengaruh ekspresi e, lalu mengembalikan asal nilainya.
func (s *effects) value(e ast.Expr) origin {
	if e == nil {
		return origin{}
	}
	o := s.origin(e)
	t := e.Base().Type
	if t == ast.Py {
		s.unsafe(e.Base().Pos, "Python libraries such as NumPy already use many cores by themselves", "uses Python")
	}
	if !shared(t) {
		return origin{}
	}
	return o
}

func (s *effects) origin(e ast.Expr) origin {
	switch e := e.(type) {
	case *ast.Name:
		if e.Const != nil {
			return origin{own: outside, in: outside}
		}
		return origin{s.own[e.Name], s.in[s.root(e.Name)], []string{e.Name}}
	case *ast.ToPy:
		return s.value(e.X)
	case *ast.FromPy:
		return s.value(e.X)
	case *ast.ToFloat:
		s.value(e.X)
	case *ast.Wrap:
		return s.value(e.X)
	case *ast.Try:
		return s.value(e.X)
	case *ast.Unary:
		s.value(e.X)
	case *ast.Binary: // list + list membuat list baru dengan isi yang sama
		x, y := s.value(e.X), s.value(e.Y)
		return origin{0, x.in | y.in, append(append([]string(nil), x.from...), y.from...)}
	case *ast.Field:
		if e.Const != nil {
			return origin{own: outside, in: outside}
		}
		if e.Std != nil {
			return origin{own: outside, in: outside}
		}
		return s.value(e.X).opened()
	case *ast.Index:
		x := s.value(e.X)
		s.value(e.I)
		s.value(e.J)
		if _, slice := e.I.(*ast.Slice); slice {
			return origin{0, x.in, x.from}
		}
		if e.X.Base().Type.Kind == ast.KStruct {
			return x.opened()
		}
		return x.inside()
	case *ast.Slice:
		s.value(e.From)
		s.value(e.To)
		s.value(e.Step)
	case *ast.Tuple:
		return held(s.all(e.Elems)...)
	case *ast.ListLit:
		return held(s.all(e.Elems)...)
	case *ast.SetLit:
		return held(s.all(e.Elems)...)
	case *ast.MapLit:
		return held(append(s.all(e.Keys), s.all(e.Values)...)...)
	case *ast.Cond:
		s.value(e.Test)
		return s.value(e.A).and(s.value(e.B))
	case *ast.Comp:
		s.stmt(e.Loop)
		return s.comps[e]
	case *ast.FString:
		for _, p := range e.Parts {
			s.value(p.X)
		}
	case *ast.Lambda:
		return s.lambda(e)
	case *ast.FuncRef: // bisa dipanggil dengan nilai apa pun
		n := len(e.Fn.Params)
		args := make([]origin, n)
		for i := range args {
			args[i] = origin{own: outside, in: outside}
		}
		r := s.apply(e.Fn, args, e.Pos)
		return origin{in: r.own | r.in}
	case *ast.Method:
		return s.method(e)
	case *ast.Call:
		return s.call(e)
	}
	return origin{}
}

// lambda: isinya diperiksa di tempat, seolah-olah langsung dijalankan dengan nilai dari luar.
func (s *effects) lambda(e *ast.Lambda) origin {
	for _, p := range e.Params {
		s.set(p, origin{own: outside, in: outside})
	}
	r := s.value(e.Body)
	o := origin{in: r.own | r.in, from: r.from}
	for _, n := range e.Captures {
		o = o.and(held(origin{s.own[n.Name], s.in[s.root(n.Name)], []string{n.Name}}))
	}
	return o
}

func (s *effects) method(e *ast.Method) origin {
	if e.Call != nil {
		return s.value(e.Call)
	}
	if e.Std != nil {
		args := s.all(e.Args)
		switch e.Std.C {
		case "jmk_seed":
			s.unsafe(e.Pos, "call it once, before `parallel.map`", "calls `seed`, which changes the random numbers of the whole program")
		case parallelMap:
			// f dicatat sebagai nilai di atas, jadi pengaruhnya sudah ikut.
			return held(args...)
		}
		return origin{}
	}
	x := s.value(e.X)
	args := s.all(e.Args)
	if e.Sort != nil {
		s.value(e.Sort.Reverse)
		if e.Sort.Key != nil {
			s.invoke(e.Sort.Key, s.value(e.Sort.Key))
		}
		s.change(e.X, x)
		return origin{}
	}
	switch e.Name {
	case "append", "insert", "add", "extend", "remove", "pop", "sort", "reverse", "clear":
		if e.X.Base().Type.Kind == ast.KStr {
			break
		}
		for _, a := range args {
			if e.Name == "extend" {
				a = a.inside()
			}
			s.put(x, a)
		}
		s.change(e.X, x)
		return x.inside()
	case "get":
		return held(args...).and(x).inside()
	case "keys", "values":
		return origin{0, x.in, x.from}
	}
	return origin{}
}

// invoke: nilai berupa fungsi dipanggil. Lambda yang dibuat di fungsi ini sudah diperiksa isinya.
func (s *effects) invoke(f ast.Expr, o origin) {
	s.changes(o.own, reason{s.file[s.fn], f.Base().Pos.Line, "calls a function that is only known when the program runs", "call a function by its name"})
}

func (s *effects) call(e *ast.Call) origin {
	args := s.all(e.Args)
	if e.Py != nil {
		s.value(e.Py)
		return origin{}
	}
	if e.Fn != nil {
		f := s.value(e.Fn)
		s.invoke(e.Fn, f)
		return held(append(args, f)...).opened()
	}
	if e.Target == nil {
		switch {
		case e.Type != nil && e.Type.Kind == ast.KStruct:
			return held(args...)
		case e.Func == "input":
			s.unsafe(e.Pos, "read it first, before `parallel.map`", "uses `input`")
		case e.Func == "copy" && len(args) == 1:
			return origin{0, args[0].in, args[0].from}
		}
		return origin{}
	}
	fn := e.Target
	slots := make([]origin, 0, len(fn.Params))
	if e.Recv != nil {
		slots = append(slots, s.value(e.Recv))
		if fn.Mutates {
			s.replaced(e.Recv)
		}
	}
	for _, at := range e.Order {
		if at >= 0 {
			slots = append(slots, args[at])
		} else { // nilai bawaan bisa berupa konstanta
			slots = append(slots, origin{own: outside, in: outside})
		}
	}
	return s.apply(fn, slots, e.Pos)
}

// apply memakai pengaruh fn untuk nilai-nilai ini.
func (s *effects) apply(fn *ast.Func, args []origin, pos diag.Pos) origin {
	x := s.of(fn)
	if x.unsafe != nil && s.sum.unsafe == nil {
		s.sum.unsafe = x.unsafe
	}
	real := func(bits uint64) uint64 {
		out := bits & outside
		for i, a := range args {
			if i >= len(fn.Params) || !shared(fn.Params[i].Type.Type) {
				continue
			}
			if bits&selfBit(i) != 0 {
				out |= a.own
			}
			if bits&contentBit(i) != 0 {
				out |= a.in
			}
		}
		return out
	}
	for b := x.changed; b != 0; b &= b - 1 {
		if to := real(b & -b); to != 0 {
			s.changes(to, *x.why[b&-b])
		}
	}
	var from []string
	for i, a := range args {
		if i < len(fn.Params) && shared(fn.Params[i].Type.Type) {
			from = append(from, a.from...)
			if in := real(x.stored[i]); x.stored[i] != 0 {
				s.put(a, origin{in, in, nil})
				for k, b := range args {
					if k != i && x.stored[i]&(selfBit(k)|contentBit(k)) != 0 {
						s.put(a, b)
					}
				}
			}
		}
	}
	return origin{real(x.ret.own), real(x.ret.in), from}
}
