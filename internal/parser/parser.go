// Package parser mengubah token menjadi pohon sintaks.
package parser

import (
	"strconv"
	"strings"

	"jamak/internal/ast"
	"jamak/internal/diag"
	"jamak/internal/lexer"
)

// maxDepth mencegah kode yang bertumpuk sangat dalam menghabiskan stack.
const maxDepth = 100

type parser struct {
	toks  []lexer.Token
	i     int
	depth int
	errs  *diag.List
	// parenthesized mencatat ekspresi di dalam kurung, supaya (a < b) == c tetap boleh.
	parenthesized map[ast.Expr]bool
	hidden        int             // jumlah nama buatan parser
	consts        map[string]bool // konstanta yang sudah dibaca
}

func Parse(toks []lexer.Token, errs *diag.List) *ast.File {
	p := &parser{toks: toks, errs: errs, consts: map[string]bool{}}
	f := &ast.File{}
	if p.docstring() {
		p.advance()
		p.advance()
	}
	var free *ast.Func // kode di luar fungsi
	for p.tok().Kind != lexer.EOF {
		if p.isWord("use") && p.toks[p.i+1].Kind == lexer.Ident {
			p.usePython(f, len(f.Funcs)+len(f.Structs)+len(f.Consts) > 0 || free != nil)
			continue
		}
		if f.UsePython && p.isKeyword("import") || p.isWord("from") && p.toks[p.i+1].Kind == lexer.Ident {
			if len(f.Funcs)+len(f.Structs)+len(f.Consts) > 0 || free != nil {
				p.fail("move it to the top of the file", "imports must come first")
			}
			if list := p.pyImports(f.UsePython); list == nil {
				p.skipLine()
			} else if p.endLine(f) != nil {
				f.PyImports = append(f.PyImports, list...)
			}
			continue
		}
		if p.isKeyword("import") {
			if len(f.Funcs)+len(f.Structs)+len(f.Consts) > 0 || free != nil {
				p.fail("move it to the top of the file", "`import` must come first")
			}
			p.advance()
			t := p.tok()
			if t.Kind != lexer.Ident {
				p.fail("", "expected a module name after `import`, found %s", t.Describe())
				p.skipLine()
				continue
			}
			p.advance()
			if p.isSymbol(",") {
				p.fail("write each `import` on its own line", "only one module can be imported at a time")
				p.skipLine()
				continue
			}
			im := &ast.Import{Name: t.Text, Pos: t.Pos}
			if p.endLine(im) != nil {
				f.Imports = append(f.Imports, im)
			}
			continue
		}
		if p.isKeyword("func") || p.isKeyword("def") {
			if p.isKeyword("def") {
				p.fail("write `func` instead", "`def` is not used in Jamak")
			}
			if fn := p.function(nil); fn != nil {
				f.Funcs = append(f.Funcs, fn)
			}
			continue
		}
		if p.isKeyword("struct") {
			if st := p.structDef(); st != nil {
				f.Structs = append(f.Structs, st)
			}
			continue
		}
		t := p.tok()
		if t.Kind == lexer.Indent {
			p.fail("remove the spaces at the start of this line", "unexpected indentation")
			p.skipLine()
			continue
		}
		if t.Kind == lexer.Dedent || t.Kind == lexer.Newline {
			p.advance()
			continue
		}
		s := p.statement()
		if k := p.constant(s); k != nil {
			f.Consts = append(f.Consts, k)
			continue
		}
		if free == nil {
			none := &ast.TypeName{Name: "None", Pos: t.Pos, Len: t.Len}
			free = &ast.Func{Name: "main", Pos: t.Pos, Implicit: true,
				Result: &ast.TypeName{Name: "or", Elem: none, Or: "Error", Pos: t.Pos, Len: t.Len}}
		}
		if s != nil {
			free.Body = append(free.Body, s)
		}
	}
	if free != nil {
		f.Funcs = append(f.Funcs, free)
	}
	return f
}

// docstring menyatakan apakah ada """keterangan""" di sini, yang boleh ada di awal file, struct, dan fungsi.
func (p *parser) docstring() bool {
	t := p.tok()
	return t.Kind == lexer.String && t.Triple && p.toks[p.i+1].Kind == lexer.Newline
}

// IsConstName berlaku untuk nama yang hurufnya besar semua.
func IsConstName(s string) bool { return s != strings.ToLower(s) && s == strings.ToUpper(s) }

// constant mengenali NAMA = nilai tetap di luar fungsi.
func (p *parser) constant(s ast.Stmt) *ast.Const {
	a, ok := s.(*ast.Assign)
	if !ok {
		return nil
	}
	n, ok := a.Target.(*ast.Name)
	if !ok || !IsConstName(n.Name) || a.Op != "" || p.consts[n.Name] || !p.fixed(a.Value) {
		return nil
	}
	p.consts[n.Name] = true
	return &ast.Const{Name: n, Type: a.Type, Value: a.Value}
}

// fixed menyatakan apakah nilai ini tidak bergantung pada variabel atau fungsi buatan pengguna.
func (p *parser) fixed(e ast.Expr) bool {
	all := func(list []ast.Expr) bool {
		for _, x := range list {
			if !p.fixed(x) {
				return false
			}
		}
		return true
	}
	switch e := e.(type) {
	case *ast.IntLit, *ast.FloatLit, *ast.StringLit, *ast.BoolLit, *ast.NoneLit, *ast.ImagLit:
		return true
	case *ast.Name:
		return p.consts[e.Name]
	case *ast.Unary:
		return p.fixed(e.X)
	case *ast.Binary:
		return p.fixed(e.X) && p.fixed(e.Y)
	case *ast.Tuple:
		return all(e.Elems)
	case *ast.ListLit:
		return all(e.Elems)
	case *ast.SetLit:
		return all(e.Elems)
	case *ast.MapLit:
		return all(e.Keys) && all(e.Values)
	case *ast.Field: // math.pi, atau konstanta dari file lain
		n, ok := e.X.(*ast.Name)
		return ok && (IsConstName(e.Name) || n.Name == "math")
	case *ast.Call: // uint8(5), complex(1, 2)
		switch e.Func {
		case "int", "float", "str", "rune", "complex", "float32", "int8", "int16", "int32", "uint8", "uint16", "uint32", "uint64":
			return e.Names == nil && all(e.Args)
		}
	}
	return false
}

