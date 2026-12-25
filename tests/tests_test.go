package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"jamak/internal/driver"
	"jamak/internal/format"
	"jamak/internal/toolchain"
)

var modes = map[string]toolchain.Options{
	"normal":   {},
	"stress":   {Stress: true},
	"sanitize": {Sanitize: true, Stress: true},
}

const windows = runtime.GOOS == "windows"

func init() {
	os.Setenv("JMK_THREADS", "4") // supaya pembagian kerja ikut diuji di komputer kecil
	if windows {                  // pemeriksa ini tidak ada di Windows
		delete(modes, "sanitize")
	}
}

// slashes membuat path di pesan error sama di semua sistem.
func slashes(s string) string {
	if windows {
		return strings.ReplaceAll(s, "\\", "/")
	}
	return s
}

func TestRun(t *testing.T) {
	files, _ := filepath.Glob("run/*.jmk")
	if len(files) == 0 {
		t.Fatal("tidak ada program tes")
	}
	for _, path := range files {
		for mode, opt := range modes {
			t.Run(filepath.Base(path)+"/"+mode, func(t *testing.T) {
				want, err := os.ReadFile(strings.TrimSuffix(path, ".jmk") + ".out")
				if err != nil {
					t.Fatal(err)
				}
				code, err := driver.Load(path)
				if err != nil {
					t.Fatal(err)
				}
				bin := toolchain.Output(filepath.Join(t.TempDir(), "program"), false)
				if err := toolchain.Compile(code, bin, opt); err != nil {
					t.Fatal(err)
				}
				var stderr bytes.Buffer
				cmd := exec.Command(bin)
				// Mesin uji bisa memuat pustaka lain lebih dulu. ASan aslinya menolak itu.
				cmd.Env = append(os.Environ(), "ASAN_OPTIONS=detect_stack_use_after_return=0:verify_asan_link_order=0")
				cmd.Stderr = &stderr
				got, err := cmd.Output()
				if err != nil {
					t.Fatalf("%v\n%s", err, stderr.String())
				}
				if !bytes.Equal(got, want) {
					t.Errorf("keluaran:\n%q\nseharusnya:\n%q", got, want)
				}
			})
		}
	}
}

