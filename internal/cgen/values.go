package cgen

import (
	"fmt"
	"strings"

	"jamak/internal/ast"
	"jamak/internal/check"
)

// apart menjalankan f dengan penampung sendiri, lalu mengembalikan kode yang ditulisnya.
// Keadaan fungsi yang sedang ditulis tidak berubah.
func (g *gen) apart(fn *ast.Func, f func()) string {
	b, temps, indent, old, fresh, own, catch := g.b, g.temps, g.indent, g.fn, g.fresh, g.own, g.catch
	g.b, g.temps, g.indent, g.fn, g.fresh, g.own, g.catch = &strings.Builder{}, 0, 0, fn, map[string]bool{}, nil, false
	f()
	text := g.b.String()
	g.b, g.temps, g.indent, g.fn, g.fresh, g.own, g.catch = b, temps, indent, old, fresh, own, catch
	return text
}

// funcTypes menulis bentuk nilai fungsi: alamat fungsi C, dan nilai luar yang dibawanya.
func (g *gen) funcTypes(p *ast.Program) {
	for _, t := range p.FuncTypes {
		args := "void *"
		for _, x := range t.Params {
			args += ", " + cname(x)
		}
		g.line("struct %s { %s (*call)(%s); void *env; };", t.Tag, cname(t.Elem), args)
	}
}

// signatureEnv adalah tanda tangan fungsi C untuk nilai bertipe fungsi.
func signatureEnv(fn *ast.Func, name string) string {
	result, args := "void", "void *env"
	if fn.Result != nil {
		result = cname(fn.Result.Type)
	}
	for _, p := range fn.Params {
		args += ", " + cname(p.Type.Type) + " v_" + p.Name.Name
	}
	return fmt.Sprintf("static %s %s(%s)", result, name, args)
}

// lambda menulis fungsi C untuk lambda, lalu mengembalikan alamat nilai luarnya (atau NULL).
func (g *gen) lambda(e *ast.Lambda) string {
	name := e.Fn.Tag
	text := g.apart(e.Fn, func() {
		if len(e.Captures) > 0 {
			g.line("typedef struct {")
			for _, c := range e.Captures {
				g.line("    %s v_%s;", cname(c.Type), c.Name)
			}
			g.line("} E_%s;", name)
		}
		g.line("%s {", signatureEnv(e.Fn, name))
		g.indent++
		for _, c := range e.Captures {
			g.line("%s v_%s = ((E_%s *)env)->v_%s;", cname(c.Type), c.Name, name, c.Name)
		}
		x := g.expr(e.Body)
		if e.Fn.Result == nil {
			g.done(x)
		} else {
			g.line("return %s;", x)
		}
		g.indent--
		g.line("}")
	})
	g.extra.WriteString(text)
	if len(e.Captures) == 0 {
		return "NULL"
	}
	g.temps++
	env := fmt.Sprintf("t%d", g.temps)
	g.line("E_%s *%s = jmk_alloc(sizeof(E_%s), true);", name, env, name)
	for _, c := range e.Captures {
		g.line("%s->v_%s = %s;", env, c.Name, g.name(c))
	}
	return env
}

// funcRef membungkus fungsi biasa supaya bentuknya sama dengan lambda.
func (g *gen) funcRef(e *ast.FuncRef) string {
	name := "th_" + e.Fn.Tag
	if !g.once[name] {
		g.once[name] = true
		var args []string
		for _, p := range e.Fn.Params {
			args = append(args, "v_"+p.Name.Name)
		}
		back := "return "
		if e.Fn.Result == nil {
			back = ""
		}
		g.extra.WriteString(fmt.Sprintf("%s { %s%s(%s); }\n", signatureEnv(e.Fn, name), back, e.Fn.Tag, strings.Join(args, ", ")))
	}
	return g.temp(e.Type, "{%s, NULL}", name)
}

// callValue memanggil nilai bertipe fungsi.
func (g *gen) callValue(c *ast.Call) string {
	f := g.temp(c.Fn.Base().Type, "%s", g.expr(c.Fn))
	args := f + ".env"
	for _, a := range c.Args {
		args += ", " + g.expr(a)
	}
	if c.Type == ast.None {
		g.line("%s.call(%s);", f, args)
		return ""
	}
	return g.temp(c.Type, "%s.call(%s)", f, args)
}

