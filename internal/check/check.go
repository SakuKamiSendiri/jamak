// Package check memeriksa arti program dan mengisi tipe setiap ekspresi.
package check

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"jamak/internal/ast"
	"jamak/internal/diag"
)

// IsPrint menyatakan apakah nama ini fungsi cetak bawaan.
func IsPrint(name string) bool { return name == "print" || name == "println" }

// IsBuiltin menyatakan apakah nama ini fungsi atau tipe bawaan.
func IsBuiltin(name string) bool { return builtins[name] }

// Bawaan menurut FR-029, termasuk yang belum dibuat.
var builtins = map[string]bool{
	"print": true, "println": true, "len": true, "range": true, "copy": true,
	"int": true, "float": true, "str": true, "bool": true, "enumerate": true, "zip": true, "input": true,
}

var typeNames = map[string]*ast.Type{
	"int": ast.Int, "float": ast.Float, "bool": ast.Bool, "str": ast.Str, "None": ast.None,
	"float32": ast.Float32, "rune": ast.Rune, "complex": ast.Complex, "Error": ast.Error,
}

func init() {
	for _, t := range ast.Sized {
		typeNames[t.Name] = t
	}
	builtins["Ok"] = true
	for name := range typeNames {
		if name != "None" {
			builtins[name] = true
		}
	}
}

// Nama tipe dari bahasa lain.
var otherNames = map[string]string{
	"int64": "`int` is always 64-bit, use that", "float64": "`float` is always 64-bit, use that",
	"double": "use `float`", "string": "use `str`", "byte": "use `uint8`", "uint": "use `uint64`",
	"boolean": "use `bool`", "char": "use `rune`", "any": "every value needs a known type",
}

type variable struct {
	name *ast.Name
	typ  *ast.Type
	used bool
	copy bool // salinan item dalam `for x in list`
}

// module adalah isi modul yang di-import.
type module struct {
	im      *ast.Import
	funcs   map[string]*ast.Func
	structs map[string]*ast.Struct
	consts  map[string]*ast.Const
	std     map[string]*ast.Std // nil untuk modul buatan pengguna
	used    bool
}

type checker struct {
	funcs   map[string]*ast.Func
	structs map[string]*ast.Struct
	lists   map[*ast.Type]*ast.Type
	options map[*ast.Type]*ast.Type
	results map[*ast.Type]*ast.Type
	maps    map[[2]*ast.Type]*ast.Type // kunci kedua nil untuk set
	prog    *ast.Program
	file    *ast.File
	imports map[string]*module
	done    map[*ast.File]*module
	py      map[string]*ast.PyImport
	pySeen  map[*ast.Type]bool
	errs    *diag.List
	unused  []*ast.Name
	fn      *ast.Func
	scopes  []map[string]*variable
	gone    map[string]bool // nama yang bloknya sudah berakhir, untuk saran
	loops   int
	inside  []inside // lambda yang sedang diperiksa, yang terdalam paling akhir
	lambdas int
	tuples  map[string]*ast.Type // tuple dan tipe fungsi
	consts  map[string]*ast.Const
	pending []pending       // isi parallel.map yang belum diperiksa keamanannya
	outside map[string]bool // variabel dari kode di luar fungsi, untuk saran
}

// Check memeriksa semua file. Error dicatat di file masing-masing.
func Check(prog *ast.Program) {
	c := &checker{lists: map[*ast.Type]*ast.Type{}, options: map[*ast.Type]*ast.Type{},
		results: map[*ast.Type]*ast.Type{}, maps: map[[2]*ast.Type]*ast.Type{}, prog: prog, pySeen: map[*ast.Type]bool{}, tuples: map[string]*ast.Type{}, done: map[*ast.File]*module{}}
	c.list(ast.Str) // selalu ada, dipakai split()
	for _, f := range prog.Files {
		for _, im := range f.PyImports {
			im.Index = len(prog.PyImports)
			prog.PyImports = append(prog.PyImports, im)
		}
	}
	for i, f := range prog.Files {
		f.Index = i
		c.checkFile(f, i == len(prog.Files)-1)
		if f.Errs.Any() {
			return // file berikutnya mungkin bergantung pada file ini
		}
	}
	c.safety()
}

func (c *checker) checkFile(f *ast.File, last bool) {
	errs := f.Errs
	c.file, c.errs, c.unused = f, errs, nil
	c.funcs, c.structs, c.imports = map[string]*ast.Func{}, map[string]*ast.Struct{}, map[string]*module{}
	c.done[f] = &module{funcs: c.funcs, structs: c.structs}
	for _, im := range f.Imports {
		if c.imports[im.Name] != nil {
			errs.Add(im.Pos, len(im.Name), "", "`%s` is imported twice", im.Name)
			continue
		}
		m := &module{im: im, std: Std(im.Name)}
		if im.File != nil {
			m.funcs, m.structs, m.consts = c.done[im.File].funcs, c.done[im.File].structs, c.done[im.File].consts
		}
		c.imports[im.Name] = m
	}
	c.py = map[string]*ast.PyImport{}
	c.outside = nil
	for _, im := range f.PyImports {
		if old := c.py[im.Name]; old != nil && (old.Root || !strings.Contains(old.Module, ".") && old.Attr == "") && im.Root && strings.Split(old.Module, ".")[0] == im.Name {
			continue // import a.b dan import a.c memberi nama a yang sama
		}
		if c.py[im.Name] != nil || c.imports[im.Name] != nil {
			errs.Add(im.Pos, im.Len, "give one of them another name with `as`", "`%s` is imported twice", im.Name)
		}
		if im.Name == im.Module && im.Attr == "" && (im.Name == "parallel" || im.Name == "matrix") {
			errs.Add(im.Pos, im.Len, "move it above `use python`", "`%s` is a Jamak module", im.Name)
		}
		if builtins[im.Name] {
			errs.Add(im.Pos, im.Len, "choose another name with `as`", "`%s` is a built-in name", im.Name)
		}
		c.py[im.Name] = im
	}
	c.structDefs()
	tag := ""
	if !last {
		tag = strconv.Itoa(f.Index)
	}
	c.constants(f, tag, last)
	for _, s := range f.Structs {
		c.defaults(s.Fields, "fields")
	}
	for _, fn := range f.Funcs {
		fn.Tag = "f" + tag + "_" + fn.Name
		if c.consts[fn.Name] != nil {
			errs.Add(fn.Pos, len(fn.Name), "choose another name", "`%s` is already a constant", fn.Name)
		}
		if c.imports[fn.Name] != nil || c.py[fn.Name] != nil {
			errs.Add(fn.Pos, len(fn.Name), "choose another name", "`%s` is an imported module", fn.Name)
		}
		if fn.Implicit && !last {
			errs.Add(fn.Pos, 1, "move this code into a function", "an imported file can only have `struct`, `func` and constants")
			return
		}
		if fn.Implicit && c.funcs["main"] != nil {
			errs.Add(fn.Pos, 1, "move this code into `main`, or remove `func main()` and write everything outside", "code cannot be outside a function when there is `func main()`")
			return
		}
		if fn.Implicit {
			c.outside = map[string]bool{}
			for _, s := range fn.Body {
				if a, ok := s.(*ast.Assign); ok {
					if n, ok := a.Target.(*ast.Name); ok {
						c.outside[n.Name] = true
					}
				}
			}
		}
		if builtins[fn.Name] {
			errs.Add(fn.Pos, len(fn.Name), "choose another name", "`%s` is a built-in function", fn.Name)
		} else if c.structs[fn.Name] != nil {
			errs.Add(fn.Pos, len(fn.Name), "choose another name", "`%s` is already a struct", fn.Name)
		} else if old := c.funcs[fn.Name]; old != nil {
			errs.Add(fn.Pos, len(fn.Name), "", "function `%s` is already defined on line %d", fn.Name, old.Pos.Line)
		} else {
			c.funcs[fn.Name] = fn
		}
		c.header(fn)
	}
	for _, s := range f.Structs {
		c.structFuncs(s, tag)
	}
	c.findMutates(f)
	if m := c.funcs["main"]; m != nil {
		if !last {
			errs.Add(m.Pos, 4, "rename it", "an imported file cannot have `main`")
		}
		if len(m.Params) > 0 || m.Result != nil && m.Result.Type != c.result(ast.None) {
			errs.Add(m.Pos, 4, "write `func main():`, or `func main() -> None or Error:`", "`main` takes no parameters and returns nothing")
		}
	}
	for _, s := range f.Structs {
		for _, fn := range s.Funcs {
			c.function(fn)
		}
	}
	for _, fn := range f.Funcs {
		c.function(fn)
	}
	if errs.Any() {
		return // nama yang tidak dipakai sering hanya akibat dari error lain
	}
	c.tests(f)
	if last && !c.prog.Library && !c.prog.Part && c.funcs["main"] == nil {
		errs.Add(diag.Pos{Line: 1, Col: 1}, 1, "write the code below the functions, or put it in `func main():`", "this program has nothing to run")
	}
	for _, im := range f.Imports {
		if !c.imports[im.Name].used {
			errs.Add(im.Pos, len(im.Name), "remove this line", "`%s` is imported but never used", im.Name)
		}
	}
	for _, im := range f.PyImports {
		if !im.Used && !c.py[im.Name].Used {
			errs.Add(im.Pos, im.Len, "remove this line", "`%s` is imported but never used", im.Name)
		}
	}
	for _, k := range f.Consts {
		if !k.Used {
			c.at(k.Name, "remove it", "constant `%s` is never used", k.Name.Name)
		}
	}
	for _, n := range c.unused {
		c.at(n, "remove it, or name it `_` if you do not need the value", "variable `%s` is never used", n.Name)
	}
}

// header memeriksa tipe parameter, nilai bawaan, dan tipe hasil.
func (c *checker) header(fn *ast.Func) {
	for i := range fn.Params {
		p := &fn.Params[i]
		if fn.Struct != nil && i == 0 { // self
			p.Type = &ast.TypeName{Name: fn.Struct.Name, Pos: p.Name.Pos, Len: p.Name.Len, Type: fn.Struct.Type}
			continue
		}
		c.typeName(p.Type)
		if p.Type.Type == ast.None {
			c.errs.Add(p.Type.Pos, 4, "", "a parameter cannot be `None`")
			p.Type.Type = ast.Invalid
		}
	}
	c.defaults(fn.Params, "parameters")
	if fn.Result != nil {
		c.typeName(fn.Result)
		if fn.Result.Type == ast.None {
			fn.Result = nil
		}
	}
}

// defaults memeriksa nilai bawaan. Nilainya dibuat baru di setiap panggilan, jadi `[]` aman.
func (c *checker) defaults(list []ast.Param, what string) {
	seen := false
	for i := range list {
		p := &list[i]
		if p.Default == nil {
			if seen {
				c.at(p.Name, "move it to the front, or give it a default too", "%s without a default must come first", what)
				return
			}
			continue
		}
		seen = true
		if bad := c.notConstant(p.Default); bad != nil {
			c.at(bad, "write the value itself, like `0`, `\"\"` or `[]`, or use a constant", "a default must be a fixed value")
			p.Default = nil
			return
		}
		p.Default = c.want(p.Default, p.Type.Type, "`"+p.Name.Name+"` is `"+p.Type.Type.Name+"`")
	}
}

// notConstant mencari bagian yang bukan nilai tetap, atau nil jika tidak ada.
func (c *checker) notConstant(e ast.Expr) ast.Expr {
	var parts []ast.Expr
	switch e := e.(type) {
	case *ast.Name:
		if c.consts[e.Name] != nil {
			return nil
		}
		return e
	case *ast.Tuple:
		parts = e.Elems
	case *ast.IntLit, *ast.FloatLit, *ast.StringLit, *ast.BoolLit, *ast.NoneLit, *ast.ImagLit:
		return nil
	case *ast.Unary:
		parts = []ast.Expr{e.X}
	case *ast.ListLit:
		parts = e.Elems
	case *ast.SetLit:
		parts = e.Elems
	case *ast.MapLit:
		parts = append(append(parts, e.Keys...), e.Values...)
	default:
		return e
	}
	for _, x := range parts {
		if bad := c.notConstant(x); bad != nil {
			return bad
		}
	}
	return nil
}

func (c *checker) structFuncs(s *ast.Struct, tag string) {
	seen := map[string]int{}
	for _, f := range s.Fields {
		seen[f.Name.Name] = f.Name.Pos.Line
	}
	for _, fn := range s.Funcs {
		// Panjang nama struct ikut ditulis, supaya A_b.c dan A.b_c tidak bertabrakan di C.
		fn.Tag = "m" + tag + "_" + strconv.Itoa(len(s.Name)) + s.Name + "_" + fn.Name
		if line := seen[fn.Name]; line != 0 {
			c.errs.Add(fn.Pos, len(fn.Name), "choose another name", "`%s` already has `%s` on line %d", s.Name, fn.Name, line)
		}
		seen[fn.Name] = fn.Pos.Line
		c.header(fn)
	}
}

