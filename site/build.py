"""Membuat situs dokumentasi: python3 site/build.py <keluaran.html>

Setiap contoh di isi.md dijalankan dengan jmk dari folder utama, lalu hasilnya ditempel.
Jenis blok: ```jmk (harus berhasil), ```jmk-error (harus ditolak), ```jmk-stop (harus berhenti
karena kesalahan), ```jmk-tes (jmk test), ```jmk-python, dan ```jmk-file (disimpan saja, namanya di
baris pertama). Jenisnya menyatu dengan nama bahasanya, karena sebagian editor menghapus teks lain
di belakang tanda ```.
"""
import html, os, re, subprocess, sys, tempfile

import markdown

here = os.path.dirname(os.path.abspath(__file__))
JMK = os.path.join(here, "..", "jmk")

WORDS = "func struct if elif else for in while break continue return assert match case import use and or not lambda True False None".split()
TYPES = "int float bool str rune complex list map set Error Ok float32 int8 int16 int32 uint8 uint16 uint32 uint64".split()
TOKEN = re.compile(r'(?P<c>#.*)|(?P<s>f?"""[\s\S]*?"""|f?"(?:\\.|[^"\\\n])*"|f?\'(?:\\.|[^\'\\\n])*\')|(?P<n>\b\d[\d_]*(?:\.\d+)?j?\b)|(?P<w>[A-Za-z_]\w*)')


def color(code):
    out, at, before = [], 0, ""
    for m in TOKEN.finditer(code):
        out.append(html.escape(code[at:m.start()], quote=False))
        text, at = m.group(), m.end()
        kind = m.lastgroup
        if kind == "w":
            kind = "k" if text in WORDS else "t" if text in TYPES and code[m.start() - 1:m.start()] != "." else "f" if code[at:at + 1] == "(" or before in ("func", "struct") else ""
            before = text
        text = html.escape(text, quote=False)
        out.append(f'<span class="{kind}">{text}</span>' if kind else text)
    return "".join(out) + html.escape(code[at:], quote=False)


def run(code, kind, folder, name="contoh.jmk"):
    path = os.path.join(folder, name)
    open(path, "w").write(code)
    if kind == "file":
        return None
    cmd = [JMK, {"tes": "test", "error": "check"}.get(kind, "run"), name]
    got = subprocess.run(cmd, cwd=folder, capture_output=True, text=True, timeout=120, env={**os.environ, "NO_COLOR": "1"})
    good = got.returncode == 0
    if good != (kind in ("", "python")):
        sys.exit(f"contoh {kind or 'biasa'} tidak sesuai harapan:\n{code}\n{got.stdout}{got.stderr}")
    text = (got.stdout + got.stderr).rstrip("\n")
    return re.sub(r"\(\d+\.\d+s\)", "(0.01s)", text)


def figure(code, lang, kind, folder):
    code = code.strip("\n")
    file = ""
    if kind == "file":
        first, code = code.split("\n", 1)
        file = first.strip("# ")
    if lang != "jmk":
        label = {"sh": "Terminal", "py": "Python"}.get(lang, "Notebook")
        return f'<figure class="code plain"><figcaption>{label}<button type="button" class="copy">Salin</button></figcaption><pre tabindex="0"><code>{html.escape(code, quote=False)}</code></pre></figure>'
    name = "hitung.jmk" if kind == "tes" else "contoh.jmk"
    out = run(code + "\n", kind, folder, file or name)
    head = html.escape(file) or "Jamak"
    body = f'<figure class="code"><figcaption>{head}<button type="button" class="copy">Salin</button></figcaption><pre tabindex="0"><code>{color(code)}</code></pre>'
    if out:
        what = {"error": "Ditolak compiler", "stop": "Program berhenti", "tes": "Hasil jmk test"}.get(kind, "Hasil")
        body += f'<div class="out{" bad" if kind in ("error", "stop") else ""}"><b>{what}</b><pre tabindex="0">{html.escape(out, quote=False)}</pre></div>'
    return body + "</figure>"


def slug(text):
    return re.sub(r"[^a-z0-9]+", "-", re.sub(r"<[^>]+>|`", "", text).lower()).strip("-")


def pages():
    out = []
    for part in re.split(r"^=== ", open(os.path.join(here, "isi.md")).read(), flags=re.M)[1:]:
        head, text = part.split("\n", 1)
        id, title, group = [x.strip() for x in head.split("|")]
        blocks = []
        with tempfile.TemporaryDirectory() as folder:
            def block(m):
                blocks.append(figure(m.group(3), m.group(1), (m.group(2) or "")[1:], folder))
                return f"\n\nBLOCK{len(blocks) - 1}END\n\n"
            text = re.sub(r"^```(\w+)(-\w+)?[ \t]*\n([\s\S]*?)^```[ \t]*$", block, text, flags=re.M)
        body = markdown.markdown(text, extensions=["tables"])
        body = re.sub(r"<p>BLOCK(\d+)END</p>", lambda m: blocks[int(m.group(1))], body)
        body = body.replace("<table>", '<div class="scroll"><table>').replace("</table>", "</table></div>")
        body = re.sub(r"<h2>(.*?)</h2>", lambda m: f'<h2 id="{id}-{slug(m.group(1))}">{m.group(1)}</h2>', body)
        title = re.sub(r"`([^`]+)`", r"\1", title)
        out.append((id, title, group, body))
    return out


def main():
    all = pages()
    ids = {p[0] for p in all} | {"beranda"}
    for id, _, _, body in all:
        for link in re.findall(r'href="#([^"]+)"', body):
            if link not in ids and f'id="{link}"' not in "".join(p[3] for p in all):
                sys.exit(f"tautan rusak di {id}: #{link}")
    menu, last = "", None
    for id, title, group, _ in all:
        if group != last:
            menu += ("</ul>" if last else "") + f"<h2>{group}</h2><ul>"
            last = group
        menu += f'<li><a href="#{id}">{html.escape(title)}</a></li>'
    menu += "</ul>"
    body = "".join(f'<article class="page" id="{id}" data-group="{group}" hidden><h1>{html.escape(title)}</h1>{text}</article>\n' for id, title, group, text in all)
    page = open(os.path.join(here, "templat.html")).read()
    with tempfile.TemporaryDirectory() as folder:
        hero = figure(open(os.path.join(here, "beranda.jmk")).read(), "jmk", "", folder)
    for key, value in {"{{menu}}": menu, "{{pages}}": body, "{{hero}}": hero}.items():
        page = page.replace(key, value)
    open(sys.argv[1], "w").write(page)
    print(len(all), "halaman,", len(page) // 1024, "KB")


main()
