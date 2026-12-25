package cgen

import (
	"fmt"

	"jamak/internal/ast"
)

// json menulis pemanggilan json.loads dan json.dumps.
func (g *gen) json(m *ast.Method) string {
	x := g.expr(m.Args[0])
	g.temps++
	t := fmt.Sprintf("t%d", g.temps)
	if m.Want != nil {
		g.line("%s %s = {0};\n    jmk_json %sj;", cname(m.Type), t, t)
		g.line("jmk_json_start(&%sj, %s);", t, x)
		g.line("%s.ok = jmk_json_end(&%sj, %s, &%s.error);", t, t, jsonRead(m.Want, "&"+t+"j", "&"+t+".value"), t)
		return t
	}
	indent := "-1"
	if len(m.Args) == 2 {
		indent = g.temp(ast.Int, "%s", g.expr(m.Args[1]))
		g.line("jmk_json_indent(%s, %d);", indent, g.at(m.Pos))
	}
	g.line("jmk_json_out %s = {%s, 0, %d};\n    size_t %sn = jmk_capture();", t, indent, g.at(m.Pos), t)
	g.line("%s", jsonWrite(m.Args[0].Base().Type, x, "&"+t))
	return g.temp(ast.Str, "jmk_captured(%sn)", t)
}

// jsonRead adalah ekspresi C yang membaca satu nilai ke alamat out.
func jsonRead(t *ast.Type, j, out string) string {
	switch t {
	case ast.Int, ast.Float, ast.Str, ast.Bool, ast.Rune, ast.Uint64:
		return fmt.Sprintf("jmk_json_%s(%s, %s)", t.Name, j, out)
	}
	return fmt.Sprintf("js_from_%s(%s, %s)", tag(t), j, out)
}

func jsonWrite(t *ast.Type, x, o string) string {
	switch {
	case t == ast.Str:
		return fmt.Sprintf("jmk_json_put_str(%s);", x)
	case t == ast.Rune:
		return fmt.Sprintf("jmk_json_put_str(jmk_rune_to_str(%s));", x)
	case t == ast.Bool:
		return fmt.Sprintf("if (%s) jmk_write(\"true\", 4);\n    else jmk_write(\"false\", 5);", x)
	case t.IsFloat():
		return fmt.Sprintf("jmk_json_put_float(%s, %t, %s);", x, t == ast.Float32, o)
	case t.IsInt():
		return fmt.Sprintf("%s(%s);", printer(t), x)
	}
	return fmt.Sprintf("js_to_%s(%s, %s);", tag(t), x, o)
}

// jsonTypes menulis pembaca dan penulis JSON untuk setiap tipe yang membutuhkannya.
func (g *gen) jsonTypes(p *ast.Program) {
	small := map[*ast.Type]bool{}
	need := func(t *ast.Type) { // uint8 dan sejenisnya, serta float32
		if (t.Kind != ast.KSized || t == ast.Uint64) && t != ast.Float32 || small[t] {
			return
		}
		small[t] = true
		n, from := tag(t), "int64_t"
		if t == ast.Float32 {
			from = "double"
		}
		g.line("static bool js_from_%s(jmk_json *j, %s *out) {\n    %s v;\n    jmk_json before = *j;", n, cname(t), from)
		if t == ast.Float32 {
			g.line("    if (!jmk_json_float(j, &v)) return false;\n    *out = (float)v;\n    if (!isinf(*out)) return true;")
		} else {
			g.line("    if (!jmk_json_int(j, &v)) return false;\n    if (!__builtin_add_overflow(v, 0, out)) return true;")
		}
		g.line("    *j = before;\n    return jmk_json_fail(j, \"does not fit in %s\");\n}", t.Name)
	}
	for _, t := range p.JSONIn {
		g.line("static bool js_from_%s(jmk_json *j, %s *out);", tag(t), cname(t))
		for _, x := range []*ast.Type{t.Key, t.Elem} {
			if x != nil {
				need(x)
			}
		}
		if t.Kind == ast.KStruct {
			for _, f := range t.Struct.Fields {
				need(f.Type.Type)
			}
		}
	}
	for _, t := range p.JSONOut {
		g.line("static void js_to_%s(%s v, jmk_json_out *o);", tag(t), cname(t))
	}
	for _, t := range p.JSONIn {
		g.b.WriteString(g.apart(&ast.Func{}, func() { g.jsonFrom(t) }))
	}
	for _, t := range p.JSONOut {
		g.jsonTo(t)
	}
}