// onSelf mengikuti self.a.b lewat field bertipe struct. Mengembalikan nil jika tidak berawal dari self.
func onSelf(e ast.Expr, self *ast.Struct) *ast.Struct {
	switch e := e.(type) {
	case *ast.Name:
		if e.Name == "self" {
			return self
		}
	case *ast.Field:
		if s := onSelf(e.X, self); s != nil {
			for _, f := range s.Fields {
				if f.Name.Name == e.Name && f.Type.Type.Kind == ast.KStruct {
					return f.Type.Type.Struct
				}
			}
		}
	}
	return nil
}

// findMutates menandai fungsi struct yang mengubah self, langsung atau lewat fungsi lain.
func (c *checker) findMutates(f *ast.File) {
	calls := map[*ast.Func][]*ast.Func{}
	for _, s := range f.Structs {
		for _, fn := range s.Funcs {
			change := func(target ast.Expr) {
				if x, ok := target.(*ast.Field); ok && onSelf(x.X, s) != nil {
					fn.Mutates = true
				}
			}
			ast.Walk(fn.Body, func(x any) {
				switch x := x.(type) {
				case *ast.Assign:
					change(x.Target)
				case *ast.MultiAssign:
					for _, t := range x.Targets {
						change(t)
					}
				case *ast.Method:
					if in := onSelf(x.X, s); in != nil && in.Func(x.Name) != nil {
						calls[fn] = append(calls[fn], in.Func(x.Name))
					}
				}
			})
		}
	}
	for again := true; again; {
		again = false
		for fn, list := range calls {
			for _, other := range list {
				if other.Mutates && !fn.Mutates {
					fn.Mutates, again = true, true
				}
			}
		}
	}
}

func (c *checker) list(elem *ast.Type) *ast.Type {
	if elem == ast.Invalid {
		return elem
	}
	t := c.lists[elem]
	if t == nil {
		t = &ast.Type{Kind: ast.KList, Name: "list[" + elem.Name + "]", Elem: elem}
		c.lists[elem] = t
		c.prog.Lists = append(c.prog.Lists, t)
	}
	return t
}

// mapOf adalah tipe map[k, v], atau set[k] jika v bernilai nil.
func (c *checker) mapOf(k, v *ast.Type) *ast.Type {
	if k == ast.Invalid || v == ast.Invalid {
		return ast.Invalid
	}
	key := [2]*ast.Type{k, v}
	if c.maps[key] == nil {
		t := &ast.Type{Kind: ast.KSet, Name: "set[" + k.Name + "]", Elem: k}
		if v != nil {
			t = &ast.Type{Kind: ast.KMap, Name: "map[" + k.Name + ", " + v.Name + "]", Key: k, Elem: v}
			c.list(v) // untuk values()
		}
		c.maps[key] = t
		c.prog.Maps = append(c.prog.Maps, t)
		c.list(k) // untuk keys()
	}
	return c.maps[key]
}

// canBeKey berlaku untuk kunci map dan isi set.
func canBeKey(t *ast.Type) bool {
	return t.IsInt() || t == ast.Str || t == ast.Rune || t == ast.Bool
}

// module mengembalikan modul jika e adalah nama modul yang di-import.
func (c *checker) module(e ast.Expr) *module {
	n, ok := e.(*ast.Name)
	if !ok || c.lookup(n.Name) != nil {
		return nil
	}
	m := c.imports[n.Name]
	if m != nil {
		m.used = true
	}
	return m
}

// option adalah tipe `t or None`.
func (c *checker) option(t *ast.Type) *ast.Type { return c.wrap(c.options, ast.KOption, t, " or None") }

// result adalah tipe `t or Error`. t boleh None.
func (c *checker) result(t *ast.Type) *ast.Type {
	return c.wrap(c.results, ast.KResult, t, " or Error")
}

func (c *checker) wrap(known map[*ast.Type]*ast.Type, kind ast.Kind, t *ast.Type, suffix string) *ast.Type {
	if t == ast.Invalid {
		return t
	}
	if known[t] == nil {
		known[t] = &ast.Type{Kind: kind, Name: t.Name + suffix, Elem: t}
		c.prog.Wraps = append(c.prog.Wraps, known[t])
	}
	return known[t]
}

func isWrap(t *ast.Type) bool { return t.Kind == ast.KOption || t.Kind == ast.KResult }

func (c *checker) structDefs() {
	for _, s := range c.file.Structs {
		s.Type = &ast.Type{Kind: ast.KStruct, Name: s.Name, Struct: s}
		s.Tag = "S_" + s.Name
		if c.file != c.prog.Files[len(c.prog.Files)-1] {
			s.Tag = "S" + strconv.Itoa(c.file.Index) + "_" + s.Name
		}
		if builtins[s.Name] || s.Name == "list" || s.Name == "map" || s.Name == "set" || c.imports[s.Name] != nil || c.py[s.Name] != nil {
			c.errs.Add(s.Pos, len(s.Name), "choose another name", "`%s` is a built-in name", s.Name)
		} else if old := c.structs[s.Name]; old != nil {
			c.errs.Add(s.Pos, len(s.Name), "", "struct `%s` is already defined on line %d", s.Name, old.Pos.Line)
		} else {
			c.structs[s.Name] = s
		}
	}
	for _, s := range c.file.Structs {
		seen := map[string]bool{}
		for _, f := range s.Fields {
			if seen[f.Name.Name] {
				c.at(f.Name, "", "field `%s` is used twice", f.Name.Name)
			}
			seen[f.Name.Name] = true
			c.typeName(f.Type)
			if f.Type.Type == ast.None {
				c.errs.Add(f.Type.Pos, 4, "", "a field cannot be `None`")
				f.Type.Type = ast.Invalid
			}
		}
	}
	// Urutkan supaya struct yang dimuat didefinisikan lebih dulu di C.
	var order []*ast.Struct
	state := map[*ast.Struct]int{}
	var visit func(s *ast.Struct)
	visit = func(s *ast.Struct) {
		state[s] = 1
		for _, f := range parts(s) {
			t := f.Type.Type
			if t.Kind != ast.KStruct || c.structs[t.Name] != t.Struct {
				continue
			}
			switch in := t.Struct; state[in] {
			case 0:
				visit(in)
			case 1:
				c.at(f.Name, "use `list["+in.Name+"]` instead", "struct `%s` cannot contain itself directly", in.Name)
			}
		}
		state[s] = 2
		order = append(order, s)
	}
	for _, s := range c.file.Structs {
		if state[s] == 0 {
			visit(s)
		}
	}
	c.file.Structs = order
}

// parts adalah field yang disimpan langsung di dalam s, termasuk yang ada di dalam tuple dan `or None`.
func parts(s *ast.Struct) []ast.StructField {
	var out []ast.StructField
	for _, f := range s.Fields {
		t := f.Type.Type
		for isWrap(t) {
			t = t.Elem
		}
		if !t.IsTuple() {
			out = append(out, ast.StructField{Name: f.Name, Type: &ast.TypeName{Type: t}})
			continue
		}
		for _, x := range parts(t.Struct) {
			out = append(out, ast.StructField{Name: f.Name, Type: x.Type})
		}
	}
	return out
}

func (c *checker) typeName(t *ast.TypeName) {
	t.Type = ast.Invalid
	switch {
	case t.Items != nil && t.Name == "tuple" || t.Name == "func" && t.Or == "":
		items := make([]*ast.Type, len(t.Items))
		for i, x := range t.Items {
			c.typeName(x)
			if items[i] = x.Type; x.Type == ast.None {
				c.errs.Add(x.Pos, x.Len, "", "`None` cannot be used here")
				items[i] = ast.Invalid
			}
		}
		if t.Name == "tuple" {
			t.Type = c.tuple(items)
			return
		}
		result := ast.None
		if t.Elem != nil {
			c.typeName(t.Elem)
			result = t.Elem.Type
		}
		t.Type = c.funcType(items, result)
	case t.Or != "":
		c.typeName(t.Elem)
		in := t.Elem.Type
		if in.Kind == ast.KResult || in == ast.Error || in.Kind == ast.KOption && t.Or == "None" || in == ast.None && t.Or == "None" {
			c.errs.Add(t.Pos, t.Len, "the order is `T or None or Error`", "`%s or %s` is not a valid type", in, t.Or)
		} else if t.Or == "None" {
			t.Type = c.option(in)
		} else {
			t.Type = c.result(in)
		}
	case t.Module == "python" && t.Name == "Object" && t.Elem == nil && c.imports["python"] == nil:
		t.Type = ast.Py
	case t.Module != "":
		m := c.imports[t.Module]
		if m == nil {
			c.errs.Add(t.Pos, len(t.Module), "add `import "+t.Module+"` at the top", "unknown module `%s`", t.Module)
			return
		}
		m.used = true
		if t.Module == "matrix" && t.Name == "Matrix" && m.std != nil && t.Elem == nil {
			t.Type = ast.Matrix
			return
		}
		if m.structs[t.Name] == nil || t.Elem != nil {
			c.errs.Add(t.Pos, t.Len, "", "`%s` has no type `%s`", t.Module, t.Name)
			return
		}
		t.Type = m.structs[t.Name].Type
	case t.Name == "map" || t.Name == "set":
		if t.Elem == nil || (t.Name == "map") != (t.Key != nil) {
			c.errs.Add(t.Pos, t.Len, "", "%s", map[string]string{"map": "write it like `map[str, int]`", "set": "write it like `set[str]`"}[t.Name])
			return
		}
		key := t.Elem
		c.typeName(t.Elem)
		if t.Key != nil {
			key = t.Key
			c.typeName(key)
			if t.Elem.Type == ast.None {
				c.errs.Add(t.Elem.Pos, 4, "use `set` if there are only keys", "a map cannot hold `None`")
				return
			}
		}
		if !canBeKey(key.Type) && key.Type != ast.Invalid {
			c.errs.Add(key.Pos, key.Len, "use an `int`, `str`, `rune` or `bool`", "`%s` cannot be a key", key.Type)
			return
		}
		if t.Key != nil {
			t.Type = c.mapOf(key.Type, t.Elem.Type)
		} else {
			t.Type = c.mapOf(key.Type, nil)
		}
	case t.Name == "list" && t.Key != nil:
		c.errs.Add(t.Pos, t.Len, "write it like `list[int]`", "`list` takes one type")
	case t.Name == "list":
		if t.Elem == nil {
			c.errs.Add(t.Pos, t.Len, "write it like `list[int]`", "`list` needs the type of its items")
			return
		}
		c.typeName(t.Elem)
		if t.Elem.Type == ast.None {
			c.errs.Add(t.Elem.Pos, 4, "", "a list cannot hold `None`")
			return
		}
		t.Type = c.list(t.Elem.Type)
	case t.Elem != nil:
		c.errs.Add(t.Pos, t.Len, "", "`%s` does not take a type in `[]`", t.Name)
	case typeNames[t.Name] != nil:
		t.Type = typeNames[t.Name]
	case c.structs[t.Name] != nil:
		t.Type = c.structs[t.Name].Type
	default:
		names := []string{"list", "map", "set"}
		for n := range typeNames {
			names = append(names, n)
		}
		for n := range c.structs {
			names = append(names, n)
		}
		help := otherNames[t.Name]
		if help == "" {
			help = suggest(t.Name, names)
		}
		c.errs.Add(t.Pos, t.Len, help, "unknown type `%s`", t.Name)
	}
}

func (c *checker) at(e ast.Expr, help, format string, args ...any) {
	c.errs.Add(e.Base().Pos, e.Base().Len, help, format, args...)
}

func (c *checker) push() { c.scopes = append(c.scopes, map[string]*variable{}) }

func (c *checker) pop() {
	for name, v := range c.scopes[len(c.scopes)-1] {
		c.gone[name] = true
		if !v.used {
			c.unused = append(c.unused, v.name)
		}
	}
	c.scopes = c.scopes[:len(c.scopes)-1]
}

func (c *checker) lookup(name string) *variable {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if v := c.scopes[i][name]; v != nil {
			return v
		}
	}
	return nil
}

func (c *checker) declare(n *ast.Name, t *ast.Type) *variable {
	if builtins[n.Name] {
		c.at(n, "choose another name", "`%s` is a built-in name", n.Name)
	}
	if c.imports[n.Name] != nil || c.py[n.Name] != nil {
		c.at(n, "choose another name", "`%s` is an imported module", n.Name)
	}
	if c.consts[n.Name] != nil {
		c.at(n, "choose another name", "`%s` is already a constant", n.Name)
	}
	n.Type = t
	v := &variable{name: n, typ: t, used: n.Name[0] == '_'}
	c.scopes[len(c.scopes)-1][n.Name] = v
	return v
}

