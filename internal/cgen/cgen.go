// Package cgen menerjemahkan program yang sudah lolos pemeriksaan menjadi C.
//
// Setiap operasi disimpan ke variabel sementara. Dengan begitu urutan eksekusi
// selalu dari kiri ke kanan, hal yang tidak dijamin oleh C.
package cgen

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"jamak/internal/ast"
	"jamak/internal/check"
	"jamak/internal/diag"
)

func newGen() *gen {
	return &gen{b: &strings.Builder{}, once: map[string]bool{}, eq: map[*ast.Type]bool{}, counter: map[*ast.For]string{}, fn: &ast.Func{}}
}

type gen struct {
	b       *strings.Builder
	extra   strings.Builder    // lambda dan kode bantu, ditulis sebelum fungsi yang memakainya
	eq      map[*ast.Type]bool // tipe yang punya fungsi eq_
	once    map[string]bool    // kode bantu yang sudah ditulis
	counter map[*ast.For]string
	files   []*ast.File
	temps   int
	labels  int
	indent  int
	fn      *ast.Func
	file    int
	need    map[*ast.Type]bool // tipe yang butuh kode pengubah Python
	fresh   map[string]bool    // objek Python sementara, lihat done
	own     map[string]bool    // lihat owners
	catch   bool               // di dalam `...?`: exception Python menjadi Error, bukan menghentikan program
}

// cname adalah tipe C untuk sebuah tipe Jamak.
func cname(t *ast.Type) string {
	switch t.Kind {
	case ast.KNone:
		return "void"
	case ast.KInt:
		return "int64_t"
	case ast.KFloat:
		return "double"
	case ast.KBool:
		return "bool"
	case ast.KStr:
		return "jmk_str"
	case ast.KSized:
		return t.Name + "_t"
	case ast.KFloat32:
		return "float"
	case ast.KRune:
		return "jmk_rune"
	case ast.KComplex:
		return "jmk_complex"
	case ast.KList, ast.KMap, ast.KSet:
		return tag(t) + " *"
	case ast.KPy:
		return "jmk_pyobj *"
	case ast.KMatrix:
		return "jmk_matrix *"
	case ast.KError:
		return "jmk_error"
	case ast.KStruct, ast.KOption, ast.KResult, ast.KFunc:
		return tag(t)
	}
	panic("tipe tidak dikenal: " + t.Name)
}

// tag adalah nama tipe yang bisa menjadi bagian dari nama C.
func tag(t *ast.Type) string {
	switch t.Kind {
	case ast.KPy:
		return "py"
	case ast.KMatrix:
		return "matrix"
	case ast.KList:
		return "L_" + tag(t.Elem)
	case ast.KMap:
		return "M_" + tag(t.Key) + "_" + tag(t.Elem)
	case ast.KSet:
		return "T_" + tag(t.Elem)
	case ast.KStruct:
		return t.Struct.Tag
	case ast.KFunc:
		return t.Tag
	case ast.KOption:
		return "O_" + tag(t.Elem)
	case ast.KResult:
		return "R_" + tag(t.Elem)
	}
	return t.Name
}

// hasPointer menentukan apakah GC perlu memeriksa isi tipe ini.
func hasPointer(t *ast.Type) bool {
	if t.Kind == ast.KStruct {
		for _, f := range t.Struct.Fields {
			if hasPointer(f.Type.Type) {
				return true
			}
		}
		return false
	}
	if t.Kind == ast.KOption {
		return hasPointer(t.Elem)
	}
	return t.Kind == ast.KFunc || t.Kind == ast.KPy || t.Kind == ast.KMatrix || t.Kind == ast.KMap || t.Kind == ast.KSet || t.Kind == ast.KStr || t.Kind == ast.KList || t.Kind == ast.KError || t.Kind == ast.KResult
}

func printer(t *ast.Type) string {
	switch t.Kind {
	case ast.KList, ast.KMap, ast.KSet, ast.KStruct, ast.KOption, ast.KResult, ast.KFunc:
		return "P_" + tag(t)
	}
	return "jmk_print_" + tag(t)
}

// equal adalah makro C untuk membandingkan dua nilai, kosong jika tidak bisa.
func equal(t *ast.Type) string {
	switch {
	case t == ast.Str:
		return "JMK_SAME_STR"
	case t.IsInt() || t.IsFloat() || t == ast.Rune || t == ast.Bool:
		return "JMK_SAME"
	}
	return ""
}

// item mencetak nilai sebagai isi list atau struct, jadi teks memakai tanda kutip.
func item(t *ast.Type, value string) string {
	if t == ast.Str {
		return "jmk_print_quoted(" + value + ");"
	}
	if t.Kind == ast.KOption && (t.Elem == ast.Str || t.Elem == ast.Rune) {
		return "Q_" + tag(t) + "(" + value + ");"
	}
	if t == ast.Py {
		return "jmk_print_py_repr(" + value + ");"
	}
	if t == ast.Rune {
		return "jmk_print_quoted(jmk_rune_to_str(" + value + "));"
	}
	return printer(t) + "(" + value + ");"
}
func findOption(p *ast.Program, elem *ast.Type) *ast.Type {
	for _, t := range p.Wraps {
		if t.Kind == ast.KOption && t.Elem == elem {
			return t
		}
	}
	return nil
}

// builtinList adalah tipe list yang sudah didefinisikan di jmk.h.
func builtinList(l *ast.Type) bool {
	e := l.Elem
	return e == ast.Str || e == ast.Rune || e == ast.Float || e.Kind == ast.KList && e.Elem == ast.Float
}