// Semua contoh harus bisa di-compile dan dijalankan.
func TestExamples(t *testing.T) {
	files, _ := filepath.Glob("../examples/*.jmk")
	if len(files) == 0 {
		t.Fatal("tidak ada contoh")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			code, err := driver.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			python := driver.NeedsPython(code)
			bin := toolchain.Output(filepath.Join(t.TempDir(), "program"), python)
			if python {
				err = toolchain.Script(code, driver.ProgramModule, bin, toolchain.Options{})
			} else {
				err = toolchain.Compile(code, bin, toolchain.Options{})
			}
			if err != nil {
				t.Fatal(err)
			}
			cmd := toolchain.Command(bin, python)
			cmd.Dir = ".."
			if out, err := cmd.CombinedOutput(); strings.Contains(string(out), "is not installed") {
				t.Skip(string(out))
			} else if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}

// run menjalankan program dan mengembalikan stdout, stderr, dan apakah berhasil.
func run(t *testing.T, path string, opt toolchain.Options) (string, string, bool) {
	code, err := driver.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	bin := toolchain.Output(filepath.Join(t.TempDir(), "program"), false)
	if err := toolchain.Compile(code, bin, opt); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Stdout, cmd.Stderr = &out, &errs
	cmd.Env = append(os.Environ(), "ASAN_OPTIONS=detect_stack_use_after_return=0:verify_asan_link_order=0")
	err = cmd.Run()
	return out.String(), slashes(errs.String()), err == nil
}

func TestModules(t *testing.T) {
	for _, name := range []string{"modules/main", "modules/methods", "modules/usesconst"} {
		want, _ := os.ReadFile(name + ".out")
		for _, opt := range modes {
			if out, errs, _ := run(t, name+".jmk", opt); out != string(want) {
				t.Errorf("keluaran:\n%s%s\nseharusnya:\n%s", out, errs, want)
			}
		}
	}
	_, errs, ok := run(t, "modules/panic.jmk", toolchain.Options{})
	if want := "modules/helper.jmk:5: error: index 2 is out of range, the list has 2 items\n"; ok || errs != want {
		t.Errorf("stderr %q, seharusnya %q", errs, want)
	}
	if _, err := driver.Load("modules/cycle/a.jmk"); err == nil || !strings.Contains(slashes(err.Error()), "modules/cycle/b.jmk:1:8: error: `a` and this file import each other") {
		t.Errorf("import melingkar: %v", err)
	}
	if _, err := driver.Load("modules/usesfree.jmk"); err == nil || !strings.Contains(slashes(err.Error()), "extra.jmk:3:1: error: an imported file can only have `struct`, `func` and constants") {
		t.Errorf("kode di luar fungsi di file yang di-import: %v", err)
	}
	if _, err := driver.Load("modules/helper.jmk"); err == nil || !strings.Contains(slashes(err.Error()), "this program has nothing to run") {
		t.Errorf("tanpa main: %v", err)
	}
}

// Modul Python diuji dari Python. Dilewati jika header Python tidak ada.
func TestPython(t *testing.T) {
	include, suffix, err := toolchain.PythonInfo()
	if err != nil {
		t.Skip(err)
	}
	code, err := driver.LoadPython("python/sample.jmk", "sample")
	if err != nil {
		t.Fatal(err)
	}
	script, _ := filepath.Abs("python/check.py")
	for _, stress := range []bool{false, true} {
		dir := t.TempDir()
		if err := toolchain.Compile(code, filepath.Join(dir, "sample"+suffix), toolchain.Options{Python: include, Stress: stress}); err != nil {
			t.Fatal(err)
		}
		args := []string{script}
		if stress {
			args = append(args, "stress")
		}
		cmd := exec.Command(toolchain.PythonName(), args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("stress=%v: %v\n%s", stress, err, out)
		}
	}
	_, err = driver.LoadPython("python/private.jmk", "private")
	if err == nil || !strings.Contains(slashes(err.Error()), "private.jmk:1:13: error: `Error` cannot come from Python") {
		t.Errorf("tipe yang tidak didukung: %v", err)
	}
}

// Program yang memakai `use python` dijalankan sebagai skrip.
func TestInterop(t *testing.T) {
	if _, _, err := toolchain.PythonInfo(); err != nil {
		t.Skip(err)
	}
	folder, _ := filepath.Abs("interop")
	for _, name := range []string{"main", "owners", "callbacks", "imports", "modern", "lambdas", "cores"} {
		want, _ := os.ReadFile("interop/" + name + ".out")
		code, err := driver.Load("interop/" + name + ".jmk")
		if err != nil {
			t.Fatal(err)
		}
		if !driver.NeedsPython(code) {
			t.Fatal("program ini seharusnya membutuhkan Python")
		}
		for _, stress := range []bool{false, true} {
			out := toolchain.Output(filepath.Join(t.TempDir(), "program"), true)
			if err := toolchain.Script(code, driver.ProgramModule, out, toolchain.Options{Stress: stress}); err != nil {
				t.Fatal(err)
			}
			cmd := toolchain.Command(out, true)
			cmd.Env = append(os.Environ(), "PYTHONPATH="+folder)
			got, _ := cmd.CombinedOutput()
			if slashes(string(got)) != strings.ReplaceAll(string(want), "tests/interop", "interop") {
				t.Errorf("%s, stress=%v:\n%s", name, stress, got)
			}
		}
	}
}

// Program di panic/ harus berhenti di baris yang diberi "# panic: ...".
func TestPanic(t *testing.T) {
	files, _ := filepath.Glob("panic/*.jmk")
	want := map[string]string{"panic/main.jmk": "error: `x1` is not an int\n"}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, _ := os.ReadFile(path)
			before, after, _ := strings.Cut(string(src), "# panic: ")
			msg, _, _ := strings.Cut(after, "\n")
			expect := slashes(path) + ":" + strconv.Itoa(strings.Count(before, "\n")+1) + ": error: " + msg + "\n"
			if w, ok := want[slashes(path)]; ok {
				expect = w
			}
			code, err := driver.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			bin := toolchain.Output(filepath.Join(t.TempDir(), "program"), false)
			if err := toolchain.Compile(code, bin, toolchain.Options{Sanitize: !windows, Stress: true}); err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd := exec.Command(bin)
			// Mesin uji bisa memuat pustaka lain lebih dulu. ASan aslinya menolak itu.
			cmd.Env = append(os.Environ(), "ASAN_OPTIONS=detect_stack_use_after_return=0:verify_asan_link_order=0")
			cmd.Stderr = &stderr
			if cmd.Run() == nil || slashes(stderr.String()) != expect {
				t.Errorf("stderr %q, seharusnya %q", stderr.String(), expect)
			}
		})
	}
}