func (c *checker) function(fn *ast.Func) {
	c.fn, c.scopes, c.gone, c.loops, c.inside = fn, nil, map[string]bool{}, 0, nil
	c.push()
	for _, p := range fn.Params {
		if c.lookup(p.Name.Name) != nil {
			c.at(p.Name, "", "parameter `%s` is used twice", p.Name.Name)
		}
		c.declare(p.Name, p.Type.Type).used = true
	}
	ends := c.block(fn.Body)
	if fn.Result != nil && !ends && !mayEnd(fn) {
		c.errs.Add(fn.Pos, len(fn.Name), "add a `return` for every path", "function `%s` can end without returning `%s`", fn.Name, fn.Result.Type)
	}
}

// mayEnd berlaku untuk `None or Error`: sampai di akhir fungsi berarti berhasil.
func mayEnd(fn *ast.Func) bool {
	t := fn.Result.Type
	return t == ast.Invalid || t.Kind == ast.KResult && t.Elem == ast.None
}

// block mengembalikan true jika eksekusi tidak mungkin melewati akhir blok.
func (c *checker) block(body []ast.Stmt) bool {
	c.push()
	defer c.pop()
	ends := false
	for _, s := range body {
		if ends {
			pos, n := start(s)
			c.errs.Add(pos, n, "remove it, or move it before the line that ends the block", "this code can never run")
			break
		}
		ends = c.stmt(s)
	}
	return ends
}

func (c *checker) stmt(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ExprStmt:
		switch s.X.(type) {
		case *ast.Call, *ast.Method, *ast.Try:
			t := c.expr(s.X)
			if m, ok := s.X.(*ast.Method); ok && m.Std != nil && m.Std.Ends {
				return true
			}
			if t.Kind == ast.KResult {
				c.unhandled(s.X, t)
			} else if t != ast.None && t != ast.Invalid && t != ast.Py {
				c.at(s.X, "use it, or write `_ = ...` to ignore it", "the `%s` returned here is not used", t)
			}
			return false
		}
		if c.expr(s.X) != ast.Invalid {
			c.at(s.X, "", "this value is not used")
		}
	case *ast.Collect:
		c.collect(s.Comp)
	case *ast.Assert:
		c.assert(s)
	case *ast.Assign:
		c.assign(s)
	case *ast.MultiAssign:
		c.multiAssign(s)
	case *ast.Match:
		return c.match(s)
	case *ast.If:
		all := s.Else != nil
		for i := range s.Branches {
			b := &s.Branches[i]
			c.condition(b.Cond)
			all = c.block(b.Body) && all
		}
		if s.Else != nil {
			all = c.block(s.Else) && all
		}
		return all
	case *ast.While:
		c.condition(s.Cond)
		c.loops++
		c.block(s.Body)
		c.loops--
		lit, ok := s.Cond.(*ast.BoolLit)
		return ok && lit.Value && !hasBreak(s.Body)
	case *ast.For:
		c.forStmt(s)
	case *ast.Return:
		c.ret(s)
		return true
	case *ast.Break:
		c.inLoop(s.Pos, "break")
		return true
	case *ast.Continue:
		c.inLoop(s.Pos, "continue")
		return true
	}
	return false
}

// start mencari posisi awal pernyataan untuk pesan error.
func start(s ast.Stmt) (diag.Pos, int) {
	first := func(e ast.Expr) (diag.Pos, int) {
		for {
			switch x := e.(type) {
			case *ast.Field:
				e = x.X
			case *ast.Index:
				e = x.X
			case *ast.Method:
				e = x.X
			default:
				return e.Base().Pos, e.Base().Len
			}
		}
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		return first(s.X)
	case *ast.Assign:
		return first(s.Target)
	case *ast.If:
		return first(s.Branches[0].Cond)
	case *ast.While:
		return first(s.Cond)
	case *ast.For:
		return s.Pos, 3
	case *ast.MultiAssign:
		return first(s.Targets[0])
	case *ast.Match:
		return s.Pos, 5
	case *ast.Return:
		return s.Pos, 6
	case *ast.Break:
		return s.Pos, 5
	case *ast.Continue:
		return s.Pos, 8
	}
	return diag.Pos{Line: 1, Col: 1}, 1
}

// hasBreak mencari break milik loop ini, bukan milik loop di dalamnya.
func hasBreak(body []ast.Stmt) bool {
	for _, s := range body {
		switch s := s.(type) {
		case *ast.Break:
			return true
		case *ast.If:
			for _, b := range s.Branches {
				if hasBreak(b.Body) {
					return true
				}
			}
			if hasBreak(s.Else) {
				return true
			}
		case *ast.Match:
			for _, m := range s.Cases {
				if hasBreak(m.Body) {
					return true
				}
			}
		}
	}
	return false
}

func (c *checker) forStmt(s *ast.For) {
	item, second := ast.Int, ast.Invalid
	if s.List != nil {
		t := c.loopOver(s)
		if t == nil {
			t = c.plain(s.List)
		}
		item = ast.Invalid
		switch t.Kind {
		case ast.KList, ast.KSet, ast.KIter:
			item = t.Elem
		case ast.KMap:
			item, second = t.Key, t.Elem
		case ast.KPy:
			item, second = ast.Py, ast.Py
		case ast.KInvalid:
		default:
			c.at(s.List, "use a list, map, set or `range()`", "`for` cannot go through `%s`", t)
		}
		if t.Kind == ast.KStr {
			s.List.Base().Type = ast.Invalid
		}
		if s.Value != nil && t.Kind == ast.KList && item.IsTuple() && len(item.Struct.Fields) == 2 {
			item, second = item.Struct.Fields[0].Type.Type, item.Struct.Fields[1].Type.Type
		} else if s.Value != nil && t.Kind != ast.KMap && t != ast.Py && t != ast.Invalid && item != ast.Invalid {
			c.at(s.Value, "for an index, use `for i, x in enumerate(items):`", "each item of `%s` is one value, not two", t)
		}
	} else if s.Value != nil {
		c.at(s.Value, "", "`range` gives one value")
	}
	for i, a := range s.Range {
		s.Range[i] = c.want(a, ast.Int, "`range` needs `int`")
	}
	if len(s.Range) == 3 {
		if lit, ok := s.Range[2].(*ast.IntLit); ok && lit.Value == 0 {
			c.at(lit, "", "the step of `range` cannot be 0")
		}
	}
	if c.lookup(s.Var.Name) != nil {
		c.at(s.Var, "choose another name", "variable `%s` already exists", s.Var.Name)
	}
	c.push()
	if n := s.Index; n != nil {
		if n.Type = ast.Int; c.lookup(n.Name) != nil && n.Name != "_" {
			c.at(n, "choose another name", "variable `%s` already exists", n.Name)
		}
		if n.Name != "_" {
			c.declare(n, ast.Int)
		}
	}
	s.Var.Type = item
	if s.Var.Name != "_" {
		c.declare(s.Var, item).copy = s.List != nil && item.Kind == ast.KStruct
	}
	if v := s.Value; v != nil {
		v.Type = second
		if c.lookup(v.Name) != nil && v.Name != "_" {
			c.at(v, "choose another name", "variable `%s` already exists", v.Name)
		}
		if v.Name != "_" {
			c.declare(v, second).copy = second.Kind == ast.KStruct
		}
	}
	c.loops++
	c.block(s.Body)
	c.loops--
	c.pop()
}

func (c *checker) inLoop(pos diag.Pos, word string) {
	if c.loops == 0 {
		c.errs.Add(pos, len(word), "", "`%s` can only be used inside a loop", word)
	}
}

func (c *checker) ret(s *ast.Return) {
	if c.fn.Implicit {
		c.errs.Add(s.Pos, 6, "to stop the program, use `os.exit(0)`", "`return` can only be used inside a function")
		return
	}
	switch {
	case s.Value == nil && c.fn.Result != nil && mayEnd(c.fn):
	case s.Value == nil && c.fn.Result != nil:
		c.errs.Add(s.Pos, 6, "", "`%s` must return `%s`", c.fn.Name, c.fn.Result.Type)
	case s.Value != nil && c.fn.Result == nil:
		if c.expr(s.Value) != ast.Invalid {
			c.at(s.Value, "add the type, like `func "+c.fn.Name+"() -> int:`", "`%s` has no return type", c.fn.Name)
		}
	case s.Value != nil:
		s.Value = c.want(s.Value, c.fn.Result.Type, "`"+c.fn.Name+"` returns `"+c.fn.Result.Type.Name+"`")
	}
}

func (c *checker) condition(e ast.Expr) {
	if t := c.plain(e); t != ast.Bool && t != ast.Py && t != ast.Invalid {
		help := ""
		if t.IsNumber() {
			help = "compare it, like `x != 0`"
		}
		c.at(e, help, "a condition must be `bool`, but this is `%s`", t)
	}
}

func (c *checker) assign(s *ast.Assign) {
	n, isName := s.Target.(*ast.Name)
	if isName && n.Name == "_" {
		if s.Op != "" || s.Type != nil {
			c.at(n, "", "`_` only ignores a value, write `_ = ...`")
			return
		}
		n.Type = c.value(s.Value)
		if n.Type.Kind == ast.KResult {
			c.unhandled(s.Value, n.Type)
		}
		s.New = true
		return
	}
	var old *ast.Type
	if isName && (c.replacesSelf(n) || c.replacesConst(n)) {
		c.funcOrValue(s.Value)
		return
	}
	if isName {
		if v := c.lookup(n.Name); v != nil {
			old = v.typ
			n.Type = old
		}
	} else {
		old = c.value(s.Target)
		c.canChange(s.Target)
	}
	if s.Op != "" {
		if old == nil {
			c.expr(n)
			c.expr(s.Value)
			return
		}
		b := s.Value.Base()
		s.Value = &ast.Binary{Node: ast.Node{Pos: b.Pos, Len: b.Len}, Op: s.Op,
			X: &ast.Current{Node: ast.Node{Pos: b.Pos, Len: b.Len, Type: old}}, Y: s.Value}
	}
	if s.Type != nil {
		c.typeName(s.Type)
		if old != nil {
			c.at(n, "remove the type to change its value", "variable `%s` already exists", n.Name)
			return
		}
		if s.Type.Type == ast.None {
			c.errs.Add(s.Type.Pos, 4, "", "a variable cannot be `None`")
			s.Type.Type = ast.Invalid
		}
		s.Value = c.want(s.Value, s.Type.Type, "`"+n.Name+"` is `"+s.Type.Type.Name+"`")
		c.declare(n, s.Type.Type)
		s.New = true
		return
	}
	if old != nil {
		what := "this item"
		if isName {
			what = "`" + n.Name + "`"
		} else if f, ok := s.Target.(*ast.Field); ok {
			what = "`" + f.Name + "`"
		}
		s.Value = c.want(s.Value, old, what+" is `"+old.Name+"`")
		return
	}
	c.declare(n, c.newValue(n, s.Value))
	s.New = true
}

func (c *checker) replacesSelf(n *ast.Name) bool {
	if n.Name != "self" || c.fn.Struct == nil {
		return false
	}
	c.at(n, "change its fields instead, like `self.name = ...`", "`self` cannot be replaced")
	return true
}

func (c *checker) replacesConst(n *ast.Name) bool {
	if c.constant(n.Name) == nil {
		return false
	}
	c.at(n, "a name in capital letters is a constant, use small letters for a value that changes", "constant `%s` cannot be changed", n.Name)
	return true
}

// newValue memeriksa nilai untuk variabel baru yang tipenya ditebak.
func (c *checker) newValue(n *ast.Name, e ast.Expr) *ast.Type {
	t := c.value(e)
	if t == ast.NoneValue {
		c.at(e, "write the type, like `"+n.Name+": int or None = None`", "the type of this `None` is not known")
		return ast.Invalid
	}
	if t.Kind == ast.KIter {
		c.at(e, "write it like `for x in ...:`", "this can only be used in `for`")
		return ast.Invalid
	}
	return t
}

func (c *checker) multiAssign(s *ast.MultiAssign) {
	if len(s.Values) == 1 {
		if !c.unpack(s) {
			return
		}
	}
	if len(s.Targets) != len(s.Values) {
		c.at(s.Targets[0], "", "%d variables need %d values, but %d given", len(s.Targets), len(s.Targets), len(s.Values))
		return
	}
	s.New = make([]bool, len(s.Targets))
	types := make([]*ast.Type, len(s.Targets))
	seen := map[string]bool{}
	for i, t := range s.Targets {
		n, ok := t.(*ast.Name)
		if !ok {
			types[i] = c.value(t)
			c.canChange(t)
			continue
		}
		if c.replacesSelf(n) || c.replacesConst(n) {
			return
		}
		if n.Name != "_" && seen[n.Name] {
			c.at(n, "", "`%s` is given a value twice", n.Name)
			return
		}
		seen[n.Name] = true
		if v := c.lookup(n.Name); v != nil {
			types[i], n.Type = v.typ, v.typ
		}
	}
	for i, v := range s.Values {
		if types[i] != nil {
			s.Values[i] = c.want(v, types[i], "this needs `"+types[i].Name+"`")
			continue
		}
		s.New[i] = true
		n := s.Targets[i].(*ast.Name)
		n.Type = c.newValue(n, v)
		if n.Name == "_" && n.Type.Kind == ast.KResult {
			c.unhandled(v, n.Type)
		}
	}
	for i, t := range s.Targets { // setelah semua nilai diperiksa, supaya nilai tidak melihat variabel baru
		if n := t.(ast.Expr); s.New[i] && n.(*ast.Name).Name != "_" {
			c.declare(n.(*ast.Name), n.Base().Type)
		}
	}
}