// types menulis definisi struct dan list, beserta fungsi cetaknya.
func (g *gen) types(f *ast.Program) {
	var structs []*ast.Struct
	for _, x := range f.Files {
		structs = append(structs, x.Structs...)
	}
	structs = append(structs, f.Tuples...)
	for _, s := range structs {
		g.line("typedef struct %s %s;", s.Tag, s.Tag)
	}
	for _, l := range f.Lists {
		if !builtinList(l) { // yang lain sudah ada di jmk.h
			g.line("typedef struct %s %s;", tag(l), tag(l))
		}
	}
	for _, m := range f.Maps {
		g.line("typedef struct %s %s;", tag(m), tag(m))
	}
	for _, t := range append(append([]*ast.Type{}, f.Wraps...), f.FuncTypes...) {
		g.line("typedef struct %s %s;", tag(t), tag(t))
	}
	g.funcTypes(f)
	// Tipe yang dimuat langsung harus lengkap lebih dulu.
	done := map[*ast.Type]bool{}
	var define func(t *ast.Type)
	define = func(t *ast.Type) {
		if done[t] {
			return
		}
		done[t] = true
		switch t.Kind {
		case ast.KStruct:
			for _, x := range t.Struct.Fields {
				define(x.Type.Type)
			}
			g.line("struct %s {", tag(t))
			for _, x := range t.Struct.Fields {
				g.line("    %s f_%s;", cname(x.Type.Type), x.Name.Name)
			}
			g.line("};")
		case ast.KOption:
			define(t.Elem)
			g.line("struct %s { bool has; %s value; };", tag(t), cname(t.Elem))
		case ast.KResult:
			define(t.Elem)
			value := ""
			if t.Elem != ast.None {
				value = cname(t.Elem) + " value; "
			}
			g.line("struct %s { bool ok; %sjmk_error error; };", tag(t), value)
		}
	}
	for _, s := range structs {
		define(s.Type)
		g.line("static void %s(%s);", printer(s.Type), cname(s.Type))
	}
	for _, t := range f.FuncTypes {
		text := "<" + t.Name + ">"
		g.line("static void %s(%s v) { jmk_write(%s, %d); }", printer(t), cname(t), quote(text), len(text))
	}
	for _, t := range f.Wraps {
		define(t)
		g.line("static void %s(%s);", printer(t), cname(t))
	}
	for _, l := range f.Lists {
		if !builtinList(l) {
			g.line("JMK_LIST_TYPE(%s, %s);", tag(l), cname(l.Elem))
		}
		g.line("JMK_LIST_FUNCS(%s, %s, %t)", tag(l), cname(l.Elem), hasPointer(l.Elem))
		g.line("static void %s(%s);", printer(l), cname(l))
	}
	for _, t := range f.EqTypes {
		g.line("static bool eq_%s(%s a, %s b);", tag(t), cname(t), cname(t))
		g.eq[t] = true
	}
	for _, l := range f.Lists {
		if e := g.equal(l.Elem); e != "" {
			g.line("JMK_LIST_CONTAINS(%s, %s, %s)", tag(l), cname(l.Elem), e)
		}
	}
	for _, m := range f.Maps {
		key, value := m.Elem, "jmk_unit"
		if m.Kind == ast.KMap {
			key, value = m.Key, cname(m.Elem)
		}
		hash, missing := "jmk_hash_int", "jmk_missing_int((int64_t)k, line)"
		switch {
		case key == ast.Str:
			hash, missing = "jmk_hash_str", "jmk_missing_str(k, line)"
		case key == ast.Rune:
			missing = "jmk_missing_str(jmk_rune_to_str(k), line)"
		}
		g.line("JMK_MAP(%s, %s, %s, %t, %s, %s, %s)", tag(m), cname(key), value, hasPointer(key) || m.Kind == ast.KMap && hasPointer(m.Elem), hash, equal(key), missing)
		g.line("static void %s(%s);", printer(m), cname(m))
		g.line("JMK_MAP_KEYS(%s, L_%s)", tag(m), tag(key))
		if m.Kind == ast.KMap {
			g.line("JMK_MAP_VALUES(%s, %s, %s)", tag(m), value, "L_"+tag(m.Elem))
			if o := findOption(f, m.Elem); o != nil {
				g.line("JMK_MAP_GET(%s, %s, %s)", tag(m), cname(key), tag(o))
			}
		}
	}
	g.equalities(f)

	for _, t := range f.Wraps {
		if t.Kind == ast.KOption {
			show := func(name, code string) {
				g.line("static void %s(%s v) {", name, cname(t))
				g.line("    if (v.has) %s", code)
				g.line("    else jmk_write(\"None\", 4);\n}")
			}
			show(printer(t), printer(t.Elem)+"(v.value);")
			if t.Elem == ast.Str || t.Elem == ast.Rune {
				show("Q_"+tag(t), item(t.Elem, "v.value"))
			}
			continue
		}
		g.line("static void %s(%s v) {", printer(t), cname(t))
		g.line("    if (!v.ok) {\n        jmk_write(\"Error(\", 6);\n        jmk_print_quoted(v.error.message);\n    } else {")
		g.line("        jmk_write(\"Ok(\", 3);")
		if t.Elem != ast.None {
			g.line("        %s", item(t.Elem, "v.value"))
		}
		g.line("    }\n    jmk_write(\")\", 1);\n}")
	}
	for _, s := range structs {
		g.line("static void %s(%s v) {", printer(s.Type), s.Tag)
		g.line("    if (!jmk_print_enter()) return;")
		text, end := s.Name+"(", ")"
		if s.Tuple {
			text = "("
			if len(s.Fields) == 1 {
				end = ",)"
			}
		}
		for i, x := range s.Fields {
			if i > 0 {
				text = ", "
			}
			if !s.Tuple {
				text += x.Name.Name + "="
			}
			g.line("    jmk_write(%s, %d);", quote(text), len(text))
			g.line("    %s", item(x.Type.Type, "v.f_"+x.Name.Name))
		}
		g.line("    jmk_write(\"%s\", %d);\n    jmk_print_leave();\n}", end, len(end))
	}
	for _, l := range f.Lists {
		g.line("static void %s(%s l) {", printer(l), cname(l))
		g.line("    if (!jmk_print_enter()) return;")
		g.line("    jmk_write(\"[\", 1);")
		g.line("    for (int64_t i = 0; i < l->len; i++) {")
		g.line("        if (i > 0) jmk_write(\", \", 2);")
		g.line("        %s", item(l.Elem, "l->data[i]"))
		g.line("    }\n    jmk_write(\"]\", 1);\n    jmk_print_leave();\n}")
	}
	for _, m := range f.Maps {
		g.line("static void %s(%s m) {", printer(m), cname(m))
		g.line("    if (!jmk_print_enter()) return;")
		if m.Kind == ast.KSet {
			g.line("    if (m->len == 0) {\n        jmk_write(\"set()\", 5);\n        jmk_print_leave();\n        return;\n    }")
		}
		g.line("    jmk_write(\"{\", 1);\n    bool first = true;")
		g.line("    for (int64_t i = 0; i < m->used; i++) {")
		g.line("        if (m->entries[i].hash == 0) continue;")
		g.line("        if (!first) jmk_write(\", \", 2);\n        first = false;")
		if m.Kind == ast.KMap {
			g.line("        %s\n        jmk_write(\": \", 2);\n        %s", item(m.Key, "m->entries[i].key"), item(m.Elem, "m->entries[i].value"))
		} else {
			g.line("        %s", item(m.Elem, "m->entries[i].key"))
		}
		g.line("    }\n    jmk_write(\"}\", 1);\n    jmk_print_leave();\n}")
	}
}

// Generate menerima nama file untuk pesan error saat program berjalan.
func Generate(p *ast.Program) string {
	g := newGen()
	g.line("#include \"jmk.h\"\n")
	paths := g.program(p)
	g.line("\nstatic void start(void) {\n    constants();")
	if mainFunc := p.Files[len(p.Files)-1].Func("main"); mainFunc.Result != nil {
		g.line("    R_None r = f_main();\n    if (!r.ok) jmk_fail(r.error);")
	} else {
		g.line("    f_main();")
	}
	g.line("}\n\nstatic const char *const files[] = {%s};", paths)
	g.line("\nint main(int argc, char **argv) {\n    return jmk_start(start, files, argc, argv);\n}")
	return g.b.String()
}

// program menulis semua tipe dan fungsi, lalu mengembalikan daftar nama file untuk pesan error.
func (g *gen) program(p *ast.Program) string {
	g.types(p)
	if g.need != nil {
		g.conversions(p, g.need)
	}
	var funcs []*ast.Func
	paths := ""
	g.files = p.Files
	for _, f := range p.Files {
		for _, s := range f.Structs {
			funcs = append(funcs, s.Funcs...)
		}
		funcs = append(funcs, f.Funcs...)
		paths += quote(f.Path) + ", "
	}
	for _, fn := range funcs {
		g.line("%s;", signature(fn))
	}
	g.constants(p)
	g.jsonTypes(p)
	for i, f := range p.Files {
		g.file = i
		for _, s := range f.Structs {
			for _, fn := range s.Funcs {
				g.function(fn)
			}
		}
		for _, fn := range f.Funcs {
			g.function(fn)
		}
	}
	return paths
}

func (g *gen) function(fn *ast.Func) {
	text := g.apart(fn, func() { g.functionBody(fn) })
	g.b.WriteString(g.extra.String())
	g.extra.Reset()
	g.b.WriteString(text)
}

func (g *gen) functionBody(fn *ast.Func) {
	if g.need != nil {
		g.own = owners(fn)
	}
	g.line("\n%s {", signature(fn))
	g.body(fn.Body)
	if fn.Tests != nil {
		g.runTest(fn.Tests)
	}
	if fn.Result != nil && fn.Result.Type.Kind == ast.KResult && fn.Result.Type.Elem == ast.None {
		g.line("    return (%s){.ok = true};", cname(fn.Result.Type))
	} else if fn.Result != nil {
		g.line("    __builtin_unreachable();")
	}
	g.line("}")
}

