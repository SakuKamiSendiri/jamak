package cgen

import (
	"fmt"
	"strings"

	"jamak/internal/ast"
)

// InteropMark adalah baris pertama kode C untuk program yang memakai Python.
const InteropMark = "#define JMK_INTEROP\n"

// pyCheck menangani exception Python jika kondisi C ini benar.
func (g *gen) pyCheck(line int, failed string) {
	if g.catch {
		g.line("if (__builtin_expect(%s, 0)) return (%s){.error = {jmk_py_exception()}};", failed, cname(g.fn.Result.Type))
	} else {
		g.line("if (__builtin_expect(%s, 0)) jmk_py_stop(%d);", failed, line)
	}
}

// pyTemp menyimpan objek Python dari ekspresi C yang bernilai NULL jika gagal.
func (g *gen) pyTemp(line int, format string, args ...any) string {
	t := g.temp(ast.Py, format, args...)
	g.pyCheck(line, t+" == NULL")
	g.fresh[t] = true
	return t
}

// done melepas objek sementara yang baru saja dipakai untuk terakhir kali, tanpa menunggu GC.
// Hanya hasil pyTemp yang boleh dilepas, karena variabel dan isi list bisa dipakai lagi.
func (g *gen) done(codes ...string) {
	for _, x := range codes {
		if g.fresh[x] {
			delete(g.fresh, x)
			g.line("jmk_py_release(%s);", x)
		}
	}
}

// fromPy mengubah objek Python x. convert adalah format berisi x dan hasilnya.
func (g *gen) fromPy(x, convert string, t *ast.Type, line int) string {
	g.temps++
	name := fmt.Sprintf("t%d", g.temps)
	g.line("%s %s;\n    memset(&%s, 0, sizeof %s);", cname(t), name, name, name)
	g.line("jmk_where = \"this value\";")
	g.pyCheck(line, "!"+fmt.Sprintf(convert, x, name))
	g.done(x)
	return name
}

// cond adalah expr untuk syarat. Objek Python dinilai benar atau salah seperti di Python.
func (g *gen) cond(e ast.Expr) string {
	x := g.expr(e)
	if e.Base().Type != ast.Py {
		return x
	}
	t := g.temp(ast.Int, "PyObject_IsTrue(%s->o)", x)
	g.pyCheck(g.at(e.Base().Pos), t+" < 0")
	g.done(x)
	return g.temp(ast.Bool, "%s != 0", t)
}

// pyPlace menangani a.nama dan a[i] milik objek Python: kode untuk membaca, dan format untuk mengisi.
// used berisi objek sementara yang bisa dilepas setelah tempat itu selesai dipakai.
func (g *gen) pyPlace(e ast.Expr) (x, get, set string, used []string) {
	switch e := e.(type) {
	case *ast.Field:
		if e.X.Base().Type != ast.Py {
			return "", "", "", nil
		}
		x = g.expr(e.X)
		return x, fmt.Sprintf("jmk_py_own(PyObject_GetAttrString(%s->o, %s))", x, quote(e.Name)),
			fmt.Sprintf("jmk_py_set_field(%s, %s, %%s)", x, quote(e.Name)), []string{x}
	case *ast.Index:
		if e.X.Base().Type != ast.Py {
			return "", "", "", nil
		}
		x = g.expr(e.X)
		_, named := e.X.(*ast.Name)
		i := g.expr(e.I)
		if e.J != nil {
			a, b := i, g.expr(e.J)
			i = g.pyTemp(g.at(e.Pos), "jmk_py_own(PyTuple_Pack(2, %s->o, %s->o))", a, b)
			g.done(a, b)
		}
		return x, fmt.Sprintf("jmk_py_own(PyObject_GetItem(%s->o, %s->o))", x, i), fmt.Sprintf("jmk_py_set_item(%s, %s, %%s, %t)", x, i, named), []string{x, i}
	}
	return "", "", "", nil
}