func (c *checker) match(s *ast.Match) bool {
	t := c.value(s.X)
	if t == ast.NoneValue {
		c.at(s.X, "", "this is always `None`")
		t = ast.Invalid
	}
	wrapped := isWrap(t)
	if !wrapped && !t.IsInt() && t != ast.Str && t != ast.Rune && t != ast.Bool && t != ast.Invalid {
		c.at(s.X, "", "`match` cannot be used with `%s`", t)
		t = ast.Invalid
	}
	seen := map[any]bool{}
	all := true
	for _, m := range s.Cases {
		bind := ast.Invalid
		if m.Kind == ast.CaseName && c.constant(m.Name.Name) != nil {
			k := c.constant(m.Name.Name)
			k.Used = true
			if m.Value = k.Value; !IsLiteral(k.Value) {
				c.at(m.Name, "", "constant `%s` cannot be used in a `case`", m.Name.Name)
				m.Value = &ast.IntLit{Node: m.Name.Node}
			}
			m.Kind, m.Name = ast.CaseValue, nil
		}
		var key any = m.Kind
		bad := false
		switch m.Kind {
		case ast.CaseNone:
			bad = t.Kind != ast.KOption
		case ast.CaseOk:
			bad = t.Kind != ast.KResult
			if !bad {
				bind = t.Elem
				if bind == ast.None && m.Name != nil {
					c.at(m.Name, "write `case Ok:`", "there is no value here")
				} else if bind != ast.None && m.Name == nil {
					c.errs.Add(m.Pos, m.Len, "write `case Ok(x):`, or `case Ok(_):` to ignore it", "the value of `Ok` is ignored")
				}
			}
		case ast.CaseError:
			bad = t.Kind != ast.KResult
			bind = ast.Error
			if m.Name == nil {
				c.errs.Add(m.Pos, m.Len, "write `case Error(e):`, or `case Error(_):` to ignore it", "the error is ignored")
			}
		case ast.CaseName:
			bad = t.Kind == ast.KResult
			if bind = t; t.Kind == ast.KOption {
				bind = t.Elem
			}
		case ast.CaseValue:
			if wrapped {
				bad = true
				break
			}
			m.Value = c.want(cloneLit(m.Value), t, "`match` compares `"+t.Name+"`")
			switch v := m.Value.(type) {
			case *ast.IntLit:
				key = v.Value
			case *ast.StringLit:
				key = v.Value
			case *ast.BoolLit:
				key = v.Value
			}
		}
		if t == ast.Invalid {
			bind = t
		} else if bad {
			help := map[bool]string{true: "use `case Ok(x):` and `case Error(e):`", false: ""}[t.Kind == ast.KResult]
			if t.Kind == ast.KOption {
				help = "use `case None:` and `case x:`"
			}
			c.errs.Add(m.Pos, m.Len, help, "this `case` can never match `%s`", t)
		} else if seen[key] || !wrapped && seen[ast.CaseName] {
			c.errs.Add(m.Pos, m.Len, "", "an earlier `case` already handles this")
		}
		seen[key] = true
		c.push()
		if m.Name != nil && m.Name.Name != "_" {
			if c.lookup(m.Name.Name) != nil {
				c.at(m.Name, "choose another name", "variable `%s` already exists", m.Name.Name)
			}
			if bind == ast.None {
				bind = ast.Invalid
			}
			c.declare(m.Name, bind)
		}
		all = c.block(m.Body) && all
		c.pop()
	}
	missing := ""
	switch {
	case t == ast.Invalid:
	case t.Kind == ast.KOption && !seen[ast.CaseNone]:
		missing = "case None:"
	case t.Kind == ast.KOption && !seen[ast.CaseName]:
		missing = "case x:"
	case t.Kind == ast.KResult && !seen[ast.CaseError]:
		missing = "case Error(e):"
	case t.Kind == ast.KResult && !seen[ast.CaseOk]:
		missing = "case Ok(x):"
	case !wrapped && !seen[ast.CaseName] && !(t == ast.Bool && seen[true] && seen[false]):
		missing = "case _:"
	}
	if missing != "" {
		c.errs.Add(s.Pos, 5, "add `"+missing+"`", "this `match` does not handle every possibility")
	}
	return all
}

// cloneLit menyalin nilai, karena konstanta yang sama bisa dipakai dengan tipe berbeda.
func cloneLit(e ast.Expr) ast.Expr {
	switch x := e.(type) {
	case *ast.IntLit:
		y := *x
		return &y
	case *ast.StringLit:
		y := *x
		return &y
	}
	return e
}

// unhandled melaporkan nilai yang mungkin None atau Error tetapi langsung dipakai.
func (c *checker) unhandled(e ast.Expr, t *ast.Type) {
	if t.Kind == ast.KResult {
		c.at(e, "add `?` to pass the error on, or use `match`", "this may be an `Error` and is not handled")
	} else {
		c.at(e, "check it with `match` first", "this may be `None` and is not handled")
	}
}

// plain memeriksa nilai yang langsung dipakai, jadi tidak boleh None atau Error.
func (c *checker) plain(e ast.Expr) *ast.Type {
	t := c.value(e)
	if isWrap(t) {
		c.unhandled(e, t)
		t = ast.Invalid
	} else if t == ast.NoneValue {
		c.at(e, "", "`None` cannot be used here")
		t = ast.Invalid
	}
	e.Base().Type = t
	return t
}

// canChange menolak perubahan yang hanya mengenai salinan sementara.
func (c *checker) canChange(e ast.Expr) {
	if c.changesConst(e) {
		return
	}
	for x := e; ; { // isi tuple, termasuk field di dalamnya
		if f, ok := x.(*ast.Field); ok && f.X.Base().Type != ast.Py {
			x = f.X
			continue
		}
		if i, ok := x.(*ast.Index); ok && i.X.Base().Type.IsTuple() {
			c.at(e, "make a new tuple, or use a struct", "a tuple cannot be changed")
			return
		}
		break
	}
	for {
		f, ok := e.(*ast.Field)
		if !ok {
			break
		}
		if f.X.Base().Type == ast.Py {
			return
		}
		if f.X.Base().Type == ast.Matrix {
			c.at(f, "make a new matrix with `matrix.zeros(rows, cols)`", "the size of a matrix cannot be changed")
			return
		}
		if f.X.Base().Type == ast.Complex {
			c.at(f, "make a new one with `complex(real, imag)`", "part of a `complex` cannot be changed")
			return
		}
		e = f.X
	}
	switch e := e.(type) {
	case *ast.Index:
		if _, ok := e.I.(*ast.Slice); ok && e.X.Base().Type != ast.Py && e.Base().Type != ast.Invalid {
			c.at(e, "change the items one by one", "a slice is a copy, so this change would be lost")
		}
	case *ast.Name:
		if v := c.lookup(e.Name); v != nil && c.captured(e.Name) {
			c.at(e, "do this in a normal function", "a `lambda` works on a copy of `%s`, so this change would be lost", e.Name)
		} else if v != nil && v.copy {
			c.at(e, "loop with `for i in range(len(items)):` and change `items[i]`", "`%s` is a copy, so this change would be lost", e.Name)
		}
	default:
		if e.Base().Type != ast.Invalid {
			c.at(e, "store it in a variable first", "this value is temporary, so the change would be lost")
		}
	}
}

// value memeriksa ekspresi yang harus menghasilkan nilai.
func (c *checker) value(e ast.Expr) *ast.Type {
	t := c.expr(e)
	if t == ast.None {
		c.at(e, "", "`%s` does not return a value", callName(e))
		e.Base().Type = ast.Invalid
		return ast.Invalid
	}
	return t
}

func callName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Method:
		return e.Name
	case *ast.Try:
		return callName(e.X)
	case *ast.Call:
		return e.Func
	}
	return "this"
}

// want memeriksa ekspresi terhadap tipe yang dibutuhkan, dan mengubah int menjadi float jika perlu.
func (c *checker) want(e ast.Expr, t *ast.Type, why string) ast.Expr {
	if x, ok := e.(*ast.Cond); ok && t != ast.Invalid {
		c.condition(x.Test)
		x.A, x.B = c.want(x.A, t, why), c.want(x.B, t, why)
		x.Type = t
		return x
	}
	c.wantJSON(e, t)
	if t.Kind == ast.KFunc {
		if x, ok := c.wantFunc(e, t); ok {
			return x
		}
	}
	if x, ok := e.(*ast.Tuple); ok && t.IsTuple() {
		if len(x.Elems) != len(t.Struct.Fields) {
			c.at(x, "", "%s, but this has %d values", why, len(x.Elems))
			c.value(x)
			return x
		}
		for i, y := range x.Elems {
			item := t.Struct.Fields[i].Type.Type
			x.Elems[i] = c.want(y, item, "this value is `"+item.Name+"`")
		}
		x.Type = t
		return x
	}
	if t == ast.Py {
		if l, ok := e.(*ast.Lambda); ok {
			return c.pyLambda(l)
		}
		if fn := c.funcValue(e); fn != nil {
			return c.callback(e, fn)
		}
		switch x := e.(type) { // isinya boleh berbeda-beda tipe, seperti di Python
		case *ast.Tuple:
			for i, y := range x.Elems {
				x.Elems[i] = c.want(y, t, why)
			}
			x.Type = t
			return x
		case *ast.ListLit:
			return c.toPy(c.want(x, c.list(t), why))
		case *ast.MapLit:
			key := ast.Str
			if len(x.Keys) > 0 {
				key = c.key(x, c.sameType(x.Keys, "keys"))
			}
			if key == ast.Invalid {
				return e
			}
			m := c.mapOf(key, t)
			for i := range x.Keys {
				x.Values[i] = c.want(x.Values[i], t, "a value for Python")
			}
			x.Type = m
			return c.toPy(x)
		}
	}
	if isWrap(t) {
		in := t
		for isWrap(in) {
			in = in.Elem
		}
		literal := false
		switch x := e.(type) {
		case *ast.ListLit:
			literal = in.Kind == ast.KList
		case *ast.Comp:
			literal = in.Kind == x.Kind
		case *ast.Tuple:
			literal = in.IsTuple()
		case *ast.Lambda, *ast.Name, *ast.Field:
			literal = in.Kind == ast.KFunc && c.isFunc(e)
		case *ast.MapLit, *ast.SetLit:
			literal = in.Kind == ast.KMap || in.Kind == ast.KSet
		case *ast.Binary:
			_, isList := x.X.(*ast.ListLit)
			literal = isList && in.Kind == ast.KList
		case *ast.IntLit:
			literal = x.Huge && in == ast.Uint64
		}
		if literal {
			return wrapTo(c.want(e, in, why), t)
		}
	}
	if b, ok := e.(*ast.Binary); ok && b.Op == "*" && t.Kind == ast.KList {
		if l, ok := b.X.(*ast.ListLit); ok { // [0] * n mengikuti tipe yang diminta
			b.X = c.want(l, t, why)
			b.Y = c.want(b.Y, ast.Int, "the number of repeats must be `int`")
			b.Type = t
			return b
		}
	}
	if l, ok := e.(*ast.IntLit); ok && l.Huge && t == ast.Uint64 {
		l.Type = t
		return l
	}
	if x, ok := e.(*ast.Comp); ok && t.Kind == x.Kind {
		x.Want = t
	}
	if l, ok := e.(*ast.ListLit); ok && t.Kind == ast.KList {
		for i, x := range l.Elems {
			l.Elems[i] = c.want(x, t.Elem, "this list holds `"+t.Elem.Name+"`")
		}
		l.Type = t
		return l
	}
	if m, ok := e.(*ast.MapLit); ok && (t.Kind == ast.KMap || t.Kind == ast.KSet && m.Keys == nil) {
		for i := range m.Keys {
			m.Keys[i] = c.want(m.Keys[i], t.Key, "the keys are `"+t.Key.Name+"`")
			m.Values[i] = c.want(m.Values[i], t.Elem, "the values are `"+t.Elem.Name+"`")
		}
		m.Type = t
		return m
	}
	if l, ok := e.(*ast.SetLit); ok && t.Kind == ast.KSet {
		for i, x := range l.Elems {
			l.Elems[i] = c.want(x, t.Elem, "this set holds `"+t.Elem.Name+"`")
		}
		l.Type = t
		return l
	}
	c.value(e)
	return c.wantKnown(e, t, why)
}