var reported = regexp.MustCompile(`(?m)^[^\s:]+\.jmk:(\d+):\d+: error: (.*)$`)

// Setiap komentar "# error: ..." harus cocok dengan tepat satu pesan di baris itu.
func TestReject(t *testing.T) {
	files, _ := filepath.Glob("reject/*.jmk")
	if len(files) == 0 {
		t.Fatal("tidak ada program tes")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := map[int]string{}
			for i, line := range strings.Split(string(src), "\n") {
				if _, msg, ok := strings.Cut(line, "# error: "); ok {
					want[i+1] = msg
				}
			}
			_, err = driver.Load(path)
			if err == nil {
				t.Fatal("program seharusnya ditolak")
			}
			for _, m := range reported.FindAllStringSubmatch(err.Error(), -1) {
				line, _ := strconv.Atoi(m[1])
				if w, ok := want[line]; !ok || !strings.HasPrefix(m[2], w) {
					t.Errorf("baris %d: pesan %q, seharusnya %q", line, m[2], w)
				}
				delete(want, line)
			}
			for line, msg := range want {
				t.Errorf("baris %d: pesan %q tidak muncul", line, msg)
			}
		})
	}
}

// Masukan apa pun tidak boleh membuat compiler crash.
func FuzzTranslate(f *testing.F) {
	for _, pattern := range []string{"run/*.jmk", "reject/*.jmk", "panic/*.jmk"} {
		files, _ := filepath.Glob(pattern)
		for _, path := range files {
			src, _ := os.ReadFile(path)
			f.Add(string(src))
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		done := make(chan bool)
		go func() { driver.Translate("fuzz.jmk", src); done <- true }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			debug.SetTraceback("all")
			panic("compiler macet")
		}
	})
}

// TestInspect memeriksa hasil yang dipakai ekstensi VS Code.
func TestInspect(t *testing.T) {
	src := "import extra\n\nx: list[int] = [1]\nprintln(\"\U0001F30F\", y)\n"
	got := driver.Inspect("modules/editor.jmk", src)
	if len(got.Errors) != 1 || slashes(got.Errors[0].File) != "modules/extra.jmk" || got.Errors[0].Line != 3 {
		t.Errorf("error di file yang di-import: %+v", got.Errors)
	}
	got = driver.Inspect("editor.jmk", "x = [1]\nprintln(\"\U0001F30F\", x, y)\n")
	if want := (driver.Problem{File: "editor.jmk", Line: 2, Col: 17, Len: 1, Message: "unknown name `y`"}); len(got.Errors) != 1 || got.Errors[0] != want {
		t.Errorf("error: %+v", got.Errors)
	}
	if want := (driver.Hint{Line: 1, Col: 1, Len: 1, Text: "x: list[int]"}); len(got.Names) == 0 || got.Names[0] != want {
		t.Errorf("tipe: %+v", got.Names)
	}
	// File yang hanya berisi fungsi, atau masih kosong, bukan kesalahan di editor.
	for _, src := range []string{"", "RATE = 1\n\nfunc add(a: int, b: int = 2) -> int: return a + b\n"} {
		if got := driver.Inspect("editor.jmk", src); len(got.Errors) != 0 {
			t.Errorf("%q: %+v", src, got.Errors)
		}
	}
	// Tidak boleh berhenti di tengah jalan untuk program apa pun.
	files, _ := filepath.Glob("*/*.jmk")
	for _, path := range files {
		src, _ := os.ReadFile(path)
		driver.Inspect(path, string(src))
	}
}

