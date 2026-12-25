package check

import (
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"jamak/internal/ast"
)

// ---------- tuple ----------

// key membuat kunci unik dari sederet tipe. Nama tipe tidak cukup, karena dua file bisa punya
// struct bernama sama.
func typesKey(list []*ast.Type) string {
	var b strings.Builder
	for _, t := range list {
		fmt.Fprintf(&b, "%p,", t)
	}
	return b.String()
}

func typeList(list []*ast.Type) string {
	names := make([]string, len(list))
	for i, t := range list {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

// tuple adalah tipe (a, b, ...).
func (c *checker) tuple(items []*ast.Type) *ast.Type {
	for _, t := range items {
		if t == ast.Invalid {
			return t
		}
	}
	key := typesKey(items)
	if t := c.tuples[key]; t != nil {
		return t
	}
	name := "(" + typeList(items) + ")"
	if len(items) == 1 {
		name = "(" + items[0].Name + ",)"
	}
	s := &ast.Struct{Name: name, Tag: "U" + strconv.Itoa(len(c.prog.Tuples)), Tuple: true}
	for i, t := range items {
		s.Fields = append(s.Fields, ast.StructField{Name: &ast.Name{Name: strconv.Itoa(i)}, Type: &ast.TypeName{Name: t.Name, Type: t}})
	}
	s.Type = &ast.Type{Kind: ast.KStruct, Name: name, Struct: s}
	c.tuples[key] = s.Type
	c.prog.Tuples = append(c.prog.Tuples, s)
	return s.Type
}

func (c *checker) tupleLit(e *ast.Tuple) *ast.Type {
	items := make([]*ast.Type, len(e.Elems))
	for i, x := range e.Elems {
		items[i] = c.value(x)
		if items[i] == ast.NoneValue {
			c.at(x, "write the type of the whole value", "the type of this `None` is not known")
			items[i] = ast.Invalid
		} else if items[i].Kind == ast.KIter {
			c.at(x, "write it like `for x in ...:`", "this can only be used in `for`")
			items[i] = ast.Invalid
		}
	}
	return c.tuple(items)
}

// tupleIndex memeriksa t[0]. Nomornya harus ditulis langsung, karena setiap isi bisa berbeda tipe.
func (c *checker) tupleIndex(e *ast.Index, t *ast.Type) *ast.Type {
	n, ok := e.I.(*ast.IntLit)
	if !ok || e.J != nil {
		c.at(e, "write the number itself, like `x[0]`, or use `a, b = x`", "a tuple needs a fixed index")
		return ast.Invalid
	}
	size := int64(len(t.Struct.Fields))
	if n.Value < -size || n.Value >= size {
		c.at(e, "", "index %d is out of range, the tuple has %d items", n.Value, size)
		return ast.Invalid
	}
	if n.Value < 0 {
		n.Value += size
	}
	n.Type = ast.Int
	return t.Struct.Fields[n.Value].Type.Type
}

// unpack memeriksa a, b = f(). Bagian-bagiannya menjadi Current di s.Values.
func (c *checker) unpack(s *ast.MultiAssign) bool {
	n := len(s.Targets)
	whole := s.Values[0]
	t := c.value(whole)
	if t.Kind == ast.KResult || t.Kind == ast.KOption {
		c.unhandled(whole, t)
		return false
	}
	if t == ast.Invalid {
		for _, x := range s.Targets { // supaya baris berikutnya tidak ikut disalahkan
			if name, ok := x.(*ast.Name); ok && name.Name != "_" && c.lookup(name.Name) == nil {
				c.declare(name, t).used = true
			}
		}
		return false
	}
	if t != ast.Py && !t.IsTuple() {
		c.at(s.Targets[0], "", "%d variables need %d values, but 1 given", n, n)
		return false
	}
	if t.IsTuple() && len(t.Struct.Fields) != n {
		c.at(s.Targets[0], "", "%d variables need %d values, but this gives %d", n, n, len(t.Struct.Fields))
		return false
	}
	s.Whole, s.Values = whole, nil
	b := whole.Base()
	for i := range s.Targets {
		item := t
		if t != ast.Py {
			item = t.Struct.Fields[i].Type.Type
		}
		part := &ast.Current{Node: ast.Node{Pos: b.Pos, Len: b.Len, Type: item}}
		s.Items = append(s.Items, part)
		s.Values = append(s.Values, part)
	}
	return true
}

// ---------- a if b else c ----------

func (c *checker) cond(e *ast.Cond) *ast.Type {
	c.condition(e.Test)
	a, b := c.value(e.A), c.value(e.B)
	switch {
	case a == ast.Invalid || b == ast.Invalid:
		return ast.Invalid
	case a.Kind == ast.KIter || b.Kind == ast.KIter:
		c.at(e, "", "`%s` cannot be used here", a)
		return ast.Invalid
	case a == b:
		return a
	}
	join := func(t *ast.Type) *ast.Type {
		e.A = c.wantKnown(e.A, t, "both sides must have the same type")
		e.B = c.wantKnown(e.B, t, "both sides must have the same type")
		return t
	}
	for _, x := range [][2]*ast.Type{{a, b}, {b, a}} {
		switch {
		case x[0] == ast.NoneValue && x[1].Kind == ast.KOption:
			return join(x[1])
		case x[0] == ast.NoneValue && !isWrap(x[1]):
			return join(c.option(x[1]))
		case isWrap(x[0]) && x[0].Elem == x[1]:
			return join(x[0])
		case x[0] == ast.Py && !isWrap(x[1]):
			return join(ast.Py)
		}
	}
	if y := c.adapt(e.A, b); y != nil {
		e.A = y
		return b
	}
	if y := c.adapt(e.B, a); y != nil {
		e.B = y
		return a
	}
	c.at(e, "", "both sides must have the same type, but these are `%s` and `%s`", a, b)
	return ast.Invalid
}

// ---------- fungsi sebagai nilai ----------

// funcType adalah tipe func(params) -> result.
func (c *checker) funcType(params []*ast.Type, result *ast.Type) *ast.Type {
	for _, t := range append([]*ast.Type{result}, params...) {
		if t == ast.Invalid {
			return t
		}
	}
	key := "f" + typesKey(append([]*ast.Type{result}, params...))
	if t := c.tuples[key]; t != nil {
		return t
	}
	t := &ast.Type{Kind: ast.KFunc, Name: "func(" + typeList(params) + ")", Elem: result, Params: params, Tag: "F" + strconv.Itoa(len(c.prog.FuncTypes))}
	if result != ast.None {
		t.Name += " -> " + result.Name
	}
	c.tuples[key] = t
	c.prog.FuncTypes = append(c.prog.FuncTypes, t)
	return t
}

func resultOf(fn *ast.Func) *ast.Type {
	if fn.Result == nil {
		return ast.None
	}
	return fn.Result.Type
}

// typeOfFunc adalah tipe sebuah fungsi yang dipakai sebagai nilai.
func (c *checker) typeOfFunc(fn *ast.Func) *ast.Type {
	var params []*ast.Type
	for _, p := range fn.Params {
		params = append(params, p.Type.Type)
	}
	return c.funcType(params, resultOf(fn))
}

// inside mencatat lambda yang sedang diperiksa. base adalah jumlah scope di luarnya.
type inside struct {
	base int
	node *ast.Lambda
}

// lambda memeriksa isi lambda untuk parameter bertipe params. result bernilai nil jika tipenya
// ditebak. py: lambda ini diberikan ke Python.
func (c *checker) lambda(e *ast.Lambda, params []*ast.Type, result *ast.Type, py bool) *ast.Type {
	if len(e.Params) != len(params) {
		c.at(e, "", "this needs a function with %d parameters, but this `lambda` has %d", len(params), len(e.Params))
		return ast.Invalid
	}
	fn := &ast.Func{Name: "lambda", Tag: "lam" + strconv.Itoa(c.lambdas), Pos: e.Pos, Lambda: e}
	c.lambdas++
	if result != nil && result != ast.None {
		fn.Result = &ast.TypeName{Name: result.Name, Type: result}
	}
	e.Fn = fn
	before, loops := c.fn, c.loops
	c.fn, c.loops = fn, 0
	c.inside = append(c.inside, inside{len(c.scopes), e})
	c.push()
	for i, n := range e.Params {
		fn.Params = append(fn.Params, ast.Param{Name: n, Type: &ast.TypeName{Name: params[i].Name, Type: params[i]}})
		n.Type = params[i]
		if n.Name == "_" {
			n.Name += strconv.Itoa(i) + "_" // boleh ada beberapa `_`
			continue
		}
		if c.lookup(n.Name) != nil {
			c.at(n, "choose another name", "variable `%s` already exists", n.Name)
		}
		c.declare(n, params[i]).used = true
	}
	switch {
	case result == nil:
		result = c.expr(e.Body)
		if result == ast.NoneValue && py {
			e.Body = c.wantKnown(e.Body, ast.Py, "")
			result = ast.Py
		}
		if result == ast.NoneValue {
			c.at(e.Body, "", "the type of this `None` is not known")
			result = ast.Invalid
		}
		if result != ast.None {
			fn.Result = &ast.TypeName{Name: result.Name, Type: result}
		}
	case result == ast.None:
		if t := c.expr(e.Body); t.Kind == ast.KResult {
			c.unhandled(e.Body, t)
		} else if t != ast.None && t != ast.Invalid && t != ast.Py {
			c.at(e.Body, "", "this function must not return anything, but this is `%s`", t)
		}
	default:
		e.Body = c.want(e.Body, result, "this function returns `"+result.Name+"`")
	}
	c.pop()
	c.inside = c.inside[:len(c.inside)-1]
	c.fn, c.loops = before, loops
	return c.funcType(params, result)
}

// capture mencatat variabel luar yang dipakai di dalam lambda. level adalah nomor scope-nya.
func (c *checker) capture(n *ast.Name, t *ast.Type, level int) {
	for _, in := range c.inside {
		if level >= in.base {
			continue
		}
		known := false
		for _, x := range in.node.Captures {
			known = known || x.Name == n.Name
		}
		if !known {
			in.node.Captures = append(in.node.Captures, &ast.Name{Node: ast.Node{Pos: n.Pos, Len: n.Len, Type: t}, Name: n.Name})
		}
	}
}

// captured menyatakan apakah variabel ini berasal dari luar lambda yang sedang diperiksa.
func (c *checker) captured(name string) bool {
	if len(c.inside) == 0 {
		return false
	}
	return c.level(name) < c.inside[len(c.inside)-1].base
}

func (c *checker) level(name string) int {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if c.scopes[i][name] != nil {
			return i
		}
	}
	return -1
}

// builtinFunc mengubah nama fungsi bawaan seperti len menjadi lambda x: len(x).
func (c *checker) builtinFunc(e ast.Expr) ast.Expr {
	n, ok := e.(*ast.Name)
	if !ok || c.lookup(n.Name) != nil || !builtins[n.Name] || n.Name == "range" || n.Name == "Ok" || n.Name == "enumerate" || n.Name == "zip" {
		return e
	}
	x := func() *ast.Name { return &ast.Name{Node: n.Node, Name: "_x"} }
	return &ast.Lambda{Node: n.Node, Params: []*ast.Name{x()}, Body: &ast.Call{Node: n.Node, Func: n.Name, Args: []ast.Expr{x()}}}
}

// isFunc menyatakan apakah e jelas berupa fungsi.
func (c *checker) isFunc(e ast.Expr) bool {
	_, lambda := e.(*ast.Lambda)
	return lambda || c.funcValue(e) != nil
}

// wantFunc memeriksa e terhadap tipe func(...). Hasil false berarti e bukan fungsi yang ditulis langsung.
func (c *checker) wantFunc(e ast.Expr, t *ast.Type) (ast.Expr, bool) {
	e = c.builtinFunc(e)
	if l, ok := e.(*ast.Lambda); ok {
		l.Type = c.lambda(l, t.Params, t.Elem, false)
		return l, true
	}
	fn := c.funcValue(e)
	if fn == nil {
		return e, false
	}
	return c.funcRef(e, fn, t), true
}

func (c *checker) funcRef(e ast.Expr, fn *ast.Func, t *ast.Type) ast.Expr {
	n := *e.Base()
	n.Type = c.typeOfFunc(fn)
	if n.Type != t && n.Type != ast.Invalid && t != ast.Invalid {
		c.at(e, "", "this needs `%s`, but `%s` is `%s`", t, fn.Name, n.Type)
		n.Type = ast.Invalid
	}
	return &ast.FuncRef{Node: n, Fn: fn}
}

// callValue memeriksa f(x) dengan f berupa nilai bertipe fungsi.
func (c *checker) callValue(e *ast.Call, f ast.Expr) *ast.Type {
	t := f.Base().Type
	e.Fn, e.Py = f, nil
	c.noNames(e.Names)
	if len(e.Args) != len(t.Params) {
		c.at(e, "", "this function takes %d values, but %d given", len(t.Params), len(e.Args))
	}
	for i, a := range e.Args {
		if i < len(t.Params) {
			e.Args[i] = c.want(a, t.Params[i], "this function needs `"+t.Params[i].Name+"`")
		} else {
			c.value(a)
		}
	}
	return t.Elem
}

// ---------- sort(key=..., reverse=...) ----------

// orderable menyatakan apakah dua nilai bertipe ini bisa dibandingkan dengan <.
func orderable(t *ast.Type) bool {
	if t.IsTuple() {
		for _, f := range t.Struct.Fields {
			if !orderable(f.Type.Type) {
				return false
			}
		}
		return true
	}
	return t.IsInt() || t.IsFloat() || t == ast.Str || t == ast.Rune || t == ast.Bool
}

func (c *checker) sort(e *ast.Method, t *ast.Type) *ast.Type {
	s := &ast.Sort{Node: e.Node, List: e.X}
	for i, a := range e.Args {
		if e.Names == nil || e.Names[i] == nil {
			c.at(a, "write it like `sort(key=lambda x: ...)` or `sort(reverse=True)`", "`sort` needs the names of its values")
			c.funcOrValue(a)
			return ast.None
		}
		switch e.Names[i].Name {
		case "key":
			a = c.builtinFunc(a)
			got := ast.Invalid
			if l, ok := a.(*ast.Lambda); ok {
				got = c.lambda(l, []*ast.Type{t.Elem}, nil, false)
				l.Type = got
			} else if fn := c.funcValue(a); fn != nil {
				a = c.funcRef(a, fn, c.funcType([]*ast.Type{t.Elem}, resultOf(fn)))
				got = a.Base().Type
			} else if got = c.plain(a); got.Kind != ast.KFunc && got != ast.Invalid {
				c.at(a, "write it like `key=lambda x: ...`", "`key` must be a function, but this is `%s`", got)
				got = ast.Invalid
			} else if got != ast.Invalid && (len(got.Params) != 1 || got.Params[0] != t.Elem) {
				c.at(a, "", "`key` must take one `%s`, but this is `%s`", t.Elem, got)
				got = ast.Invalid
			}
			s.Key = a
			if got == ast.Invalid {
				return ast.None
			}
			if !orderable(got.Elem) {
				c.at(a, "", "`%s` cannot be sorted", got.Elem)
				return ast.None
			}
		case "reverse":
			s.Reverse = c.want(a, ast.Bool, "`reverse` is `bool`")
		default:
			c.at(e.Names[i], suggest(e.Names[i].Name, []string{"key", "reverse"}), "`sort` has no parameter `%s`", e.Names[i].Name)
			c.funcOrValue(a)
		}
	}
	if s.Key == nil && !orderable(t.Elem) && t.Elem != ast.Invalid {
		c.at(e, "tell it how, like `sort(key=lambda x: ...)`", "`%s` cannot be sorted", t)
	}
	e.Sort = s
	return ast.None
}

// funcOrValue memeriksa nilai yang tidak akan dipakai, supaya variabelnya tetap dianggap terpakai.
func (c *checker) funcOrValue(e ast.Expr) {
	if !c.isFunc(e) {
		c.value(e)
	}
}

// ---------- enumerate dan zip ----------

// loopOver menangani for ... in enumerate(...) dan zip(...). Mengembalikan tipe yang dilalui, atau
// nil jika s bukan keduanya.
func (c *checker) loopOver(s *ast.For) *ast.Type {
	call, ok := s.List.(*ast.Call)
	if !ok || call.Py != nil {
		return nil
	}
	switch call.Func {
	case "enumerate":
		if n := len(call.Args); n < 1 || n > 2 || call.Names != nil && (n != 2 || call.Names[0] != nil || call.Names[1].Name != "start") {
			c.at(call, "write it like `enumerate(items)` or `enumerate(items, start=1)`", "`enumerate` takes 1 or 2 values")
			return ast.Invalid
		}
		if s.Value == nil {
			c.at(s.Var, "write it like `for i, x in enumerate(items):`", "`enumerate` gives two values")
			return ast.Invalid
		}
		s.Start = &ast.IntLit{Node: call.Node}
		if len(call.Args) == 2 {
			s.Start = call.Args[1]
		}
		s.Start = c.want(s.Start, ast.Int, "`start` is `int`")
		s.Index, s.Var, s.Value, s.List = s.Var, s.Value, nil, call.Args[0]
		if t := c.loopOver(s); t != nil {
			return t
		}
		return c.plain(s.List)
	case "zip":
		c.noNames(call.Names)
		if len(call.Args) < 2 {
			c.at(call, "write it like `for a, b in zip(x, y):`", "`zip` takes at least 2 values")
			return ast.Invalid
		}
		items := make([]*ast.Type, len(call.Args))
		py, bad := false, false
		for i, a := range call.Args {
			t := c.plain(a)
			switch {
			case t == ast.Invalid:
				bad = true
			case t == ast.Py:
				py = true
			case t.Kind == ast.KList:
				items[i] = t.Elem
			default:
				c.at(a, "", "`zip` needs lists, but this is `%s`", t)
				bad = true
			}
		}
		if bad {
			return ast.Invalid
		}
		if py { // memakai zip milik Python
			im := &ast.PyImport{Name: "zip", Module: "builtins", Attr: "zip", Index: len(c.prog.PyImports), Used: true}
			c.prog.PyImports = append(c.prog.PyImports, im)
			n := call.Node
			n.Type = ast.Py
			for i, a := range call.Args {
				call.Args[i] = c.wantKnown(a, ast.Py, "a value for Python")
			}
			call.Py, call.Names, call.Type = &ast.Name{Node: n, Name: "zip", Py: im}, nil, ast.Py
			return ast.Py
		}
		s.Zip = call.Args
		call.Type = c.list(c.tuple(items))
		return call.Type
	}
	return nil
}

// ---------- konstanta ----------

func (c *checker) constants(f *ast.File, tag string, last bool) {
	c.consts = map[string]*ast.Const{}
	c.done[f].consts = c.consts
	c.fn = &ast.Func{Name: "this value"}
	c.scopes = nil
	c.push()
	for _, k := range f.Consts {
		n := k.Name
		k.Tag = "c" + tag + "_" + n.Name
		if c.imports[n.Name] != nil || c.py[n.Name] != nil || c.structs[n.Name] != nil {
			c.at(n, "choose another name", "`%s` already exists", n.Name)
		}
		if k.Type != nil {
			if c.typeName(k.Type); k.Type.Type == ast.None {
				c.errs.Add(k.Type.Pos, 4, "", "a constant cannot be `None`")
				k.Type.Type = ast.Invalid
			}
			k.Value = c.want(k.Value, k.Type.Type, "`"+n.Name+"` is `"+k.Type.Type.Name+"`")
			n.Type = k.Type.Type
		} else {
			n.Type = c.newValue(n, k.Value)
		}
		k.Value = fold(k.Value)
		k.Used = !last || c.prog.Part || n.Name[0] == '_'
		c.consts[n.Name] = k
	}
	c.scopes = nil
}

// constant mencari konstanta di file ini, kecuali jika ada variabel dengan nama itu.
func (c *checker) constant(name string) *ast.Const {
	if c.lookup(name) != nil {
		return nil
	}
	return c.consts[name]
}

// constRoot mencari konstanta yang isinya akan berubah jika e diubah.
func constRoot(e ast.Expr) *ast.Const {
	for {
		switch x := e.(type) {
		case *ast.Name:
			return x.Const
		case *ast.Field:
			if x.Const != nil {
				return x.Const
			}
			e = x.X
		case *ast.Index:
			e = x.X
		default:
			return nil
		}
	}
}

func (c *checker) changesConst(e ast.Expr) bool {
	k := constRoot(e)
	if k == nil {
		return false
	}
	c.at(e, "use small letters for a value that changes, or change a copy: `items = copy("+k.Name.Name+")`", "constant `%s` cannot be changed", k.Name.Name)
	return true
}

// IsLiteral menyatakan apakah nilai ini cukup ditulis langsung di tempat pemakaiannya.
func IsLiteral(e ast.Expr) bool {
	switch e.(type) {
	case *ast.IntLit, *ast.FloatLit, *ast.StringLit, *ast.BoolLit:
		return true
	}
	return false
}

// fold menghitung perhitungan int dan float sederhana saat compile. Yang bisa meluap atau
// membagi dengan nol dibiarkan, supaya pesannya sama dengan kode lain.
func fold(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.ToFloat:
		if x, ok := fold(e.X).(*ast.IntLit); ok && e.Type == ast.Float {
			return &ast.FloatLit{Node: e.Node, Value: float64(x.Value)}
		}
	case *ast.Unary:
		switch x := fold(e.X).(type) {
		case *ast.IntLit:
			if e.Op == "-" && e.Type == ast.Int && x.Value != math.MinInt64 {
				return &ast.IntLit{Node: e.Node, Value: -x.Value}
			}
		case *ast.FloatLit:
			if e.Op == "-" {
				return &ast.FloatLit{Node: e.Node, Value: -x.Value}
			}
		}
	case *ast.Binary:
		e.X, e.Y = fold(e.X), fold(e.Y)
		if x, ok := e.X.(*ast.IntLit); ok && e.Type == ast.Int {
			if y, ok := e.Y.(*ast.IntLit); ok {
				if v, ok := foldInt(e.Op, x.Value, y.Value); ok {
					return &ast.IntLit{Node: e.Node, Value: v}
				}
			}
		}
		if x, ok := e.X.(*ast.FloatLit); ok && e.Type == ast.Float {
			if y, ok := e.Y.(*ast.FloatLit); ok {
				v := math.NaN()
				switch e.Op {
				case "+":
					v = x.Value + y.Value
				case "-":
					v = x.Value - y.Value
				case "*":
					v = x.Value * y.Value
				case "/":
					v = x.Value / y.Value
				}
				if !math.IsNaN(v) && !math.IsInf(v, 0) {
					return &ast.FloatLit{Node: e.Node, Value: v}
				}
			}
		}
	}
	return e
}

func foldInt(op string, x, y int64) (int64, bool) {
	switch op {
	case "+":
		v := x + y
		return v, (v > x) == (y > 0)
	case "-":
		v := x - y
		return v, (v < x) == (y > 0)
	case "*":
		if x < 0 || y < 0 {
			return 0, false
		}
		high, low := bits.Mul64(uint64(x), uint64(y))
		return int64(low), high == 0 && low <= math.MaxInt64
	}
	return 0, false
}