// less adalah nama makro atau fungsi C untuk a < b.
func (g *gen) less(t *ast.Type) string {
	if t == ast.Str {
		return "JMK_LESS_STR"
	}
	if !t.IsTuple() {
		return "JMK_LESS"
	}
	name := "less_" + tag(t)
	if !g.once[name] {
		g.once[name] = true
		var b strings.Builder
		fmt.Fprintf(&b, "static inline bool %s(%s a, %s b) {\n", name, cname(t), cname(t))
		for i, f := range t.Struct.Fields {
			less := g.less(f.Type.Type)
			fmt.Fprintf(&b, "    if (%s(a.f_%d, b.f_%d)) return true;\n    if (%s(b.f_%d, a.f_%d)) return false;\n", less, i, i, less, i, i)
		}
		b.WriteString("    return false;\n}\n")
		g.extra.WriteString(b.String())
	}
	return name
}

func (g *gen) sort(s *ast.Sort) {
	item := s.List.Base().Type.Elem
	key := item
	list := g.temp(s.List.Base().Type, "%s", g.expr(s.List))
	f, reverse := "", "false"
	if s.Key != nil {
		key = s.Key.Base().Type.Elem
		f = g.temp(s.Key.Base().Type, "%s", g.expr(s.Key))
	}
	if s.Reverse != nil {
		reverse = g.temp(ast.Bool, "%s", g.expr(s.Reverse))
	}
	name := "sort_" + tag(item) + "_by_" + tag(key)
	scan := hasPointer(item) || hasPointer(key)
	if !g.once[name] {
		less := g.less(key)
		g.once[name] = true
		g.extra.WriteString(fmt.Sprintf("JMK_SORT_BY(%s, %s, %s, %t, %s)\n", name, cname(key), cname(item), scan, less))
	}
	g.temps++
	p := fmt.Sprintf("t%d", g.temps)
	n := g.temp(ast.Int, "%s->len", list)
	g.line("%s_pair *%s = jmk_alloc((size_t)(%s + 1) * sizeof(%s_pair), %t);", name, p, n, name, scan)
	g.line("for (int64_t i = 0; i < %s; i++) {", n)
	g.line("    %s[i].value = %s->data[i];", p, list)
	if f == "" {
		g.line("    %s[i].key = %s[i].value;", p, p)
	} else {
		g.line("    %s[i].key = %s.call(%s.env, %s[i].value);", p, f, f, p)
		g.line("    if (%s->len != %s) jmk_panic(%d, \"the list changed while sorting it\");", list, n, g.at(s.Pos))
	}
	g.line("}\n%s(%s, %s, %s);\nfor (int64_t i = 0; i < %s; i++) %s->data[i] = %s[i].value;", name, p, n, reverse, n, list, p)
}

func (g *gen) condExpr(e *ast.Cond) string {
	g.temps++
	t := fmt.Sprintf("t%d", g.temps)
	g.line("%s %s;", cname(e.Type), t)
	g.line("if (%s) {", g.cond(e.Test))
	for i, x := range []ast.Expr{e.A, e.B} {
		if i == 1 {
			g.line("} else {")
		}
		g.indent++
		g.line("%s = %s;", t, g.expr(x))
		g.indent--
	}
	g.line("}")
	return t
}

func (g *gen) multiAssign(s *ast.MultiAssign) {
	if s.Whole != nil {
		x := g.expr(s.Whole)
		if s.Whole.Base().Type == ast.Py {
			g.temps++
			u, n := fmt.Sprintf("t%d", g.temps), len(s.Items)
			g.line("jmk_pyobj *%s[%d];", u, n)
			g.pyCheck(g.at(s.Whole.Base().Pos), fmt.Sprintf("!jmk_py_unpack(%s, %s, %d)", x, u, n))
			g.done(x)
			for i, part := range s.Items {
				part.Code = fmt.Sprintf("%s[%d]", u, i)
			}
		} else {
			x = g.temp(s.Whole.Base().Type, "%s", x)
			for i, part := range s.Items {
				part.Code = fmt.Sprintf("%s.f_%d", x, i)
			}
		}
	}
	values := make([]string, len(s.Values))
	for i, v := range s.Values {
		values[i] = g.temp(v.Base().Type, "%s", g.expr(v))
	}
	for i, t := range s.Targets {
		n, isName := t.(*ast.Name)
		if isName && n.Name == "_" {
			continue
		}
		if s.New[i] {
			g.line("%s v_%s = %s;", cname(n.Type), n.Name, values[i])
		} else {
			g.store(t, values[i])
		}
	}
}