// store mengisi sasaran yang sudah ada dengan nilai C.
func (g *gen) store(target ast.Expr, value string) {
	if x, _, set, used := g.pyPlace(target); x != "" {
		g.pyCheck(g.at(target.Base().Pos), "!"+fmt.Sprintf(set, value))
		g.done(used...)
		return
	}
	g.line("%s = %s;", g.target(target), value)
}

// pyRead membaca a.nama atau a[i], atau mengembalikan "" jika bukan milik objek Python.
func (g *gen) pyRead(e ast.Expr) string {
	x, get, _, used := g.pyPlace(e)
	if x == "" {
		return ""
	}
	t := g.pyTemp(g.at(e.Base().Pos), "%s", get)
	g.done(used...)
	return t
}

// pyCall memanggil fungsi C yang menerima nilai-nilai dari pyArgs di akhir.
func (g *gen) pyCall(line int, start, owner string, args []ast.Expr, names []*ast.Name) string {
	list, used := g.pyArgs(args, names)
	t := g.pyTemp(line, "%s, %s)", start, list)
	g.done(append(used, owner)...)
	return t
}

// pyArgs: jumlah nilai, isinya, jumlah yang bernama, dan nama-namanya.
func (g *gen) pyArgs(args []ast.Expr, names []*ast.Name) (list string, used []string) {
	if len(args) == 0 {
		return "0, NULL, 0, NULL", nil
	}
	var values, named []string
	for _, a := range args {
		x := g.expr(a)
		used = append(used, x)
		values = append(values, x+"->o")
	}
	for _, n := range names {
		if n != nil {
			named = append(named, quote(n.Name))
		}
	}
	list = "NULL"
	if named != nil {
		list = "(const char *const[]){" + strings.Join(named, ", ") + "}"
	}
	return fmt.Sprintf("%d, (PyObject *[]){%s}, %d, %s", len(values), strings.Join(values, ", "), len(named), list), used
}

func (g *gen) forPy(s *ast.For) {
	line := g.at(s.Pos)
	g.line("{")
	g.indent++
	list := g.expr(s.List)
	it := g.pyTemp(line, "jmk_py_own(PyObject_GetIter(%s->o))", list)
	g.done(list)
	g.line("for (;;) {")
	g.indent++
	g.temps++
	x := fmt.Sprintf("t%d", g.temps)
	g.line("jmk_pyobj *%s;", x)
	g.pyCheck(line, "!jmk_py_next("+it+", &"+x+")")
	g.line("if (%s == NULL) break;", x)
	if s.Value == nil {
		g.line("jmk_pyobj *v_%s = %s;", s.Var.Name, x)
	} else {
		u := x + "u"
		g.line("jmk_pyobj *%s[2];", u)
		g.pyCheck(line, fmt.Sprintf("!jmk_py_unpack(%s, %s, 2)", x, u))
		g.line("jmk_pyobj *v_%s = %s[0], *%s = %s[1];", s.Var.Name, u, secondName(s), u)
	}
	g.line("{")
	g.loopBody(s)
	g.line("}")
	g.indent--
	g.line("}")
	g.indent--
	g.line("}")
}

// imports menulis kode untuk semua import Python.
func (g *gen) imports(p *ast.Program) {
	if len(p.PyImports) == 0 {
		g.line("static bool imports(void) {\n    static bool done;\n    if (!done) constants();\n    return done = true;\n}")
		return
	}
	g.line("static bool imports(void) {\n    static bool done;\n    if (done) return true;")
	for _, im := range p.PyImports {
		g.line("    if (!jmk_py_import(&py[%d], %s, %s)) return false;", im.Index, quote(im.Module), quote(im.Attr))
		if im.Root { // submodulnya sudah dimuat, sekarang ambil paket utamanya
			g.line("    if (!jmk_py_import(&py[%d], %s, \"\")) return false;", im.Index, quote(im.Name))
		}
	}
	g.line("    constants();\n    return done = true;\n}")
}
