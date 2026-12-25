"""Dijalankan oleh tests_test.go di folder yang berisi modul sample."""
import array, gc, os, sys, threading, time

def peak():
    """RAM tertinggi proses ini, dalam KB."""
    if os.name != "nt":
        import resource
        return resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
    import ctypes
    size = 80
    info = (ctypes.c_size_t * 10)()
    kernel = ctypes.windll.kernel32
    kernel.GetCurrentProcess.restype = ctypes.c_void_p
    kernel.K32GetProcessMemoryInfo.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_uint32]
    assert kernel.K32GetProcessMemoryInfo(kernel.GetCurrentProcess(), info, size)
    return info[1] // 1024

sys.path.insert(0, os.getcwd())
import sample

def raises(kind, text, f, *a, **k):
    try:
        f(*a, **k)
    except kind as e:
        assert text in str(e), f"{e!r} tidak memuat {text!r}"
    else:
        raise AssertionError(f"{f.__name__}{a} seharusnya gagal")

assert sample.add(2, 3) == 5 and sample.add(b=1, a=-2) == -1 and sample.add(2, b=5) == 7
assert sample.half(5) == 2.5 and sample.half(1.5) == 0.75
assert sample.total([1, 2.5]) == 3.5 and sample.total((1,)) == 1 and sample.total([]) == 0
assert sample.total(array.array("d", [1, 2])) == 3 and sample.total(array.array("i", [1, 2])) == 3
assert sample.invert([0, 255, 5]) == [255, 0, 250]
assert sample.count("a b a é".split()) == {"a": 2, "b": 1, "é": 1}
u = {"name": "Ana", "age": 20, "tags": {"x"}, "friend": None}
assert sample.birthday(u) == {"name": "Ana", "age": 21, "tags": {"x", "older"}, "friend": None} and u["age"] == 20
assert sample.maybe(None) == 0 and sample.maybe(9) is None and sample.maybe(3) == 3
assert sample.divide(1, 4) == 0.25 and sample.check(1) is None
assert sample.shout("né", "🌏") == "Né🌏" and sample.turn(1 + 2j) == -2 + 1j and sample.turn(2) == 2j
assert sample.flip([True, False], True) == [False, True]
assert sample.grow({"value": 1, "children": []}) == {"value": 1, "children": [{"value": 2, "children": []}]}
assert sample.use_private() == "x" and not hasattr(sample, "_private")
assert "add(a: int, b: int) -> int" in sample.add.__doc__ and sample.add.__text_signature__

assert sample.options(2) == "x 2.0 [2]" and sample.options(2) == "x 2.0 [2]"
assert sample.options(2, factor=1.5, name="é") == "é 3.0 [2]" and sample.options(1, items=[7]) == "x 1.0 [7, 1]"
assert sample.options(1, box={"size": 5}) == "x 15"
assert sample.options.__text_signature__ == '($module, a, name="x", factor=1, items=..., box=None)', sample.options.__text_signature__
raises(TypeError, "missing 'a'", sample.options)
raises(TypeError, "name must be str", sample.options, 1, 2)
assert sample.span((1, "a")) == (2, "a", [1.5, 2.0]) and sample.span([1, "a"], (1, 2)) == (2, "a+", [1.5, 2.0])
assert "top=10" in sample.span.__text_signature__
raises(sample.Error, "too big", sample.span, (11, ""))
raises(TypeError, "p must be a tuple with 2 values, not tuple", sample.span, (1, 2, 3))
raises(TypeError, "int", sample.span, ("a", "b"))
raises(sample.Error, "cannot divide by zero", sample.divide, 1, 0)
raises(sample.Error, "negative: -5", sample.check, -5)
raises(RuntimeError, "sample.jmk:", sample.pick, [1], 5)
raises(RuntimeError, "index 5 is out of range", sample.pick, [1], 5)
raises(RuntimeError, "integer overflow", sample.add, 2**63 - 1, 1)
raises(RuntimeError, "does not fit in uint64", sample.big, -1)
raises(OverflowError, "a does not fit in int", sample.add, 2**63, 1)
raises(OverflowError, "pixels does not fit in uint8", sample.invert, [300])
raises(TypeError, "a must be int, not str", sample.add, "1", 2)
raises(TypeError, "a must be int, not float", sample.add, 1.0, 2)
raises(TypeError, "a must be int, not bool", sample.add, True, 2)
raises(TypeError, "words must be a list, not str", sample.count, "abc")
raises(TypeError, "missing 'b'", sample.add, 1)
raises(TypeError, "takes 2 values, but 3 given", sample.add, 1, 2, 3)
raises(TypeError, "no argument 'c'", sample.add, 1, c=2)
raises(TypeError, "given 'a' twice", sample.add, 1, a=2)
raises(KeyError, "friend", sample.birthday, {"name": "a", "age": 1, "tags": set()})
raises(KeyError, "keys that User does not have", sample.birthday, {**u, "more": 1})
raises(SystemExit, "3", sample.stop)

