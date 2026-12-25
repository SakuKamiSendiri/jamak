package cgen

import (
	"fmt"
	"strconv"
	"strings"

	"jamak/internal/ast"
	"jamak/internal/check"
	"jamak/internal/diag"
)

// Exported menyatakan apakah fungsi ini terlihat dari Python.
func Exported(fn *ast.Func) bool { return fn.Name != "main" && fn.Name[0] != '_' }

// CheckPython menolak fungsi yang tipenya tidak bisa dibawa ke Python.
func CheckPython(prog *ast.Program) {
	f := prog.Files[len(prog.Files)-1]
	count := 0
	if f.Func("main") != nil {
		count++ // bisa dijalankan lewat _main()
	}
	for _, fn := range f.Funcs {
		if !Exported(fn) {
			continue
		}
		count++
		for _, p := range fn.Params {
			if !check.Portable(p.Type.Type) {
				f.Errs.Add(p.Type.Pos, p.Type.Len, "start the name of the function with `_` to keep it private", "`%s` cannot come from Python", p.Type.Type)
			}
		}
		if fn.Result == nil {
			continue
		}
		t := fn.Result.Type
		if t.Kind == ast.KResult {
			t = t.Elem
		}
		if t != ast.None && !check.Portable(t) {
			f.Errs.Add(fn.Result.Pos, fn.Result.Len, "start the name of the function with `_` to keep it private", "`%s` cannot be given to Python", t)
		}
	}
	if count == 0 && !f.Errs.Any() {
		f.Errs.Add(diag.Pos{Line: 1, Col: 1}, 1, "names starting with `_` and `main` are private", "there is no function that Python can use")
	}
}

// GeneratePython menulis kode C untuk modul Python.
func GeneratePython(p *ast.Program, name string) string {
	g := newGen()
	if len(p.PyImports) > 0 {
		g.b.WriteString(InteropMark)
	}
	g.line("#include \"interop.h\"\n")
	if n := len(p.PyImports); n > 0 {
		g.line("static jmk_pyobj py[%d];", n)
	}
	for _, fn := range p.Callbacks {
		g.line("static PyMethodDef m_cb_%s;", fn.Tag)
	}
	var funcs []*ast.Func
	need := map[*ast.Type]bool{}
	for _, t := range p.PyTypes {
		reach(t, need)
	}
	for _, fn := range p.Files[len(p.Files)-1].Funcs {
		if !Exported(fn) {
			continue
		}
		funcs = append(funcs, fn)
		for _, x := range fn.Params {
			reach(x.Type.Type, need)
		}
		if fn.Result != nil {
			t := fn.Result.Type
			if t.Kind == ast.KResult {
				t = t.Elem
			}
			reach(t, need)
		}
	}
	g.need = need
	paths := g.program(p)
	g.imports(p)
	if m := p.Files[len(p.Files)-1].Func("main"); m != nil {
		run := *m
		run.Name = "_main"
		funcs = append(funcs, &run)
	}
	for _, fn := range funcs {
		g.wrapper(fn, fn.Name)
	}
	for _, fn := range p.Callbacks {
		g.wrapper(fn, "cb_"+fn.Tag)
		g.line("static PyMethodDef m_cb_%s = {\"%s\", (PyCFunction)(void (*)(void))w_cb_%s, METH_FASTCALL | METH_KEYWORDS, %s};", fn.Tag, fn.Name, fn.Tag, quote(doc(fn)))
	}
	g.line("\nstatic PyMethodDef methods[] = {")
	for _, fn := range funcs {
		g.line("    {\"%s\", (PyCFunction)(void (*)(void))w_%s, METH_FASTCALL | METH_KEYWORDS, %s},", fn.Name, fn.Name, quote(doc(fn)))
	}
	g.line("    {NULL}\n};\n\nstatic PyModuleDef module = {PyModuleDef_HEAD_INIT, \"%s\", \"Written in Jamak.\", -1, methods};", name)
	g.line("static const char *const files[] = {%s};", paths)
	g.line("\nPyMODINIT_FUNC __attribute__((visibility(\"default\"))) PyInit_%s(void) {\n    return jmk_py_module(&module, \"%s\", \"%s.Error\", files);\n}", name, name, name)
	return g.b.String()
}

