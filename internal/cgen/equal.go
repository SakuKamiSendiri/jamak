package cgen

import (
	"fmt"
	"strings"

	"jamak/internal/ast"
)

// equal adalah nama makro atau fungsi C yang membandingkan dua nilai, atau "" jika tidak ada.
func (g *gen) equal(t *ast.Type) string {
	if g.eq[t] {
		return "eq_" + tag(t)
	}
	if t == ast.Complex {
		return "JMK_SAME"
	}
	return equal(t)
}

// equalities menulis fungsi pembanding untuk list, map, set, tuple, struct, dan `or None`.
func (g *gen) equalities(p *ast.Program) {
	for _, t := range p.EqTypes {
		n := tag(t)
		g.line("static bool eq_%s(%s a, %s b) {", n, cname(t), cname(t))
		switch t.Kind {
		case ast.KOption:
			g.line("    return a.has == b.has && (!a.has || %s(a.value, b.value));", g.equal(t.Elem))
		case ast.KList:
			g.line("    if (a->len != b->len) return false;\n    for (int64_t i = 0; i < a->len; i++) {")
			g.line("        if (!%s(a->data[i], b->data[i])) return false;\n    }\n    return true;", g.equal(t.Elem))
		case ast.KSet, ast.KMap:
			g.line("    if (a->len != b->len) return false;\n    for (int64_t i = 0; i < a->used; i++) {\n        if (a->entries[i].hash == 0) continue;")
			g.line("        if (!%s_contains(b, a->entries[i].key)) return false;", n)
			if t.Kind == ast.KMap {
				g.line("        if (!%s(a->entries[i].value, *%s_at(b, a->entries[i].key, 0))) return false;", g.equal(t.Elem), n)
			}
			g.line("    }\n    return true;")
		case ast.KStruct:
			var parts []string
			for _, f := range t.Struct.Fields {
				parts = append(parts, fmt.Sprintf("%s(a.f_%s, b.f_%s)", g.equal(f.Type.Type), f.Name.Name, f.Name.Name))
			}
			g.line("    return %s;", strings.Join(parts, " && "))
		}
		g.line("}")
	}
}

func (g *gen) assert(s *ast.Assert) {
	g.line("{")
	g.indent++
	if s.X != nil {
		s.Left.Code = g.temp(s.X.Base().Type, "%s", g.expr(s.X))
		s.Right.Code = g.temp(s.Y.Base().Type, "%s", g.expr(s.Y))
	}
	g.line("if (__builtin_expect(!(%s), 0)) {", g.cond(s.Cond))
	g.indent++
	write := func(text string) { g.line("jmk_write(%s, %d);", quote(text), len(text)) }
	msg := ""
	if s.Msg != nil {
		msg = g.temp(ast.Str, "%s", g.expr(s.Msg))
	}
	g.line("size_t from = jmk_capture();")
	write("assert failed: " + g.source(s))
	if msg != "" {
		write("\n    ")
		g.line("jmk_print_str(%s);", msg)
	}
	if s.X != nil {
		write("\n    left is  ")
		g.line("%s", item(s.X.Base().Type, s.Left.Code))
		write("\n    right is ")
		g.line("%s", item(s.Y.Base().Type, s.Right.Code))
	}
	g.line("jmk_panic_str(%d, jmk_captured(from));", g.at(s.Pos))
	g.indent--
	g.line("}")
	g.indent--
	g.line("}")
}

// source adalah tulisan asli kondisi sebuah assert.
func (g *gen) source(s *ast.Assert) string {
	line := []rune(strings.Split(g.files[g.file].Src, "\n")[s.Pos.Line-1])
	to := len(line)
	if s.To > 0 {
		to = min(to, s.To-1)
	}
	return strings.TrimRight(string(line[min(s.Pos.Col-1, to):to]), " \t\r")
}

// runTest menjalankan satu tes, yang namanya diberikan sebagai nilai pertama.
func (g *gen) runTest(tests []*ast.Func) {
	g.line("    L_str *args = jmk_args();\n    if (args->len < 2) return (R_None){.ok = true};\n    jmk_str name = args->data[1];")
	for _, t := range tests {
		g.line("    if (JMK_SAME_STR(name, ((jmk_str){%s, %d}))) {", quote(t.Name), len(t.Name))
		if t.Result == nil {
			g.line("        %s();", t.Tag)
		} else {
			g.line("        return %s();", t.Tag)
		}
		g.line("    }")
	}
}
