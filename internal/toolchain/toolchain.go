// Package toolchain mencari dan menjalankan compiler C.
package toolchain

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"

	"jamak/runtime"
)

// Options: Sanitize menyalakan pemeriksa bawaan gcc, Stress memaksa GC di setiap alokasi.
// Python berisi folder header Python jika hasilnya modul Python.
type Options struct {
	Sanitize, Stress bool
	Python           string
}

const windows = goruntime.GOOS == "windows"

// Compiler C beserta argumen yang selalu dipakai.
type compiler struct {
	path string
	args []string
}

func (cc compiler) zig() bool { return len(cc.args) > 0 }

func find() (compiler, error) {
	names := []string{os.Getenv("CC"), "cc", "gcc", "clang"}
	if windows {
		// gcc yang ada di Windows sering versi lama atau 32-bit, jadi Zig yang dipakai.
		// Zig ikut terpasang bersama `pip install jamak`, di sebelah folder jamak.
		names = []string{os.Getenv("CC"), "", "zig"}
		if self, err := os.Executable(); err == nil {
			names[1] = filepath.Join(filepath.Dir(self), "..", "ziglang", "zig.exe")
		}
	}
	for _, name := range names {
		if name == "" {
			continue
		}
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		cc := compiler{path: path}
		if strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe") == "zig" {
			cc.args = []string{"cc"}
			if windows {
				// Tanpa target, hasilnya hanya jalan di prosesor yang sama dengan komputer ini.
				arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[goruntime.GOARCH]
				cc.args = append(cc.args, "-target", arch+"-windows-gnu")
			}
		}
		return cc, nil
	}
	if windows {
		return compiler{}, errors.New("error: no C compiler found\nhelp: run `pip install ziglang`, or install Zig from https://ziglang.org")
	}
	return compiler{}, errors.New("error: no C compiler found\nhelp: install gcc or clang, or set CC")
}

func (opt Options) flags() []string {
	// Tanpa -ffp-contract=off, hasil float bisa berbeda antar compiler dan prosesor.
	args := []string{"-std=c11", "-w", "-ffp-contract=off"}
	if opt.Stress {
		args = append(args, "-DJMK_GC_STRESS")
	}
	if !windows {
		args = append(args, "-pthread")
	}
	if opt.Python != "" {
		args = append(args, "-fvisibility=hidden")
		if !windows {
			args = append(args, "-fPIC")
		}
	}
	if opt.Sanitize {
		return append(args, "-g", "-O1", "-fsanitize=address,undefined", "-fno-sanitize-recover=all")
	}
	return append(args, "-O2", "-ffunction-sections", "-fdata-sections")
}

