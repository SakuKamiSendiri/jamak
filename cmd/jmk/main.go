// Perintah jmk: compiler bahasa Jamak.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"jamak/internal/driver"
	"jamak/internal/toolchain"
)

const usage = `Jamak compiler

usage:
  jmk run <file.jmk> [args]          compile and run
  jmk build <file.jmk> [-o output]   compile to a program
  jmk build --python <file.jmk>      compile to a Python module
  jmk check <file.jmk>               check for errors only
  jmk test [file or folder] [name]   run the functions named test_...
  jmk fmt [--check] <file or folder> format the code
`

func main() {
	if len(os.Args) == 2 && os.Args[1] == "test" {
		os.Args = append(os.Args, ".")
	}
	if len(os.Args) < 3 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	args := os.Args[2:]
	if os.Args[1] == "build" && args[0] == "--python" {
		if err := pythonModule(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if os.Args[1] == "check" && args[0] == "--json" {
		if err := inspect(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if tool := map[string]func([]string) (int, error){"test": test, "fmt": formatFiles}[os.Args[1]]; tool != nil {
		code, err := tool(args)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(code)
	}
	code, err := command(os.Args[1], args[0], args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func command(name, path string, rest []string) (int, error) {
	if name != "run" && name != "build" && name != "check" {
		return 0, fmt.Errorf("error: unknown command `%s`\n\n%s", name, usage)
	}
	if filepath.Ext(path) != ".jmk" {
		return 0, fmt.Errorf("error: `%s` is not a .jmk file", path)
	}
	out := strings.TrimSuffix(filepath.Base(path), ".jmk")
	if name == "build" && len(rest) == 2 && rest[0] == "-o" {
		out = rest[1]
	} else if name != "run" && len(rest) > 0 {
		return 0, fmt.Errorf("error: unexpected argument `%s`\n\n%s", rest[0], usage)
	}
	code, err := driver.Load(path)
	if err != nil || name == "check" {
		return 0, err
	}
	python := driver.NeedsPython(code)
	if name == "build" {
		return 0, compile(path, code, toolchain.Output(out, python))
	}
	dir, err := os.MkdirTemp("", "jmk-run-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	bin := toolchain.Output(filepath.Join(dir, "program"), python)
	if err := compile(path, code, bin); err != nil {
		return 0, err
	}
	cmd := toolchain.Command(bin, python, rest...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code < 0 || uint32(code) >= 0xC0000000 { // sinyal di Linux, exception di Windows
			fmt.Fprintf(os.Stderr, "error: the program crashed (%s)\n", exit)
			return 1, nil
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

// compile membuat program dari kode C hasil driver.
func compile(path, code, out string) error {
	opt := toolchain.Options{Sanitize: os.Getenv("JMK_SANITIZE") == "1"}
	if !driver.NeedsPython(code) {
		return toolchain.Compile(code, out, opt)
	}
	// Modul Python milik pengguna di folder yang sama juga bisa di-import.
	folder, _ := filepath.Abs(filepath.Dir(path))
	list := string(os.PathListSeparator)
	if old := os.Getenv("PYTHONPATH"); !strings.HasPrefix(old+list, folder+list) {
		os.Setenv("PYTHONPATH", strings.TrimSuffix(folder+list+old, list))
	}
	return toolchain.Script(code, driver.ProgramModule, out, opt)
}

// inspect dipakai editor: isi file dibaca dari stdin, supaya yang belum disimpan ikut diperiksa.
func inspect(args []string) error {
	if len(args) != 1 {
		return errors.New("error: write it like `jmk check --json file.jmk`, with the code on stdin")
	}
	src, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	out := json.NewEncoder(os.Stdout)
	out.SetEscapeHTML(false)
	return out.Encode(driver.Inspect(args[0], string(src)))
}

func pythonModule(args []string) error {
	if len(args) != 1 || filepath.Ext(args[0]) != ".jmk" {
		return fmt.Errorf("error: give one .jmk file\n\n%s", usage)
	}
	name := strings.TrimSuffix(filepath.Base(args[0]), ".jmk")
	for i, c := range name {
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return fmt.Errorf("error: `%s` cannot be the name of a Python module\nhelp: use the letters a-z, digits and `_` in the file name", name)
		}
	}
	code, err := driver.LoadPython(args[0], name)
	if err != nil {
		return err
	}
	include, suffix, err := toolchain.PythonInfo()
	if err != nil {
		return err
	}
	out := name + suffix
	if err := toolchain.Compile(code, out, toolchain.Options{Python: include, Stress: os.Getenv("JMK_STRESS") == "1"}); err != nil {
		return err
	}
	fmt.Println("created", out)
	return nil
}