// reach mengumpulkan semua tipe yang perlu diubah.
func reach(t *ast.Type, need map[*ast.Type]bool) {
	if need[t] {
		return
	}
	need[t] = true
	if t.Key != nil {
		reach(t.Key, need)
	}
	if t.Elem != nil {
		reach(t.Elem, need)
	}
	if t.Struct != nil {
		for _, f := range t.Struct.Fields {
			reach(f.Type.Type, need)
		}
	}
}

// doc diawali tanda tangan fungsi, supaya help() dan editor bisa membacanya.
func doc(fn *ast.Func) string {
	names, full := []string{"$module"}, []string{}
	for _, p := range fn.Params {
		if p.Default != nil {
			names = append(names, p.Name.Name+"="+literal(p.Default))
			full = append(full, p.Name.Name+": "+p.Type.Type.Name+" = "+literal(p.Default))
			continue
		}
		names = append(names, p.Name.Name)
		full = append(full, p.Name.Name+": "+p.Type.Type.Name)
	}
	result := ""
	if fn.Result != nil {
		result = " -> " + fn.Result.Type.Name
	}
	return fmt.Sprintf("%s(%s)\n--\n\n%s(%s)%s", fn.Name, strings.Join(names, ", "), fn.Name, strings.Join(full, ", "), result)
}

// literal menulis nilai bawaan seperti di Python, atau `...` jika panjang.
func literal(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Name:
		if e.Const != nil {
			return literal(e.Const.Value)
		}
	case *ast.IntLit:
		if e.Type.IsInt() {
			return strconv.FormatInt(e.Value, 10)
		}
	case *ast.FloatLit:
		return strconv.FormatFloat(e.Value, 'g', -1, 64)
	case *ast.BoolLit:
		return map[bool]string{true: "True", false: "False"}[e.Value]
	case *ast.NoneLit:
		return "None"
	case *ast.ToFloat:
		return literal(e.X)
	case *ast.Wrap:
		return literal(e.X)
	case *ast.StringLit:
		if len(e.Value) < 20 && !strings.ContainsAny(e.Value, "\"\\\n\r\t\x00") {
			return "\"" + e.Value + "\""
		}
	}
	return "..."
}