// name adalah nama variabel di C. Fungsi yang mengubah self menerima alamatnya.
func (g *gen) name(n *ast.Name) string {
	if n.Name == "self" && g.fn.Mutates {
		return "(*v_self)"
	}
	return "v_" + n.Name
}

func signature(fn *ast.Func) string {
	result, params := "void", []string{}
	if fn.Result != nil {
		result = cname(fn.Result.Type)
	}
	for i, p := range fn.Params {
		star := ""
		if i == 0 && fn.Mutates {
			star = "*"
		}
		params = append(params, cname(p.Type.Type)+" "+star+"v_"+p.Name.Name)
	}
	if len(params) == 0 {
		params = []string{"void"}
	}
	return fmt.Sprintf("static %s %s(%s)", result, fn.Tag, strings.Join(params, ", "))
}

// at menyimpan file dan baris dalam satu angka, dibaca kembali oleh jmk_panic.
func (g *gen) at(p diag.Pos) int { return g.file<<22 | p.Line }

func (g *gen) line(format string, args ...any) {
	g.b.WriteString(strings.Repeat("    ", g.indent))
	fmt.Fprintf(g.b, format, args...)
	g.b.WriteByte('\n')
}

func (g *gen) body(body []ast.Stmt) {
	g.indent++
	var owned []string
	for _, s := range body {
		g.stmt(s)
		if a, ok := s.(*ast.Assign); ok && a.New {
			if n, ok := a.Target.(*ast.Name); ok && n.Type == ast.Py && g.own[n.Name] {
				owned = append(owned, "v_"+n.Name)
			}
		}
	}
	if len(body) > 0 {
		switch body[len(body)-1].(type) {
		case *ast.Return, *ast.Break, *ast.Continue:
			owned = nil
		}
	}
	for _, v := range owned {
		g.line("jmk_py_release(%s);", v)
	}
	g.indent--
}

func (g *gen) temp(t *ast.Type, format string, args ...any) string {
	g.temps++
	name := fmt.Sprintf("t%d", g.temps)
	g.line("%s %s = %s;", cname(t), name, fmt.Sprintf(format, args...))
	return name
}

func (g *gen) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		g.done(g.expr(s.X))
	case *ast.Collect:
		g.collect(s.Comp)
	case *ast.Assert:
		g.assert(s)
	case *ast.Assign:
		g.assign(s)
	case *ast.MultiAssign:
		g.multiAssign(s)
	case *ast.Match:
		g.match(s)
	case *ast.If:
		g.ifStmt(s)
	case *ast.While:
		g.line("for (;;) {")
		g.indent++
		g.line("if (!%s) break;", g.cond(s.Cond))
		g.line("{")
		g.body(s.Body)
		g.line("}")
		g.indent--
		g.line("}")
	case *ast.For:
		g.forStmt(s)
	case *ast.Return:
		if s.Value == nil && g.fn.Result != nil {
			g.line("return (%s){.ok = true};", cname(g.fn.Result.Type))
		} else if s.Value == nil {
			g.line("return;")
		} else {
			g.line("return %s;", g.expr(s.Value))
		}
	case *ast.Break:
		g.line("break;")
	case *ast.Continue:
		g.line("continue;")
	}
}

// match memakai goto seperti ifStmt, supaya break di dalamnya tetap mengenai loop.
func (g *gen) match(s *ast.Match) {
	g.labels++
	end := g.labels
	t := s.X.Base().Type
	g.line("{")
	g.indent++
	x := g.temp(t, "%s", g.expr(s.X))
	for _, m := range s.Cases {
		cond, value := "", x+".value"
		switch m.Kind {
		case ast.CaseNone:
			cond = "!" + x + ".has"
		case ast.CaseOk:
			cond = x + ".ok"
		case ast.CaseError:
			cond, value = "!"+x+".ok", x+".error"
		case ast.CaseName:
			if cond = x + ".has"; t.Kind != ast.KOption {
				cond, value = "true", x
			}
		case ast.CaseValue:
			if cond = x + " == " + g.expr(m.Value); t == ast.Str {
				cond = fmt.Sprintf("jmk_str_compare(%s, %s) == 0", x, g.expr(m.Value))
			}
		}
		g.line("if (%s) {", cond)
		g.indent++
		if m.Name != nil && m.Name.Name != "_" {
			g.line("%s v_%s = %s;", cname(m.Name.Type), m.Name.Name, value)
		}
		g.line("{")
		g.body(m.Body)
		g.line("}")
		g.line("goto end%d;", end)
		g.indent--
		g.line("}")
	}
	g.line("__builtin_unreachable();")
	g.indent--
	g.line("}")
	g.line("end%d:;", end)
}

func (g *gen) assign(s *ast.Assign) {
	name, isName := s.Target.(*ast.Name)
	if isName && name.Name == "_" {
		g.line("(void)%s;", g.expr(s.Value))
		return
	}
	if s.New {
		g.line("%s v_%s = %s;", cname(name.Type), name.Name, g.expr(s.Value))
		return
	}
	if isName && g.own[name.Name] && name.Type == ast.Py {
		if s.Op != "" {
			current(s.Value).Code = "v_" + name.Name
		}
		v := g.expr(s.Value)
		g.line("jmk_py_release(v_%s);\n    v_%s = %s;", name.Name, name.Name, v)
		return
	}
	if s.Op == "" {
		v := g.expr(s.Value)
		if !isName { // nilainya disimpan dulu, karena sasaran ikut dihitung setelahnya
			v = g.temp(s.Target.Base().Type, "%s", v)
		}
		g.store(s.Target, v)
		return
	}
	if x, get, set, used := g.pyPlace(s.Target); x != "" {
		current(s.Value).Code = g.pyTemp(g.at(s.Target.Base().Pos), "%s", get)
		v := g.expr(s.Value)
		g.pyCheck(g.at(s.Target.Base().Pos), "!"+fmt.Sprintf(set, v))
		g.done(append(used, v)...)
		return
	}
	place := g.place(s.Target)
	current(s.Value).Code = g.temp(s.Target.Base().Type, "%s", place)
	g.line("%s = %s;", place, g.expr(s.Value))
}

// root menyatakan apakah e adalah variabel, atau field di dalam variabel.
func root(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Name:
		return e.Py == nil && e.Const == nil
	case *ast.Field:
		return e.Std == nil && e.X.Base().Type.Kind == ast.KStruct && root(e.X)
	}
	return false
}

func current(e ast.Expr) *ast.Current {
	for {
		switch x := e.(type) {
		case *ast.ToFloat:
			e = x.X
		case *ast.ToPy:
			e = x.X
		case *ast.FromPy:
			e = x.X
		case *ast.Wrap:
			e = x.X
		case *ast.Binary:
			e = x.X
		case *ast.Current:
			return x
		}
	}
}

// place mengembalikan ekspresi C yang bisa diberi nilai. Boleh dipakai berkali-kali.
func (g *gen) place(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Field:
		if e.Const == nil {
			return g.place(e.X) + ".f_" + e.Name
		}
	case *ast.Index:
		if e.X.Base().Type.IsTuple() {
			return g.expr(e)
		}
		if e.J != nil {
			m := g.temp(ast.Matrix, "%s", g.expr(e.X))
			i := g.temp(ast.Int, "%s", g.expr(e.I))
			j := g.temp(ast.Int, "%s", g.expr(e.J))
			return fmt.Sprintf("(*jmk_matrix_at(%s, %s, %s, %d))", m, i, j, g.at(e.Pos))
		}
		list := g.temp(e.X.Base().Type, "%s", g.expr(e.X))
		i := g.temp(e.I.Base().Type, "%s", g.expr(e.I))
		return fmt.Sprintf("(*%s_at(%s, %s, %d))", tag(e.X.Base().Type), list, i, g.at(e.Pos))
	}
	if n, ok := e.(*ast.Name); ok && n.Const == nil {
		return g.name(n)
	}
	return g.expr(e)
}