// wantKnown sama dengan want, untuk ekspresi yang sudah diperiksa.
func (c *checker) wantKnown(e ast.Expr, t *ast.Type, why string) ast.Expr {
	got := e.Base().Type
	if got == t || got == ast.Invalid || t == ast.Invalid {
		return e
	}
	if got == ast.NoneValue {
		n := *e.Base()
		n.Type = t
		if t.Kind == ast.KOption || t == ast.Py {
			return &ast.NoneLit{Node: n}
		}
		if t.Kind == ast.KResult && t.Elem == ast.None {
			return &ast.Wrap{Node: n}
		}
		if t.Kind == ast.KResult && t.Elem.Kind == ast.KOption {
			return &ast.Wrap{Node: n, X: c.wantKnown(e, t.Elem, why)}
		}
		c.at(e, "", "%s, so it cannot be `None`", why)
		return e
	}
	if t.Kind == ast.KResult && got == ast.Error || isWrap(t) && got == t.Elem {
		return wrapTo(e, t)
	}
	if got == ast.Py {
		in := t
		if t.Kind == ast.KResult {
			in = t.Elem
		}
		if in == ast.None || !Portable(in) {
			c.at(e, "", "%s, but this is `%s`", why, got)
			return e
		}
		c.needPy(in)
		n := *e.Base()
		n.Type = in
		return wrapTo(&ast.FromPy{Node: n, X: e}, t)
	}
	if t == ast.Py && got.Kind != ast.KResult {
		return c.toPy(e)
	}
	if isWrap(t) && t.Elem != ast.None && !isWrap(got) {
		in := t.Elem
		for isWrap(in) {
			in = in.Elem
		}
		if x := c.wantKnown(e, in, why); x.Base().Type == in {
			return wrapTo(x, t)
		}
		return e
	}
	if isWrap(got) {
		c.unhandled(e, got)
		return e
	}
	if x := c.adapt(e, t); x != nil {
		return x
	}
	help := ""
	switch {
	case got.IsFloat() && t.IsInt():
		help = "use `" + t.Name + "(...)` to drop the decimals"
	case got.IsNumber() && got != ast.Complex && t.IsNumber() || got == ast.Rune && t.IsInt() || got.IsInt() && t == ast.Rune:
		help = "use `" + t.Name + "(...)` to convert it"
	}
	c.at(e, help, "%s, but this is `%s`", why, got)
	return e
}

// needPy mencatat tipe yang butuh kode pengubah.
func (c *checker) needPy(t *ast.Type) {
	if !c.pySeen[t] {
		c.pySeen[t] = true
		c.prog.PyTypes = append(c.prog.PyTypes, t)
	}
}

func (c *checker) toPy(e ast.Expr) ast.Expr {
	n := *e.Base()
	if n.Type == ast.Py || n.Type == ast.Invalid {
		return e
	}
	if !Portable(n.Type) {
		c.at(e, "", "`%s` cannot be given to Python", n.Type)
		return e
	}
	c.needPy(n.Type)
	n.Type = ast.Py
	return &ast.ToPy{Node: n, X: e}
}

// funcValue mengembalikan fungsi Jamak jika e hanya menyebut namanya, tanpa memanggilnya.
func (c *checker) funcValue(e ast.Expr) *ast.Func {
	switch e := e.(type) {
	case *ast.Name:
		if c.lookup(e.Name) == nil {
			return c.funcs[e.Name]
		}
	case *ast.Field:
		if n, ok := e.X.(*ast.Name); ok && c.lookup(n.Name) == nil && c.imports[n.Name] != nil {
			if fn := c.imports[n.Name].funcs[e.Name]; fn != nil {
				c.imports[n.Name].used = true
				return fn
			}
		}
	}
	return nil
}

// pyLambda memeriksa lambda yang diberikan ke Python. Semua parameternya objek Python.
func (c *checker) pyLambda(e *ast.Lambda) ast.Expr {
	params := make([]*ast.Type, len(e.Params))
	for i := range params {
		params[i] = ast.Py
	}
	t := c.lambda(e, params, nil, true)
	if t == ast.Invalid {
		e.Type = t
		return e
	}
	return c.callback(e, e.Fn)
}

func (c *checker) callback(e ast.Expr, fn *ast.Func) ast.Expr {
	n := *e.Base()
	n.Type = ast.Py
	for _, p := range fn.Params {
		if !Portable(p.Type.Type) && p.Type.Type != ast.Invalid {
			c.at(e, "", "Python cannot call `%s`, because `%s` is `%s`", fn.Name, p.Name.Name, p.Type.Type)
			return &ast.FuncRef{Node: n, Fn: fn}
		}
		c.needPy(p.Type.Type)
	}
	if fn.Result != nil {
		t := fn.Result.Type
		if t.Kind == ast.KResult {
			t = t.Elem
		}
		if t != ast.None && !Portable(t) && t != ast.Invalid {
			c.at(e, "", "Python cannot call `%s`, because it returns `%s`", fn.Name, fn.Result.Type)
		}
		if t != ast.None && t != ast.Invalid {
			c.needPy(t)
		}
	}
	known := false
	for _, x := range c.prog.Callbacks {
		known = known || x == fn
	}
	if !known {
		c.prog.Callbacks = append(c.prog.Callbacks, fn)
	}
	return &ast.FuncRef{Node: n, Fn: fn}
}

// pyIndex memeriksa isi [] milik objek Python, termasuk potongan.
func (c *checker) pyIndex(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case nil:
		return nil
	case *ast.Slice:
		e.Type = ast.Py
		for _, x := range []*ast.Expr{&e.From, &e.To, &e.Step} {
			if *x != nil {
				*x = c.want(*x, ast.Py, "a value for Python")
			}
		}
		return e
	case *ast.Tuple:
		e.Type = ast.Py
		for i, x := range e.Elems {
			e.Elems[i] = c.pyIndex(x)
		}
		return e
	}
	return c.want(e, ast.Py, "a value for Python")
}

// pyArgs mengubah semua nilai untuk fungsi Python.
func (c *checker) pyArgs(args []ast.Expr) {
	for i, a := range args {
		args[i] = c.want(a, ast.Py, "a value for Python")
	}
}

// Portable menyatakan apakah tipe ini bisa diubah dari dan ke objek Python.
func Portable(t *ast.Type) bool { return portable(t, map[*ast.Type]bool{}) }

func portable(t *ast.Type, seen map[*ast.Type]bool) bool {
	if seen[t] {
		return true
	}
	seen[t] = true
	switch t.Kind {
	case ast.KError, ast.KResult, ast.KIter, ast.KNone, ast.KFunc:
		return false
	case ast.KList, ast.KSet, ast.KOption:
		return portable(t.Elem, seen)
	case ast.KMap:
		return portable(t.Key, seen) && portable(t.Elem, seen)
	case ast.KStruct:
		for _, f := range t.Struct.Fields {
			if !portable(f.Type.Type, seen) {
				return false
			}
		}
	}
	return true
}

// noNames menolak f(x=1) untuk selain struct dan fungsi Python.
func (c *checker) noNames(names []*ast.Name) {
	for _, n := range names {
		if n != nil {
			c.at(n, "remove the names", "this function does not take named values")
			return
		}
	}
}

func wrapTo(e ast.Expr, t *ast.Type) ast.Expr {
	b := e.Base()
	if b.Type == t || b.Type == ast.Invalid {
		return e
	}
	if b.Type != ast.Error && b.Type != t.Elem {
		e = wrapTo(e, t.Elem)
	}
	return &ast.Wrap{Node: ast.Node{Pos: b.Pos, Len: b.Len, Type: t}, X: e}
}

// adapt mengubah e menjadi tipe t jika itu selalu aman, atau mengembalikan nil.
// Angka yang ditulis langsung mengikuti tipe yang dibutuhkan.
func (c *checker) adapt(e ast.Expr, t *ast.Type) ast.Expr {
	switch x := e.(type) {
	case *ast.IntLit:
		if x.Type != ast.Int {
			return nil
		}
		if t.IsInt() {
			if !t.Fits(x) {
				c.at(x, "", "%d does not fit in `%s`", x.Value, t)
			}
			x.Type = t
			return x
		}
		if t == ast.Float32 {
			n := x.Node
			n.Type = t
			return &ast.FloatLit{Node: n, Value: float64(x.Value)}
		}
	case *ast.FloatLit:
		if t == ast.Float32 {
			if math.IsInf(float64(float32(x.Value)), 0) {
				c.at(x, "", "this number does not fit in `float32`")
			}
			x.Type = t
			return x
		}
	case *ast.StringLit:
		if t == ast.Rune && utf8.RuneCountInString(x.Value) == 1 {
			v, _ := utf8.DecodeRuneInString(x.Value)
			n := x.Node
			n.Type = t
			return &ast.IntLit{Node: n, Value: int64(v)}
		}
	case *ast.Unary:
		if x.Op == "-" && t == ast.Float32 {
			if y := c.adapt(x.X, t); y != nil {
				x.X, x.Type = y, t
				return x
			}
		}
	}
	from := e.Base().Type
	if from == ast.Int && t == ast.Float || (from == ast.Int || from == ast.Float) && t == ast.Complex {
		n := *e.Base()
		n.Type = t
		return &ast.ToFloat{Node: n, X: e}
	}
	return nil
}

// comp memeriksa [nilai for x in data]. Loop di dalamnya diperiksa seperti loop biasa.
func (c *checker) comp(e *ast.Comp) *ast.Type {
	e.Type = ast.Invalid
	loops := c.loops
	c.stmt(e.Loop)
	c.loops = loops
	return e.Type
}

// collect memeriksa nilai di bagian terdalam Comp, lalu menentukan tipe hasilnya.
func (c *checker) collect(e *ast.Comp) {
	if t := e.Want; t != nil {
		what := map[ast.Kind]string{ast.KList: "this list holds", ast.KSet: "this set holds", ast.KMap: "the values are"}[e.Kind]
		if e.Key != nil {
			e.Key = c.want(e.Key, t.Key, "the keys are `"+t.Key.Name+"`")
		}
		e.Value = c.want(e.Value, t.Elem, what+" `"+t.Elem.Name+"`")
		e.Type = t
		return
	}
	item := func(x ast.Expr) *ast.Type {
		t := c.value(x)
		if t == ast.NoneValue {
			c.at(x, "write the type, like `items: list[int or None] = ...`", "the type of this `None` is not known")
			return ast.Invalid
		}
		if t.Kind == ast.KIter {
			c.at(x, "write it like `for x in ...:`", "this can only be used in `for`")
			return ast.Invalid
		}
		return t
	}
	var key *ast.Type
	if e.Key != nil {
		key = c.key(e.Key, item(e.Key))
	}
	value := item(e.Value)
	switch e.Kind {
	case ast.KList:
		e.Type = c.list(value)
	case ast.KSet:
		e.Type = c.mapOf(c.key(e.Value, value), nil)
	case ast.KMap:
		e.Type = c.mapOf(key, value)
	}
}

func (c *checker) expr(e ast.Expr) *ast.Type {
	t := c.typeOf(e)
	e.Base().Type = t
	return t
}

