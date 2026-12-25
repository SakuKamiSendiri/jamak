package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jamak/internal/ast"
	"jamak/internal/check"
	"jamak/internal/diag"
)

// Report adalah hasil pemeriksaan untuk editor, ditulis sebagai JSON oleh `jmk check --json`.
type Report struct {
	Errors []Problem `json:"errors"`
	Names  []Hint    `json:"names"`
}

// Problem adalah satu error. Baris dan kolom dimulai dari 1, dihitung per karakter.
type Problem struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Len     int    `json:"len"`
	Message string `json:"message"`
	Help    string `json:"help"`
}

// Hint adalah keterangan yang muncul saat kursor berada di atas sebuah nama.
type Hint struct {
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Len  int    `json:"len"`
	Text string `json:"text"`
}

// Inspect memeriksa src sebagai isi file path, yang mungkin belum disimpan.
func Inspect(path, src string) Report {
	path = filepath.Clean(path)
	out := Report{Errors: []Problem{}, Names: []Hint{}}
	l := &loader{prog: &ast.Program{}, files: map[string]*ast.File{}, read: func(path string) (string, bool) {
		data, err := os.ReadFile(path)
		return string(data), err == nil
	}}
	if err := l.add(path, src); err != nil {
		out.Errors = append(out.Errors, Problem{File: path, Line: 1, Col: 1, Len: 1, Message: err.Error()})
		return out
	}
	collect := func() bool {
		for _, f := range l.prog.Files {
			for _, e := range f.Errs.Shown() {
				out.Errors = append(out.Errors, Problem{f.Path, e.Pos.Line, e.Pos.Col, max(1, e.Len), e.Msg, e.Help})
			}
		}
		return len(out.Errors) > 0
	}
	if collect() {
		return out
	}
	f := l.prog.Files[len(l.prog.Files)-1]
	l.prog.Part = f.Func("main") == nil
	check.Check(l.prog)
	collect()
	out.Names = hints(f)
	return out
}

func hints(f *ast.File) []Hint {
	out, seen := []Hint{}, map[diag.Pos]bool{}
	add := func(pos diag.Pos, name, text string) {
		if pos.Line > 0 && !seen[pos] && !strings.HasPrefix(name, "_") {
			seen[pos] = true
			out = append(out, Hint{pos.Line, pos.Col, len([]rune(name)), text})
		}
	}
	value := func(pos diag.Pos, name string, t *ast.Type) {
		if t != nil && t != ast.Invalid && t != ast.NoneValue {
			add(pos, name, name+": "+t.Name)
		}
	}
	visit := func(x any) {
		switch x := x.(type) {
		case *ast.Name:
			value(x.Pos, x.Name, x.Type)
		case *ast.Field:
			value(x.Pos, x.Name, x.Type)
		case *ast.Call:
			if x.Target != nil {
				add(x.Pos, x.Func, signature(x.Target))
			}
		}
	}
	funcs := append([]*ast.Func{}, f.Funcs...)
	for _, s := range f.Structs {
		funcs = append(funcs, s.Funcs...)
	}
	for _, fn := range funcs {
		if !fn.Implicit {
			add(fn.Pos, fn.Name, signature(fn))
		}
		for _, p := range fn.Params {
			if p.Type != nil {
				value(p.Name.Pos, p.Name.Name, p.Type.Type)
			}
		}
		ast.Walk(fn.Body, visit)
	}
	for _, k := range f.Consts {
		value(k.Name.Pos, k.Name.Name, k.Name.Type)
	}
	return out
}

// signature menulis fungsi seperti di kodenya: func add(a: int, b: int) -> int.
func signature(fn *ast.Func) string {
	var params []string
	for i, p := range fn.Params {
		text := p.Name.Name
		if p.Type != nil && p.Type.Type != nil && (i > 0 || fn.Struct == nil) {
			text += ": " + p.Type.Type.Name
		}
		if p.Default != nil {
			text += " = ..."
		}
		params = append(params, text)
	}
	owner, result := "", ""
	if fn.Struct != nil {
		owner = fn.Struct.Name + "."
	}
	if fn.Result != nil && fn.Result.Type != nil {
		result = " -> " + fn.Result.Type.Name
	}
	return fmt.Sprintf("func %s%s(%s)%s", owner, fn.Name, strings.Join(params, ", "), result)
}
