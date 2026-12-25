package check

import (
	"strings"

	"jamak/internal/ast"
)

// Nama untuk mengenali kedua fungsi json, yang tipenya mengikuti pemakaiannya.
const (
	jsonLoads = "json.loads"
	jsonDumps = "json.dumps"
)

// wantJSON memberi tahu json.loads tipe yang diminta. Dipanggil sebelum e diperiksa.
func (c *checker) wantJSON(e ast.Expr, t *ast.Type) {
	if x, ok := e.(*ast.Try); ok {
		e = x.X
	}
	if t.Kind == ast.KResult {
		t = t.Elem
	}
	m, ok := e.(*ast.Method)
	if !ok || t == ast.None {
		return
	}
	if in := c.module(m.X); in != nil && in.std[m.Name] != nil && in.std[m.Name].C == jsonLoads {
		m.Want = t
	}
}

func (c *checker) json(e *ast.Method, x *ast.Std) *ast.Type {
	e.Std = x
	if x.C == jsonLoads {
		c.noNames(e.Names)
		if len(e.Args) != 1 {
			c.at(e, "", "`loads` takes 1 value, but %d given", len(e.Args))
			return ast.Invalid
		}
		e.Args[0] = c.want(e.Args[0], ast.Str, "`loads` needs `str`")
		if e.Want == ast.Invalid {
			return e.Want
		}
		if e.Want == nil {
			c.at(e, "write the type, like `data: map[str, int] = json.loads(text)?`", "the type of this JSON is not known")
			return ast.Invalid
		}
		if !c.jsonType(e, e.Want, &c.prog.JSONIn) {
			return ast.Invalid
		}
		return c.result(e.Want)
	}
	n := len(e.Args)
	if n < 1 || n > 2 || e.Names != nil && (e.Names[0] != nil || e.Names[1] == nil || e.Names[1].Name != "indent") || n == 2 && e.Names == nil {
		c.at(e, "", "write it like `json.dumps(data)` or `json.dumps(data, indent=2)`")
		for _, a := range e.Args {
			c.value(a)
		}
		return ast.Str
	}
	t := c.value(e.Args[0])
	if t == ast.NoneValue {
		c.at(e.Args[0], "", "the type of this `None` is not known")
	} else if t != ast.Invalid {
		c.jsonType(e.Args[0], t, &c.prog.JSONOut)
	}
	if n == 2 {
		e.Args[1] = c.want(e.Args[1], ast.Int, "`indent` is `int`")
	}
	return ast.Str
}

// jsonType mencatat t dan semua tipe di dalamnya. Hasilnya false jika ada yang tidak punya bentuk JSON.
func (c *checker) jsonType(e ast.Expr, t *ast.Type, list *[]*ast.Type) bool {
	if t == ast.Invalid {
		return false
	}
	for _, x := range *list {
		if x == t {
			return true
		}
	}
	bad := func(help string) bool {
		c.at(e, help, "`%s` cannot be used as JSON", t)
		return false
	}
	in := func(x *ast.Type) bool { return c.jsonType(e, x, list) }
	switch t.Kind {
	case ast.KResult:
		c.unhandled(e, t)
		return false
	case ast.KList, ast.KSet, ast.KOption:
		*list = append(*list, t)
		return in(t.Elem)
	case ast.KMap:
		if t.Key != ast.Str && !t.Key.IsInt() {
			return bad("the keys must be `str` or `int`")
		}
		*list = append(*list, t)
		return in(t.Elem)
	case ast.KStruct:
		*list = append(*list, t)
		for _, f := range t.Struct.Fields {
			if !in(f.Type.Type) {
				return false
			}
		}
		return true
	}
	if t.IsInt() || t.IsFloat() || t == ast.Str || t == ast.Bool || t == ast.Rune {
		return true
	}
	if t == ast.Py {
		return bad("use the `json` module from Python, or write the type first")
	}
	return bad("")
}

// timeFormat memeriksa kode di time.strftime jika teksnya ditulis langsung.
func (c *checker) timeFormat(e ast.Expr) {
	s, ok := e.(*ast.StringLit)
	if !ok {
		return
	}
	for i := 0; i < len(s.Value); i++ {
		if s.Value[i] != '%' {
			continue
		}
		if i++; i == len(s.Value) || !strings.ContainsRune("YymdHIMSfjAaBbpz%", rune(s.Value[i])) {
			code := s.Value[i-1:]
			if r := []rune(code); len(r) > 2 {
				code = string(r[:2])
			}
			c.at(e, "examples: `%Y-%m-%d`, `%H:%M:%S`, `%A, %d %B %Y`", "`%s` is not a valid time code", code)
			return
		}
	}
}