func TestFormat(t *testing.T) {
	src, _ := os.ReadFile("format/ugly.jmk")
	want, _ := os.ReadFile("format/ugly.out")
	got, err := format.Source("ugly.jmk", string(src))
	if err != nil || got != string(want) {
		t.Errorf("hasil:\n%s%v", got, err)
	}
	if again, _ := format.Source("ugly.jmk", got); again != got {
		t.Errorf("dirapikan dua kali hasilnya berbeda:\n%s", again)
	}
	// Semua contoh sudah rapi, jadi tidak boleh berubah.
	files, _ := filepath.Glob("../examples/*.jmk")
	for _, path := range files {
		src, _ := os.ReadFile(path)
		if got, err := format.Source(path, string(src)); err != nil || got != string(src) {
			t.Errorf("%s belum rapi: %v", path, err)
		}
	}
	for src, want := range map[string]string{"": "", "x=1\r\ny = x\r\n": "x = 1\r\ny = x\r\n", "# a": "# a\n", "\n\n\nx  =  1": "x = 1\n"} {
		if got, err := format.Source("a.jmk", src); err != nil || got != want {
			t.Errorf("%q menjadi %q, seharusnya %q (%v)", src, got, want, err)
		}
	}
	if _, err := format.Source("a.jmk", "x = (1\n"); err == nil {
		t.Error("kode yang salah tulis harus ditolak")
	}
}

// TestTool menjalankan `jmk test` sungguhan. Waktunya dibuang, karena selalu berubah.
func TestTool(t *testing.T) {
	if windows {
		t.Skip("butuh perintah go")
	}
	bin := filepath.Join(t.TempDir(), "jmk")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/jmk").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	out, err := exec.Command(bin, "test", "tool").CombinedOutput()
	if err == nil {
		t.Error("tes yang gagal harus memberi kode keluar 1")
	}
	got := regexp.MustCompile(` \([0-9.]+s\)`).ReplaceAllString(string(out), "")
	if want, _ := os.ReadFile("tool/output.txt"); got != string(want) {
		t.Errorf("keluaran:\n%s", got)
	}
	if out, err := exec.Command(bin, "test", "tool/calc_test.jmk", "add").CombinedOutput(); err != nil {
		t.Errorf("%s", out)
	}
}

// FuzzFormat: hasil yang sudah rapi tidak boleh berubah lagi, dan perapinya tidak boleh menyerah.
func FuzzFormat(f *testing.F) {
	files, _ := filepath.Glob("*/*.jmk")
	for _, path := range files {
		src, _ := os.ReadFile(path)
		f.Add(string(src))
	}
	f.Fuzz(func(t *testing.T, src string) {
		out, err := format.Source("a.jmk", src)
		if err != nil {
			if strings.Contains(err.Error(), "safely") {
				t.Fatal(err)
			}
			return
		}
		if again, err := format.Source("a.jmk", out); err != nil || again != out {
			t.Fatalf("berubah lagi (%v):\n%q\n%q", err, out, again)
		}
	})
}
