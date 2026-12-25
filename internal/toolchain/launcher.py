# Program Jamak yang memakai package Python. Dibuat oleh jmk, jangan diubah.
import base64, hashlib, importlib.util, os, signal, sys, tempfile

DATA = "{data}"

def load_from(folder):
    path = os.path.join(folder, "{module}{suffix}")
    data = base64.b64decode(DATA)
    try:
        with open(path, "rb") as f:
            ready = f.read() == data
    except OSError:
        ready = False
    if not ready:
        with open(path, "wb") as f:
            f.write(data)
    spec = importlib.util.spec_from_file_location("{module}", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module

def load():
    if os.name == "nt":
        # Windows tidak bisa menghapus modul yang sedang dipakai, jadi modulnya disimpan dan dipakai lagi.
        name = hashlib.sha256(DATA.encode()).hexdigest()[:24]
        folder = os.path.join(tempfile.gettempdir(), "jamak", name)
        os.makedirs(folder, exist_ok=True)
        return load_from(folder)
    with tempfile.TemporaryDirectory() as folder:
        return load_from(folder)

def main():
    signal.signal(signal.SIGINT, signal.SIG_DFL)
    # Keluaran program Jamak selalu UTF-8 dengan akhir baris \n, di Windows juga.
    sys.stdout.reconfigure(encoding="utf-8", newline="\n")
    sys.stderr.reconfigure(encoding="utf-8", newline="\n")
    try:
        module = load()
    except ImportError as e:
        sys.exit(f"error: this program was built for another Python version: {e}")
    try:
        module._main()
    except module.Error as e:
        sys.exit(f"error: {e}")
    except ModuleNotFoundError as e:
        sys.exit(f"error: the Python package `{e.name}` is not installed\nhelp: pip install {e.name.split('.')[0]}")
    except (ImportError, MemoryError) as e:
        sys.exit(f"error: {e}")
    except RuntimeError as e:
        sys.exit(str(e))
    finally:
        sys.stdout.flush()

if __name__ == "__main__":
    main()
