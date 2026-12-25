package check

import "jamak/internal/ast"

// comparable menyatakan apakah dua nilai bertipe ini bisa dibandingkan dengan ==.
// List, map, set, tuple, dan struct dibandingkan isinya.
func (c *checker) comparable(t *ast.Type) bool {
	if t.IsNumber() || t == ast.Bool || t == ast.Str || t == ast.Rune {
		return true
	}
	for _, x := range c.prog.EqTypes {
		if x == t {
			return true
		}
	}
	size := len(c.prog.EqTypes)
	ok := false
	switch t.Kind {
	case ast.KList, ast.KSet, ast.KMap, ast.KOption:
		c.prog.EqTypes = append(c.prog.EqTypes, t)
		ok = c.comparable(t.Elem)
	case ast.KStruct:
		c.prog.EqTypes = append(c.prog.EqTypes, t)
		ok = true
		for _, f := range t.Struct.Fields {
			ok = ok && c.comparable(f.Type.Type)
		}
	}
	if !ok {
		c.prog.EqTypes = c.prog.EqTypes[:size]
	}
	return ok
}

// equality memeriksa x == y jika salah satunya boleh None, atau y ditulis langsung seperti [1, 2].
// Hasilnya nil jika bukan bentuk itu. e.X sudah diperiksa.
func (c *checker) equality(e *ast.Binary) *ast.Type {
	x := e.X.Base().Type
	same := func(t *ast.Type) *ast.Type {
		if !c.comparable(t) {
			c.at(e, "", "`%s` values cannot be compared with `%s`", t, e.Op)
		}
		return ast.Bool
	}
	if x.Kind == ast.KOption {
		e.Y = c.want(e.Y, x, "the left side is `"+x.Name+"`")
		return same(x)
	}
	literal := false
	switch y := e.Y.(type) {
	case *ast.ListLit:
		literal = x.Kind == ast.KList
	case *ast.MapLit:
		literal = x.Kind == ast.KMap || x.Kind == ast.KSet && y.Keys == nil
	case *ast.SetLit:
		literal = x.Kind == ast.KSet
	case *ast.Comp:
		literal = x.Kind == y.Kind
	case *ast.Tuple:
		literal = x.IsTuple() && len(y.Elems) == len(x.Struct.Fields)
	}
	if literal {
		e.Y = c.want(e.Y, x, "the left side is `"+x.Name+"`")
		return same(x)
	}
	return nil
}

func (c *checker) assert(s *ast.Assert) {
	if t, ok := s.Cond.(*ast.Tuple); ok && len(t.Elems) == 2 { // assert (x, "pesan") selalu benar di Python
		c.at(t, "remove the parentheses, like `assert x, \"message\"`", "`assert` needs a condition, but this is a tuple")
		return
	}
	c.condition(s.Cond)
	if s.Msg != nil {
		s.Msg = c.want(s.Msg, ast.Str, "the message must be `str`")
	}
	b, ok := s.Cond.(*ast.Binary)
	if !ok || b.Type != ast.Bool || b.Op == "and" || b.Op == "or" {
		return
	}
	shown := func(e ast.Expr) bool {
		t := e.Base().Type
		return t != nil && t != ast.Py && t != ast.NoneValue && t != ast.Invalid
	}
	if !shown(b.X) || !shown(b.Y) {
		return
	}
	s.X, s.Y = b.X, b.Y
	s.Left, s.Right = &ast.Current{Node: *b.X.Base()}, &ast.Current{Node: *b.Y.Base()}
	b.X, b.Y = s.Left, s.Right
}

// tests memeriksa bentuk fungsi test_... sebelum dijalankan `jmk test`.
func (c *checker) tests(f *ast.File) {
	for _, fn := range f.Funcs {
		for _, t := range fn.Tests {
			if len(t.Params) > 0 {
				c.at(t.Params[0].Name, "remove it", "a test cannot have parameters")
			}
			if t.Result != nil && t.Result.Type != ast.Invalid && (t.Result.Type.Kind != ast.KResult || t.Result.Type.Elem != ast.None) {
				c.errs.Add(t.Result.Pos, t.Result.Len, "use `assert` inside the test instead", "a test cannot return `%s`", t.Result.Type)
			}
		}
	}
}
