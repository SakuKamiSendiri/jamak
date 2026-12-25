package cgen

import "jamak/internal/ast"

// owners mencari variabel objek Python yang nilainya tidak pernah dibagikan: setiap isinya baru
// dibuat, dan setiap pemakaiannya hanya membaca. Isi variabel seperti itu boleh dilepas saat
// bloknya selesai atau saat diisi ulang. Yang lain menunggu GC.
func owners(fn *ast.Func) map[string]bool {
	w := &walker{own: map[string]bool{}, shared: map[string]bool{}}
	for _, p := range fn.Params {
		w.shared[p.Name.Name] = true
	}
	w.block(fn.Body)
	for name := range w.shared {
		delete(w.own, name)
	}
	return w.own
}

type walker struct{ own, shared map[string]bool }

// isNew menyatakan apakah ekspresi ini selalu membuat pembungkus objek baru.
func isNew(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.ToPy, *ast.Binary, *ast.Unary, *ast.FuncRef:
		return true
	case *ast.Try:
		return isNew(e.X)
	case *ast.Call:
		return e.Py != nil
	case *ast.Method:
		return e.X.Base().Type == ast.Py
	case *ast.Index:
		return e.X.Base().Type == ast.Py
	case *ast.Field:
		return e.X.Base().Type == ast.Py
	}
	return false
}

func (w *walker) assigned(target ast.Expr, value ast.Expr) {
	n, ok := target.(*ast.Name)
	if !ok || n.Type != ast.Py {
		return
	}
	w.own[n.Name] = true
	if value == nil || !isNew(value) {
		w.shared[n.Name] = true
	}
}

func (w *walker) block(body []ast.Stmt) {
	for _, s := range body {
		w.stmt(s)
	}
}

func (w *walker) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		w.read(s.X)
	case *ast.Assert:
		w.value(s.X, false)
		w.value(s.Y, false)
		w.read(s.Cond)
		w.value(s.Msg, false)
	case *ast.Collect:
		w.value(s.Comp.Key, false)
		w.value(s.Comp.Value, false)
	case *ast.Assign:
		w.assigned(s.Target, s.Value)
		if _, isName := s.Target.(*ast.Name); !isName {
			w.read(s.Target)
			w.value(s.Value, isPyPlace(s.Target))
			return
		}
		w.value(s.Value, false)
	case *ast.MultiAssign:
		w.value(s.Whole, true) // isinya dibagi ke objek-objek baru
		for i, t := range s.Targets {
			w.assigned(t, nil)
			if _, isName := t.(*ast.Name); !isName {
				w.read(t)
			}
			w.value(s.Values[i], false)
		}
	case *ast.If:
		for _, b := range s.Branches {
			w.read(b.Cond)
			w.block(b.Body)
		}
		w.block(s.Else)
	case *ast.While:
		w.read(s.Cond)
		w.block(s.Body)
	case *ast.For:
		w.value(s.Start, true)
		w.all(s.Zip, false)
		w.shared[s.Var.Name] = true
		if s.Value != nil {
			w.shared[s.Value.Name] = true
		}
		for _, e := range s.Range {
			w.read(e)
		}
		if s.List != nil {
			w.read(s.List)
		}
		w.block(s.Body)
	case *ast.Match:
		w.value(s.X, false)
		for _, c := range s.Cases {
			if c.Name != nil {
				w.shared[c.Name.Name] = true
			}
			w.block(c.Body)
		}
	case *ast.Return:
		if s.Value != nil {
			w.value(s.Value, false)
		}
	}
}

func isPyPlace(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Index:
		return e.X.Base().Type == ast.Py
	case *ast.Field:
		return e.X.Base().Type == ast.Py
	}
	return false
}

// read: nilainya hanya dibaca saat itu juga.
func (w *walker) read(e ast.Expr) { w.value(e, true) }

func (w *walker) all(list []ast.Expr, read bool) {
	for _, e := range list {
		w.value(e, read)
	}
}

// value: jika read bernilai false, nilainya mungkin disimpan di tempat lain.
func (w *walker) value(e ast.Expr, read bool) {
	switch e := e.(type) {
	case nil:
	case *ast.Name:
		if !read {
			w.shared[e.Name] = true
		}
	case *ast.ToPy: // list atau struct di dalamnya langsung disalin ke Python
		w.value(e.X, false)
	case *ast.FromPy:
		w.read(e.X)
	case *ast.ToFloat:
		w.read(e.X)
	case *ast.Wrap:
		w.value(e.X, false)
	case *ast.Try:
		w.value(e.X, false)
	case *ast.Unary:
		w.read(e.X)
	case *ast.Binary:
		w.read(e.X)
		w.read(e.Y)
	case *ast.Field:
		w.read(e.X)
	case *ast.Index:
		w.read(e.X)
		w.read(e.I)
		w.value(e.J, true)
	case *ast.Slice:
		for _, x := range []ast.Expr{e.From, e.To, e.Step} {
			w.value(x, true)
		}
	case *ast.Tuple:
		w.all(e.Elems, e.Type == ast.Py)
	case *ast.Cond:
		w.read(e.Test)
		w.value(e.A, false)
		w.value(e.B, false)
	case *ast.FuncRef:
		if e.Fn.Lambda != nil {
			w.value(e.Fn.Lambda, false)
		}
	case *ast.Lambda:
		for _, c := range e.Captures {
			w.shared[c.Name] = true
		}
	case *ast.ListLit:
		w.all(e.Elems, false)
	case *ast.SetLit:
		w.all(e.Elems, false)
	case *ast.MapLit:
		w.all(e.Keys, false)
		w.all(e.Values, false)
	case *ast.Comp:
		w.stmt(e.Loop)
	case *ast.FString:
		for _, p := range e.Parts {
			w.value(p.X, true)
		}
	case *ast.Method:
		if e.Call != nil {
			w.value(e.Call.Recv, false)
			w.value(e.Call.Fn, true)
			w.value(e.Call, false)
			return
		}
		if e.Sort != nil {
			w.value(e.Sort.Key, true)
			w.value(e.Sort.Reverse, true)
		}
		w.read(e.X)
		w.all(e.Args, e.X.Base().Type == ast.Py)
	case *ast.Call:
		w.all(e.Args, e.Py != nil || e.Target == nil && e.Type.Kind != ast.KStruct)
		w.value(e.Py, true)
		w.value(e.Fn, true)
	}
}