// target seperti place, tetapi m[k] boleh berupa kunci baru.
func (g *gen) target(e ast.Expr) string {
	if x, ok := e.(*ast.Index); ok && x.X.Base().Type.Kind == ast.KMap {
		m := g.temp(x.X.Base().Type, "%s", g.expr(x.X))
		return fmt.Sprintf("(*%s_slot(%s, %s))", tag(x.X.Base().Type), m, g.expr(x.I))
	}
	return g.place(e)
}

// forMap menangani map dan set.
func (g *gen) forMap(s *ast.For) {
	t := s.List.Base().Type
	g.line("{")
	g.indent++
	m := g.temp(t, "%s", g.expr(s.List))
	n := g.temp(ast.Int, "%s->used", m)
	c := g.temp(ast.Int, "%s->len", m)
	g.temps++
	k := fmt.Sprintf("t%d", g.temps)
	g.line("for (int64_t %s = 0; %s < %s; %s++) {", k, k, n, k)
	g.indent++
	word := map[ast.Kind]string{ast.KMap: "map", ast.KSet: "set"}[t.Kind]
	g.line("if (%s->used != %s || %s->len != %s) jmk_panic(%d, \"the %s changed while looping over it\");", m, n, m, c, g.at(s.Pos), word)
	g.line("if (%s->entries[%s].hash == 0) continue;", m, k)
	g.line("%s v_%s = %s->entries[%s].key;", cname(s.Var.Type), s.Var.Name, m, k)
	if s.Value != nil {
		name := secondName(s)
		g.line("%s %s = %s->entries[%s].value;", cname(s.Value.Type), name, m, k)
	}
	g.line("{")
	g.loopBody(s)
	g.line("}")
	g.indent--
	g.line("}")
	g.indent--
	g.line("}")
}

// forReader menangani file.lines() dan csv.rows(). File ditutup di semua jalan keluar dari loop.
func (g *gen) forReader(s *ast.For) {
	g.line("{")
	g.indent++
	m := s.List.(*ast.Method)
	args := g.std(m)
	g.temps++
	r := fmt.Sprintf("t%d", g.temps)
	g.line("jmk_reader %s __attribute__((cleanup(jmk_close_reader))) = %s;", r, args)
	next := map[bool]string{true: "jmk_next_line", false: "jmk_next_row"}[s.Var.Type.Elem == ast.Str]
	g.line("for (;;) {")
	g.indent++
	g.line("%s v_%s = {0};", cname(s.Var.Type), s.Var.Name)
	g.line("if (!%s(&%s, &v_%s.ok, &v_%s.value, &v_%s.error)) break;", next, r, s.Var.Name, s.Var.Name, s.Var.Name)
	g.line("{")
	g.loopBody(s)
	g.line("}")
	g.indent--
	g.line("}")
	g.indent--
	g.line("}")
}

// std menulis panggilan fungsi modul standar.
func (g *gen) std(m *ast.Method) string {
	var args []string
	for _, a := range m.Args {
		args = append(args, g.expr(a))
	}
	missing := len(m.Std.Args) - len(args)
	args = append(args, m.Std.Defaults[len(m.Std.Defaults)-missing:]...)
	if m.Std.Line {
		args = append(args, strconv.Itoa(g.at(m.Pos)))
	}
	return m.Std.C + "(" + strings.Join(args, ", ") + ")"
}

// generic menulis math.abs, math.min, math.max, dan math.sum.
func (g *gen) generic(m *ast.Method) string {
	var a []string
	for _, x := range m.Args {
		a = append(a, g.expr(x))
	}
	t := m.Type
	switch {
	case m.Name == "min":
		return g.temp(t, "%s < %s ? %s : %s", a[1], a[0], a[1], a[0])
	case m.Name == "max":
		return g.temp(t, "%s > %s ? %s : %s", a[1], a[0], a[1], a[0])
	case m.Name == "abs" && t.IsFloat():
		return g.temp(t, "fabs(%s)", a[0])
	case m.Name == "abs" && t.Kind == ast.KSized && !t.Signed:
		return a[0]
	case m.Name == "abs":
		return g.temp(t, "%s < 0 ? %s(0, %s, %d) : %s", a[0], intOp(t, "-"), a[0], g.at(m.Pos), a[0])
	}
	list := g.temp(m.Args[0].Base().Type, "%s", a[0])
	total := g.temp(t, "0")
	add := fmt.Sprintf("%s + %s->data[i]", total, list)
	if t.IsInt() {
		add = fmt.Sprintf("%s(%s, %s->data[i], %d)", intOp(t, "+"), total, list, g.at(m.Pos))
	}
	g.line("for (int64_t i = 0; i < %s->len; i++) %s = %s;", list, total, add)
	return total
}

func (g *gen) stdCall(m *ast.Method) string {
	if strings.HasPrefix(m.Std.C, "json.") {
		return g.json(m)
	}
	if m.Std.C == "parallel.map" {
		return g.parallel(m)
	}
	if m.Std.Generic {
		return g.generic(m)
	}
	code := g.std(m)
	t := m.Type
	if t == ast.None {
		g.line("%s;", code)
		return ""
	}
	if t.Kind != ast.KOption && t.Kind != ast.KResult {
		return g.temp(t, "%s", code)
	}
	// Fungsi C mengisi hasilnya lewat alamat, karena tipe R_ dan O_ dibuat di sini.
	g.temps++
	x := fmt.Sprintf("t%d", g.temps)
	g.line("%s %s = {0};", cname(t), x)
	out := "&" + x + ".value"
	flag := "has"
	if t.Kind == ast.KResult {
		flag = "ok"
		if out += ", &" + x + ".error"; t.Elem == ast.None {
			out = "&" + x + ".error"
		}
	}
	g.line("%s.%s = %s, %s);", x, flag, strings.TrimSuffix(code, ")"), out)
	return x
}

// forRunes membaca karakter langsung dari teksnya, tanpa membuat list dari runes().
func (g *gen) forRunes(s *ast.For, text ast.Expr) {
	g.line("{")
	g.indent++
	t := g.temp(ast.Str, "%s", g.expr(text))
	i := g.temp(ast.Int, "0")
	g.line("while (%s < %s.len) {", i, t)
	g.indent++
	g.line("jmk_rune v_%s = jmk_next_rune(%s, &%s);", s.Var.Name, t, i)
	g.line("{")
	g.loopBody(s)
	g.line("}")
	g.indent--
	g.line("}")
	g.indent--
	g.line("}")
}

func (g *gen) forList(s *ast.For) {
	if m, ok := s.List.(*ast.Method); ok && m.Name == "runes" && m.Call == nil && m.Std == nil {
		g.forRunes(s, m.X)
		return
	}
	g.line("{")
	g.indent++
	list := g.temp(s.List.Base().Type, "%s", g.expr(s.List))
	n := g.temp(ast.Int, "%s->len", list)
	g.temps++
	k := fmt.Sprintf("t%d", g.temps)
	g.line("for (int64_t %s = 0; %s < %s; %s++) {", k, k, n, k)
	g.line("    if (%s->len != %s) jmk_panic(%d, \"the list changed while looping over it\");", list, n, g.at(s.Pos))
	if s.Value != nil { // isinya tuple
		g.line("    %s v_%s = %s->data[%s].f_0;", cname(s.Var.Type), s.Var.Name, list, k)
		g.line("    %s %s = %s->data[%s].f_1;", cname(s.Value.Type), secondName(s), list, k)
	} else {
		g.line("    %s v_%s = %s->data[%s];", cname(s.Var.Type), s.Var.Name, list, k)
	}
	g.line("    {")
	g.indent++
	g.loopBody(s)
	g.indent--
	g.line("    }")
	g.line("}")
	g.indent--
	g.line("}")
}