func write(dir string, files map[string]string) error {
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func run(cc compiler, args ...string) error {
	if msg, err := exec.Command(cc.path, append(cc.args[:len(cc.args):len(cc.args)], args...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("internal error: the C compiler failed, this is a bug in jmk\n%s", msg)
	}
	return nil
}

// library meng-compile runtime sekali untuk setiap compiler dan pilihan, lalu
// menyimpannya di cache. Hasilnya folder berisi jmk.h dan file .o.
func library(cc compiler, opt Options, fallback string) (string, error) {
	files := map[string]string{"jmk.h": runtime.Header, "interop.h": runtime.Python, "thread.h": runtime.Threads}
	for name, text := range runtime.Sources {
		files[name] = text
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	key := sha256.New()
	fmt.Fprintln(key, cc.path, cc.args, opt.flags(), goruntime.GOOS, goruntime.GOARCH)
	if real, err := filepath.EvalSymlinks(cc.path); err == nil {
		if info, err := os.Stat(real); err == nil {
			fmt.Fprintln(key, real, info.Size(), info.ModTime().UnixNano())
		}
	}
	for _, name := range names {
		fmt.Fprintln(key, name, len(files[name]), files[name])
	}
	dir := ""
	if base, err := os.UserCacheDir(); err == nil {
		dir = filepath.Join(base, "jamak", fmt.Sprintf("%x", key.Sum(nil)[:12]))
		if _, err := os.Stat(dir); err == nil {
			return dir, nil
		}
		if os.MkdirAll(filepath.Dir(dir), 0o700) != nil {
			dir = ""
		}
	}
	build := filepath.Join(fallback, "runtime")
	if dir != "" { // satu disk dengan cache, supaya bisa dipindah sekaligus
		if tmp, err := os.MkdirTemp(filepath.Dir(dir), "tmp-"); err == nil {
			build = tmp
			defer os.RemoveAll(tmp)
		} else {
			dir = ""
		}
	}
	if dir == "" {
		if err := os.MkdirAll(build, 0o700); err != nil {
			return "", err
		}
	}
	if err := write(build, files); err != nil {
		return "", err
	}
	if cc.zig() && windows {
		fmt.Fprintln(os.Stderr, "Preparing Jamak for the first time. This can take a few minutes, but only once.")
	}
	errs := make(chan error)
	for name := range runtime.Sources {
		go func() {
			src := filepath.Join(build, name)
			errs <- run(cc, append(opt.flags(), "-c", src, "-o", strings.TrimSuffix(src, ".c")+".o")...)
		}()
	}
	var failed error
	for range runtime.Sources {
		if err := <-errs; err != nil {
			failed = err
		}
	}
	if failed != nil || dir == "" {
		return build, failed
	}
	if err := os.Rename(build, dir); err != nil {
		if _, exists := os.Stat(dir); exists != nil { // bukan karena proses lain lebih dulu selesai
			return "", err
		}
	}
	return dir, nil
}

// Compile mengubah kode C menjadi biner, atau modul Python, di out.
func Compile(code, out string, opt Options) error {
	cc, err := find()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "jmk-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	lib, err := library(cc, opt, dir)
	if err != nil {
		return err
	}
	if err := write(dir, map[string]string{"main.c": code}); err != nil {
		return err
	}
	args := append(opt.flags(), "-I", lib)
	if opt.Python != "" {
		args = append(args, "-shared", "-isystem", opt.Python)
		if goruntime.GOOS == "darwin" {
			args = append(args, "-undefined", "dynamic_lookup")
		}
	}
	if !opt.Sanitize {
		if goruntime.GOOS == "darwin" {
			args = append(args, "-Wl,-dead_strip")
		} else {
			args = append(args, "-Wl,--gc-sections", "-s")
		}
	}
	args = append(args, "-o", out, filepath.Join(dir, "main.c"))
	runtimeNames := make([]string, 0, len(runtime.Sources))
	for name := range runtime.Sources {
		runtimeNames = append(runtimeNames, name)
	}
	sort.Strings(runtimeNames)
	for _, name := range runtimeNames {
		args = append(args, filepath.Join(lib, strings.TrimSuffix(name, ".c")+".o"))
	}
	if windows {
		args = append(args, "-lshell32")
		if opt.Python != "" {
			lib, err := pythonLibrary(opt.Python)
			if err != nil {
				return err
			}
			args = append(args, lib)
		} else {
			args = append(args, "-Wl,--stack,8388608") // sama dengan Linux, bawaan Windows hanya 1 MB
		}
	}
	return run(cc, append(args, "-lm")...)
}

// pythonLibrary mencari python3xx.lib. Di Windows, modul Python harus disambungkan ke sana.
func pythonLibrary(include string) (string, error) {
	files, _ := filepath.Glob(filepath.Join(include, "..", "libs", "python3*.lib"))
	for _, f := range files {
		if name := filepath.Base(f); len(name) > len("python3.lib") && !strings.Contains(name, "t.lib") && !strings.Contains(name, "_d.lib") {
			return f, nil
		}
	}
	return "", fmt.Errorf("error: the Python library was not found in %s\nhelp: install Python from https://www.python.org", filepath.Join(filepath.Dir(include), "libs"))
}

// PythonInfo mencari Python (atau JMK_PYTHON) dan mengembalikan folder header serta akhiran nama modul.
func PythonInfo() (include, suffix string, err error) {
	name := PythonName()
	out, err := exec.Command(name, "-c", "import sysconfig as s; print(s.get_path('include')); print(s.get_config_var('EXT_SUFFIX'))").Output()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if err != nil || len(lines) != 2 {
		return "", "", fmt.Errorf("error: cannot run `%s`\nhelp: install Python 3, or set JMK_PYTHON", name)
	}
	include, suffix = strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1])
	if _, err := os.Stat(filepath.Join(include, "Python.h")); err != nil {
		return "", "", fmt.Errorf("error: `Python.h` was not found in %s\nhelp: install the Python headers, for example `sudo apt install python3-dev`", include)
	}
	return include, suffix, nil
}

//go:embed launcher.py
var launcher string

// Script meng-compile program yang memakai Python menjadi satu skrip yang bisa dijalankan.
// Modulnya ikut di dalam skrip, karena program ini tetap membutuhkan Python dan package-nya.
func Script(code, module, out string, opt Options) error {
	include, suffix, err := PythonInfo()
	if err != nil {
		return err
	}
	opt.Python = include
	dir, err := os.MkdirTemp("", "jmk-py-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	lib := filepath.Join(dir, module+suffix)
	if err := Compile(code, lib, opt); err != nil {
		return err
	}
	data, err := os.ReadFile(lib)
	if err != nil {
		return err
	}
	exe, err := exec.Command(PythonName(), "-c", "import sys; print(sys.executable)").Output()
	if err != nil {
		return err
	}
	text := "#!" + strings.TrimSpace(string(exe)) + "\n" + launcher
	text = strings.NewReplacer("{module}", module, "{suffix}", suffix, "{data}", base64.StdEncoding.EncodeToString(data)).Replace(text)
	return os.WriteFile(out, []byte(text), 0o755)
}

// PythonName adalah perintah untuk menjalankan Python.
func PythonName() string {
	if name := os.Getenv("JMK_PYTHON"); name != "" {
		return name
	}
	if windows {
		return "python"
	}
	return "python3"
}

// Output melengkapi nama file hasil. Windows mengenali program dari akhiran namanya.
func Output(name string, python bool) string {
	if !windows || filepath.Ext(name) != "" {
		return name
	}
	if python {
		return name + ".py"
	}
	return name + ".exe"
}

// Command menjalankan hasil Compile atau Script.
func Command(path string, python bool, args ...string) *exec.Cmd {
	if windows && python {
		return exec.Command(PythonName(), append([]string{path}, args...)...)
	}
	return exec.Command(path, args...)
}
