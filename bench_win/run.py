"""Benchmark runner kompatibel Windows untuk Jamak vs Go vs Python.

Mengukur waktu CPU proses (User + Kernel lewat Win32 GetProcessTimes) sekaligus
waktu wall-clock agar terlihat jelas jika Windows Defender / SmartScreen menahan
eksekusi awal file .exe baru tanpa memengaruhi angka performa CPU sebenarnya.
"""
import ctypes
from ctypes import wintypes
import os
import subprocess
import sys
import tempfile
import time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BENCH = os.path.join(ROOT, "bench")
ZIG_EXE = os.path.join(ROOT, ".env", "Lib", "site-packages", "ziglang", "zig.exe")

TESTS = [
    ("Mandelbrot", "mandelbrot"),
    ("Bilangan prima", "primes"),
    ("K-means 100k", "kmeans"),
    ("Banyak objek kecil", "trees"),
    ("Olah teks", "words"),
]


class FILETIME(ctypes.Structure):
    _fields_ = [("dwLowDateTime", wintypes.DWORD), ("dwHighDateTime", wintypes.DWORD)]


def _filetime_to_sec(ft):
    return ((ft.dwHighDateTime << 32) | ft.dwLowDateTime) * 1e-7


def _run_timed(cmd):
    start = time.perf_counter()
    proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    out, err = proc.communicate()
    wall = time.perf_counter() - start
    if proc.returncode != 0:
        raise subprocess.CalledProcessError(proc.returncode, cmd, output=out, stderr=err)

    creation, exit_t, kernel, user = FILETIME(), FILETIME(), FILETIME(), FILETIME()
    ok = ctypes.windll.kernel32.GetProcessTimes(
        wintypes.HANDLE(int(proc._handle)),
        ctypes.byref(creation),
        ctypes.byref(exit_t),
        ctypes.byref(kernel),
        ctypes.byref(user),
    )
    cpu = (_filetime_to_sec(kernel) + _filetime_to_sec(user)) if ok else wall
    return cpu, wall, out


def measure(cmd, repeat, warmup=1):
    out = None
    for _ in range(warmup):
        _, _, out = _run_timed(cmd)
    best_cpu = float("inf")
    best_wall = float("inf")
    for _ in range(repeat):
        cpu, wall, out = _run_timed(cmd)
        if cpu < best_cpu:
            best_cpu = cpu
        if wall < best_wall:
            best_wall = wall
    return best_cpu, best_wall, out


def main():
    env = os.environ.copy()
    if os.path.exists(ZIG_EXE) and not env.get("CC"):
        env["CC"] = ZIG_EXE

    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as tmp:
        jmk = os.path.join(tmp, "jmk.exe")
        print("Membangun compiler jmk...", flush=True)
        subprocess.run(["go", "build", "-o", jmk, "./cmd/jmk"], cwd=ROOT, check=True)

        print(
            f"\n{'Benchmark':<20} {'Jamak CPU':>10} {'Go CPU':>9} {'Py CPU':>9} "
            f"{'vs Py':>7} {'vs Go':>7} {'| Jmk Wall':>11} {'Go Wall':>9}",
            flush=True,
        )
        print("-" * 89, flush=True)

        for label, folder in TESTS:
            src = os.path.join(BENCH, folder, "main")
            jmk_bin = os.path.join(tmp, f"{folder}_jmk.exe")
            go_bin = os.path.join(tmp, f"{folder}_go.exe")

            subprocess.run([jmk, "build", src + ".jmk", "-o", jmk_bin], env=env, check=True)
            subprocess.run(["go", "build", "-o", go_bin, src + ".go"], check=True)

            py_exe = getattr(sys, "_base_executable", sys.executable)
            cj, wj, oj = measure([jmk_bin], 5, warmup=1)
            cg, wg, og = measure([go_bin], 5, warmup=1)
            cp, _, op = measure([py_exe, src + ".py"], 2, warmup=1)

            if not (oj == og == op):
                print(f"PERINGATAN: Output {label} berbeda!", flush=True)

            vs_py = f"{cp / cj:.1f}x" if cj > 0 else "n/a"
            vs_go = f"{cj / cg:.2f}x" if cg > 0 else "n/a"
            print(
                f"{label:<20} {cj:>9.3f}s {cg:>8.3f}s {cp:>8.2f}s "
                f"{vs_py:>7} {vs_go:>7} {'|':>2} {wj:>8.3f}s {wg:>8.3f}s",
                flush=True,
            )


if __name__ == "__main__":
    main()