// ifStmt memakai goto, bukan blok bertumpuk, karena clang membatasi kedalaman blok.
func (g *gen) ifStmt(s *ast.If) {
	g.labels++
	end := g.labels
	simple := len(s.Branches) == 1 && s.Else == nil
	g.line("{")
	g.indent++
	for _, b := range s.Branches {
		g.line("if (%s) {", g.cond(b.Cond))
		g.body(b.Body)
		if !simple {
			g.line("    goto end%d;", end)
		}
		g.line("}")
	}
	if s.Else != nil {
		g.line("{")
		g.body(s.Else)
		g.line("}")
	}
	g.indent--
	g.line("}")
	if !simple {
		g.line("end%d:;", end)
	}
}

func (g *gen) forRange(s *ast.For) {
	g.line("{")
	g.indent++
	from, step := "INT64_C(0)", int64(1)
	var args []string
	for _, a := range s.Range {
		// Salinan: batas loop tidak ikut berubah jika variabelnya diubah di dalam loop.
		args = append(args, g.temp(ast.Int, "%s", g.expr(a)))
	}
	to := args[0]
	if len(args) > 1 {
		from, to = args[0], args[1]
	}
	if len(args) == 3 {
		lit, ok := s.Range[2].(*ast.IntLit)
		if step = 0; ok {
			step = lit.Value
		}
	}
	g.temps++
	k := fmt.Sprintf("t%d", g.temps)
	if step == 1 {
		g.line("for (int64_t %s = %s; %s < %s; %s++) {", k, from, k, to, k)
		g.line("    int64_t v_%s = %s;", s.Var.Name, k)
	} else {
		n := g.count(from, to, args[2], g.at(s.Pos))
		g.line("for (uint64_t %s = 0; %s < %s; %s++) {", k, k, n, k)
		g.line("    int64_t v_%s = (int64_t)((uint64_t)%s + %s * (uint64_t)%s);", s.Var.Name, from, k, args[2])
	}
	g.line("    {")
	g.indent++
	g.loopBody(s)
	g.indent--
	g.line("    }")
	g.line("}")
	g.indent--
	g.line("}")
}

func (g *gen) count(from, to, step string, line int) string {
	g.temps++
	n := fmt.Sprintf("t%d", g.temps)
	g.line("uint64_t %s = jmk_range_count(%s, %s, %s, %d);", n, from, to, step, line)
	return n
}

// collect memasukkan satu nilai ke hasil [nilai for x in data].
func (g *gen) collect(c *ast.Comp) {
	name := tag(c.Type)
	if c.Kind == ast.KMap {
		k := g.temp(c.Type.Key, "%s", g.expr(c.Key))
		v := g.temp(c.Type.Elem, "%s", g.expr(c.Value))
		g.line("*%s_slot(%s, %s) = %s;", name, c.Code, k, v)
		return
	}
	v := g.expr(c.Value)
	g.line("%s_%s(%s, %s);", name, map[ast.Kind]string{ast.KList: "append", ast.KSet: "slot"}[c.Kind], c.Code, v)
}

// parts menghitung semua nilai di dalam f-string. Teks biasa menjadi "".
func (g *gen) parts(f *ast.FString) []string {
	out := make([]string, len(f.Parts))
	for i, p := range f.Parts {
		if p.X == nil {
			continue
		}
		x, t := g.expr(p.X), p.X.Base().Type
		switch {
		case t == ast.Py:
			spec := strings.ReplaceAll(quote(p.Spec), "%", "%%")
			x = g.fromPy(x, "jmk_py_text(%s->o, "+spec+", &%s)", ast.Str, g.at(p.X.Base().Pos))
		case p.Format != nil:
			x = g.format(x, t, p.Format)
		}
		out[i] = x
	}
	return out
}

func (g *gen) format(x string, t *ast.Type, f *ast.Format) string {
	char := func(c byte) string { return strconv.Itoa(int(c)) }
	spec := fmt.Sprintf("(jmk_format){%d, %s, %s, %s, %s, %d, %d}", f.Fill, char(f.Align), char(f.Sign), char(f.Group), char(f.Type), f.Width, f.Precision)
	real := f.Type != 0 && strings.IndexByte("feg%", f.Type) >= 0
	switch {
	case t.IsFloat():
		return g.temp(ast.Str, "jmk_format_float(%s, %t, %s)", x, t == ast.Float32, spec)
	case t.IsInt() && real:
		return g.temp(ast.Str, "jmk_format_float((double)%s, false, %s)", x, spec)
	case t == ast.Uint64:
		return g.temp(ast.Str, "jmk_format_int(%s, false, %s)", x, spec)
	case t.IsInt():
		x = g.temp(ast.Int, "%s", x)
		return g.temp(ast.Str, "jmk_format_int(%s < 0 ? 0 - (uint64_t)%s : (uint64_t)%s, %s < 0, %s)", x, x, x, x, spec)
	case t == ast.Bool:
		x = g.temp(ast.Str, "jmk_bool_to_str(%s)", x)
	case t == ast.Rune:
		x = g.temp(ast.Str, "jmk_rune_to_str(%s)", x)
	}
	return g.temp(ast.Str, "jmk_format_str(%s, %s)", x, spec)
}

// show mencetak isi f-string. Teks biasa diserahkan ke text, supaya bisa digabung.
func (g *gen) show(f *ast.FString, values []string, text func(string), flush func()) {
	for i, p := range f.Parts {
		if p.X == nil {
			text(p.Text)
			continue
		}
		t := p.X.Base().Type
		if p.Format != nil || t == ast.Py {
			t = ast.Str
		}
		flush()
		g.line("%s(%s);", printer(t), values[i])
	}
}

