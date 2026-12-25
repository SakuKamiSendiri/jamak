"""Membuat paket pip untuk Linux, Windows, dan macOS: python3 python/make_wheel.py <folder hasil>"""
import base64, hashlib, os, subprocess, sys, tempfile, zipfile

here = os.path.dirname(os.path.abspath(__file__))
version = "0.11.1"
for system, arch, wheel_tag in [
    ("linux", "amd64", "py3-none-manylinux2014_x86_64"),
    ("linux", "arm64", "py3-none-manylinux2014_aarch64"),
    ("windows", "amd64", "py3-none-win_amd64"),
    ("darwin", "arm64", "py3-none-macosx_13_0_arm64"),
    ("darwin", "amd64", "py3-none-macosx_13_0_x86_64"),
]:
    program = "jamak/jmk.exe" if system == "windows" else "jamak/jmk"
    # Zig membawa compiler C, supaya pengguna Windows tidak perlu memasangnya sendiri.
    needs = "Requires-Dist: ziglang==0.17.1\n" if system == "windows" else ""
    with tempfile.TemporaryDirectory() as tmp:
        jmk = os.path.join(tmp, "jmk")
        env = {**os.environ, "CGO_ENABLED": "0", "GOOS": system, "GOARCH": arch}
        subprocess.run(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", jmk, "./cmd/jmk"], cwd=os.path.dirname(here), env=env, check=True)
        info = f"jamak-{version}.dist-info/"
        files = {
            "jamak/__init__.py": open(os.path.join(here, "jamak", "__init__.py"), "rb").read(),
            "jamak/__main__.py": open(os.path.join(here, "jamak", "__main__.py"), "rb").read(),
            program: open(jmk, "rb").read(),
            info + "METADATA": f"Metadata-Version: 2.1\nName: jamak\nVersion: {version}\nSummary: Bahasa pemrograman Jamak, untuk dipakai dari Python dan notebook\nAuthor: SakuKamiSendiri\nLicense: MIT\nLicense-File: LICENSE\nLicense-File: RUNTIME-EXCEPTION.md\nRequires-Python: >=3.10\n{needs}".encode(),
            info + "WHEEL": f"Wheel-Version: 1.0\nGenerator: jamak\nRoot-Is-Purelib: false\nTag: {wheel_tag}\n".encode(),
            info + "LICENSE": open(os.path.join(here, "..", "LICENSE"), "rb").read(),
            info + "RUNTIME-EXCEPTION.md": open(os.path.join(here, "..", "RUNTIME-EXCEPTION.md"), "rb").read(),
            info + "entry_points.txt": b"[console_scripts]\njmk = jamak:_command\n",
        }
        record = "".join(
            f"{n},sha256={base64.urlsafe_b64encode(hashlib.sha256(d).digest()).rstrip(b'=').decode()},{len(d)}\n" for n, d in files.items()
        )
        files[info + "RECORD"] = (record + info + "RECORD,,\n").encode()
        out = os.path.join(sys.argv[1], f"jamak-{version}-{wheel_tag}.whl")
        with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
            for name, data in files.items():
                entry = zipfile.ZipInfo(name, (2026, 1, 1, 0, 0, 0))
                # pip hanya memberi izin menjalankan jika entri ini ditandai sebagai file biasa
                entry.external_attr = (0o100755 if name == program else 0o100644) << 16
                entry.compress_type = zipfile.ZIP_DEFLATED
                z.writestr(entry, data)
        print(out)
