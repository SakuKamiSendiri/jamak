package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"jamak/internal/driver"
	"jamak/internal/format"
	"jamak/internal/toolchain"
)

// find mengumpulkan semua file .jmk di path, yang boleh berupa file atau folder.
func find(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("error: `%s` was not found", path)
	}
	if !info.IsDir() {
		if filepath.Ext(path) != ".jmk" {
			return nil, fmt.Errorf("error: `%s` is not a .jmk file", path)
		}
		return []string{path}, nil
	}
	var out []string
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != path && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() && filepath.Ext(p) == ".jmk" {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

var hasTest = regexp.MustCompile(`(?m)^func[ \t]+test_`)

// test menjalankan semua fungsi test_... Setiap tes berjalan sebagai proses sendiri, supaya yang
// berhenti di tengah jalan tidak mengganggu yang lain.
func test(args []string) (int, error) {
	if len(args) > 2 {
		return 0, fmt.Errorf("error: unexpected argument `%s`\n\n%s", args[2], usage)
	}
	files, err := find(args[0])
	if err != nil {
		return 0, err
	}
	only := ""
	if len(args) == 2 {
		only = args[1]
	}
	passed, failed, start := 0, 0, time.Now()
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("error: cannot read `%s`", path)
		}
		if !hasTest.Match(src) {
			continue
		}
		ok, bad, err := testFile(path, only)
		if err != nil { // file ini salah tulis, yang lain tetap dijalankan
			fmt.Printf("%s\n  FAIL  it could not be compiled\n%s\n", path, indent(err.Error()))
			bad++
		}
		passed, failed = passed+ok, failed+bad
	}
	if passed+failed == 0 {
		if only != "" {
			return 0, fmt.Errorf("error: no test has `%s` in its name", only)
		}
		return 0, errors.New("error: no tests were found\nhelp: write a function like `func test_add():` with `assert` inside")
	}
	fmt.Printf("\n%d passed, %d failed (%.2fs)\n", passed, failed, time.Since(start).Seconds())
	if failed > 0 {
		return 1, nil
	}
	return 0, nil
}

func testFile(path, only string) (passed, failed int, err error) {
	code, all, err := driver.LoadTest(path)
	if err != nil {
		return 0, 0, err
	}
	var names []string
	for _, name := range all {
		if strings.Contains(name, only) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return 0, 0, nil
	}
	dir, err := os.MkdirTemp("", "jmk-test-")
	if err != nil {
		return 0, 0, err
	}
	defer os.RemoveAll(dir)
	python := driver.NeedsPython(code)
	bin := toolchain.Output(filepath.Join(dir, "program"), python)
	if err := compile(path, code, bin); err != nil {
		return 0, 0, err
	}
	fmt.Println(path)
	for _, name := range names {
		start := time.Now()
		out, err := toolchain.Command(bin, python, name).CombinedOutput()
		if took := time.Since(start).Seconds(); err == nil {
			passed++
			fmt.Printf("  ok    %s (%.2fs)\n", name, took)
			continue
		} else {
			failed++
			fmt.Printf("  FAIL  %s (%.2fs)\n", name, took)
		}
		text := strings.TrimRight(string(out), "\r\n")
		if text == "" {
			text = "the program crashed (" + err.Error() + ")"
		}
		fmt.Println(indent(text))
	}
	return passed, failed, nil
}

func indent(text string) string { return "        " + strings.ReplaceAll(text, "\n", "\n        ") }

// formatFiles merapikan file di tempatnya. `-` berarti dari stdin ke stdout, untuk editor.
func formatFiles(args []string) (int, error) {
	check := args[0] == "--check"
	if check {
		args = args[1:]
	}
	if len(args) == 1 && args[0] == "-" {
		src, err := io.ReadAll(os.Stdin)
		if err != nil {
			return 0, err
		}
		out, err := format.Source("stdin", string(src))
		if err == nil {
			_, err = os.Stdout.WriteString(out)
		}
		return 0, err
	}
	if len(args) == 0 {
		return 0, fmt.Errorf("error: give a file or folder, like `jmk fmt .`\n\n%s", usage)
	}
	code := 0
	for _, arg := range args {
		files, err := find(arg)
		if err != nil {
			return 0, err
		}
		for _, path := range files {
			src, err := os.ReadFile(path)
			if err != nil {
				return 0, fmt.Errorf("error: cannot read `%s`", path)
			}
			out, err := format.Source(path, string(src))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				code = 1
				continue
			}
			if out == string(src) {
				continue
			}
			fmt.Println(path)
			if check {
				code = 1
			} else if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
				return 0, fmt.Errorf("error: cannot write `%s`", path)
			}
		}
	}
	return code, nil
}
