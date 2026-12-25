package cgen

import (
	"fmt"

	"jamak/internal/ast"
)

// parallel menulis parallel.map(f, items). Setiap pasangan tipe mendapat satu fungsi C yang
// menghitung item ke-i, lalu jmk_run membaginya ke semua inti.
func (g *gen) parallel(m *ast.Method) string {
	ft, items, out := m.Args[0].Base().Type, m.Args[1].Base().Type, m.Type
	may := ft.Elem.Kind == ast.KResult // fungsinya bisa memberi Error
	item := ft.Elem
	if may {
		item, out = item.Elem, out.Elem
	}
	nothing := item == ast.None // None or Error: tidak ada hasil yang disimpan
	name := "par_" + ft.Tag
	if !g.once[name] {
		g.once[name] = true
		code := fmt.Sprintf("typedef struct { %s f; %s items; ", cname(ft), cname(items))
		if !nothing {
			code += fmt.Sprintf("%s *out; ", cname(item))
		}
		code += fmt.Sprintf("jmk_error *errors; } %s_job;\nstatic bool %s(void *ctx, int64_t i) {\n    %s_job *j = ctx;\n", name, name, name)
		call := "j->f.call(j->f.env, j->items->data[i])"
		switch {
		case !may:
			code += "    j->out[i] = " + call + ";\n    return true;\n"
		default:
			code += fmt.Sprintf("    %s r = %s;\n", cname(ft.Elem), call)
			if !nothing {
				code += "    if (r.ok) j->out[i] = r.value;\n"
			}
			code += "    if (!r.ok) j->errors[i] = r.error;\n    return r.ok;\n"
		}
		g.extra.WriteString(code + "}\n")
	}
	list := g.temp(items, "%s", g.expr(m.Args[1]))
	f := g.temp(ft, "%s", g.expr(m.Args[0]))
	g.temps++
	job := fmt.Sprintf("t%d", g.temps)
	g.line("%s_job %s = {.f = %s, .items = %s};", name, job, f, list)
	result := ""
	if !nothing {
		result = g.temp(out, "%s_new(%s->len)", tag(out), list)
		g.line("%s.out = %s->data;", job, result)
	}
	if !may {
		g.line("jmk_run(%s->len, %s, &%s, true);", list, name, job)
		return result
	}
	g.line("%s.errors = jmk_alloc((size_t)(%s->len + 1) * sizeof(jmk_error), true);", job, list)
	bad := g.temp(ast.Int, "jmk_run(%s->len, %s, &%s, true)", list, name, job)
	g.temps++
	r := fmt.Sprintf("t%d", g.temps)
	g.line("%s %s = {.ok = %s < 0};", cname(m.Type), r, bad)
	if !nothing {
		g.line("if (%s.ok) %s.value = %s;", r, r, result)
	}
	g.line("if (!%s.ok) %s.error = %s.errors[%s];", r, r, job, bad)
	return r
}
