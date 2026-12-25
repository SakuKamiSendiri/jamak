// Package driver menyatukan semua tahap compiler.
package driver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"jamak/internal/ast"
	"jamak/internal/cgen"
	"jamak/internal/check"
	"jamak/internal/diag"
	"jamak/internal/lexer"
	"jamak/internal/parser"
)

// maxFiles dibatasi oleh cara nomor baris disimpan, lihat jmk_panic.
const maxFiles = 500

// ProgramModule adalah nama modul untuk program yang memakai Python, lihat toolchain.Script.
const ProgramModule = "jamak_program"

type loader struct {
	prog  *ast.Program
	files map[string]*ast.File // nil selama isinya masih dibaca
	// read membaca file yang di-import. Hasil false berarti file tidak ada.
	read func(path string) (string, bool)
}

// Load membaca file beserta semua yang di-import, lalu mengembalikan kode C
// atau pesan error yang siap ditampilkan.
func Load(path string) (string, error) { return load(path, "", nil) }

// LoadPython sama dengan Load, tetapi menghasilkan modul Python dengan nama itu.
func LoadPython(path, module string) (string, error) { return load(path, module, nil) }

// LoadTest membuat program yang menjalankan satu fungsi test_..., menurut nama yang diberikan
// sebagai nilai pertama. Kode lain di luar fungsi tidak dijalankan. names berisi semua tesnya.
func LoadTest(path string) (code string, names []string, err error) {
	code, err = load(path, "", func(f *ast.File) {
		for _, fn := range f.Funcs {
			if strings.HasPrefix(fn.Name, "test_") {
				names = append(names, fn.Name)
			}
		}
	})
	return code, names, err
}

func load(path, module string, test func(*ast.File)) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("error: file `%s` was not found", path)
	}
	if err != nil {
		return "", fmt.Errorf("error: cannot read `%s`", path)
	}
	return translate(path, string(data), module, test, func(path string) (string, bool) {
		data, err := os.ReadFile(path)
		return string(data), err == nil
	})
}

// Translate menerjemahkan satu file. Hanya modul standar yang bisa di-import.
func Translate(path, src string) (string, error) {
	return translate(path, src, "", nil, func(string) (string, bool) { return "", false })
}

// NeedsPython menyatakan apakah kode C hasil Load harus dijalankan lewat Python.
func NeedsPython(code string) bool { return strings.HasPrefix(code, cgen.InteropMark) }

func translate(path, src, module string, test func(*ast.File), read func(string) (string, bool)) (string, error) {
	l := &loader{prog: &ast.Program{Library: module != ""}, files: map[string]*ast.File{}, read: read}
	if err := l.add(filepath.Clean(path), src); err != nil {
		return "", err
	}
	if err := l.errors(); err != nil {
		return "", err
	}
	if test != nil {
		f := l.prog.Files[len(l.prog.Files)-1]
		test(f)
		testMain(f)
	}
	check.Check(l.prog)
	if err := l.errors(); err != nil {
		return "", err
	}
	if module == "" && len(l.prog.PyImports) > 0 {
		return cgen.GeneratePython(l.prog, ProgramModule), nil
	}
	if module == "" {
		return cgen.Generate(l.prog), nil
	}
	cgen.CheckPython(l.prog)
	if err := l.errors(); err != nil {
		return "", err
	}
	return cgen.GeneratePython(l.prog, module), nil
}

// testMain mengganti main dengan main yang menjalankan tes. main yang asli tetap diperiksa.
func testMain(f *ast.File) {
	main := &ast.Func{Name: "main", Pos: diag.Pos{Line: 1, Col: 1}}
	none := &ast.TypeName{Name: "None"}
	main.Result = &ast.TypeName{Name: "or", Elem: none, Or: "Error"}
	for _, fn := range f.Funcs {
		if fn.Name == "main" {
			fn.Name = "_program"
		}
		if strings.HasPrefix(fn.Name, "test_") {
			main.Tests = append(main.Tests, fn)
		}
	}
	f.Funcs = append(f.Funcs, main)
}

func (l *loader) errors() error {
	var out []string
	for _, f := range l.prog.Files {
		if f.Errs.Any() {
			out = append(out, strings.TrimRight(f.Errs.Format(f.Path, f.Src), "\n"))
		}
	}
	if out == nil {
		return nil
	}
	return errors.New(strings.Join(out, "\n\n"))
}

// add membaca satu file. Semua yang di-import masuk ke Program lebih dulu.
func (l *loader) add(path, src string) error {
	if !utf8.ValidString(src) {
		return fmt.Errorf("%s: error: file is not valid UTF-8", path)
	}
	src = strings.TrimPrefix(src, "\uFEFF")
	errs := &diag.List{}
	f := parser.Parse(lexer.Lex(src, errs), errs)
	f.Path, f.Src, f.Errs = path, src, errs
	l.files[path] = nil
	for _, im := range f.Imports {
		target := filepath.Join(filepath.Dir(path), im.Name+".jmk")
		if check.Std(im.Name) != nil {
			if _, exists := l.read(target); exists {
				errs.Add(im.Pos, len(im.Name), "rename your file", "`%s.jmk` has the same name as a standard module", im.Name)
			}
			continue
		}
		known, seen := l.files[target]
		if !seen {
			text, ok := l.read(target)
			if !ok {
				errs.Add(im.Pos, len(im.Name), "it should be a file named `"+im.Name+".jmk` in the same folder. For a Python package, add `use python` above this line", "module `%s` was not found", im.Name)
				continue
			}
			if len(l.files) >= maxFiles {
				return fmt.Errorf("error: a program cannot have more than %d files", maxFiles)
			}
			if err := l.add(target, text); err != nil {
				return err
			}
			known = l.files[target]
		}
		if known == nil {
			errs.Add(im.Pos, len(im.Name), "move the shared part into a third file", "`%s` and this file import each other", im.Name)
			continue
		}
		im.File = known
	}
	l.files[path] = f
	l.prog.Files = append(l.prog.Files, f)
	return nil
}
