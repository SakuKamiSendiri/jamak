"""Jamak di dalam Python dan notebook.

    %load_ext jamak

    %%jamak
    func add(a: int, b: int) -> int:
        return a + b

Setelah itu add(2, 3) bisa dipanggil dari sel Python mana pun.
"""
import hashlib
import importlib.util
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time

__version__ = "0.11.1"
JMK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "jmk.exe" if os.name == "nt" else "jmk")


class CompileError(Exception):
    """Kode Jamak ditolak compiler. Isinya pesan dari compiler."""


def _jmk(args, folder):
    env = {**os.environ, "JMK_PYTHON": sys.executable}
    return subprocess.run([JMK, *args], cwd=folder, env=env, capture_output=True, encoding="utf-8")


def _write(folder, name, code):
    with open(os.path.join(folder, name + ".jmk"), "w", encoding="utf-8") as f:
        f.write(code)


def _folder():
    """Folder sementara untuk satu modul."""
    if os.name != "nt":
        return tempfile.TemporaryDirectory()
    # Windows tidak bisa menghapus modul yang sedang dipakai, jadi sisa kemarin dibersihkan belakangan.
    base = os.path.join(tempfile.gettempdir(), "jamak-cells")
    os.makedirs(base, exist_ok=True)
    for old in os.scandir(base):
        if time.time() - old.stat().st_mtime > 24 * 3600:
            shutil.rmtree(old.path, ignore_errors=True)
    return tempfile.TemporaryDirectory(dir=base, ignore_cleanup_errors=True)


def compile(code):
    """Meng-compile kode Jamak dan mengembalikan modul berisi fungsi-fungsinya."""
    name = "jamak_" + hashlib.sha256(code.encode()).hexdigest()[:16]
    if name in sys.modules:
        return sys.modules[name]
    with _folder() as folder:
        _write(folder, name, code)
        result = _jmk(["build", "--python", name + ".jmk"], folder)
        if result.returncode != 0:
            raise CompileError(result.stderr.strip().replace(name + ".jmk", "cell"))
        path = next(os.path.join(folder, f) for f in os.listdir(folder) if f.endswith((".so", ".pyd")))
        spec = importlib.util.spec_from_file_location(name, path)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
    sys.modules[name] = module
    return module


def run(code):
    """Menjalankan main() dan mengembalikan (keluaran, pesan error)."""
    with tempfile.TemporaryDirectory() as folder:
        _write(folder, "cell", code)
        path = os.path.join(folder, "cell.jmk")
        # Folder kerjanya tetap milik notebook, supaya file data bisa dibaca dengan nama biasa.
        result = _jmk(["run", path], None)
        return result.stdout, result.stderr.replace(path, "cell")


def _cell(line, cell):
    from IPython import get_ipython

    # Program yang memakai package Python dijalankan di dalam notebook, supaya grafiknya tampil.
    # Begitu juga yang memakai input(), supaya kotak isiannya tampil.
    inside = re.search(r"^use[ \t]+python\b|\binput[ \t]*\(", cell, re.M) is not None
    names = re.findall(r"^func[ \t]+([A-Za-z_]\w*)", cell, re.M)
    outside = re.findall(r"^(?!(?:func|struct|import|from|use)\b)[^\s#)\]}].*", cell, re.M)
    # Konstanta (NAMA = nilai) bukan kode yang perlu dijalankan.
    other = [x for x in outside if not re.match(r"[A-Z_][A-Z0-9_]*[ \t]*(:[^=]*)?=[^=]", x)]
    runs = "main" in names or bool(other)
    public = [n for n in names if n != "main" and not n.startswith("_")]
    module = None
    if public or inside or not runs:
        try:
            module = compile(cell)
        except CompileError as e:
            print(e, file=sys.stderr)
            return
        get_ipython().push({n: getattr(module, n) for n in public})
        runs = runs or hasattr(module, "_main")
    if runs and (inside or not other and "main" not in names):
        try:
            module._main()
        except (module.Error, RuntimeError) as e:
            print(str(e).replace(module.__name__ + ".jmk", "cell"), file=sys.stderr)
        except ModuleNotFoundError as e:
            print(f"error: the Python package `{e.name}` is not installed\nhelp: run `%pip install {e.name.split('.')[0]}`", file=sys.stderr)
    elif runs:
        out, err = run(cell)
        print(out, end="")
        print(err, end="", file=sys.stderr)


def load_ipython_extension(ipython):
    ipython.register_magic_function(_cell, "cell", "jamak")


def _command():
    os.environ.setdefault("JMK_PYTHON", sys.executable)
    if os.name == "nt":  # execv di Windows tidak menunggu programnya selesai
        sys.exit(subprocess.call([JMK, *sys.argv[1:]]))
    os.execv(JMK, [JMK, *sys.argv[1:]])
