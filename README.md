# Jamak

Bahasa pemrograman serbaguna: sintaks mirip Python, sesederhana Go, error sebagai nilai seperti Rust, hasilnya satu biner native. Compiler ini ditulis dengan Go dan menghasilkan C.

**Status: beta (0.11).** Cocok untuk belajar dan bereksperimen. Sintaksnya masih bisa berubah sebelum 1.0. Rancangan dan rencana berikutnya ada di `docs/`, dan dokumentasi untuk pemakai ada di `site/`.

## Kebutuhan

- Go 1.24 atau lebih baru, untuk membangun `jmk`
- gcc atau clang di Linux dan macOS, untuk meng-compile program Jamak. Di Windows dipakai Zig, yang ikut terpasang lewat pip.

## Mulai

```
go build -o jmk ./cmd/jmk
./jmk run examples/hello.jmk
./jmk build examples/hello.jmk -o hello
./hello
```

## Windows

```
pip install jamak-0.11.1-py3-none-win_amd64.whl
python -m jamak run hello.jmk
python -m jamak build hello.jmk
hello.exe
```

Pip ikut mengunduh Zig (sekitar 100 MB) sebagai compiler C. Compile pertama butuh satu sampai beberapa menit, sesudahnya kurang dari satu detik. `hello.exe` jalan di Windows 10 atau lebih baru, tanpa Jamak dan Python. Program dengan `use python` menjadi file `.py` dan dijalankan dengan `python`.

## Banyak inti prosesor

```
import parallel

func work(n: int) -> int: return n * n

println(parallel.map(work, range(1000)))
```

`parallel.map(f, items)` membagi item ke semua inti. Hasil dan yang dicetak tetap menurut urutan item, jadi sama dengan `[f(x) for x in items]`. Jika `f` bisa memberi `Error`, hasilnya `list or Error` dengan error dari item paling awal. Fungsi yang mengubah data luar, memakai Python, atau memanggil `input` ditolak compiler.

`JMK_THREADS=2` membatasi jumlah inti. Perkalian `@` dan operasi matrix besar memakai semua inti tanpa diminta. Loop biasa tetap satu inti.

## Tes dan kerapian

```
jmk test              # semua fungsi test_... di folder ini
jmk test calc.jmk add # hanya tes di calc.jmk yang namanya memuat add
jmk fmt .             # merapikan semua file .jmk di folder ini
jmk fmt --check .     # hanya menyebut file yang belum rapi
```

## VS Code

Pasang `jamak-vscode.vsix` lewat Extensions, `...`, **Install from VSIX...**. Isinya warna kode, garis merah saat mengetik, tipe saat nama disorot, dan tombol jalankan. Kodenya ada di `vscode/`, dibungkus dengan `npx @vscode/vsce package --allow-missing-repository`.

## Contoh

- `examples/modern.jmk`: f-string, fungsi di dalam struct, nilai bawaan, dan comprehension
- `examples/functional.jmk`: tuple, `lambda`, konstanta, dan `sort` dengan kunci
- `examples/pi.jmk`: memakai semua inti prosesor
- `examples/students_json.jmk`: membaca dan menulis JSON
- `examples/kmeans.jmk`: k-means dari nol pada data Iris
- `examples/logistic.jmk`: regresi logistik dari nol
- `examples/words.jmk`: menghitung kata di sebuah file
- `examples/sales.jmk`: menulis dan merangkum CSV
- `examples/errors.jmk`: menangani data yang rusak

## Memakai package Python

```
use python
import pandas as pd

df = pd.read_csv("examples/iris.csv")
mean: float = df["petal_length"].mean()
println(mean)
```

Import sebelum `use python` adalah modul Jamak atau file sendiri, sesudahnya dari Python.

Butuh header Python (`sudo apt install python3-dev`) dan package-nya. Contoh: `examples/pandas.jmk`, `examples/python_packages.jmk`, dan `examples/pytorch.jmk`. Kecepatan package-nya sama seperti dipanggil dari Python. Yang lebih cepat adalah loop Jamak di sekitarnya.

## Dipakai dari Python

```
jmk build --python fitur.jmk
python3 -c "import fitur; print(fitur.tokenize('Halo, dunia!'))"
```

Membutuhkan header Python (`sudo apt install python3-dev`). Contoh lengkap dengan NumPy dan scikit-learn ada di `examples/python/`.

## Di notebook (Jupyter dan Google Colab)

`python3 python/make_wheel.py <folder>` membuat paket pip untuk Linux dan Windows. Setelah dipasang:

```
%load_ext jamak

%%jamak
func add(a: int, b: int) -> int:
    return a + b
```

`add(2, 3)` lalu bisa dipanggil dari sel Python. Kode di luar fungsi langsung dijalankan. Contoh lengkap ada di `python/jamak_colab.ipynb`. Setiap sel berdiri sendiri: fungsi Jamak di satu sel belum bisa memanggil fungsi Jamak di sel lain.

## Dokumentasi

Isinya ada di `site/isi.md`. Setelah di-push, GitHub membuat halamannya di `site/public` dan Vercel menayangkannya. Untuk mencoba di komputer sendiri: `python3 site/build.py index.html`. Semua contoh kodenya dijalankan dulu, dan hasilnya ditempel otomatis. Butuh `pip install markdown`.

## Tes

```
go test ./...
go test ./tests -fuzz FuzzTranslate -fuzztime 30s -fuzzminimizetime 10x
```

## Benchmark

```
python3 bench/run.py
```

Tes yang sama bisa dijalankan di Windows, atau di Linux lewat Wine: `GOOS=windows go test -c -o tests.exe ./tests`.

## Lisensi

[MIT](LICENSE), hak cipta SakuKamiSendiri dan para kontributor Jamak. Program yang kamu buat dengan Jamak bebas dilisensikan apa saja, lihat [RUNTIME-EXCEPTION.md](RUNTIME-EXCEPTION.md). Mau ikut membantu? Baca [CONTRIBUTING.md](CONTRIBUTING.md).

`examples/iris.csv` adalah data Iris dari R. A. Fisher (1936).