// dotted membaca nama seperti sklearn.linear_model.
func (p *parser) dotted() (string, lexer.Token, bool) {
	first := p.tok()
	name := ""
	for {
		t := p.tok()
		if t.Kind != lexer.Ident {
			p.fail("", "expected a name, found %s", t.Describe())
			return "", first, false
		}
		p.advance()
		name += t.Text
		if !p.isSymbol(".") {
			return name, first, true
		}
		p.advance()
		name += "."
	}
}

func (p *parser) isWord(s string) bool {
	return p.tok().Kind == lexer.Ident && p.tok().Text == s
}

func (p *parser) usePython(f *ast.File, late bool) {
	use := p.advance()
	switch {
	case !p.isWord("python"):
		p.fail("write `use python`", "only `python` can be used, found %s", p.tok().Describe())
		p.skipLine()
		return
	case f.UsePython:
		p.errs.Add(use.Pos, use.Len, "remove this line", "`use python` is written twice")
	case late:
		p.errs.Add(use.Pos, use.Len, "move it to the top of the file", "`use python` must come first")
	}
	f.UsePython = true
	p.advance()
	p.endLine(f)
	if !p.isKeyword("import") && !p.isWord("from") {
		p.errs.Add(use.Pos, use.Len, "write the Python imports below it, like `import pandas as pd`", "`use python` has no imports after it")
	}
}

// pyImports membaca import dengan bentuk yang sama seperti di Python.
func (p *parser) pyImports(allowed bool) []*ast.PyImport {
	word := p.advance()
	module, at, close := "", word, false
	if word.Text == "from" {
		var ok bool
		if module, at, ok = p.dotted(); !ok {
			return nil
		}
		if module == "python" || strings.HasPrefix(module, "python.") {
			p.errs.Add(word.Pos, word.Len, "write `use python` on its own line, then import like in Python", "`from python` is not used in Jamak")
			return nil
		}
		if !allowed {
			p.errs.Add(at.Pos, len(module), "for a Python package, add `use python` above this line", "`from` is only used for Python")
			return nil
		}
		if !p.isKeyword("import") {
			p.fail("write it like `from "+module+" import name`", "expected `import`, found %s", p.tok().Describe())
			return nil
		}
		p.advance()
		if p.isSymbol("*") {
			p.fail("write the names you need", "`import *` is not allowed, because it hides where names come from")
			return nil
		}
		if close = p.isSymbol("("); close {
			p.advance()
		}
	}
	var list []*ast.PyImport
	for {
		name, at, ok := p.dotted()
		if !ok {
			return nil
		}
		im := &ast.PyImport{Name: name, Module: name, Pos: at.Pos, Len: len(name)}
		if module != "" {
			im.Module, im.Attr = module, name
			if strings.Contains(name, ".") {
				p.errs.Add(im.Pos, im.Len, "", "expected one name, found `%s`", name)
				return nil
			}
		}
		if p.isWord("as") {
			p.advance()
			t := p.tok()
			if t.Kind != lexer.Ident {
				p.fail("", "expected a name after `as`, found %s", t.Describe())
				return nil
			}
			p.advance()
			im.Name, im.Pos, im.Len = t.Text, t.Pos, t.Len
		} else if root, _, dotted := strings.Cut(name, "."); dotted {
			im.Name, im.Root = root, true
		}
		list = append(list, im)
		if !p.isSymbol(",") {
			break
		}
		p.advance()
		if close && p.isSymbol(")") {
			break
		}
	}
	if close && !p.symbol(")", "after the names") {
		return nil
	}
	return list
}

func (p *parser) tok() lexer.Token { return p.toks[p.i] }

func (p *parser) advance() lexer.Token {
	t := p.toks[p.i]
	if t.Kind != lexer.EOF {
		p.i++
	}
	return t
}

func (p *parser) isKeyword(s string) bool {
	return p.tok().Kind == lexer.Keyword && p.tok().Text == s
}

func (p *parser) isSymbol(s string) bool {
	return p.tok().Kind == lexer.Symbol && p.tok().Text == s
}

func (p *parser) fail(help, format string, args ...any) {
	p.errs.Add(p.tok().Pos, p.tok().Len, help, format, args...)
}

func (p *parser) symbol(s, where string) bool {
	if p.isSymbol(s) {
		p.advance()
		return true
	}
	p.fail("", "expected `%s` %s, found %s", s, where, p.tok().Describe())
	return false
}

// skipLine maju ke awal baris berikutnya, melewati blok di bawahnya jika ada.
func (p *parser) skipLine() {
	for k := p.tok().Kind; k != lexer.Newline && k != lexer.EOF && k != lexer.Indent && k != lexer.Dedent; k = p.tok().Kind {
		p.advance()
	}
	if p.tok().Kind == lexer.Newline || p.tok().Kind == lexer.Dedent {
		p.advance()
	}
	if p.tok().Kind == lexer.Indent {
		p.skipBlock()
	}
}