func (g *gen) jsonFrom(t *ast.Type) {
	n := tag(t)
	g.line("static bool js_from_%s(jmk_json *j, %s *out) {", n, cname(t))
	g.indent++
	switch t.Kind {
	case ast.KOption:
		g.line("*out = (%s){0};\n    if (jmk_json_null(j)) return true;", cname(t))
		g.line("return out->has = %s;", jsonRead(t.Elem, "j", "&out->value"))
	case ast.KList, ast.KSet:
		size, put := "", "slot"
		if t.Kind == ast.KList {
			size, put = "0", "append"
		}
		g.line("if (!jmk_json_open(j, '[')) return false;\n    %s r = %s_new(%s);\n    int64_t i = 0;", cname(t), n, size)
		g.line("for (bool first = true; jmk_json_next(j, &first, ']'); i++) {")
		g.line("    %s v = {0};\n        if (!%s) return jmk_json_at(j, i);\n        %s_%s(r, v);\n    }", cname(t.Elem), jsonRead(t.Elem, "j", "&v"), n, put)
		g.line("*out = r;\n    return j->why[0] == 0;")
	case ast.KMap:
		g.line("if (!jmk_json_open(j, '{')) return false;\n    %s r = %s_new();\n    jmk_str key;", cname(t), n)
		g.line("for (bool first = true; jmk_json_key(j, &first, &key);) {")
		key := "key"
		if t.Key != ast.Str {
			key = "k"
			g.line("    %s k;\n        jmk_json inner;\n        jmk_json_start(&inner, key);", cname(t.Key))
			g.line("    if (!%s || inner.p != inner.end) return jmk_json_fail(j, \"needs names that are whole numbers\");", jsonRead(t.Key, "&inner", "&k"))
		}
		g.line("    %s v = {0};\n        if (!%s) return jmk_json_in(j, key);\n        *%s_slot(r, %s) = v;\n    }", cname(t.Elem), jsonRead(t.Elem, "j", "&v"), n, key)
		g.line("*out = r;\n    return j->why[0] == 0;")
	case ast.KStruct:
		if t.IsTuple() {
			g.line("if (!jmk_json_open(j, '[')) return false;\n    bool first = true;")
			size := len(t.Struct.Fields)
			wrong := fmt.Sprintf("jmk_json_fail(j, \"needs %d items in this list\")", size)
			for i, f := range t.Struct.Fields {
				g.line("if (!jmk_json_next(j, &first, ']')) return %s;", wrong)
				g.line("if (!%s) return jmk_json_at(j, %d);", jsonRead(f.Type.Type, "j", fmt.Sprintf("&out->f_%d", i)), i)
			}
			g.line("if (jmk_json_next(j, &first, ']')) return %s;\n    return j->why[0] == 0;", wrong)
			break
		}
		g.line("if (!jmk_json_open(j, '{')) return false;\n    bool seen[%d] = {0};\n    jmk_str key;", len(t.Struct.Fields))
		g.line("for (bool first = true; jmk_json_key(j, &first, &key);) {")
		g.indent++
		for i, f := range t.Struct.Fields {
			name := f.Name.Name
			g.line("if (JMK_SAME_STR(key, ((jmk_str){%s, %d}))) {", quote(name), len(name))
			g.line("    if (!%s) return jmk_json_in(j, key);\n            seen[%d] = true;\n            continue;\n        }", jsonRead(f.Type.Type, "j", "&out->f_"+name), i)
		}
		g.line("if (!jmk_json_skip(j)) return jmk_json_in(j, key);")
		g.indent--
		g.line("}\n    if (j->why[0] != 0) return false;")
		for i, f := range t.Struct.Fields {
			g.line("if (!seen[%d]) {", i)
			g.indent++
			if f.Default != nil {
				g.line("out->f_%s = %s;", f.Name.Name, g.expr(f.Default))
			} else if f.Type.Type.Kind == ast.KOption {
				g.line("out->f_%s = (%s){0};", f.Name.Name, cname(f.Type.Type))
			} else {
				g.line("return jmk_json_missing(j, %s);", quote(f.Name.Name))
			}
			g.indent--
			g.line("}")
		}
		g.line("return true;")
	}
	g.indent--
	g.line("}")
}

func (g *gen) jsonTo(t *ast.Type) {
	g.line("static void js_to_%s(%s v, jmk_json_out *o) {", tag(t), cname(t))
	switch {
	case t.Kind == ast.KOption:
		g.line("    if (v.has) {\n        %s\n    } else {\n        jmk_write(\"null\", 4);\n    }\n}", jsonWrite(t.Elem, "v.value", "o"))
		return
	case t.Kind == ast.KList:
		g.line("    bool first = true;\n    jmk_json_put_open(o, \"[\");\n    for (int64_t i = 0; i < v->len; i++) {\n        jmk_json_put_next(o, &first);")
		g.line("        %s\n    }\n    jmk_json_put_close(o, first, \"]\");\n}", jsonWrite(t.Elem, "v->data[i]", "o"))
		return
	case t.Kind == ast.KSet:
		g.line("    bool first = true;\n    jmk_json_put_open(o, \"[\");\n    for (int64_t i = 0; i < v->used; i++) {\n        if (v->entries[i].hash == 0) continue;\n        jmk_json_put_next(o, &first);")
		g.line("        %s\n    }\n    jmk_json_put_close(o, first, \"]\");\n}", jsonWrite(t.Elem, "v->entries[i].key", "o"))
		return
	case t.Kind == ast.KMap:
		key := jsonWrite(t.Key, "v->entries[i].key", "o")
		if t.Key != ast.Str {
			key = "jmk_write(\"\\\"\", 1);\n        " + key + "\n        jmk_write(\"\\\"\", 1);"
		}
		g.line("    bool first = true;\n    jmk_json_put_open(o, \"{\");\n    for (int64_t i = 0; i < v->used; i++) {\n        if (v->entries[i].hash == 0) continue;\n        jmk_json_put_next(o, &first);")
		g.line("        %s\n        jmk_write(\": \", 2);", key)
		g.line("        %s\n    }\n    jmk_json_put_close(o, first, \"}\");\n}", jsonWrite(t.Elem, "v->entries[i].value", "o"))
		return
	}
	open, close := "{", "}"
	if t.IsTuple() {
		open, close = "[", "]"
	}
	g.line("    bool first = true;\n    jmk_json_put_open(o, \"%s\");", open)
	for _, f := range t.Struct.Fields {
		g.line("    jmk_json_put_next(o, &first);")
		if name := "\"" + f.Name.Name + "\": "; !t.IsTuple() {
			g.line("    jmk_write(%s, %d);", quote(name), len(name))
		}
		g.line("    %s", jsonWrite(f.Type.Type, "v.f_"+f.Name.Name, "o"))
	}
	g.line("    jmk_json_put_close(o, false, \"%s\");\n}", close)
}