func (g *gen) conversions(p *ast.Program, need map[*ast.Type]bool) {
	var order []*ast.Type
	for _, f := range p.Files {
		for _, s := range f.Structs {
			order = append(order, s.Type)
		}
	}
	for _, s := range p.Tuples {
		order = append(order, s.Type)
	}
	order = append(append(append(order, p.Wraps...), p.Lists...), p.Maps...)
	var used []*ast.Type
	for _, t := range order {
		if need[t] {
			used = append(used, t)
			g.line("static bool from_%s(PyObject *o, %s *out);\nstatic PyObject *to_%s(%s v);", tag(t), cname(t), tag(t), cname(t))
		}
	}
	for _, t := range used {
		n := tag(t)
		switch t.Kind {
		case ast.KList:
			g.line("JMK_PY_LIST(%s, %s, %s, %s, %s)", n, n, cname(t.Elem), tag(t.Elem), arrayKind(t.Elem))
		case ast.KOption:
			g.line("static bool from_%s(PyObject *o, %s *out) {\n    if (o == Py_None) return true;\n    out->has = true;\n    return from_%s(o, &out->value);\n}", n, n, tag(t.Elem))
			g.line("static PyObject *to_%s(%s v) {\n    if (!v.has) Py_RETURN_NONE;\n    return to_%s(v.value);\n}", n, n, tag(t.Elem))
		case ast.KSet:
			g.line("static bool from_%s(PyObject *o, %s **out) {", n, n)
			g.line("    if (!PyAnySet_Check(o)) return jmk_py_expected(\"a set\", o);")
			g.line("    %s *m = %s_new();\n    PyObject *items = PySequence_List(o);\n    if (items == NULL) return false;", n, n)
			g.line("    for (Py_ssize_t i = 0; i < PyList_GET_SIZE(items); i++) {\n        %s k = {0};", cname(t.Elem))
			g.line("        if (!from_%s(PyList_GET_ITEM(items, i), &k)) {\n            Py_DECREF(items);\n            return false;\n        }\n        %s_slot(m, k);\n    }", tag(t.Elem), n)
			g.line("    Py_DECREF(items);\n    *out = m;\n    return true;\n}")
			g.line("static PyObject *to_%s(%s *m) {\n    PyObject *r = PySet_New(NULL);", n, n)
			g.line("    for (int64_t i = 0; r != NULL && i < m->used; i++) {\n        if (m->entries[i].hash == 0) continue;\n        PyObject *k = to_%s(m->entries[i].key);", tag(t.Elem))
			g.line("        if (k == NULL || PySet_Add(r, k) != 0) Py_CLEAR(r);\n        Py_XDECREF(k);\n    }\n    return r;\n}")
		case ast.KMap:
			g.line("static bool from_%s(PyObject *o, %s **out) {", n, n)
			g.line("    if (!PyDict_Check(o)) return jmk_py_expected(\"a dict\", o);")
			g.line("    %s *m = %s_new();\n    PyObject *items = PyDict_Items(o);\n    if (items == NULL) return false;", n, n)
			g.line("    for (Py_ssize_t i = 0; i < PyList_GET_SIZE(items); i++) {\n        PyObject *pair = PyList_GET_ITEM(items, i);")
			g.line("        %s k;\n        %s v;\n        memset(&k, 0, sizeof k);\n        memset(&v, 0, sizeof v);", cname(t.Key), cname(t.Elem))
			g.line("        if (!from_%s(PyTuple_GET_ITEM(pair, 0), &k) || !from_%s(PyTuple_GET_ITEM(pair, 1), &v)) {\n            Py_DECREF(items);\n            return false;\n        }", tag(t.Key), tag(t.Elem))
			g.line("        *%s_slot(m, k) = v;\n    }\n    Py_DECREF(items);\n    *out = m;\n    return true;\n}", n)
			g.line("static PyObject *to_%s(%s *m) {\n    PyObject *r = PyDict_New();", n, n)
			g.line("    for (int64_t i = 0; r != NULL && i < m->used; i++) {\n        if (m->entries[i].hash == 0) continue;")
			g.line("        PyObject *k = to_%s(m->entries[i].key), *v = k != NULL ? to_%s(m->entries[i].value) : NULL;", tag(t.Key), tag(t.Elem))
			g.line("        if (v == NULL || PyDict_SetItem(r, k, v) != 0) Py_CLEAR(r);\n        Py_XDECREF(k);\n        Py_XDECREF(v);\n    }\n    return r;\n}")
		case ast.KStruct:
			if t.IsTuple() {
				g.tupleConversion(t)
				continue
			}
			g.line("static bool from_%s(PyObject *o, %s *out) {", n, n)
			g.line("    if (!PyDict_Check(o)) return jmk_py_expected(\"a dict for %s\", o);", t.Name)
			for _, f := range t.Struct.Fields {
				g.line("    {\n        PyObject *x = PyDict_GetItemString(o, \"%s\");", f.Name.Name)
				g.line("        if (x == NULL) {\n            PyErr_Format(PyExc_KeyError, \"%%s needs the key '%s'\", jmk_where);\n            return false;\n        }", f.Name.Name)
				g.line("        if (!from_%s(x, &out->f_%s)) return false;\n    }", tag(f.Type.Type), f.Name.Name)
			}
			g.line("    return PyDict_GET_SIZE(o) == %d || (PyErr_Format(PyExc_KeyError, \"%%s has keys that %s does not have\", jmk_where), false);\n}", len(t.Struct.Fields), t.Name)
			g.line("static PyObject *to_%s(%s v) {\n    PyObject *r = PyDict_New(), *x;", n, n)
			for _, f := range t.Struct.Fields {
				g.line("    x = r != NULL ? to_%s(v.f_%s) : NULL;", tag(f.Type.Type), f.Name.Name)
				g.line("    if (x == NULL || PyDict_SetItemString(r, \"%s\", x) != 0) Py_CLEAR(r);\n    Py_XDECREF(x);", f.Name.Name)
			}
			g.line("    return r;\n}")
		}
	}
}