func (c *checker) typeOf(e ast.Expr) *ast.Type {
	switch e := e.(type) {
	case *ast.StringLit:
		return ast.Str
	case *ast.FString:
		c.text(e)
		return ast.Str
	case *ast.Comp:
		return c.comp(e)
	case *ast.Tuple:
		return c.tupleLit(e)
	case *ast.Cond:
		return c.cond(e)
	case *ast.Lambda:
		c.at(e, "write the type, like `f: func(int) -> int = lambda x: x + 1`", "the types in this `lambda` are not known")
		return ast.Invalid
	case *ast.IntLit:
		if e.Huge {
			c.at(e, "", "this number does not fit in `int` (64-bit)")
			return ast.Invalid
		}
		return ast.Int
	case *ast.ImagLit:
		return ast.Complex
	case *ast.FloatLit:
		return ast.Float
	case *ast.BoolLit:
		return ast.Bool
	case *ast.Name:
		if v := c.lookup(e.Name); v != nil {
			v.used = true
			c.capture(e, v.typ, c.level(e.Name))
			return v.typ
		}
		if k := c.consts[e.Name]; k != nil {
			k.Used = true
			e.Const = k
			return k.Name.Type
		}
		if im := c.py[e.Name]; im != nil {
			im.Used = true
			e.Py = im
			return ast.Py
		}
		help := ""
		if c.gone[e.Name] {
			help = "it only exists inside the block above, give it a value before that block"
		} else if c.imports[e.Name] != nil {
			c.imports[e.Name].used = true
			c.at(e, "write what you need from it, like `"+e.Name+".name`", "`%s` is a module, not a value", e.Name)
			return ast.Invalid
		} else if !c.fn.Implicit && c.outside[e.Name] {
			help = "it is outside this function, so pass it as a parameter"
		} else if c.funcs[e.Name] != nil {
			help = "add `()` to call the function, or write the type to keep it, like `f: func(int) -> int = " + e.Name + "`"
		} else {
			var names []string
			for _, s := range c.scopes {
				for n := range s {
					names = append(names, n)
				}
			}
			help = suggest(e.Name, names)
		}
		c.at(e, help, "unknown name `%s`", e.Name)
		return ast.Invalid
	case *ast.Current:
		return e.Type
	case *ast.NoneLit:
		return ast.NoneValue
	case *ast.Try:
		return c.try(e)
	case *ast.ListLit:
		return c.listLit(e)
	case *ast.MapLit:
		return c.mapLit(e)
	case *ast.SetLit:
		return c.mapOf(c.key(e, c.sameType(e.Elems, "items")), nil)
	case *ast.Index:
		return c.index(e)
	case *ast.Field:
		return c.field(e)
	case *ast.Method:
		return c.method(e)
	case *ast.Call:
		return c.call(e)
	case *ast.Unary:
		t := c.plain(e.X)
		if t == ast.Invalid {
			return t
		}
		if e.Op == "not" {
			if t == ast.Py {
				return ast.Bool
			}
			if t != ast.Bool {
				c.at(e, "", "`not` needs `bool`, but this is `%s`", t)
				return ast.Invalid
			}
			return t
		}
		if e.Op == "~" {
			if t != ast.Py && !t.IsInt() {
				c.at(e, "", "`~` cannot be used with `%s`", t)
				return ast.Invalid
			}
			return t
		}
		if t == ast.Matrix || t == ast.Py {
			return t
		}
		if !t.IsNumber() || t.Kind == ast.KSized && !t.Signed {
			c.at(e, "", "`-` needs a number that can be negative, but this is `%s`", t)
			return ast.Invalid
		}
		return t
	case *ast.Binary:
		return c.binary(e)
	}
	return ast.Invalid
}

func (c *checker) try(e *ast.Try) *ast.Type {
	t := c.value(e.X)
	switch {
	case t == ast.Invalid:
		return t
	case t.Kind == ast.KOption:
		c.at(e, "use `match` for a value that may be `None`", "`?` only passes on an `Error`")
		return ast.Invalid
	case t == ast.Py: // exception Python menjadi Error
		if !pyWork(e.X) {
			c.at(e, "remove the `?`", "this can never be an `Error`")
			return t
		}
	case t.Kind != ast.KResult:
		c.at(e, "remove the `?`", "this can never be an `Error`")
		return t
	}
	if r := c.fn.Result; r == nil || r.Type.Kind != ast.KResult && r.Type != ast.Invalid {
		now := "None"
		if r != nil {
			now = r.Type.Name
		}
		c.at(e, "write `-> "+now+" or Error`, or use `match` here", "`?` needs `%s` to return an `Error`", c.fn.Name)
	}
	if t == ast.Py {
		return t
	}
	return t.Elem
}

// pyWork menyatakan apakah ekspresi ini menjalankan sesuatu di Python.
func pyWork(e ast.Expr) bool {
	switch e.(type) {
	case *ast.Name, *ast.Current, *ast.Try:
		return false
	case *ast.Call:
		return e.(*ast.Call).Py != nil
	case *ast.Method:
		m := e.(*ast.Method)
		return m.X.Base().Type == ast.Py || m.Call != nil && m.Call.Py != nil
	case *ast.Index:
		return e.(*ast.Index).X.Base().Type == ast.Py
	case *ast.Field:
		return e.(*ast.Field).X.Base().Type == ast.Py
	}
	return true
}

func (c *checker) listLit(e *ast.ListLit) *ast.Type {
	if len(e.Elems) == 0 {
		c.at(e, "write the type, like `items: list[int] = []`", "the type of this empty list is not known")
		return ast.Invalid
	}
	return c.list(c.sameType(e.Elems, "items"))
}

func (c *checker) mapLit(e *ast.MapLit) *ast.Type {
	if len(e.Keys) == 0 {
		c.at(e, "write the type, like `ages: map[str, int] = {}`", "the type of this empty `{}` is not known")
		return ast.Invalid
	}
	k := c.key(e, c.sameType(e.Keys, "keys"))
	return c.mapOf(k, c.sameType(e.Values, "values"))
}

func (c *checker) key(e ast.Expr, t *ast.Type) *ast.Type {
	if t != ast.Invalid && !canBeKey(t) {
		c.at(e, "use an `int`, `str`, `rune` or `bool`", "`%s` cannot be a key", t)
		return ast.Invalid
	}
	return t
}

// sameType mencari satu tipe untuk semua nilai, dan mengubah angka jika perlu.
func (c *checker) sameType(elems []ast.Expr, what string) *ast.Type {
	item := c.value(elems[0])
	if item == ast.NoneValue {
		c.at(elems[0], "write the type, like `items: list[int or None] = ...`", "the type of this `None` is not known")
		return ast.Invalid
	}
	for _, x := range elems[1:] {
		t := c.value(x)
		wider := func(a, b *ast.Type) bool {
			return a == ast.Int && (b == ast.Float || b == ast.Complex) || a == ast.Float && b == ast.Complex
		}
		if wider(item, t) {
			item = t
		} else if t != item && !wider(t, item) && t != ast.Invalid && item != ast.Invalid {
			c.at(x, "all "+what+" must have the same type", "these "+what+" are `%s`, but this is `%s`", item, t)
			return ast.Invalid
		}
	}
	for i, x := range elems {
		if x.Base().Type != item && item != ast.Invalid {
			if y := c.adapt(x, item); y != nil {
				elems[i] = y
			}
		}
	}
	return item
}

func (c *checker) index(e *ast.Index) *ast.Type {
	t := c.plain(e.X)
	if t == ast.Py {
		e.I = c.pyIndex(e.I)
		e.J = c.pyIndex(e.J)
		return t
	}
	if t.IsTuple() {
		return c.tupleIndex(e, t)
	}
	if _, many := e.I.(*ast.Tuple); many {
		if t != ast.Invalid {
			c.at(e, "", "`%s` cannot take this many indexes", t)
		}
		return ast.Invalid
	}
	if x, ok := e.I.(*ast.Slice); ok && e.J == nil && (t.Kind == ast.KList || t == ast.Str) {
		if x.Step != nil {
			c.at(x, "use a loop with `range(from, to, step)`", "a slice of `%s` cannot have a step", t)
		}
		if x.From != nil {
			x.From = c.want(x.From, ast.Int, "an index must be `int`")
		}
		if x.To != nil {
			x.To = c.want(x.To, ast.Int, "an index must be `int`")
		}
		x.Type = ast.Int
		return t
	}
	for _, x := range []ast.Expr{e.I, e.J} {
		if x, ok := x.(*ast.Slice); ok {
			if t != ast.Invalid {
				c.at(x, "", "`%s` cannot be sliced", t)
			}
			return ast.Invalid
		}
	}
	if t == ast.Str {
		c.at(e, "write `text[0:1]` for one character, or loop over `text.runes()`", "`str` cannot be used with one index")
		c.value(e.I)
		return ast.Invalid
	}
	if t == ast.Matrix {
		if e.J == nil {
			c.at(e, "use `m.row(i)` for a whole row", "a matrix needs two indexes, like `m[i, j]`")
			return ast.Float
		}
		e.I = c.want(e.I, ast.Int, "an index must be `int`")
		e.J = c.want(e.J, ast.Int, "an index must be `int`")
		return ast.Float
	}
	if e.J != nil {
		if t != ast.Invalid {
			c.at(e, "write it like `x[i][j]`", "only a matrix takes two indexes")
		}
		c.value(e.I)
		c.value(e.J)
		return ast.Invalid
	}
	if t.Kind == ast.KMap {
		e.I = c.want(e.I, t.Key, "the keys are `"+t.Key.Name+"`")
		return t.Elem
	}
	e.I = c.want(e.I, ast.Int, "an index must be `int`")
	if t.Kind == ast.KList {
		return t.Elem
	}
	if t != ast.Invalid {
		help := ""
		if t.Kind == ast.KSet {
			help = "use `x in items` to check, or loop with `for`"
		}
		c.at(e, help, "`%s` cannot be used with `[]`", t)
	}
	return ast.Invalid
}

func (c *checker) field(e *ast.Field) *ast.Type {
	if m := c.module(e.X); m != nil {
		name := e.X.(*ast.Name).Name
		if x := m.std[e.Name]; x != nil && x.Value {
			e.Std = x
			if x.Result == ast.None { // os.args
				return c.list(ast.Str)
			}
			return x.Result
		}
		if k := m.consts[e.Name]; k != nil {
			e.Const = k
			return k.Name.Type
		}
		help := suggest(e.Name, m.names())
		if m.std[e.Name] != nil || m.funcs[e.Name] != nil || m.structs[e.Name] != nil {
			help = "add `()` to use it"
		}
		c.at(e, help, "`%s` has no value `%s`", name, e.Name)
		return ast.Invalid
	}
	t := c.plain(e.X)
	if t == ast.Py {
		return t
	}
	if t.Kind == ast.KStruct {
		var names []string
		for _, f := range t.Struct.Fields {
			if f.Name.Name == e.Name {
				return f.Type.Type
			}
			names = append(names, f.Name.Name)
		}
		if t.Struct.Func(e.Name) != nil {
			c.at(e, "add `()` to call it", "`%s` is a function", e.Name)
		} else {
			c.at(e, suggest(e.Name, names), "`%s` has no field `%s`", t, e.Name)
		}
	} else if t == ast.Error && e.Name == "message" {
		return ast.Str
	} else if t == ast.Matrix && (e.Name == "rows" || e.Name == "cols") {
		return ast.Int
	} else if t == ast.Complex && (e.Name == "real" || e.Name == "imag") {
		return ast.Float
	} else if signature(t, e.Name) != nil {
		c.at(e, "add `()` to call it", "`%s` is a function", e.Name)
	} else if t != ast.Invalid {
		c.at(e, "", "`%s` has no field `%s`", t, e.Name)
	}
	return ast.Invalid
}

func (m *module) names() []string {
	var names []string
	for n := range m.std {
		names = append(names, n)
	}
	for n := range m.funcs {
		names = append(names, n)
	}
	for n := range m.structs {
		names = append(names, n)
	}
	for n := range m.consts {
		names = append(names, n)
	}
	return names
}

// moduleCall memeriksa modul.fungsi(...).
func (c *checker) moduleCall(e *ast.Method, m *module) *ast.Type {
	name := e.X.(*ast.Name).Name
	if x := m.std[e.Name]; x != nil && !x.Value {
		if x.C == jsonLoads || x.C == jsonDumps {
			return c.json(e, x)
		}
		if x.C == parallelMap {
			return c.parallel(e, x)
		}
		c.noNames(e.Names)
		if x.Generic {
			return c.generic(e, x)
		}
		least := len(x.Args) - len(x.Defaults)
		if len(e.Args) < least || len(e.Args) > len(x.Args) {
			c.at(e, "", "`%s` takes %d values, but %d given", e.Name, len(x.Args), len(e.Args))
			return x.Result
		}
		for i, a := range e.Args {
			want := x.Args[i]
			if want == nil {
				want = c.list(ast.Str)
			} else if want == listRows {
				want = c.list(c.list(ast.Float))
			}
			e.Args[i] = c.want(a, want, "`"+e.Name+"` needs `"+want.Name+"`")
		}
		e.Std = x
		if x.C == "jmk_strftime" {
			c.timeFormat(e.Args[0])
		}
		switch x.Result {
		case optionStr:
			return c.option(ast.Str)
		case resultStr:
			return c.result(ast.Str)
		case resultNone:
			return c.result(ast.None)
		case iterStr:
			return c.iter(ast.Str)
		case iterRows:
			return c.iter(c.list(ast.Str))
		}
		return x.Result
	}
	call := &ast.Call{Node: e.Node, Func: e.Name, Args: e.Args, Names: e.Names}
	if s := m.structs[e.Name]; s != nil {
		e.Call = call
		call.Type = c.construct(call, s)
		return call.Type
	}
	if fn := m.funcs[e.Name]; fn != nil {
		e.Call = call
		call.Type = c.callFunc(call, fn)
		return call.Type
	}
	help := suggest(e.Name, m.names())
	if x := m.std[e.Name]; x != nil {
		help = "remove the `()`"
	}
	c.at(e, help, "`%s` has no function `%s`", name, e.Name)
	for _, a := range e.Args {
		c.value(a)
	}
	return ast.Invalid
}