class Evil:
    def __index__(self):
        return sample.add(1, 1)
raises(RuntimeError, "still running", sample.add, Evil(), 1)
assert sample.add(1, 1) == 2

# file ditutup walaupun fungsi berhenti di tengah jalan
with open("rows.csv", "w") as f:
    f.write("a,b\n" * 5)
before = len(os.listdir("/proc/self/fd")) if sys.platform == "linux" else 0
for _ in range(200):
    raises(RuntimeError, "out of range", sample.broken_read, "rows.csv")
if before:
    assert len(os.listdir("/proc/self/fd")) == before

# thread lain tetap jalan, dan panggilan bersamaan antre
results = []
def work(i):
    for _ in range(300):
        results.append(sample.count([str(i)] * 50) == {str(i): 50})
        try:
            sample.pick([1], 7)
        except RuntimeError:
            results.append(True)
threads = [threading.Thread(target=work, args=(i,)) for i in range(8)]
ticks = 0
spinner = threading.Thread(target=sample.spin, args=(30_000_000,))
spinner.start()
while spinner.is_alive():
    ticks += 1
    time.sleep(0.001)
assert ticks > 5, ticks
for t in threads: t.start()
for t in threads: t.join()
assert len(results) == 4800 and all(results)

# referensi dan memori
if "stress" not in sys.argv:
    data, words = [1.0, 2.0], ["a", "b"]
    refs = sys.getrefcount(data), sys.getrefcount(words), sys.getrefcount(u), sys.getrefcount(None)
    def many(n):
        for i in range(n):
            sample.total(data); sample.count(words); sample.birthday(u); sample.maybe(9); sample.deep(20)
            try: sample.divide(1, 0)
            except sample.Error: pass
            try: sample.count([1])
            except TypeError: pass
            try: sample.pick([1], 9)
            except RuntimeError: pass
    many(20000); gc.collect()
    ram = peak()
    many(100000); sample.garbage(5_000_000); gc.collect()
    grown = (peak() - ram) / 1024
    assert grown < 8, f"RAM naik {grown:.1f} MB"
    now = sys.getrefcount(data), sys.getrefcount(words), sys.getrefcount(u), sys.getrefcount(None)
    assert refs[:3] == now[:3] and abs(refs[3] - now[3]) < 50, (refs, now)

try:
    import numpy as np
except ImportError:
    raises(ImportError, "NumPy", sample.multiply, [[1]], [[1]])
    print("ok tanpa numpy")
    sys.exit()
a, b = np.random.rand(7, 5), np.random.rand(5, 9)
c = sample.multiply(a, b)
assert c.shape == (7, 9) and c.dtype == np.float64 and np.allclose(c, a @ b)
assert np.allclose(sample.multiply(a.T, a), a.T @ a) and sample.multiply([[1, 2]], [[3], [4]]).tolist() == [[11]]
assert np.allclose(sample.multiply(a.astype("float32"), b), a @ b, atol=1e-6)
assert sample.total(np.arange(10.0)[::-3]) == 9 + 6 + 3 and sample.total(np.arange(4)) == 6
assert sample.total32(np.ones(5, "float32")) == 5
assert sample.invert(np.array([1, 2], "uint8")) == [254, 253] and sample.invert(np.array([1, 2])) == [254, 253]
assert sample.pick(np.array([5, 6]), np.int64(1)) == 6 and sample.half(np.float32(3)) == 1.5
assert sample.flip(np.array([True, False]), np.bool_(False)) == [True, False]
raises(OverflowError, "uint8", sample.invert, np.array([256]))
raises(TypeError, "must be float", sample.total, np.array([[1.0, 2.0]]))
raises(ValueError, "2 dimensions", sample.multiply, np.ones(3), b)
raises(RuntimeError, "cannot multiply a 7x5 matrix and a 7x5 matrix", sample.multiply, a, a)
print("ok")