func (g *gen) tupleConversion(t *ast.Type) {
	n, size := tag(t), len(t.Struct.Fields)
	g.line("static bool from_%s(PyObject *o, %s *out) {", n, n)
	g.line("    if (!PyTuple_Check(o) && !PyList_Check(o) || PySequence_Size(o) != %d) return jmk_py_expected(\"a tuple with %d values\", o);", size, size)
	for i, f := range t.Struct.Fields {
		g.line("    if (!from_%s(PySequence_Fast_GET_ITEM(o, %d), &out->f_%d)) return false;", tag(f.Type.Type), i, i)
	}
	g.line("    return true;\n}")
	g.line("static PyObject *to_%s(%s v) {\n    PyObject *r = PyTuple_New(%d), *x;", n, n, size)
	for i, f := range t.Struct.Fields {
		g.line("    x = r != NULL ? to_%s(v.f_%d) : NULL;", tag(f.Type.Type), i)
		g.line("    if (x == NULL) Py_CLEAR(r);\n    else PyTuple_SET_ITEM(r, %d, x);", i)
	}
	g.line("    return r;\n}")
}

// arrayKind adalah jenis array NumPy yang bisa disalin langsung, lihat jmk_py_format.
func arrayKind(t *ast.Type) string {
	switch {
	case t.IsFloat():
		return "'f'"
	case t.Kind == ast.KInt || t.Kind == ast.KSized && t.Signed:
		return "'i'"
	case t.Kind == ast.KSized:
		return "'u'"
	case t == ast.Bool:
		return "'?'"
	}
	return "0"
}

// wrapper menulis dua fungsi C. Nilai Jamak hanya ada di b_, yang dipanggil dari w_, karena
// GC memeriksa stack mulai dari w_. Di ARM, variabel milik w_ sendiri terletak di luar jangkauan itu.
func (g *gen) wrapper(fn *ast.Func, id string) {
	n := len(fn.Params)
	names, call, least := "", make([]string, n), 0
	for i, p := range fn.Params {
		names += "\"" + p.Name.Name + "\", "
		if p.Default == nil {
			least++
		}
		call[i] = fmt.Sprintf("a%d", i)
	}
	g.line("\nstatic __attribute__((noinline)) PyObject *b_%s(PyObject *self, PyObject **in) {\n    if (!imports()) return NULL;", id)
	if fn.Name == "_main" {
		g.line("    if (!jmk_py_argv()) return NULL;")
	}
	for i, p := range fn.Params {
		g.line("    %s a%d;\n    memset(&a%d, 0, sizeof a%d);\n    jmk_where = \"%s\";", cname(p.Type.Type), i, i, i, p.Name.Name)
		if p.Default != nil {
			g.line("    if (in[%d] == NULL) {", i)
			g.indent++
			g.line("a%d = %s;", i, g.expr(p.Default))
			g.indent--
			g.line("    } else")
		}
		g.line("    if (!from_%s(in[%d], &a%d)) return NULL;", tag(p.Type.Type), i, i)
	}
	g.line("    jmk_py_begin();")
	if fn.Lambda != nil {
		call = append([]string{"jmk_py_env(self)"}, call...)
	}
	code := fn.Tag + "(" + strings.Join(call, ", ") + ")"
	if fn.Result == nil {
		g.line("    %s;\n    jmk_py_end();\n    return Py_NewRef(Py_None);", code)
	} else {
		t := fn.Result.Type
		g.line("    %s r = %s;\n    jmk_py_end();", cname(t), code)
		switch {
		case t.Kind == ast.KResult && t.Elem == ast.None:
			g.line("    return r.ok ? Py_NewRef(Py_None) : jmk_py_fail(r.error);")
		case t.Kind == ast.KResult:
			g.line("    return r.ok ? to_%s(r.value) : jmk_py_fail(r.error);", tag(t.Elem))
		default:
			g.line("    return to_%s(r);", tag(t))
		}
	}
	g.line("}\n\nstatic PyObject *w_%s(PyObject *self, PyObject *const *args, Py_ssize_t given, PyObject *kw) {", id)
	g.line("    static const char *const names[] = {%sNULL};\n    PyObject *in[%d];", names, n+1)
	g.line("    if (!jmk_py_args(\"%s\", names, %d, %d, args, given, kw, in)) return NULL;", fn.Name, n, least)
	g.line("    jmk_py_frame frame;\n    if (!jmk_py_enter(&frame, __builtin_frame_address(0))) return NULL;")
	g.line("    if (setjmp(jmk_jump) != 0) {\n        jmk_py_recover(&frame);\n        jmk_py_leave(&frame);\n        return NULL;\n    }")
	g.line("    PyObject *result = b_%s(self, in);\n    jmk_py_leave(&frame);\n    return result;\n}", id)
}