// generic memeriksa math.abs, math.min, math.max, dan math.sum.
func (c *checker) generic(e *ast.Method, x *ast.Std) *ast.Type {
	if len(e.Args) != len(x.Args) {
		c.at(e, "", "`%s` takes %d values, but %d given", e.Name, len(x.Args), len(e.Args))
		return ast.Invalid
	}
	t := c.plain(e.Args[0])
	if len(e.Args) == 2 {
		u := c.plain(e.Args[1])
		if a := c.adapt(e.Args[0], u); t != u && a != nil {
			e.Args[0], t = a, u
		} else if t != u {
			e.Args[1] = c.wantKnown(e.Args[1], t, "both values must be `"+t.Name+"`")
		}
	}
	item := t
	if e.Name == "sum" {
		if t.Kind == ast.KList {
			item = t.Elem
		} else if t != ast.Invalid {
			item = ast.None
		}
	}
	if !item.IsInt() && !item.IsFloat() && item != ast.Invalid {
		c.at(e, "", "`%s` cannot be used with `%s`", e.Name, t)
		return ast.Invalid
	}
	e.Std = x
	return item
}

// iter adalah deretan `t or Error` yang dibaca sambil jalan.
func (c *checker) iter(t *ast.Type) *ast.Type {
	return &ast.Type{Kind: ast.KIter, Name: "a reader", Elem: c.result(t)}
}

type methodType struct {
	args   []*ast.Type
	result *ast.Type
	min    int // jumlah minimal nilai
}

var strMethods = map[string]*methodType{
	"split":      {[]*ast.Type{ast.Str}, nil, 0}, // hasil list[str]
	"strip":      {nil, ast.Str, 0},
	"lower":      {nil, ast.Str, 0},
	"upper":      {nil, ast.Str, 0},
	"replace":    {[]*ast.Type{ast.Str, ast.Str}, ast.Str, 2},
	"startswith": {[]*ast.Type{ast.Str}, ast.Bool, 1},
	"endswith":   {[]*ast.Type{ast.Str}, ast.Bool, 1},
	"contains":   {[]*ast.Type{ast.Str}, ast.Bool, 1},
	"runes":      {nil, ast.Rune, 0},                 // hasil list[rune]
	"join":       {[]*ast.Type{nil}, ast.Str, 1},     // menerima list[str]
	"index":      {[]*ast.Type{ast.Str}, ast.Int, 1}, // hasil int or None, lihat method()
	"count":      {[]*ast.Type{ast.Str}, ast.Int, 1},
}

func signature(t *ast.Type, name string) *methodType {
	if t == ast.Str {
		return strMethods[name]
	}
	if t == ast.Matrix {
		switch name {
		case "transpose":
			return &methodType{nil, t, 0}
		case "sum":
			return &methodType{nil, ast.Float, 0}
		case "row", "col":
			return &methodType{[]*ast.Type{ast.Int}, t, 1} // hasilnya list[float], lihat method()
		}
		return nil
	}
	if t.Kind == ast.KSet {
		switch name {
		case "add", "remove":
			return &methodType{[]*ast.Type{t.Elem}, ast.None, 1}
		case "clear":
			return &methodType{nil, ast.None, 0}
		}
		return nil
	}
	if t.Kind == ast.KMap {
		switch name {
		case "clear":
			return &methodType{nil, ast.None, 0}
		case "get":
			return &methodType{[]*ast.Type{t.Key, t.Elem}, t.Elem, 1}
		case "remove":
			return &methodType{[]*ast.Type{t.Key}, ast.None, 1}
		case "keys", "values":
			return &methodType{nil, t, 0} // hasilnya list, lihat method()
		}
	}
	if t.Kind != ast.KList {
		return nil
	}
	switch name {
	case "append":
		return &methodType{[]*ast.Type{t.Elem}, ast.None, 1}
	case "pop":
		return &methodType{[]*ast.Type{ast.Int}, t.Elem, 0}
	case "insert":
		return &methodType{[]*ast.Type{ast.Int, t.Elem}, ast.None, 2}
	case "extend":
		return &methodType{[]*ast.Type{t}, ast.None, 1}
	case "reverse", "clear":
		return &methodType{nil, ast.None, 0}
	case "index", "count": // index menghasilkan int or None, lihat method()
		return &methodType{[]*ast.Type{t.Elem}, ast.Int, 1}
	case "sort":
		return &methodType{nil, ast.None, 0}
	}
	return nil
}

func (c *checker) method(e *ast.Method) *ast.Type {
	if m := c.module(e.X); m != nil {
		return c.moduleCall(e, m)
	}
	t := c.plain(e.X)
	if t == ast.Py {
		c.pyArgs(e.Args)
		return t
	}
	if t.Kind == ast.KStruct {
		return c.structCall(e, t.Struct)
	}
	if t.Kind == ast.KList && e.Name == "sort" {
		if c.changesConst(e.X) {
			return ast.None
		}
		if e.Args != nil || t.Elem.IsTuple() || t.Elem == ast.Bool || !orderable(t.Elem) {
			return c.sort(e, t)
		}
	}
	switch e.Name {
	case "append", "pop", "add", "remove", "insert", "extend", "reverse", "clear":
		if c.changesConst(e.X) {
			for _, a := range e.Args {
				c.funcOrValue(a)
			}
			return ast.Invalid
		}
	}
	c.noNames(e.Names)
	m := signature(t, e.Name)
	if m == nil {
		if t != ast.Invalid {
			names := []string{"append", "pop", "sort", "insert", "extend", "reverse", "clear", "index", "count"}
			switch {
			case t == ast.Matrix:
				names = []string{"transpose", "sum", "row", "col"}
			case t.Kind == ast.KMap:
				names = []string{"get", "remove", "keys", "values", "clear"}
			case t.Kind == ast.KSet:
				names = []string{"add", "remove", "clear"}
			case t == ast.Str:
				names = nil
				for n := range strMethods {
					names = append(names, n)
				}
			}
			c.at(e, suggest(e.Name, names), "`%s` has no function `%s`", t, e.Name)
		}
		for _, a := range e.Args {
			c.value(a)
		}
		return ast.Invalid
	}
	if len(e.Args) < m.min || len(e.Args) > len(m.args) {
		c.at(e, "", "`%s` takes %d values, but %d given", e.Name, len(m.args), len(e.Args))
		return ast.Invalid
	}
	for i, a := range e.Args {
		want := m.args[i]
		if want == nil {
			want = c.list(ast.Str)
		}
		e.Args[i] = c.want(a, want, "`"+e.Name+"` needs `"+want.Name+"`")
	}
	if t.Kind == ast.KList && (e.Name == "index" || e.Name == "count") && t.Elem != ast.Invalid && !c.comparable(t.Elem) {
		c.at(e, "use a loop", "`%s` values cannot be compared with `==`", t.Elem)
		return ast.Invalid
	}
	if e.Name == "index" {
		return c.option(ast.Int)
	}
	if t == ast.Matrix && (e.Name == "row" || e.Name == "col") {
		return c.list(ast.Float)
	}
	if t.Kind == ast.KMap {
		switch e.Name {
		case "keys":
			return c.list(t.Key)
		case "values":
			return c.list(t.Elem)
		case "get":
			if len(e.Args) == 1 && isWrap(t.Elem) {
				c.at(e, "check with `key in map` first, then use `map[key]`", "`get` needs a default when the values may be `None`")
				return ast.Invalid
			}
			if len(e.Args) == 1 {
				return c.option(t.Elem)
			}
		}
	}
	if m.result == ast.Rune && e.Name == "runes" {
		return c.list(ast.Rune)
	}
	if m.result == nil {
		return c.list(ast.Str)
	}
	return m.result
}

// structCall memeriksa u.greet(...).
func (c *checker) structCall(e *ast.Method, s *ast.Struct) *ast.Type {
	call := &ast.Call{Node: e.Node, Func: e.Name, Args: e.Args, Names: e.Names, Recv: e.X}
	if fn := s.Func(e.Name); fn != nil {
		e.Call = call
		if fn.Mutates {
			c.canChange(e.X)
			c.fn.Snap = true
		}
		call.Type = c.callFunc(call, fn)
		return call.Type
	}
	var names []string
	for _, f := range s.Fields {
		if f.Name.Name == e.Name && f.Type.Type == ast.Py { // field berisi fungsi Python
			call.Recv = nil
			call.Py = &ast.Field{Node: e.Node, X: e.X, Name: e.Name}
			call.Py.Base().Type = ast.Py
			call.Type = ast.Py
			c.pyArgs(call.Args)
			e.Call = call
			return ast.Py
		}
		if f.Name.Name == e.Name && f.Type.Type.Kind == ast.KFunc {
			call.Recv = nil
			e.Call = call
			x := &ast.Field{Node: e.Node, X: e.X, Name: e.Name}
			x.Type = f.Type.Type
			call.Type = c.callValue(call, x)
			return call.Type
		}
		if f.Name.Name == e.Name && f.Type.Type != ast.Invalid {
			c.at(e, "remove the `()`", "`%s` is a field, not a function", e.Name)
			return ast.Invalid
		}
	}
	for _, fn := range s.Funcs {
		names = append(names, fn.Name)
	}
	help := suggest(e.Name, names)
	if help == "" && c.funcs[e.Name] != nil {
		help = "`" + e.Name + "` is not in the struct, write `" + e.Name + "(value)`"
	}
	c.at(e, help, "`%s` has no function `%s`", s.Name, e.Name)
	for _, a := range e.Args {
		c.value(a)
	}
	return ast.Invalid
}

func (c *checker) construct(e *ast.Call, s *ast.Struct) *ast.Type {
	var names []string
	for _, f := range s.Fields {
		names = append(names, f.Name.Name)
	}
	c.bind(e, s.Name, s.Fields, "field", "needs", "the fields are: "+strings.Join(names, ", "))
	return s.Type
}

// bind mencocokkan nilai dalam panggilan dengan parameter fungsi atau field struct.
func (c *checker) bind(e *ast.Call, name string, slots []ast.Param, what, verb, help string) {
	least := 0
	for _, p := range slots {
		if p.Default == nil {
			least++
		}
	}
	n := len(e.Args)
	if n > len(slots) || n < least && e.Names == nil {
		count := strconv.Itoa(len(slots))
		if least < len(slots) {
			count = strconv.Itoa(least) + " to " + count
		}
		c.at(e, help, "`%s` %s %s values, but %d given", name, verb, count, n)
		for i, a := range e.Args {
			if i < len(slots) && e.Names == nil {
				e.Args[i] = c.want(a, slots[i].Type.Type, "`"+slots[i].Name.Name+"` is `"+slots[i].Type.Type.Name+"`")
			} else {
				c.value(a)
			}
		}
		return
	}
	before := len(c.errs.Errors)
	e.Order = make([]int, len(slots))
	for i := range e.Order {
		e.Order[i] = -1
	}
	for i, a := range e.Args {
		at := i
		if e.Names != nil && e.Names[i] != nil {
			at = -1
			var names []string
			for k, p := range slots {
				if names = append(names, p.Name.Name); p.Name.Name == e.Names[i].Name {
					at = k
				}
			}
			if at < 0 {
				c.at(e.Names[i], suggest(e.Names[i].Name, names), "`%s` has no %s `%s`", name, what, e.Names[i].Name)
				c.value(a)
				continue
			}
			if e.Order[at] >= 0 {
				c.at(e.Names[i], "", "`%s` was already given `%s`", name, e.Names[i].Name)
				c.value(a)
				continue
			}
		}
		e.Order[at] = i
		p := slots[at]
		e.Args[i] = c.want(a, p.Type.Type, "`"+p.Name.Name+"` is `"+p.Type.Type.Name+"`")
	}
	for i, p := range slots {
		if e.Order[i] < 0 && p.Default == nil && len(c.errs.Errors) == before {
			c.at(e, "", "`%s` needs a value for `%s`", name, p.Name.Name)
		}
	}
}