func (g *gen) expr(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.FString:
		values := g.parts(e)
		g.temps++
		from := fmt.Sprintf("t%d", g.temps)
		g.line("size_t %s = jmk_capture();", from)
		g.show(e, values, func(s string) { g.line("jmk_write(%s, %d);", quote(s), len(s)) }, func() {})
		return g.temp(ast.Str, "jmk_captured(%s)", from)
	case *ast.Comp:
		size := ""
		if e.Kind == ast.KList {
			size = "0"
		}
		t := g.temp(e.Type, "%s_new(%s)", tag(e.Type), size)
		e.Code = t
		g.stmt(e.Loop)
		return t
	case *ast.StringLit:
		return fmt.Sprintf("((jmk_str){%s, %d})", quote(e.Value), len(e.Value))
	case *ast.IntLit:
		switch {
		case e.Type == ast.Uint64:
			return fmt.Sprintf("UINT64_C(%d)", uint64(e.Value))
		case e.Type != ast.Int:
			return fmt.Sprintf("((%s)%d)", cname(e.Type), e.Value)
		case e.Value == math.MinInt64:
			return "INT64_MIN"
		}
		return fmt.Sprintf("INT64_C(%d)", e.Value)
	case *ast.FloatLit:
		if e.Type == ast.Float32 {
			return strconv.FormatFloat(e.Value, 'x', -1, 32) + "f"
		}
		return strconv.FormatFloat(e.Value, 'x', -1, 64)
	case *ast.ImagLit:
		return fmt.Sprintf("jmk_make_complex(0, %s)", strconv.FormatFloat(e.Value, 'x', -1, 64))
	case *ast.BoolLit:
		return strconv.FormatBool(e.Value)
	case *ast.Name:
		if e.Py != nil {
			return fmt.Sprintf("(&py[%d])", e.Py.Index)
		}
		if e.Const != nil {
			return g.constant(e.Const)
		}
		if g.fn.Snap && e.Type.Kind == ast.KStruct {
			return g.temp(e.Type, "%s", g.name(e))
		}
		return g.name(e)
	case *ast.Lambda:
		if e.Type != ast.Py {
			return g.temp(e.Type, "{%s, %s}", e.Fn.Tag, g.lambda(e))
		}
	case *ast.Cond:
		return g.condExpr(e)
	case *ast.FuncRef:
		if e.Type != ast.Py {
			return g.funcRef(e)
		}
		if l := e.Fn.Lambda; l != nil {
			return g.pyTemp(g.at(e.Pos), "jmk_py_own(jmk_py_closure(&m_cb_%s, %s))", e.Fn.Tag, g.lambda(l))
		}
		return g.pyTemp(g.at(e.Pos), "jmk_py_own(PyCFunction_New(&m_cb_%s, NULL))", e.Fn.Tag)
	case *ast.Slice:
		list, used := []string{}, []string{}
		for _, x := range []ast.Expr{e.From, e.To, e.Step} {
			if x == nil {
				list = append(list, "NULL")
				continue
			}
			v := g.expr(x)
			used = append(used, v)
			list = append(list, v+"->o")
		}
		t := g.pyTemp(g.at(e.Pos), "jmk_py_own(PySlice_New(%s))", strings.Join(list, ", "))
		g.done(used...)
		return t
	case *ast.Tuple:
		if e.Type != ast.Py {
			items := make([]string, len(e.Elems))
			for i, x := range e.Elems {
				items[i] = g.expr(x)
			}
			return g.temp(e.Type, "{%s}", strings.Join(items, ", "))
		}
		list, used := "", []string{}
		for _, x := range e.Elems {
			v := g.expr(x)
			used = append(used, v)
			list += ", " + v + "->o"
		}
		t := g.pyTemp(g.at(e.Pos), "jmk_py_own(PyTuple_Pack(%d%s))", len(e.Elems), list)
		g.done(used...)
		return t
	case *ast.ToPy:
		return g.pyTemp(g.at(e.Pos), "jmk_py_own(to_%s(%s))", tag(e.X.Base().Type), g.expr(e.X))
	case *ast.FromPy:
		return g.fromPy(g.expr(e.X), "from_"+tag(e.Type)+"(%s->o, &%s)", e.Type, g.at(e.Pos))
	case *ast.Current:
		return e.Code
	case *ast.NoneLit:
		if e.Type == ast.Py {
			return "jmk_py_none()"
		}
		return "((" + cname(e.Type) + "){0})"
	case *ast.Wrap:
		switch {
		case e.X == nil:
			return g.temp(e.Type, "{.ok = true}")
		case e.Type.Kind == ast.KOption:
			return g.temp(e.Type, "{.has = true, .value = %s}", g.expr(e.X))
		case e.X.Base().Type == ast.Error:
			return g.temp(e.Type, "{.error = %s}", g.expr(e.X))
		}
		return g.temp(e.Type, "{.ok = true, .value = %s}", g.expr(e.X))
	case *ast.Try:
		if e.X.Base().Type == ast.Py {
			before := g.catch
			g.catch = true
			x := g.expr(e.X)
			g.catch = before
			return x
		}
		x := g.temp(e.X.Base().Type, "%s", g.expr(e.X))
		g.line("if (__builtin_expect(!%s.ok, 0)) return (%s){.error = %s.error};", x, cname(g.fn.Result.Type), x)
		if e.Type == ast.None {
			return ""
		}
		return x + ".value"
	case *ast.Field:
		if e.Std != nil {
			return e.Std.C + "()"
		}
		if e.Const != nil {
			return g.constant(e.Const)
		}
		if x := g.pyRead(e); x != "" {
			return x
		}
		if e.X.Base().Type == ast.Matrix {
			return g.temp(ast.Int, "%s->%s", g.expr(e.X), e.Name)
		}
		if e.X.Base().Type == ast.Complex {
			return g.temp(ast.Float, "jmk_%s(%s)", e.Name, g.expr(e.X))
		}
		if e.X.Base().Type == ast.Error {
			return g.expr(e.X) + ".message"
		}
		if root(e) && g.fn.Snap {
			return g.temp(e.Type, "%s", g.place(e))
		}
		return g.expr(e.X) + ".f_" + e.Name
	case *ast.Index:
		if x := g.pyRead(e); x != "" {
			return x
		}
		if e.X.Base().Type.IsTuple() {
			return g.temp(e.Type, "%s.f_%d", g.expr(e.X), e.I.(*ast.IntLit).Value)
		}
		if x, ok := e.I.(*ast.Slice); ok {
			list, from, to := g.expr(e.X), "INT64_C(0)", "INT64_MAX"
			if x.From != nil {
				from = g.expr(x.From)
			}
			if x.To != nil {
				to = g.expr(x.To)
			}
			if e.Type == ast.Str {
				return g.temp(e.Type, "jmk_str_slice(%s, %s, %s)", list, from, to)
			}
			return g.temp(e.Type, "%s_slice(%s, %s, %s)", tag(e.Type), list, from, to)
		}
		return g.temp(e.Type, "%s", g.place(e))
	case *ast.ListLit:
		elems := make([]string, len(e.Elems))
		for i, x := range e.Elems {
			elems[i] = g.expr(x)
		}
		t := g.temp(e.Type, "%s_new(%d)", tag(e.Type), len(elems))
		for i, x := range elems {
			g.line("%s->data[%d] = %s;", t, i, x)
		}
		return t
	case *ast.MapLit:
		keys, values := make([]string, len(e.Keys)), make([]string, len(e.Keys))
		for i := range e.Keys {
			keys[i], values[i] = g.expr(e.Keys[i]), g.expr(e.Values[i])
		}
		t := g.temp(e.Type, "%s_new()", tag(e.Type))
		for i := range keys {
			g.line("*%s_slot(%s, %s) = %s;", tag(e.Type), t, keys[i], values[i])
		}
		return t
	case *ast.SetLit:
		elems := make([]string, len(e.Elems))
		for i, x := range e.Elems {
			elems[i] = g.expr(x)
		}
		t := g.temp(e.Type, "%s_new()", tag(e.Type))
		for _, x := range elems {
			g.line("%s_slot(%s, %s);", tag(e.Type), t, x)
		}
		return t
	case *ast.Method:
		if e.Call != nil {
			return g.call(e.Call)
		}
		if e.Std != nil {
			return g.stdCall(e)
		}
		if e.Sort != nil {
			g.sort(e.Sort)
			return ""
		}
		return g.method(e)
	case *ast.ToFloat:
		return g.temp(e.Type, "(%s)%s", cname(e.Type), g.expr(e.X))
	case *ast.Call:
		return g.call(e)
	case *ast.Unary:
		if e.Op == "not" {
			return g.temp(ast.Bool, "!%s", g.cond(e.X))
		}
		x := g.expr(e.X)
		if e.Op == "~" && e.Type != ast.Py {
			return g.temp(e.Type, "(%s)~%s", cname(e.Type), x)
		}
		if e.Type == ast.Py {
			t := g.pyTemp(g.at(e.Pos), "jmk_py_own(%s(%s->o))", map[string]string{"-": "PyNumber_Negative", "~": "PyNumber_Invert"}[e.Op], x)
			g.done(x)
			return t
		}
		if e.Type == ast.Matrix {
			return g.temp(e.Type, "jmk_matrix_scale(%s, -1, '*', false)", x)
		}
		if e.Type.IsInt() {
			return g.temp(e.Type, "%s(0, %s, %d)", intOp(e.Type, "-"), x, g.at(e.Pos))
		}
		return g.temp(e.Type, "-%s", x)
	case *ast.Binary:
		return g.binary(e)
	}
	panic(fmt.Sprintf("ekspresi tidak dikenal: %T", e))
}