func (p *parser) skipBlock() {
	depth := 0
	for p.tok().Kind != lexer.EOF {
		switch p.advance().Kind {
		case lexer.Indent:
			depth++
		case lexer.Dedent:
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func node(t lexer.Token) ast.Node { return ast.Node{Pos: t.Pos, Len: t.Len} }

func (p *parser) typeName() *ast.TypeName {
	n := p.simpleType()
	for n != nil && p.isKeyword("or") {
		p.advance()
		t := p.tok()
		if !p.isKeyword("None") && t.Text != "Error" {
			p.fail("", "expected `None` or `Error` after `or`, found %s", t.Describe())
			return nil
		}
		p.advance()
		n = &ast.TypeName{Name: "or", Elem: n, Or: t.Text, Pos: n.Pos, Len: n.Len}
	}
	return n
}

// typeList membaca (int, str) setelah kurung bukanya, termasuk kurung tutupnya.
func (p *parser) typeList() ([]*ast.TypeName, bool) {
	defer func() { p.depth-- }()
	if !p.deeper() {
		return nil, false
	}
	var list []*ast.TypeName
	for !p.isSymbol(")") {
		t := p.typeName()
		if t == nil {
			return nil, false
		}
		list = append(list, t)
		if !p.isSymbol(")") && !p.symbol(",", "or `)` after the type") {
			return nil, false
		}
	}
	p.advance()
	return list, true
}

func (p *parser) simpleType() *ast.TypeName {
	t := p.tok()
	if p.isSymbol("(") {
		p.advance()
		list, ok := p.typeList()
		if !ok {
			return nil
		}
		if len(list) == 0 {
			p.errs.Add(t.Pos, t.Len, "write it like `(int, str)`", "expected a type inside `()`")
			return nil
		}
		if len(list) == 1 { // hanya pengelompokan
			return list[0]
		}
		return &ast.TypeName{Name: "tuple", Items: list, Pos: t.Pos, Len: t.Len}
	}
	if p.isKeyword("func") {
		p.advance()
		if !p.symbol("(", "after `func`, like `func(int) -> int`") {
			return nil
		}
		list, ok := p.typeList()
		if !ok {
			return nil
		}
		n := &ast.TypeName{Name: "func", Items: list, Pos: t.Pos, Len: t.Len}
		if p.isSymbol("->") {
			p.advance()
			defer func() { p.depth-- }()
			if !p.deeper() {
				return nil
			}
			if n.Elem = p.typeName(); n.Elem == nil {
				return nil
			}
		}
		return n
	}
	if t.Kind != lexer.Ident && !p.isKeyword("None") {
		p.fail("", "expected a type, found %s", t.Describe())
		return nil
	}
	p.advance()
	n := &ast.TypeName{Name: t.Text, Pos: t.Pos, Len: t.Len}
	if p.isSymbol(".") {
		p.advance()
		name := p.tok()
		if name.Kind != lexer.Ident {
			p.fail("", "expected a type after `.`, found %s", name.Describe())
			return nil
		}
		p.advance()
		n.Module, n.Name, n.Len = t.Text, name.Text, t.Len+1+name.Len
	}
	if !p.isSymbol("[") {
		return n
	}
	p.advance()
	defer func() { p.depth-- }()
	if !p.deeper() {
		return nil
	}
	if n.Elem = p.typeName(); n.Elem == nil {
		return nil
	}
	if p.isSymbol(",") {
		p.advance()
		n.Key = n.Elem
		if n.Elem = p.typeName(); n.Elem == nil {
			return nil
		}
	}
	if !p.symbol("]", "after the type") {
		return nil
	}
	return n
}

func (p *parser) structDef() *ast.Struct {
	word := p.advance()
	name := p.tok()
	if name.Kind != lexer.Ident {
		p.fail("", "expected a name after `struct`, found %s", name.Describe())
		p.skipLine()
		return nil
	}
	p.advance()
	if !p.symbol(":", "after the struct name") {
		p.skipLine()
		return nil
	}
	st := &ast.Struct{Name: name.Text, Pos: name.Pos}
	sameLine := p.tok().Kind != lexer.Newline
	if !sameLine {
		p.advance()
	}
	if p.tok().Kind != lexer.Indent {
		p.errs.Add(word.Pos, word.Len, "write each field on its own line, like `name: str`", "struct `%s` has no fields", name.Text)
		if sameLine {
			p.skipLine()
		}
		return nil
	}
	p.advance()
	if p.docstring() {
		p.advance()
		p.advance()
	}
	for p.tok().Kind != lexer.Dedent && p.tok().Kind != lexer.EOF {
		t := p.tok()
		if p.isKeyword("func") || p.isKeyword("def") {
			if p.isKeyword("def") {
				p.fail("write `func` instead", "`def` is not used in Jamak")
			}
			if fn := p.function(st); fn != nil {
				st.Funcs = append(st.Funcs, fn)
			}
			continue
		}
		if t.Kind != lexer.Ident {
			p.fail("", "expected a field name, found %s", t.Describe())
			p.skipLine()
			continue
		}
		p.advance()
		if !p.symbol(":", "and a type after the field name") {
			p.skipLine()
			continue
		}
		typ := p.typeName()
		if typ == nil {
			p.skipLine()
			continue
		}
		f := ast.StructField{Name: &ast.Name{Node: node(t), Name: t.Text}, Type: typ}
		if !p.defaultValue(&f) {
			p.skipLine()
			continue
		}
		if st.Funcs != nil {
			p.errs.Add(t.Pos, t.Len, "move it above the first `func`", "fields must come before functions")
		}
		if p.endLine(st) != nil {
			st.Fields = append(st.Fields, f)
		}
	}
	if p.tok().Kind == lexer.Dedent {
		p.advance()
	}
	return st
}

// defaultValue membaca `= nilai` setelah tipe parameter atau field.
func (p *parser) defaultValue(x *ast.Param) bool {
	if !p.isSymbol("=") {
		return true
	}
	p.advance()
	x.Default = p.inner()
	return x.Default != nil
}

// function membaca `func`. owner adalah struct pemiliknya, atau nil.
func (p *parser) function(owner *ast.Struct) *ast.Func {
	p.advance()
	name := p.tok()
	if name.Kind != lexer.Ident {
		p.fail("", "expected a function name after `func`, found %s", name.Describe())
		p.skipLine()
		return nil
	}
	p.advance()
	fn := &ast.Func{Name: name.Text, Pos: name.Pos, Struct: owner}
	if !p.header(fn) {
		p.skipLine()
		return nil
	}
	body, ok := p.block("function `"+name.Text+"`", name)
	if !ok {
		return nil
	}
	fn.Body = body
	return fn
}

func (p *parser) header(fn *ast.Func) bool {
	if !p.symbol("(", "after the function name") {
		return false
	}
	for !p.isSymbol(")") {
		t := p.tok()
		if t.Kind != lexer.Ident {
			p.fail("", "expected a parameter name or `)`, found %s", t.Describe())
			return false
		}
		p.advance()
		if fn.Struct != nil && fn.Params == nil && t.Text == "self" {
			if p.isSymbol(":") {
				p.fail("write only `self`", "`self` does not need a type")
				return false
			}
			fn.Params = []ast.Param{{Name: &ast.Name{Node: node(t), Name: t.Text}}}
			if !p.isSymbol(")") && !p.symbol(",", "or `)` after `self`") {
				return false
			}
			continue
		}
		if t.Text == "self" && !p.isSymbol(":") {
			p.errs.Add(t.Pos, t.Len, "put the function inside the struct", "`self` can only be the first parameter of a function in a struct")
			return false
		}
		if !p.isSymbol(":") {
			p.errs.Add(t.Pos, t.Len, "write it like `"+t.Text+": int`", "parameter `%s` needs a type", t.Text)
			return false
		}
		p.advance()
		typ := p.typeName()
		if typ == nil {
			return false
		}
		x := ast.Param{Name: &ast.Name{Node: node(t), Name: t.Text}, Type: typ}
		if !p.defaultValue(&x) {
			return false
		}
		fn.Params = append(fn.Params, x)
		if !p.isSymbol(")") && !p.symbol(",", "or `)` after the parameter") {
			return false
		}
	}
	p.advance()
	if fn.Struct != nil && (fn.Params == nil || fn.Params[0].Type != nil) {
		p.errs.Add(fn.Pos, len(fn.Name), "write it like `func "+fn.Name+"(self):`", "a function in a struct needs `self` as its first parameter")
		fn.Params = append([]ast.Param{{Name: &ast.Name{Node: ast.Node{Pos: fn.Pos, Len: 1}, Name: "self"}}}, fn.Params...)
	}
	if p.isSymbol("->") {
		p.advance()
		if fn.Result = p.typeName(); fn.Result == nil {
			return false
		}
	}
	return p.symbol(":", "at the end of the `func` line")
}

// block membaca isi setelah ":", di baris yang sama atau menjorok di bawahnya.
func (p *parser) block(what string, at lexer.Token) ([]ast.Stmt, bool) {
	body := []ast.Stmt{}
	if p.tok().Kind != lexer.Newline {
		if k := p.tok(); k.Kind == lexer.Keyword && (k.Text == "if" || k.Text == "for" || k.Text == "while" || k.Text == "match") {
			p.fail("put it on a new line and indent it", "`%s` cannot follow `:` on the same line", k.Text)
			p.skipLine()
			return nil, false
		}
		if s := p.statement(); s != nil {
			body = append(body, s)
		}
		return body, true
	}
	p.advance()
	if p.tok().Kind != lexer.Indent {
		p.errs.Add(at.Pos, at.Len, "indent the lines below it with 4 spaces", "%s has no body", what)
		return nil, false
	}
	if p.depth >= maxDepth {
		p.fail("move part of it into a function", "blocks are nested too deeply")
		p.skipBlock()
		return nil, false
	}
	p.depth++
	p.advance()
	if strings.HasPrefix(what, "function") && p.docstring() {
		p.advance()
		p.advance()
	}
	for p.tok().Kind != lexer.Dedent && p.tok().Kind != lexer.EOF {
		if s := p.statement(); s != nil {
			body = append(body, s)
		}
	}
	if p.tok().Kind == lexer.Dedent {
		p.advance()
	}
	p.depth--
	return body, true
}

func (p *parser) statement() ast.Stmt {
	t := p.tok()
	if t.Kind == lexer.Indent {
		p.fail("remove the extra spaces", "unexpected indentation")
		p.skipBlock()
		return nil
	}
	if t.Kind == lexer.Keyword {
		switch t.Text {
		case "if":
			return p.ifStmt()
		case "while":
			return p.while()
		case "for":
			return p.forStmt()
		case "elif", "else":
			p.fail("line it up with the `if` it belongs to", "`%s` has no matching `if`", t.Text)
			p.skipLine()
			return nil
		case "assert":
			p.advance()
			a := &ast.Assert{Pos: p.tok().Pos}
			if a.Cond = p.inner(); a.Cond == nil {
				p.skipLine()
				return nil
			}
			if last := p.toks[p.i-1]; last.Pos.Line == a.Pos.Line {
				a.To = last.Pos.Col + last.Len
			}
			if p.isSymbol(",") {
				p.advance()
				if a.Msg = p.inner(); a.Msg == nil {
					p.skipLine()
					return nil
				}
			}
			return p.endLine(a)
		case "break", "continue", "return":
			p.advance()
			var s ast.Stmt = &ast.Break{Pos: t.Pos}
			if t.Text == "continue" {
				s = &ast.Continue{Pos: t.Pos}
			}
			if t.Text == "return" {
				r := &ast.Return{Pos: t.Pos}
				if p.tok().Kind != lexer.Newline {
					list := p.exprs(nil)
					if list == nil {
						p.skipLine()
						return nil
					}
					if r.Value = list[0]; len(list) > 1 {
						r.Value = &ast.Tuple{Node: *list[0].Base(), Elems: list}
					}
				}
				s = r
			}
			return p.endLine(s)
		case "func", "def":
			p.fail("move it out, to the left edge", "a function cannot be defined inside another function")
			p.skipLine()
			return nil
		case "struct":
			p.fail("move it out, to the left edge", "a struct cannot be defined inside a function")
			p.skipLine()
			return nil
		case "match":
			return p.match()
		case "case":
			p.fail("put it inside a `match` block", "`case` has no matching `match`")
			p.skipLine()
			return nil
		case "import":
			p.fail("move it to the top of the file", "`import` cannot be used inside a function")
			p.skipLine()
			return nil
		}
	}
	x := p.expr()
	if x == nil {
		p.skipLine()
		return nil
	}
	name, isName := x.(*ast.Name)
	var typ *ast.TypeName
	if isName && p.isSymbol(":") {
		p.advance()
		if typ = p.typeName(); typ == nil {
			p.skipLine()
			return nil
		}
		if !p.isSymbol("=") {
			p.fail("", "expected `=` and a value for `%s`, found %s", name.Name, p.tok().Describe())
			p.skipLine()
			return nil
		}
	}
	if typ == nil && p.isSymbol(",") {
		return p.multiAssign(x)
	}
	op := p.tok()
	if op.Kind == lexer.Symbol {
		switch op.Text {
		case "=", "+=", "-=", "*=", "/=", "//=", "%=", "**=":
			switch x.(type) {
			case *ast.Name, *ast.Field, *ast.Index:
			default:
				b := x.Base()
				p.errs.Add(b.Pos, b.Len, "", "only a variable, field or list item can be given a value")
				p.skipLine()
				return nil
			}
			p.advance()
			v := p.expr()
			if v == nil {
				p.skipLine()
				return nil
			}
			return p.endLine(&ast.Assign{Target: x, Type: typ, Op: op.Text[:len(op.Text)-1], Value: v})
		}
	}
	return p.endLine(&ast.ExprStmt{X: x})
}

// exprs membaca satu atau lebih ekspresi yang dipisahkan koma.
func (p *parser) exprs(list []ast.Expr) []ast.Expr {
	for {
		x := p.expr()
		if x == nil {
			return nil
		}
		list = append(list, x)
		if !p.isSymbol(",") {
			return list
		}
		p.advance()
	}
}

func (p *parser) multiAssign(first ast.Expr) ast.Stmt {
	p.advance()
	m := &ast.MultiAssign{Targets: p.exprs([]ast.Expr{first})}
	if m.Targets == nil || !p.symbol("=", "after the variables") {
		p.skipLine()
		return nil
	}
	for _, t := range m.Targets {
		switch t.(type) {
		case *ast.Name, *ast.Field, *ast.Index:
		default:
			p.errs.Add(t.Base().Pos, t.Base().Len, "", "only a variable, field or list item can be given a value")
			p.skipLine()
			return nil
		}
	}
	if m.Values = p.exprs(nil); m.Values == nil {
		p.skipLine()
		return nil
	}
	return p.endLine(m)
}

func (p *parser) match() ast.Stmt {
	word := p.advance()
	x := p.expr()
	if x == nil || !p.symbol(":", "at the end of the `match` line") {
		p.skipLine()
		return nil
	}
	if p.tok().Kind == lexer.Newline {
		p.advance()
	}
	if p.tok().Kind != lexer.Indent {
		p.errs.Add(word.Pos, word.Len, "write each `case` on its own line, indented", "`match` has no cases")
		if p.tok().Kind != lexer.Dedent && p.toks[p.i-1].Kind != lexer.Newline {
			p.skipLine()
		}
		return nil
	}
	if p.depth >= maxDepth {
		p.fail("move part of it into a function", "blocks are nested too deeply")
		p.skipBlock()
		return nil
	}
	p.depth++
	p.advance()
	m, good := &ast.Match{Pos: word.Pos, X: x}, true
	for p.tok().Kind != lexer.Dedent && p.tok().Kind != lexer.EOF {
		t := p.tok()
		if !p.isKeyword("case") {
			p.fail("write it like `case Ok(value):`", "expected `case`, found %s", t.Describe())
			if t.Kind == lexer.Indent {
				p.skipBlock()
			} else {
				p.skipLine()
			}
			good = false
			continue
		}
		p.advance()
		c := p.pattern()
		if c == nil || !p.symbol(":", "at the end of the `case` line") {
			p.skipLine()
			good = false
			continue
		}
		body, ok := p.block("`case`", t)
		c.Body = body
		good = good && ok
		m.Cases = append(m.Cases, c)
	}
	if p.tok().Kind == lexer.Dedent {
		p.advance()
	}
	p.depth--
	if !good {
		return nil
	}
	return m
}

func (p *parser) pattern() *ast.Case {
	t := p.tok()
	c := &ast.Case{Pos: t.Pos, Len: t.Len}
	if p.isKeyword("None") {
		p.advance()
		c.Kind = ast.CaseNone
		return c
	}
	if t.Kind != lexer.Ident {
		c.Value = p.unary(compareLevel + 1)
		switch c.Value.(type) {
		case nil:
			return nil
		case *ast.IntLit, *ast.StringLit, *ast.BoolLit:
			return c
		}
		p.errs.Add(t.Pos, t.Len, "", "a `case` can only be a number, text, `True`, `False`, `None`, `Ok` or `Error`")
		return nil
	}
	p.advance()
	if t.Text != "Ok" && t.Text != "Error" {
		c.Kind, c.Name = ast.CaseName, &ast.Name{Node: node(t), Name: t.Text}
		return c
	}
	if c.Kind = ast.CaseOk; t.Text == "Error" {
		c.Kind = ast.CaseError
	}
	if !p.isSymbol("(") {
		return c
	}
	p.advance()
	n := p.tok()
	if n.Kind != lexer.Ident {
		p.fail("write it like `"+t.Text+"(x)`", "expected a variable name, found %s", n.Describe())
		return nil
	}
	p.advance()
	c.Name = &ast.Name{Node: node(n), Name: n.Text}
	if !p.symbol(")", "after the variable") {
		return nil
	}
	return c
}

func (p *parser) endLine(s ast.Stmt) ast.Stmt {
	if p.tok().Kind == lexer.Newline {
		p.advance()
		return s
	}
	p.fail("", "expected end of line, found %s", p.tok().Describe())
	p.skipLine()
	return nil
}

func (p *parser) condition(word lexer.Token) (ast.Expr, bool) {
	c := p.expr()
	if c == nil {
		return nil, false
	}
	if p.isSymbol("=") {
		p.fail("use `==` to compare", "`=` cannot be used in a condition")
		return nil, false
	}
	return c, p.symbol(":", "at the end of the `"+word.Text+"` line")
}

func (p *parser) ifStmt() ast.Stmt {
	s, good := &ast.If{}, true
	for {
		word := p.advance()
		b := ast.Branch{}
		ok := true
		if b.Cond, ok = p.condition(word); !ok {
			p.skipLine()
		} else {
			b.Body, ok = p.block("`"+word.Text+"`", word)
		}
		good = good && ok
		s.Branches = append(s.Branches, b)
		if p.isKeyword("elif") {
			continue
		}
		if !p.isKeyword("else") {
			break
		}
		word = p.advance()
		if p.isKeyword("if") {
			p.errs.Add(word.Pos, 7, "write `elif` instead", "`else if` is not used in Jamak")
			good = false
			continue
		}
		if !p.symbol(":", "after `else`") {
			p.skipLine()
			good = false
		} else {
			s.Else, ok = p.block("`else`", word)
			good = good && ok
		}
		break
	}
	if !good {
		return nil
	}
	return s
}

func (p *parser) while() ast.Stmt {
	word := p.advance()
	c, ok := p.condition(word)
	if !ok {
		p.skipLine()
		return nil
	}
	body, ok := p.block("`while`", word)
	if !ok {
		return nil
	}
	return &ast.While{Cond: c, Body: body}
}

func (p *parser) forStmt() ast.Stmt {
	word := p.advance()
	f := p.forHeader(word, false)
	if f == nil || !p.symbol(":", "at the end of the `for` line") {
		p.skipLine()
		return nil
	}
	body, ok := p.block("`for`", word)
	if !ok {
		return nil
	}
	f.Body = append(f.Body, body...)
	return f
}

// hiddenName membuat variabel yang tidak bisa bertabrakan dengan nama buatan pengguna.
func (p *parser) hiddenName(t lexer.Token) *ast.Name {
	p.hidden++
	return &ast.Name{Node: node(t), Name: "_" + strconv.Itoa(p.hidden)}
}

// loopVars membaca x, `a, b`, dan `i, (a, b)`. Lebih dari dua variabel, atau yang di dalam kurung,
// diambil lewat variabel tersembunyi yang langsung dibagi di awal isi loop.
func (p *parser) loopVars(f *ast.For) (names []*ast.Name, ok bool) {
	for {
		t := p.tok()
		if p.isSymbol("(") {
			p.advance()
			defer func() { p.depth-- }()
			if !p.deeper() {
				return nil, false
			}
			inner, ok := p.loopVars(f)
			if !ok || !p.symbol(")", "after the variables") {
				return nil, false
			}
			if len(inner) == 1 {
				names = append(names, inner[0])
			} else {
				names = append(names, p.split(f, t, inner))
			}
		} else if t.Kind == lexer.Ident {
			p.advance()
			names = append(names, &ast.Name{Node: node(t), Name: t.Text})
		} else if names == nil {
			p.fail("", "expected a variable name after `for`, found %s", t.Describe())
			return nil, false
		} else {
			p.fail("", "expected a variable name after `,`, found %s", t.Describe())
			return nil, false
		}
		if !p.isSymbol(",") {
			return names, true
		}
		p.advance()
	}
}

// split menambahkan `a, b = _1` di awal isi loop, dan mengembalikan _1.
func (p *parser) split(f *ast.For, t lexer.Token, names []*ast.Name) *ast.Name {
	whole := p.hiddenName(t)
	m := &ast.MultiAssign{Values: []ast.Expr{&ast.Name{Node: whole.Node, Name: whole.Name}}}
	for _, n := range names {
		m.Targets = append(m.Targets, n)
	}
	f.Body = append([]ast.Stmt{m}, f.Body...) // yang luar harus lebih dulu dari yang di dalamnya
	return whole
}

// forHeader membaca for sampai sebelum titik dua. short dipakai di dalam [] dan {}, tempat `if`
// berarti syarat, bukan `a if b else c`.
func (p *parser) forHeader(word lexer.Token, short bool) *ast.For {
	f := &ast.For{Pos: word.Pos}
	t := p.tok()
	names, ok := p.loopVars(f)
	if !ok {
		return nil
	}
	if len(names) > 2 {
		names = []*ast.Name{p.split(f, t, names)}
	}
	if f.Var = names[0]; len(names) == 2 {
		f.Value = names[1]
	}
	if !p.isKeyword("in") {
		p.fail("", "expected `in` after the variable, found %s", p.tok().Describe())
		return nil
	}
	p.advance()
	var x ast.Expr
	if short {
		x = p.binary(1)
	} else {
		x = p.expr()
	}
	if x == nil {
		return nil
	}
	if call, ok := x.(*ast.Call); ok && call.Func == "range" {
		if n := len(call.Args); n < 1 || n > 3 || call.Names != nil {
			p.errs.Add(call.Pos, call.Len, "", "`range` takes 1 to 3 values")
			return nil
		}
		f.Range = call.Args
	} else {
		f.List = x
	}
	return f
}

// comp membaca `for x in data if syarat` di dalam [] atau {}. Nilainya sudah dibaca.
func (p *parser) comp(t lexer.Token, kind ast.Kind, key, value ast.Expr, end string) ast.Expr {
	c := &ast.Comp{Node: node(t), Kind: kind, Key: key, Value: value}
	var inner *[]ast.Stmt // tempat bagian berikutnya
	add := func(s ast.Stmt, body *[]ast.Stmt) {
		if inner != nil {
			*inner = append(*inner, s)
		}
		inner = body
	}
	for n := 0; ; n++ {
		if n > maxDepth {
			p.fail("use a normal `for` loop", "this has too many parts")
			return nil
		}
		if p.isKeyword("for") {
			f := p.forHeader(p.advance(), true)
			if f == nil {
				return nil
			}
			if c.Loop == nil {
				c.Loop = f
			}
			add(f, &f.Body)
			continue
		}
		if !p.isKeyword("if") {
			break
		}
		p.advance()
		cond := p.binary(1)
		if cond == nil {
			return nil
		}
		s := &ast.If{Branches: []ast.Branch{{Cond: cond}}}
		add(s, &s.Branches[0].Body)
	}
	*inner = append(*inner, &ast.Collect{Comp: c})
	if !p.symbol(end, "after the `for`") {
		return nil
	}
	return c
}

// text membaca isi f-string.
func (p *parser) text(t lexer.Token) ast.Expr {
	f := &ast.FString{Node: node(t)}
	toks, i := p.toks, p.i
	defer func() { p.toks, p.i = toks, i }()
	for _, part := range t.Parts {
		x := ast.TextPart{Text: part.Text, Spec: part.Spec, SpecPos: part.SpecPos}
		if part.Toks != nil {
			p.toks, p.i = part.Toks, 0
			if x.X = p.inner(); x.X == nil || !p.symbol("}", "after the value") {
				return nil
			}
		}
		f.Parts = append(f.Parts, x)
	}
	return f
}

// Urutan dari yang paling lemah.
var levels = map[string]int{
	"or": 1, "and": 2,
	"==": 4, "!=": 4, "<": 4, "<=": 4, ">": 4, ">=": 4, "in": 4, "not in": 4,
	"|": 5, "^": 6, "&": 7,
	"+": 8, "-": 8, "*": 9, "/": 9, "//": 9, "%": 9, "@": 9,
}

const (
	notLevel     = 3
	compareLevel = 4
)

// expr membaca nilai apa pun, termasuk lambda dan `a if b else c`.
func (p *parser) expr() ast.Expr {
	if p.isKeyword("lambda") {
		return p.lambda()
	}
	x := p.binary(1)
	if x == nil || !p.isKeyword("if") {
		return x
	}
	t := p.advance()
	c := &ast.Cond{Node: node(t), A: x}
	if c.Test = p.binary(1); c.Test == nil {
		return nil
	}
	if !p.isKeyword("else") {
		p.fail("write it like `a if ok else b`", "expected `else` after the condition, found %s", p.tok().Describe())
		return nil
	}
	p.advance()
	if c.B = p.inner(); c.B == nil {
		return nil
	}
	return c
}

func (p *parser) lambda() ast.Expr {
	l := &ast.Lambda{Node: node(p.advance())}
	for !p.isSymbol(":") {
		t := p.tok()
		if t.Kind != lexer.Ident {
			p.fail("write it like `lambda x: x + 1`", "expected a parameter name or `:`, found %s", t.Describe())
			return nil
		}
		p.advance()
		l.Params = append(l.Params, &ast.Name{Node: node(t), Name: t.Text})
		if !p.isSymbol(":") && !p.symbol(",", "or `:` after the parameter") {
			return nil
		}
	}
	p.advance()
	if l.Body = p.inner(); l.Body == nil {
		return nil
	}
	return l
}

func (p *parser) deeper() bool {
	p.depth++
	if p.depth > maxDepth*2 {
		p.fail("split it into smaller parts", "expression is nested too deeply")
		return false
	}
	return true
}

func (p *parser) binary(level int) ast.Expr {
	x := p.unary(level)
	for x != nil {
		t := p.tok()
		if t.Kind != lexer.Symbol && t.Kind != lexer.Keyword {
			break
		}
		if p.isKeyword("not") && p.toks[p.i+1].Kind == lexer.Keyword && p.toks[p.i+1].Text == "in" {
			t.Text, t.Len = "not in", 6
		}
		l := levels[t.Text]
		if l == 0 || l < level {
			break
		}
		if b, ok := x.(*ast.Binary); ok && l == compareLevel && levels[b.Op] == compareLevel && !p.parenthesized[x] {
			p.fail("write it like `a < b and b < c`", "comparisons cannot be chained")
			return nil
		}
		p.advance()
		if t.Text == "not in" {
			p.advance()
		}
		y := p.binary(l + 1)
		if y == nil {
			return nil
		}
		x = &ast.Binary{Node: node(t), Op: t.Text, X: x, Y: y}
	}
	return x
}

func (p *parser) unary(level int) ast.Expr {
	t := p.tok()
	if p.isKeyword("not") {
		if level > notLevel {
			p.fail("put it in parentheses", "`not` cannot be used here")
			return nil
		}
		p.advance()
		defer func() { p.depth-- }()
		if !p.deeper() {
			return nil
		}
		x := p.binary(notLevel)
		if x == nil {
			return nil
		}
		return &ast.Unary{Node: node(t), Op: "not", X: x}
	}
	if p.isSymbol("-") || p.isSymbol("~") {
		p.advance()
		// -2 ** 2 berarti -(2 ** 2), seperti di Python.
		if next := p.toks[min(p.i+1, len(p.toks)-1)]; t.Text == "-" && p.tok().Kind == lexer.Int && (next.Kind != lexer.Symbol || next.Text != "**") {
			return p.integer("-", t)
		}
		defer func() { p.depth-- }()
		if !p.deeper() {
			return nil
		}
		x := p.unary(compareLevel + 1)
		if x == nil {
			return nil
		}
		return &ast.Unary{Node: node(t), Op: t.Text, X: x}
	}
	x := p.postfix(p.primary())
	if x == nil || !p.isSymbol("**") {
		return x
	}
	t = p.advance() // 2 ** 3 ** 2 berarti 2 ** (3 ** 2)
	defer func() { p.depth-- }()
	if !p.deeper() {
		return nil
	}
	y := p.unary(compareLevel + 1)
	if y == nil {
		return nil
	}
	return &ast.Binary{Node: node(t), Op: "**", X: x, Y: y}
}

// postfix membaca .nama, .nama(...), dan [indeks] di belakang nilai.
func (p *parser) postfix(x ast.Expr) ast.Expr {
	for x != nil {
		switch {
		case p.isSymbol("?"):
			x = &ast.Try{Node: node(p.advance()), X: x}
		case p.isSymbol("."):
			p.advance()
			t := p.tok()
			if t.Kind != lexer.Ident {
				p.fail("", "expected a name after `.`, found %s", t.Describe())
				return nil
			}
			p.advance()
			if !p.isSymbol("(") {
				x = &ast.Field{Node: node(t), X: x, Name: t.Text}
				continue
			}
			c := &ast.Call{}
			if !p.args(c) {
				return nil
			}
			x = &ast.Method{Node: node(t), X: x, Name: t.Text, Args: c.Args, Names: c.Names}
		case p.isSymbol("("): // hasil sebuah panggilan dipanggil lagi, seperti f(a)(b)
			c := &ast.Call{Node: node(p.tok()), Py: x}
			if !p.args(c) {
				return nil
			}
			x = c
		case p.isSymbol("["):
			t := p.advance()
			var parts []ast.Expr
			for {
				e := p.indexPart()
				if e == nil {
					return nil
				}
				parts = append(parts, e)
				if !p.isSymbol(",") {
					break
				}
				p.advance()
			}
			if !p.symbol("]", "after the index") {
				return nil
			}
			index := &ast.Index{Node: node(t), X: x, I: parts[0]}
			if len(parts) == 2 {
				index.J = parts[1]
			} else if len(parts) > 2 {
				index.I = &ast.Tuple{Node: node(t), Elems: parts}
			}
			x = index
		default:
			return x
		}
	}
	return nil
}

// indexPart membaca satu indeks atau potongan seperti 1:3, :5, dan ::2.
func (p *parser) indexPart() ast.Expr {
	t := p.tok()
	var parts [3]ast.Expr
	n := 0
	for {
		if !p.isSymbol(":") && !p.isSymbol("]") && !p.isSymbol(",") || p.isSymbol("]") && n == 0 {
			if parts[n] = p.inner(); parts[n] == nil {
				return nil
			}
		}
		if !p.isSymbol(":") || n == 2 {
			break
		}
		p.advance()
		n++
	}
	if n == 0 {
		if parts[0] == nil {
			p.fail("", "expected a value, found %s", p.tok().Describe())
		}
		return parts[0]
	}
	return &ast.Slice{Node: node(t), From: parts[0], To: parts[1], Step: parts[2]}
}

// inner membaca ekspresi di dalam kurung sambil menjaga batas kedalaman.
func (p *parser) inner() ast.Expr {
	defer func() { p.depth-- }()
	if !p.deeper() {
		return nil
	}
	return p.expr()
}

// args membaca (a, b) atau (x=a, y=b).
func (p *parser) args(c *ast.Call) bool {
	p.advance()
	for !p.isSymbol(")") {
		t := p.tok()
		if next := p.toks[min(p.i+1, len(p.toks)-1)]; t.Kind == lexer.Ident && next.Kind == lexer.Symbol && next.Text == "=" {
			p.advance()
			p.advance()
			for len(c.Names) < len(c.Args) {
				c.Names = append(c.Names, nil)
			}
			c.Names = append(c.Names, &ast.Name{Node: node(t), Name: t.Text})
		}
		a := p.inner()
		if a == nil {
			return false
		}
		c.Args = append(c.Args, a)
		if c.Names != nil && len(c.Names) != len(c.Args) {
			p.errs.Add(t.Pos, t.Len, "", "named values must come last")
			return false
		}
		if !p.isSymbol(")") && !p.symbol(",", "or `)` in the call") {
			return false
		}
	}
	p.advance()
	return true
}

func (p *parser) integer(sign string, first lexer.Token) ast.Expr {
	t := p.advance()
	n := node(first)
	if sign != "" && first.Pos.Line == t.Pos.Line {
		n.Len = t.Pos.Col + t.Len - first.Pos.Col
	}
	v, err := strconv.ParseInt(sign+t.Text, 10, 64)
	if err == nil {
		return &ast.IntLit{Node: n, Value: v}
	}
	if u, err := strconv.ParseUint(t.Text, 10, 64); err == nil && sign == "" {
		return &ast.IntLit{Node: n, Value: int64(u), Huge: true}
	}
	p.errs.Add(n.Pos, n.Len, "", "this number does not fit in `int` (64-bit)")
	return &ast.IntLit{Node: n}
}

// braces membaca {"a": 1}, {1, 2}, dan {}.
func (p *parser) braces() ast.Expr {
	t := p.advance()
	m := &ast.MapLit{Node: node(t)}
	set := &ast.SetLit{Node: node(t)}
	for !p.isSymbol("}") {
		k := p.inner()
		if k == nil {
			return nil
		}
		if first := set.Elems == nil && m.Keys == nil; first && p.isKeyword("for") {
			return p.comp(t, ast.KSet, nil, k, "}")
		}
		if set.Elems == nil && (m.Keys != nil || p.isSymbol(":")) {
			if !p.symbol(":", "and a value after the key") {
				return nil
			}
			v := p.inner()
			if v == nil {
				return nil
			}
			if m.Keys == nil && p.isKeyword("for") {
				return p.comp(t, ast.KMap, k, v, "}")
			}
			m.Keys, m.Values = append(m.Keys, k), append(m.Values, v)
		} else {
			set.Elems = append(set.Elems, k)
		}
		if !p.isSymbol("}") && !p.symbol(",", "or `}`") {
			return nil
		}
	}
	p.advance()
	if set.Elems != nil {
		return set
	}
	return m
}

func (p *parser) primary() ast.Expr {
	t := p.tok()
	switch t.Kind {
	case lexer.String:
		p.advance()
		return &ast.StringLit{Node: node(t), Value: t.Text}
	case lexer.FString:
		p.advance()
		return p.text(t)
	case lexer.Int:
		return p.integer("", t)
	case lexer.Float, lexer.Imag:
		p.advance()
		v, err := strconv.ParseFloat(t.Text, 64)
		if err != nil {
			p.errs.Add(t.Pos, t.Len, "", "this number does not fit in `float` (64-bit)")
		}
		if t.Kind == lexer.Imag {
			return &ast.ImagLit{Node: node(t), Value: v}
		}
		return &ast.FloatLit{Node: node(t), Value: v}
	case lexer.Keyword:
		if t.Text == "None" {
			p.advance()
			return &ast.NoneLit{Node: node(t)}
		}
		if t.Text == "True" || t.Text == "False" {
			p.advance()
			return &ast.BoolLit{Node: node(t), Value: t.Text == "True"}
		}
	case lexer.Symbol:
		if t.Text == "{" {
			return p.braces()
		}
		if t.Text == "[" {
			p.advance()
			l := &ast.ListLit{Node: node(t)}
			for !p.isSymbol("]") {
				e := p.inner()
				if e == nil {
					return nil
				}
				if l.Elems == nil && p.isKeyword("for") {
					return p.comp(t, ast.KList, nil, e, "]")
				}
				l.Elems = append(l.Elems, e)
				if !p.isSymbol("]") && !p.symbol(",", "or `]` in the list") {
					return nil
				}
			}
			p.advance()
			return l
		}
		if t.Text == "(" {
			p.advance()
			defer func() { p.depth-- }()
			if !p.deeper() {
				return nil
			}
			x := p.expr()
			if x != nil && p.isSymbol(",") {
				tuple := &ast.Tuple{Node: node(t), Elems: []ast.Expr{x}}
				for p.isSymbol(",") {
					p.advance()
					if p.isSymbol(")") {
						break
					}
					if x = p.expr(); x == nil {
						return nil
					}
					tuple.Elems = append(tuple.Elems, x)
				}
				x = tuple
			}
			if x == nil || !p.symbol(")", "to close the parentheses") {
				return nil
			}
			if p.parenthesized == nil {
				p.parenthesized = map[ast.Expr]bool{}
			}
			p.parenthesized[x] = true
			return x
		}
	case lexer.Ident:
		p.advance()
		if !p.isSymbol("(") {
			return &ast.Name{Node: node(t), Name: t.Text}
		}
		c := &ast.Call{Node: node(t), Func: t.Text}
		if !p.args(c) {
			return nil
		}
		return c
	}
	p.fail("", "expected a value, found %s", t.Describe())
	return nil
}
