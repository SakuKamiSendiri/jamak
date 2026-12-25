"""Bandingkan Jamak, Go, dan Python. Jalankan dari folder utama: python3 bench/run.py

Waktu yang dicatat adalah yang tercepat, tidak termasuk waktu compile.
RAM di bawah sekitar 13 MB tidak terbaca, karena itu ukuran proses pengukurnya sendiri.
"""
import os, subprocess, sys, tempfile, time

here = os.path.dirname(os.path.abspath(__file__))
root = os.path.dirname(here)


def measure(cmd, repeat):
    best, out = float("inf"), None
    # Anak pertama hanya menjalankan program, supaya RAM-nya bisa dibaca terpisah.
    script = "import resource,subprocess,sys;subprocess.run(sys.argv[1:],check=True,stdout=subprocess.DEVNULL);print(resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss)"
    ram = int(subprocess.run([sys.executable, "-c", script] + cmd, capture_output=True, text=True, check=True).stdout) / 1024
    for _ in range(repeat):
        start = time.perf_counter()
        out = subprocess.run(cmd, capture_output=True, text=True, check=True).stdout
        best = min(best, time.perf_counter() - start)
    return best, out, ram


with tempfile.TemporaryDirectory() as tmp:
    jmk = os.path.join(tmp, "jmk")
    subprocess.run(["go", "build", "-o", jmk, "./cmd/jmk"], cwd=root, check=True)
    print(f"{'program':<12}{'Jamak':>9}{'Go':>9}{'Python':>9}{'vs Python':>12}{'vs Go':>9}{'RAM Jamak/Go/Python (MB)':>28}")
    for name in ["collatz", "mandelbrot", "fib", "primes", "sieve", "trees", "words", "kmeans"]:
        src = os.path.join(here, name, "main")
        a, b = os.path.join(tmp, name + "_jmk"), os.path.join(tmp, name + "_go")
        subprocess.run([jmk, "build", src + ".jmk", "-o", a], check=True)
        subprocess.run(["go", "build", "-o", b, src + ".go"], check=True)
        (tj, oj, rj), (tg, og, rg), (tp, op, rp) = measure([a], 5), measure([b], 5), measure([sys.executable, src + ".py"], 2)
        if not oj == og == op:
            sys.exit(f"{name}: hasil berbeda: {oj!r} {og!r} {op!r}")
        print(f"{name:<12}{tj:>8.3f}s{tg:>8.3f}s{tp:>8.2f}s{tp / tj:>11.0f}x{tj / tg:>8.2f}x{rj:>12.0f} /{rg:>5.0f} /{rp:>5.0f}")