func (c *checker) binary(e *ast.Binary) *ast.Type {
	if _, none := e.Y.(*ast.NoneLit); none && (e.Op == "==" || e.Op == "!=") {
		e.Y.Base().Type = ast.NoneValue
		t := c.value(e.X)
		if t.Kind != ast.KOption && t != ast.Py && t != ast.Invalid {
			c.at(e, "", "`%s` is never `None`", t)
		}
		return ast.Bool
	}
	x := ast.Invalid
	if equal := e.Op == "==" || e.Op == "!="; equal {
		if x = c.value(e.X); x.Kind == ast.KResult {
			c.unhandled(e.X, x)
			x = ast.Invalid
		} else if t := c.equality(e); t != nil {
			return t
		}
	} else {
		x = c.plain(e.X)
	}
	switch e.Y.(type) {
	case *ast.ListLit, *ast.MapLit: // isinya boleh kosong atau berbeda tipe
		if x == ast.Py {
			e.Y = c.want(e.Y, x, "a value for Python")
		}
	}
	y := e.Y.Base().Type
	if y != ast.Py {
		if e.Op == "==" || e.Op == "!=" {
			if y = c.value(e.Y); y.Kind == ast.KOption && x != ast.Invalid && x != ast.Py { // 3 == items.index("a")
				e.X = c.wantKnown(e.X, y, "the right side is `"+y.Name+"`")
				if !c.comparable(y) {
					c.at(e, "", "`%s` values cannot be compared with `%s`", y, e.Op)
				}
				return ast.Bool
			} else if isWrap(y) {
				c.unhandled(e.Y, y)
				y = ast.Invalid
			}
		} else {
			y = c.plain(e.Y)
		}
	}
	if x == ast.Invalid || y == ast.Invalid {
		return ast.Invalid
	}
	if y == ast.Py && (e.Op == "in" || e.Op == "not in") {
		e.X = c.toPy(e.X)
		return ast.Bool
	}
	if (x == ast.Py || y == ast.Py) && (e.Op == "and" || e.Op == "or") {
		if (x == ast.Py || x == ast.Bool) && (y == ast.Py || y == ast.Bool) {
			return ast.Bool
		}
	} else if x == ast.Py && e.Op != "in" && e.Op != "not in" || y == ast.Py {
		e.X, e.Y = c.toPy(e.X), c.toPy(e.Y)
		return ast.Py
	}
	if x == ast.Matrix || y == ast.Matrix {
		switch e.Op {
		case "@":
			if x == y {
				return x
			}
		case "+", "-", "*", "/":
			real := func(t *ast.Type) bool { return t == ast.Int || t.IsFloat() }
			if x == y {
				return x
			}
			if real(x) || real(y) {
				if x == ast.Matrix {
					e.Y = c.wantKnown(e.Y, ast.Float, "a matrix holds `float`")
				} else {
					e.X = c.wantKnown(e.X, ast.Float, "a matrix holds `float`")
				}
				return ast.Matrix
			}
		}
		c.at(e, "", "`%s` cannot be used with `%s` and `%s`", e.Op, x, y)
		return ast.Invalid
	}
	if e.Op == "@" {
		c.at(e, "use `*` for numbers", "`@` multiplies two matrices")
		return ast.Invalid
	}
	if e.Op == "in" || e.Op == "not in" {
		item := y.Elem
		switch {
		case y == ast.Str:
			item = ast.Str
		case y.Kind == ast.KMap:
			item = y.Key
		case y.Kind != ast.KList && y.Kind != ast.KSet:
			c.at(e, "", "`%s` cannot be used with `%s`", e.Op, y)
			return ast.Bool
		}
		if !c.comparable(item) {
			c.at(e, "", "`%s` cannot be used with `%s`", e.Op, y)
			return ast.Bool
		}
		e.X = c.wantKnown(e.X, item, "this holds `"+item.Name+"`")
		return ast.Bool
	}
	if e.Op == "+" && x == ast.Str && y == ast.Str {
		return ast.Str
	}
	if e.Op == "*" && x.Kind == ast.KList && y == ast.Int {
		return x
	}
	if x != y {
		if l := c.adapt(e.X, y); l != nil {
			e.X, x = l, y
		} else if l := c.adapt(e.Y, x); l != nil {
			e.Y, y = l, x
		}
	}
	if x == y {
		switch e.Op {
		case "and", "or":
			if x == ast.Bool {
				return x
			}
		case "==", "!=":
			if c.comparable(x) {
				return ast.Bool
			}
		case "<", "<=", ">", ">=":
			if x.IsInt() || x.IsFloat() || x == ast.Str || x == ast.Rune {
				return ast.Bool
			}
		case "/":
			if x.IsInt() {
				return ast.Float
			}
			if x.IsNumber() {
				return x
			}
		case "&", "|", "^":
			if x.IsInt() {
				return x
			}
			if x == ast.Bool {
				c.at(e, map[string]string{"&": "write `and`", "|": "write `or`", "^": "write `!=`"}[e.Op], "`%s` cannot be used with `bool`", e.Op)
				return ast.Invalid
			}
			c.at(e, "", "`%s` cannot be used with `%s`", e.Op, x)
			return ast.Invalid
		case "//":
			if x.IsInt() {
				return x
			}
			if x.IsFloat() {
				c.at(e, "use `/`, or turn both sides into `int`", "`//` only works on `int`")
				return ast.Invalid
			}
		case "%", "**":
			if y, ok := e.Y.(*ast.IntLit); ok && e.Op == "**" && x.IsInt() && !y.Huge && y.Value < 0 {
				c.at(e, "use `float`, like `float(x) ** -1`", "a negative power of `%s` is not a whole number", x)
				return ast.Invalid
			}
			if x.IsInt() || x.IsFloat() {
				return x
			}
		default:
			if x.IsNumber() {
				return x
			}
		}
	}
	help := ""
	real := func(t *ast.Type) bool { return t.IsInt() || t.IsFloat() }
	switch {
	case e.Op == "+" && (x == ast.Str && (y.IsNumber() || y == ast.Rune) || y == ast.Str && (x.IsNumber() || x == ast.Rune)):
		help = "turn it into text with `str(...)`"
	case x != y && real(x) && real(y):
		to := x
		if y.IsFloat() || x.Kind == ast.KSized {
			to = y
		}
		help = "convert one side, like `" + to.Name + "(...)`"
	case x == ast.Rune || y == ast.Rune:
		help = "use `int(...)` to get the number of a rune"
	}
	if (e.Op == "&" || e.Op == "|") && help == "" {
		help = "put each comparison in parentheses, like `(a > 1) " + e.Op + " (b < 2)`"
	}
	c.at(e, help, "`%s` cannot be used with `%s` and `%s`", e.Op, x, y)
	return ast.Invalid
}

func (c *checker) call(e *ast.Call) *ast.Type {
	if e.Py != nil { // f(a)(b)
		if t := c.plain(e.Py); t != ast.Py {
			if t.Kind == ast.KFunc {
				return c.callValue(e, e.Py)
			}
			if t != ast.Invalid {
				c.at(e, "", "`%s` cannot be called", t)
			}
			for _, a := range e.Args {
				c.value(a)
			}
			return ast.Invalid
		}
		c.pyArgs(e.Args)
		return ast.Py
	}
	name := e.Func
	if s := c.structs[name]; s != nil {
		return c.construct(e, s)
	}
	if v := c.lookup(name); v != nil && v.typ.Kind == ast.KFunc {
		n := &ast.Name{Node: e.Node, Name: name}
		c.expr(n)
		return c.callValue(e, n)
	}
	if v := c.lookup(name); v != nil && v.typ == ast.Py || v == nil && c.py[name] != nil {
		n := &ast.Name{Node: e.Node, Name: name}
		c.expr(n)
		e.Py = n
		c.pyArgs(e.Args)
		return ast.Py
	}
	if builtins[name] {
		c.noNames(e.Names)
		return c.builtin(e)
	}
	fn := c.funcs[name]
	if fn == nil {
		names := []string{"println", "print", "len", "int", "float"}
		for n := range c.funcs {
			names = append(names, n)
		}
		for n := range c.structs {
			names = append(names, n)
		}
		c.at(e, suggest(name, names), "unknown function `%s`", name)
		for _, a := range e.Args {
			c.value(a)
		}
		return ast.Invalid
	}
	return c.callFunc(e, fn)
}

func (c *checker) callFunc(e *ast.Call, fn *ast.Func) *ast.Type {
	e.Target = fn
	params := fn.Params
	if fn.Struct != nil {
		params = params[1:]
	}
	c.bind(e, fn.Name, params, "parameter", "takes", "")
	e.Type = ast.None
	if fn.Result != nil {
		e.Type = fn.Result.Type
	}
	return e.Type
}

func (c *checker) builtin(e *ast.Call) *ast.Type {
	to := typeNames[e.Func]
	if to != nil && len(e.Args) == 1 {
		if l, ok := e.Args[0].(*ast.IntLit); ok && l.Huge && to == ast.Uint64 {
			l.Type = to
			return to
		}
	}
	types := make([]*ast.Type, len(e.Args))
	for i, a := range e.Args {
		if IsPrint(e.Func) {
			types[i] = c.shown(a)
			continue
		}
		types[i] = c.value(a)
		if types[i].Kind == ast.KResult || isWrap(types[i]) {
			c.unhandled(a, types[i])
			types[i] = ast.Invalid
		} else if types[i].Kind == ast.KIter {
			c.at(a, "write it like `for x in ...:`", "this can only be used in `for`")
			types[i] = ast.Invalid
		} else if types[i] == ast.NoneValue {
			c.at(a, "", "`None` cannot be used here")
			types[i] = ast.Invalid
		}
	}
	if IsPrint(e.Func) {
		return ast.None
	}
	if help := map[string]string{"range": "for i in range(10):", "enumerate": "for i, x in enumerate(items):", "zip": "for a, b in zip(x, y):"}[e.Func]; help != "" {
		c.at(e, "write it like `"+help+"`", "`%s` can only be used in `for`", e.Func)
		return ast.Invalid
	}
	if e.Func == "input" {
		if len(types) > 1 {
			c.at(e, "write it like `input(\"Name: \")`", "`input` takes 1 value, but %d given", len(types))
		} else if len(types) == 1 && types[0] != ast.Str && types[0] != ast.Invalid {
			c.at(e, "", "`input` needs `str`, but this is `%s`", types[0])
		}
		return c.result(ast.Str)
	}
	if to == ast.Bool {
		c.at(e, "compare it, like `x != 0`", "`bool()` is not used in Jamak")
		return ast.Invalid
	}
	if e.Func == "Ok" {
		c.at(e, "return the value itself", "`Ok` is only used in `case`")
		return ast.Invalid
	}
	if to == ast.Complex {
		if len(types) != 2 {
			c.at(e, "write it like `complex(3, 4)`", "`complex` takes 2 values, but %d given", len(types))
			return to
		}
		for i, a := range e.Args {
			if types[i] != ast.Invalid {
				e.Args[i] = c.wantKnown(a, ast.Float, "`complex` needs `float`")
			}
		}
		return to
	}
	if len(types) != 1 {
		c.at(e, "", "`%s` takes 1 value, but %d given", e.Func, len(types))
		return ast.Invalid
	}
	t, ok, result := types[0], false, to
	switch {
	case t == ast.Invalid:
		if e.Func == "len" {
			return ast.Int
		}
		if to == nil {
			return t
		}
		return to
	case t == ast.Py && (e.Func == "len" || to == ast.Str || to == ast.Int || to == ast.Float):
		if to == nil {
			return ast.Int
		}
		return to
	case t == ast.Py && to != nil && to != ast.Error:
		e.Args[0] = c.wantKnown(e.Args[0], to, "")
		return to
	case e.Func == "len":
		ok, result = t == ast.Str || t.Kind == ast.KList || t.Kind == ast.KMap || t.Kind == ast.KSet, ast.Int
	case e.Func == "copy":
		ok, result = t.Kind == ast.KList || t.Kind == ast.KMap || t.Kind == ast.KSet || t == ast.Matrix, t
	case to == ast.Error:
		ok = t == ast.Str
	case (to == ast.Int || to == ast.Float) && t == ast.Str:
		return c.result(to)
	case to == ast.Str:
		ok = t == ast.Error || t.IsNumber() || t == ast.Bool || t == ast.Str || t == ast.Rune
	case to == ast.Rune:
		ok = t.IsInt() || t == ast.Rune || t == ast.Str
		if l, lit := e.Args[0].(*ast.StringLit); lit {
			x := c.adapt(l, to)
			if x == nil {
				c.at(l, "", "a `rune` is exactly one character")
				return to
			}
			e.Args[0] = x
		}
	case to.IsInt():
		ok = t.IsInt() || t.IsFloat() || t == ast.Rune
		if l, lit := e.Args[0].(*ast.IntLit); lit && ok && t == ast.Int {
			e.Args[0] = c.adapt(l, to)
		}
	default:
		ok = t.IsInt() || t.IsFloat()
	}
	if !ok {
		c.at(e, "", "`%s()` cannot be used with `%s`", e.Func, t)
	}
	return result
}

func suggest(name string, names []string) string {
	sort.Strings(names)
	best, score := "", 3
	for _, s := range names {
		if d := distance(name, s); d < score {
			best, score = s, d
		}
	}
	if best == "" || score >= len(name) {
		return ""
	}
	return "did you mean `" + best + "`?"
}

// distance adalah jarak Levenshtein.
func distance(a, b string) int {
	if len(a)-len(b) > 2 || len(b)-len(a) > 2 {
		return 3
	}
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := diagonal
			if a[i-1] != b[j-1] {
				cost++
			}
			diagonal = row[j]
			row[j] = min(cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]
}