// intOp adalah fungsi C untuk operasi yang memeriksa luapan.
func intOp(t *ast.Type, op string) string {
	name := map[string]string{"+": "add", "-": "sub", "*": "mul", "//": "div", "%": "mod", "**": "pow"}[op]
	if t.Kind == ast.KSized {
		return "jmk_" + t.Name + "_" + name
	}
	return "jmk_" + name
}

func (g *gen) binary(e *ast.Binary) string {
	x := ""
	if e.Op == "and" || e.Op == "or" {
		x = g.cond(e.X)
	} else {
		x = g.expr(e.X)
	}
	if _, none := e.Y.(*ast.NoneLit); none {
		if e.X.Base().Type == ast.Py {
			return g.temp(ast.Bool, "%s->o %s Py_None", x, e.Op)
		}
		return g.temp(ast.Bool, "%s.has %s false", x, e.Op)
	}
	if e.Op == "and" || e.Op == "or" {
		t := g.temp(ast.Bool, "%s", x)
		not := map[string]string{"and": "", "or": "!"}[e.Op]
		g.line("if (%s%s) {", not, t)
		g.indent++
		g.line("%s = %s;", t, g.cond(e.Y))
		g.indent--
		g.line("}")
		return t
	}
	y := g.expr(e.Y)
	operand := e.X.Base().Type
	if e.Y.Base().Type == ast.Py {
		if e.Op == "in" || e.Op == "not in" {
			t := g.temp(ast.Int, "PySequence_Contains(%s->o, %s->o)", y, x)
			g.pyCheck(g.at(e.Pos), t+" < 0")
			g.done(x, y)
			return g.temp(ast.Bool, "%s == %d", t, map[string]int{"in": 1, "not in": 0}[e.Op])
		}
		t := g.pyTemp(g.at(e.Pos), "jmk_py_binary(%s, %s, %s)", x, y, quote(e.Op))
		g.done(x, y)
		return t
	}
	if e.Type == ast.Matrix {
		other := e.Y.Base().Type
		switch {
		case e.Op == "@":
			return g.temp(e.Type, "jmk_matrix_multiply(%s, %s, %d)", x, y, g.at(e.Pos))
		case operand == other:
			return g.temp(e.Type, "jmk_matrix_combine(%s, %s, '%s', %d)", x, y, e.Op, g.at(e.Pos))
		case operand == ast.Matrix:
			return g.temp(e.Type, "jmk_matrix_scale(%s, %s, '%s', false)", x, y, e.Op)
		}
		return g.temp(e.Type, "jmk_matrix_scale(%s, %s, '%s', true)", y, x, e.Op)
	}
	if e.Op == "in" || e.Op == "not in" {
		t := e.Y.Base().Type
		code := fmt.Sprintf("%s_contains(%s, %s)", tag(t), y, x)
		if t == ast.Str {
			code = fmt.Sprintf("jmk_str_contains(%s, %s)", y, x)
		}
		return g.temp(ast.Bool, "%s%s", map[string]string{"in": "", "not in": "!"}[e.Op], code)
	}
	switch {
	case e.Type == ast.Str:
		return g.temp(ast.Str, "jmk_str_add(%s, %s)", x, y)
	case e.Type.Kind == ast.KList:
		return g.temp(e.Type, "%s_repeat(%s, %s, %d)", tag(e.Type), x, y, g.at(e.Pos))
	case e.Type == ast.Bool && (e.Op == "==" || e.Op == "!=") && g.eq[operand]:
		return g.temp(ast.Bool, "%s%s(%s, %s)", map[string]string{"==": "", "!=": "!"}[e.Op], g.equal(operand), x, y)
	case e.Type == ast.Bool && operand == ast.Str:
		return g.temp(ast.Bool, "jmk_str_compare(%s, %s) %s 0", x, y, e.Op)
	case e.Type == ast.Bool:
		return g.temp(ast.Bool, "%s %s %s", x, e.Op, y)
	case e.Type.IsInt() && (e.Op == "&" || e.Op == "|" || e.Op == "^"):
		return g.temp(e.Type, "(%s)(%s %s %s)", cname(e.Type), x, e.Op, y)
	case e.Type.IsInt():
		return g.temp(e.Type, "%s(%s, %s, %d)", intOp(e.Type, e.Op), x, y, g.at(e.Pos))
	case e.Op == "/" && operand.IsInt():
		return g.temp(ast.Float, "jmk_int_ratio((double)%s, (double)%s, %d)", x, y, g.at(e.Pos))
	case e.Op == "/" && e.Type == ast.Complex:
		return g.temp(e.Type, "jmk_complex_div(%s, %s)", x, y)
	case e.Op == "*" && e.Type == ast.Complex:
		return g.temp(e.Type, "jmk_complex_mul(%s, %s)", x, y)
	case e.Op == "**":
		return g.temp(e.Type, "(%s)pow(%s, %s)", cname(e.Type), x, y)
	case e.Op == "%":
		return g.temp(e.Type, "(%s)jmk_float_mod(%s, %s)", cname(e.Type), x, y)
	}
	return g.temp(e.Type, "%s %s %s", x, e.Op, y)
}

// convert menangani int(x), uint8(x), float(x), rune(x), dan str(x).
func (g *gen) convert(x string, from, to *ast.Type, line int) string {
	switch {
	case from == to:
		return x
	case to == ast.Error:
		return g.temp(to, "{%s}", x)
	case from == ast.Error:
		return x + ".message"
	case to.Kind == ast.KResult: // int("12") dan float("1.5")
		g.temps++
		t := fmt.Sprintf("t%d", g.temps)
		g.line("%s %s = {0};", cname(to), t)
		g.line("%s.ok = jmk_parse_%s(%s, &%s.value, &%s.error);", t, to.Elem.Name, x, t, t)
		return t
	case to == ast.Str:
		if from.Kind == ast.KSized && from != ast.Uint64 {
			from = ast.Int
		}
		return g.temp(to, "jmk_%s_to_str(%s)", from.Name, x)
	case to.IsFloat():
		return g.temp(to, "(%s)%s", cname(to), x)
	case to == ast.Rune && from == ast.Str:
		return g.temp(to, "jmk_str_to_rune(%s, %d)", x, line)
	case to == ast.Uint64 && from.IsFloat():
		return g.temp(to, "jmk_float_to_uint64(%s, %d)", x, line)
	case from.IsFloat():
		x = g.temp(ast.Int, "jmk_float_to_int(%s, %d)", x, line)
		if to == ast.Int {
			return x
		}
	}
	g.temps++
	t := fmt.Sprintf("t%d", g.temps)
	bad := fmt.Sprintf("__builtin_add_overflow(%s, 0, &%s)", x, t)
	if to == ast.Rune {
		bad += " || !jmk_is_rune(" + t + ")"
	}
	g.line("%s %s;", cname(to), t)
	g.line("if (__builtin_expect(%s, 0)) jmk_panic(%d, \"this number does not fit in %s\");", bad, line, to)
	return t
}