// loopBody menulis isi loop, didahului nomor urut dari enumerate().
func (g *gen) loopBody(s *ast.For) {
	if s.Index != nil && s.Index.Name != "_" {
		g.line("    int64_t v_%s = %s++;", s.Index.Name, g.counter[s])
	}
	g.body(s.Body)
}

func (g *gen) forStmt(s *ast.For) {
	if s.Index != nil {
		g.line("{")
		g.indent++
		g.counter[s] = g.temp(ast.Int, "%s", g.expr(s.Start))
		defer func() {
			g.indent--
			g.line("}")
		}()
	}
	switch {
	case s.List == nil:
		g.forRange(s)
	case s.Zip != nil:
		g.forZip(s)
	case s.List.Base().Type.Kind == ast.KList:
		g.forList(s)
	case s.List.Base().Type == ast.Py:
		g.forPy(s)
	case s.List.Base().Type.Kind == ast.KIter:
		g.forReader(s)
	default:
		g.forMap(s)
	}
}

// secondName adalah nama C untuk variabel kedua, yang boleh sama-sama `_`.
func secondName(s *ast.For) string {
	if s.Value.Name == s.Var.Name {
		return "v_" + s.Value.Name + "2"
	}
	return "v_" + s.Value.Name
}

func (g *gen) forZip(s *ast.For) {
	g.line("{")
	g.indent++
	lists := make([]string, len(s.Zip))
	for i, x := range s.Zip {
		lists[i] = g.temp(x.Base().Type, "%s", g.expr(x))
	}
	n := g.temp(ast.Int, "%s->len", lists[0])
	for _, l := range lists[1:] {
		g.line("if (%s->len != %s) jmk_zip_length(%s, %s->len, %d);", l, n, n, l, g.at(s.Pos))
	}
	g.temps++
	k := fmt.Sprintf("t%d", g.temps)
	g.line("for (int64_t %s = 0; %s < %s; %s++) {", k, k, n, k)
	g.indent++
	var items []string
	for _, l := range lists {
		g.line("if (%s->len != %s) jmk_panic(%d, \"the list changed while looping over it\");", l, n, g.at(s.Pos))
		items = append(items, fmt.Sprintf("%s->data[%s]", l, k))
	}
	if s.Value != nil {
		g.line("%s v_%s = %s;", cname(s.Var.Type), s.Var.Name, items[0])
		g.line("%s %s = %s;", cname(s.Value.Type), secondName(s), items[1])
	} else {
		g.line("%s v_%s = {%s};", cname(s.Var.Type), s.Var.Name, strings.Join(items, ", "))
	}
	g.line("{")
	g.loopBody(s)
	g.line("}")
	g.indent--
	g.line("}")
	g.indent--
	g.line("}")
}

// constants menulis variabel C untuk konstanta yang nilainya tidak bisa ditulis langsung.
func (g *gen) constants(p *ast.Program) {
	body := g.apart(&ast.Func{}, func() {
		g.indent++
		for i, f := range p.Files {
			g.file = i
			for _, k := range f.Consts {
				if check.IsLiteral(k.Value) {
					continue
				}
				g.line("%s = %s;", k.Tag, g.expr(k.Value))
				if hasPointer(k.Name.Type) {
					g.line("jmk_root(&%s, sizeof %s);", k.Tag, k.Tag)
				}
			}
		}
	})
	for _, f := range p.Files {
		for _, k := range f.Consts {
			if !check.IsLiteral(k.Value) {
				g.line("static %s %s;", cname(k.Name.Type), k.Tag)
			}
		}
	}
	g.line("\nstatic void constants(void) {\n%s}", body)
}

func (g *gen) constant(k *ast.Const) string {
	if check.IsLiteral(k.Value) {
		return g.expr(k.Value)
	}
	return k.Tag
}