func (g *gen) method(m *ast.Method) string {
	x := g.expr(m.X)
	if m.X.Base().Type == ast.Py {
		return g.pyCall(g.at(m.Pos), fmt.Sprintf("jmk_py_method(%s, %s", x, quote(m.Name)), x, m.Args, m.Names)
	}
	args := []string{x}
	for _, a := range m.Args {
		args = append(args, g.expr(a))
	}
	t := m.X.Base().Type
	list := strings.Join(args, ", ")
	if t == ast.Matrix {
		if m.Name == "row" || m.Name == "col" {
			list += ", " + strconv.Itoa(g.at(m.Pos))
		}
		return g.temp(m.Type, "jmk_matrix_%s(%s)", m.Name, list)
	}
	if t.Kind == ast.KMap || t.Kind == ast.KSet {
		switch name := tag(t) + "_"; m.Name {
		case "add":
			g.line("%sslot(%s);", name, list)
			return ""
		case "remove", "clear":
			g.line("%s%s(%s);", name, m.Name, list)
			return ""
		case "get":
			if len(m.Args) == 2 {
				return g.temp(m.Type, "%sget_or(%s)", name, list)
			}
		}
		return g.temp(m.Type, "%s_%s(%s)", tag(t), m.Name, list)
	}
	switch {
	case m.Name == "append":
		g.line("%s_append(%s);", tag(t), list)
		return ""
	case m.Name == "sort":
		g.line("jmk_sort_%s(%s->data, %s->len);", t.Elem.Name, x, x)
		return ""
	case m.Name == "index" || m.Name == "count":
		name := "jmk_str"
		if t.Kind == ast.KList {
			name = tag(t)
		} else if m.Name == "count" {
			list += ", " + strconv.Itoa(g.at(m.Pos))
		}
		n := g.temp(ast.Int, "%s_%s(%s)", name, m.Name, list)
		if m.Name == "count" {
			return n
		}
		return g.temp(m.Type, "{%s >= 0, %s}", n, n)
	case m.Name == "insert":
		g.line("%s_insert(%s, %d);", tag(t), list, g.at(m.Pos))
		return ""
	case m.Name == "reverse" || m.Name == "extend" || m.Name == "clear":
		g.line("%s_%s(%s);", tag(t), m.Name, list)
		return ""
	case m.Name == "pop" && len(m.Args) == 1:
		return g.temp(m.Type, "%s_pop_at(%s, %d)", tag(t), list, g.at(m.Pos))
	case m.Name == "pop":
		return g.temp(m.Type, "%s_pop(%s, %d)", tag(t), x, g.at(m.Pos))
	case m.Name == "split" && len(m.Args) == 1:
		return g.temp(m.Type, "jmk_str_split_by(%s, %d)", list, g.at(m.Pos))
	}
	return g.temp(m.Type, "jmk_str_%s(%s)", m.Name, list)
}

func (g *gen) call(c *ast.Call) string {
	if c.Fn != nil {
		return g.callValue(c)
	}
	if c.Py != nil {
		f := g.expr(c.Py)
		return g.pyCall(g.at(c.Pos), fmt.Sprintf("jmk_py_invoke(%s->o", f), f, c.Args, c.Names)
	}
	if check.IsPrint(c.Func) && c.Target == nil {
		g.print(c)
		return ""
	}
	recv := ""
	if c.Recv != nil && c.Target.Mutates {
		recv = g.place(c.Recv)
	} else if c.Recv != nil {
		recv = g.expr(c.Recv)
	}
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = g.expr(a)
	}
	slots := func(list []ast.Param) []string { // menurut urutan parameter, ditambah nilai bawaan
		out := make([]string, len(list))
		for i, p := range list {
			if at := c.Order[i]; at >= 0 {
				out[i] = args[at]
			} else {
				out[i] = g.expr(p.Default)
			}
		}
		return out
	}
	from := ast.Invalid
	if len(c.Args) > 0 {
		from = c.Args[0].Base().Type
	}
	if c.Target == nil && from == ast.Py {
		if c.Func == "len" || c.Type == ast.Str || c.Type == ast.Int || c.Type == ast.Float {
			return g.fromPy(args[0], "jmk_py_"+c.Func+"(%s->o, &%s)", c.Type, g.at(c.Pos))
		}
	}
	if c.Target == nil && c.Type.Kind == ast.KStruct {
		fields := slots(c.Type.Struct.Fields)
		for i, f := range c.Type.Struct.Fields {
			fields[i] = ".f_" + f.Name.Name + " = " + fields[i]
		}
		return g.temp(c.Type, "{%s}", strings.Join(fields, ", "))
	}
	switch {
	case c.Target != nil:
	case c.Func == "input":
		prompt := "((jmk_str){\"\", 0})"
		if len(args) > 0 {
			prompt = args[0]
		}
		g.temps++
		t := fmt.Sprintf("t%d", g.temps)
		g.line("%s %s = {0};\n    %s.ok = jmk_input(%s, &%s.value, &%s.error);", cname(c.Type), t, t, prompt, t, t)
		return t
	case c.Func == "copy" && c.Type == ast.Matrix:
		return g.temp(c.Type, "jmk_matrix_scale(%s, 1, '*', false)", args[0])
	case c.Func == "copy":
		return g.temp(c.Type, "%s_copy(%s)", tag(c.Type), args[0])
	case c.Func == "complex":
		return g.temp(c.Type, "jmk_make_complex(%s, %s)", args[0], args[1])
	case c.Func == "len" && from != ast.Str:
		return g.temp(ast.Int, "%s->len", args[0])
	case c.Func == "len":
		return g.temp(ast.Int, "jmk_str_len(%s)", args[0])
	case check.IsBuiltin(c.Func):
		return g.convert(args[0], from, c.Type, g.at(c.Pos))
	}
	params := c.Target.Params
	if c.Recv != nil {
		params = params[1:]
	}
	list := slots(params)
	after := ""
	switch {
	case recv == "":
	case !c.Target.Mutates:
		list = append([]string{recv}, list...)
	case root(c.Recv):
		list = append([]string{"&" + recv}, list...)
	default: // isi list atau map bisa pindah tempat selama fungsinya berjalan, jadi yang diubah salinannya
		t := g.temp(c.Recv.Base().Type, "%s", recv)
		list = append([]string{"&" + t}, list...)
		after = recv + " = " + t + ";"
	}
	code := fmt.Sprintf("%s(%s)", c.Target.Tag, strings.Join(list, ", "))
	x := ""
	if c.Type == ast.None {
		g.line("%s;", code)
	} else {
		x = g.temp(c.Type, "%s", code)
	}
	if after != "" {
		g.line("%s", after)
	}
	return x
}

func (g *gen) print(c *ast.Call) {
	args, parts := make([]string, len(c.Args)), make([][]string, len(c.Args))
	for i, a := range c.Args { // semua nilai dihitung dulu, baru dicetak
		if f, ok := a.(*ast.FString); ok {
			parts[i] = g.parts(f)
		} else {
			args[i] = g.expr(a)
		}
	}
	text := ""
	flush := func() {
		if text != "" {
			g.line("jmk_write(%s, %d);", quote(text), len(text))
			text = ""
		}
	}
	for i, a := range c.Args {
		if i > 0 {
			text += " "
		}
		if lit, ok := a.(*ast.StringLit); ok {
			text += lit.Value
			continue
		}
		if f, ok := a.(*ast.FString); ok {
			g.show(f, parts[i], func(s string) { text += s }, flush)
			continue
		}
		flush()
		g.line("%s(%s);", printer(a.Base().Type), args[i])
	}
	if c.Func == "println" {
		text += "\n"
	}
	flush()
}

// quote memakai escape oktal tiga digit supaya aman untuk byte apa pun.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 32 || c > 126 || c == '"' || c == '\\' || c == '?' {
			fmt.Fprintf(&b, "\\%03o", c)
		} else {
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
