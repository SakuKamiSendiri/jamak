=== pasang | Memasang Jamak | Mulai

Kamu butuh Python 3.10 atau lebih baru. Unduh dulu file yang sesuai dengan komputermu:

| Komputer | File |
|---|---|
| Windows | [jamak-0.11.1-py3-none-win_amd64.whl](https://github.com/SakuKamiSendiri/jamak/releases/download/v0.11.1/jamak-0.11.1-py3-none-win_amd64.whl) |
| Linux | [jamak-0.11.1-py3-none-manylinux2014_x86_64.whl](https://github.com/SakuKamiSendiri/jamak/releases/download/v0.11.1/jamak-0.11.1-py3-none-manylinux2014_x86_64.whl) |
| Mac M1 atau lebih baru | [jamak-0.11.1-py3-none-macosx_13_0_arm64.whl](https://github.com/SakuKamiSendiri/jamak/releases/download/v0.11.1/jamak-0.11.1-py3-none-macosx_13_0_arm64.whl) |
| Mac Intel | [jamak-0.11.1-py3-none-macosx_13_0_x86_64.whl](https://github.com/SakuKamiSendiri/jamak/releases/download/v0.11.1/jamak-0.11.1-py3-none-macosx_13_0_x86_64.whl) |

Sesudah itu buka terminal di folder tempat file itu diunduh.

## Windows

Pasang Python dari [python.org](https://www.python.org/downloads/) jika belum ada. Lalu di PowerShell:

```sh
py -m pip install jamak-0.11.1-py3-none-win_amd64.whl
py -m jamak run halo.jmk
```

Pip ikut mengunduh Zig (sekitar 100 MB) sebagai compiler C, jadi tidak ada lagi yang perlu dipasang. Perintah pertama butuh satu sampai beberapa menit, sesudahnya kurang dari satu detik.

## Linux

Contoh untuk Ubuntu dan Debian. Yang dibutuhkan hanya `gcc` dan `pipx`:

```sh
sudo apt install gcc pipx
pipx ensurepath
pipx install ./jamak-0.11.1-py3-none-manylinux2014_x86_64.whl
```

Tutup lalu buka lagi terminalnya, kemudian:

```sh
jmk run halo.jmk
```

## Mac

Butuh macOS 13 atau lebih baru. Pasang compiler C bawaan Apple, lalu `pipx` lewat [Homebrew](https://brew.sh):

```sh
xcode-select --install
brew install pipx
pipx ensurepath
pipx install ./jamak-0.11.1-py3-none-macosx_13_0_arm64.whl
```

Untuk Mac Intel, ganti nama filenya. Tutup lalu buka lagi terminalnya, kemudian jalankan `jmk run halo.jmk`.

> Tes otomatis lolos di Mac M1 ke atas, tapi paket ini belum banyak dicoba orang. Mac Intel belum pernah dicoba. Kalau ada masalah, [laporkan di GitHub](https://github.com/SakuKamiSendiri/jamak/issues).

## Google Colab dan Jupyter

Unggah file untuk Linux, lalu di sel pertama tulis perintah di bawah. Ada juga [contoh notebook](https://github.com/SakuKamiSendiri/jamak/releases/download/v0.11.1/jamak_colab.ipynb) yang bisa langsung dibuka.

```text
%pip install jamak-0.11.1-py3-none-manylinux2014_x86_64.whl
%load_ext jamak
```

## Program percobaan

Simpan ini sebagai `halo.jmk`:

```jmk
println("Halo, dunia!")
```

## Kalau ada masalah

| Pesan | Yang dilakukan |
|---|---|
| `jmk` tidak dikenal | Buka terminal baru. Di Windows pakai `py -m jamak` |
| `externally-managed-environment` | Pakai `pipx`, bukan `pip` |
| `no C compiler found` | Linux: pasang `gcc`. Mac: `xcode-select --install` |
| pandas atau library lain tidak ditemukan | Jika memakai `pipx`: `pipx inject jamak pandas` |
| `is not a supported wheel` | Filenya untuk sistem lain, cek tabel di atas |

=== program-pertama | Program pertama | Mulai

Kode dijalankan dari atas ke bawah, seperti di Python. `func main()` boleh ditulis, tapi tidak wajib.

```jmk
# Menghitung rata-rata nilai
scores = [90, 75, 82]

total = 0
for s in scores:
    total += s

println("rata-rata:", total / len(scores))
```

Setiap nilai yang dipisah koma dicetak dengan satu spasi di antaranya. `println` menambah ganti baris, `print` tidak.

## Compiler-nya ketat

Jamak memeriksa seluruh program sebelum menjalankannya. Variabel dan import yang tidak dipakai dianggap kesalahan, jadi salah ketik cepat ketahuan.

```jmk-error
total = 10
totl = total + 5
println(total)
```

## Menjadi satu file program

```sh
jmk build halo.jmk
```

Hasilnya satu file yang bisa dibagikan. Di Windows namanya `halo.exe`. Komputer lain tidak perlu memasang Jamak atau Python.

## Dengan `func main()`

Bentuk ini cocok untuk program yang lebih besar. Satu file memakai kode bebas atau `main`, tidak keduanya.

```jmk
func greet(name: str) -> str:
    return "Halo, " + name

func main():
    println(greet("Ana"))
```

=== dari-python | Bedanya dengan Python | Mulai

Kalau sudah bisa Python, sebagian besar Jamak langsung terbaca. Ini yang berbeda:

| | Python | Jamak |
|---|---|---|
| Fungsi | `def f(x):` | `func f(x: int) -> int:` |
| Kelas data | `class` | `struct` |
| Kesalahan | `try` / `except` | `T or Error`, `?`, dan `match` |
| Mencetak satu baris | `print(x)` | `println(x)` |
| Tipe | diperiksa saat berjalan | diperiksa sebelum berjalan |
| Variabel tak terpakai | dibiarkan | ditolak |
| `if x:` untuk angka | boleh | tulis `if x != 0:` |
| Nilai kosong | variabel apa pun bisa `None` | hanya tipe `T or None` |
| Banyak inti | `multiprocessing` | `parallel.map(f, items)` |
| Hasil | butuh Python | satu file program |

Yang tetap sama: indentasi, `for x in items`, `list`, f-string, comprehension, `lambda`, potongan `items[1:3]`, indeks negatif, dan operator matematika.

## Jebakan yang sering

`{}` dan `[]` kosong harus ditulis tipenya, karena compiler tidak bisa menebak isinya:

```jmk
names: list[str] = []
names.append("Ana")
println(names)
```

`int` tidak bisa sebesar apa pun seperti di Python. Batasnya 64-bit, dan program berhenti dengan pesan jelas jika terlewati, bukan memberi hasil yang salah.

Tipe variabel tidak bisa berubah di tengah jalan:

```jmk-error
x = 5
x = "lima"
println(x)
```

=== variabel | Variabel dan tipe | Dasar bahasa

Tipe ditebak dari nilai pertamanya. Kamu boleh menulisnya sendiri.

```jmk
age = 20                # int
height = 1.65           # float
name = "Ana"            # str
active = True           # bool
price: float = 5        # ditulis sendiri
println(age, height, name, active, price)
```

## Tipe dasar

| Tipe | Isi |
|---|---|
| `int` | bilangan bulat 64-bit |
| `float` | bilangan desimal 64-bit |
| `bool` | `True` atau `False` |
| `str` | teks UTF-8 |
| `rune` | satu karakter |
| `complex` | bilangan kompleks, `3 + 4j` |

Untuk data besar atau format khusus ada `int8`, `int16`, `int32`, `uint8`, `uint16`, `uint32`, `uint64`, dan `float32`. Sebagai contoh, piksel gambar cukup `uint8`.

## Mengubah tipe

`int` otomatis menjadi `float`. Selain itu ditulis sendiri. Mengubah teks menjadi angka bisa gagal, jadi hasilnya perlu ditangani, lihat [Menangani error](#error).

```jmk
x = 7
println(x / 2, x // 2, x % 2, x ** 2)
println(float(x), int(3.9), str(x) + " apel")
```

`/` selalu memberi `float`, dan `//` membulatkan ke bawah.

## Beberapa variabel sekaligus

```jmk
a, b = 1, 2
a, b = b, a
println(a, b)
```

## Konstanta

Nama dengan huruf besar semua di luar fungsi adalah konstanta. Semua fungsi bisa memakainya, dan nilainya tidak bisa diganti.

```jmk
TAX = 0.11

func total(price: float) -> float:
    return price * (1 + TAX)

println(f"{total(100000):,.0f}")
```

> Fungsi hanya bisa memakai konstanta dari luar, bukan variabel biasa. Nilai lain diberikan lewat parameter.

=== teks | Teks | Dasar bahasa

Teks ditulis dengan `"` atau `'`, dan isinya tidak bisa diubah. Tiga tanda kutip dipakai untuk beberapa baris.

## Memasukkan nilai ke teks

Tulis `f` di depan kutip, lalu taruh nilainya di dalam `{}`. Bentuk setelah `:` sama dengan di Python.

```jmk
name = "Ana"
balance = 1250000.5
println(f"{name} punya Rp{balance:,.2f}")
println(f"[{name:<8}] [{name:>8}] [{name:^8}]")
println(f"{0.256:.1%} {42:05d} {255:x}")
```

## Memotong dan memeriksa

`len` dan potongan menghitung karakter, bukan byte, jadi aman untuk huruf selain Latin.

```jmk
text = "Bahasa Jamak"
println(len(text), text[0:6], text[-5:])
println("Jamak" in text, text.startswith("Bahasa"))
println(text.lower(), text.replace("a", "o"))
println("1,2,3".split(","), "-".join(["a", "b"]))
```

`text.index("J")` menghasilkan `int or None`, karena yang dicari mungkin tidak ada.

## Karakter satu per satu

```jmk
vowels = 0
for c in "Bahasa Jamak".runes():
    if c == "a":
        vowels += 1
println("huruf a:", vowels)
```

=== kondisi | Kondisi dan perulangan | Dasar bahasa

## `if`

```jmk
score = 78
if score >= 85:
    println("A")
elif score >= 70:
    println("B")
else:
    println("C")

status = "lulus" if score >= 60 else "ulang"
println(status)
```

Syarat harus `bool`. Pakai `and`, `or`, dan `not` untuk menggabungkannya. `1 < x < 3` ditulis `1 < x and x < 3`.

## `for`

```jmk
for i in range(3):
    print(i, "")
println()

for i, name in enumerate(["Ana", "Budi"], start=1):
    println(i, name)

for name, score in zip(["Ana", "Budi"], [90, 75]):
    println(name, score)
```

`range(from, to, step)` juga bisa dipakai.

## `while`

```jmk
n = 27
steps = 0
while n != 1:
    n = n // 2 if n % 2 == 0 else 3 * n + 1
    steps += 1
println(steps)
```

`break` menghentikan loop, dan `continue` lanjut ke putaran berikutnya.

## `match`

Membandingkan satu nilai dengan beberapa kemungkinan. Semua kemungkinan wajib ditangani, sisanya dengan `case _:`.

```jmk
day = 6
match day:
    case 6: println("Sabtu")
    case 7: println("Minggu")
    case _: println("hari kerja")
```

=== koleksi | List, map, set, dan tuple | Dasar bahasa

## List

Deretan nilai dengan tipe yang sama.

```jmk
items = [3, 1, 2]
items.append(5)
items.insert(0, 9)
items.sort()
println(items, len(items))
println(items[0], items[-1], items[1:3])
println(items.pop(), 9 in items, items.count(2))
```

Mengurutkan dengan aturan sendiri:

```jmk
words = ["pisang", "apel", "jeruk"]
words.sort(key=lambda w: len(w), reverse=True)
println(words)
```

## Comprehension

```jmk
squares = [x * x for x in range(6) if x % 2 == 0]
lengths = {w: len(w) for w in ["satu", "dua"]}
println(squares, lengths)
```

## Map

Pasangan kunci dan nilai, seperti `dict` di Python. Urutannya mengikuti urutan masuk.

```jmk
stock = {"apel": 5, "jeruk": 2}
stock["mangga"] = 7
stock["apel"] += 1
println(stock.get("durian", 0), "apel" in stock)

for name, count in stock:
    println(name, count)
```

`stock["durian"]` menghentikan program jika kuncinya tidak ada. `stock.get("durian")` memberi `int or None`, dan `stock.get("durian", 0)` memakai nilai cadangan.

## Set

Kumpulan nilai tanpa yang berulang.

```jmk
seen = {1, 2, 2, 3}
seen.add(4)
println(seen, len(seen))
```

## Tuple

Beberapa nilai yang tipenya boleh berbeda. Jumlah isinya tetap.

```jmk
point = (3, "kiri")
x, side = point
println(point[0], x, side)
```

## Dibagi atau disalin

`list`, `map`, dan `set` dibagi, seperti di Python: dua variabel bisa menunjuk isi yang sama. Pakai `copy` untuk menyalin.

```jmk
a = [1, 2]
b = a
c = copy(a)
b.append(3)
println(a, c)
```

=== fungsi | Fungsi | Dasar bahasa

Tipe parameter dan hasil wajib ditulis. Fungsi tanpa hasil tidak perlu `->`.

```jmk
func area(width: float, height: float = 1) -> float:
    return width * height

func show(text: str, times: int = 1):
    for _ in range(times):
        println(text)

println(area(3, 2), area(5))
show("hai", times=2)
```

Parameter boleh punya nilai bawaan dan boleh dipanggil dengan namanya. Nilai bawaan `[]` dibuat baru di setiap panggilan, jadi tidak ada jebakan seperti di Python.

## Beberapa hasil

```jmk
func min_max(items: list[int]) -> (int, int):
    low, high = items[0], items[0]
    for x in items:
        low = x if x < low else low
        high = x if x > high else high
    return low, high

low, high = min_max([4, 9, 2])
println(low, high)
```

## Fungsi sebagai nilai

Tipenya ditulis `func(int) -> int`. Isinya nama fungsi atau `lambda`.

```jmk
func apply(items: list[int], f: func(int) -> int) -> list[int]:
    return [f(x) for x in items]

func double(x: int) -> int: return x * 2

println(apply([1, 2, 3], double))
println(apply([1, 2, 3], lambda x: x * x))
```

> `lambda` menyalin variabel luar saat dibuat. Perubahan variabel itu sesudahnya tidak ikut terlihat.

=== struct | Struct | Dasar bahasa

`struct` menggabungkan beberapa nilai menjadi satu tipe baru. Fungsi di dalamnya memakai `self`.

```jmk
struct Account:
    owner: str
    balance: float = 0

    func deposit(self, amount: float):
        self.balance += amount

    func summary(self) -> str:
        return f"{self.owner}: {self.balance:,.0f}"

ana = Account("Ana")
ana.deposit(50000)
budi = Account("Budi", balance=1000)
println(ana.summary())
println(budi)
```

Tidak ada pewarisan (`inheritance`). Kalau dua struct butuh data yang sama, simpan satu struct sebagai field struct lain.

## Struct disalin

Berbeda dengan list, struct disalin saat dimasukkan ke variabel lain. Karena itu `for a in accounts` memberi salinan, dan mengubahnya ditolak compiler. Ubah lewat nomornya:

```jmk
struct Player:
    name: str
    score: int

players = [Player("Ana", 1), Player("Budi", 2)]
for i in range(len(players)):
    players[i].score += 10
println(players)
```

## Membandingkan

`==` membandingkan isi, sampai ke bagian terdalam.

```jmk
struct Point:
    x: int
    y: int

println(Point(1, 2) == Point(1, 2), [Point(0, 0)] == [])
```

=== error | Menangani error | Dasar bahasa

Jamak tidak punya `try` dan `except`. Fungsi yang bisa gagal menuliskannya di tipe hasilnya: `int or Error`. Kamu selalu tahu dari tanda tangannya apakah sebuah fungsi bisa gagal.

```jmk
func divide(a: int, b: int) -> float or Error:
    if b == 0:
        return Error("tidak bisa dibagi nol")
    return a / b

match divide(10, 0):
    case Ok(x): println("hasil", x)
    case Error(e): println("gagal:", e)
```

## Meneruskan error dengan `?`

`?` mengambil nilainya jika berhasil. Jika gagal, fungsi langsung berhenti dan memberikan error itu ke pemanggilnya.

```jmk
func add_text(a: str, b: str) -> int or Error:
    return int(a)? + int(b)?

func show(a: str, b: str):
    match add_text(a, b):
        case Ok(x): println(x)
        case Error(e): println("gagal:", e)

show("2", "3")
show("2", "tiga")
```

Di kode luar fungsi, `?` menampilkan error lalu menghentikan program.

## Tidak bisa terlupa

Error yang tidak ditangani membuat program tidak bisa di-compile:

```jmk-error
age = int("20")
println(age + 1)
```

## Nilai yang mungkin kosong

`T or None` berarti nilainya boleh tidak ada. Harus diperiksa dulu sebelum dipakai.

```jmk
func find(names: list[str], letter: str) -> str or None:
    for n in names:
        if n.startswith(letter):
            return n
    return None

match find(["Ana", "Budi"], "B"):
    case None: println("tidak ada")
    case name: println("ketemu", name)
```

## Kesalahan yang menghentikan program

Indeks di luar batas, kunci map yang tidak ada, `int` yang meluap, dan pembagian `int` dengan nol adalah kesalahan di kodenya. Program berhenti dengan nama file dan nomor baris:

```jmk-stop
items = [1, 2, 3]
i = 5
println(items[i])
```

=== modul | Membagi kode ke beberapa file | Dasar bahasa

`import nama` memuat modul bawaan, atau file `nama.jmk` di folder yang sama. Isinya dipakai dengan nama modulnya.

```jmk-file
# bentuk.jmk
PI = 3.14

struct Circle:
    radius: float

func area(c: Circle) -> float:
    return PI * c.radius ** 2
```

```jmk
import bentuk

c = bentuk.Circle(2)
println(bentuk.area(c), bentuk.PI)
```

File yang di-import hanya boleh berisi `struct`, `func`, dan konstanta. Dua file tidak boleh saling meng-import.

Jangan beri nama file sama dengan modul bawaan, misalnya `math.jmk` atau `parallel.jmk`.

=== berkas | File dan CSV | Data dan AI

## Membaca dan menulis file

Semua fungsi file bisa gagal, jadi pakai `?` atau `match`.

```jmk
import file

file.write("catatan.txt", "baris satu\nbaris dua\n")?
file.append("catatan.txt", "baris tiga\n")?
println(file.read("catatan.txt")?)

n = 0
for line in file.lines("catatan.txt"):
    n += len(line?)
println(n, file.exists("tidak-ada.txt"))
```

`file.lines` membaca baris demi baris, jadi file yang lebih besar dari RAM pun bisa diproses.

## CSV

`csv.rows` memberi satu baris sebagai `list[str]`. Nilai di dalam tanda kutip ditangani dengan benar.

```jmk
import csv
import file

file.write("jual.csv", "kota,jumlah\nDenpasar,10\nUbud,4\nDenpasar,6\n")?

totals: map[str, int] = {}
header = True
for row in csv.rows("jual.csv"):
    r = row?
    if header:
        header = False
        continue
    totals[r[0]] = totals.get(r[0], 0) + int(r[1])?
println(totals)
```

Pemisah lain ditulis sebagai nilai kedua: `csv.rows("data.csv", ";")`. Untuk menulis, `csv.line(values)` membuat satu baris CSV.

=== json | JSON | Data dan AI

Tulis tipe yang kamu harapkan, lalu Jamak mencocokkan isinya. Tidak perlu memeriksa kunci satu per satu.

```jmk
import json

struct Student:
    name: str
    scores: list[int]
    email: str or None = None

text = """[{"name": "Ana", "scores": [90, 85]},
           {"name": "Budi", "scores": [70], "email": "budi@example.com"}]"""

students: list[Student] = json.loads(text)?
for s in students:
    println(s.name, s.scores, s.email)

println(json.dumps(students[0], indent=2))
```

Field tanpa isi memakai nilai bawaannya. Field yang tidak dikenal dilewati. Jika isinya tidak cocok, error-nya menyebut letaknya:

```jmk
import json

func read(text: str) -> list[map[str, int]] or Error:
    return json.loads(text)

match read("[{\"a\": 1}, {\"a\": \"dua\"}]"):
    case Ok(x): println(x)
    case Error(e): println(e)
```

> JSON yang bentuknya tidak diketahui sebelumnya belum didukung. Untuk itu pakai modul `json` milik Python lewat `use python`.

=== matematika | Matematika dan matrix | Data dan AI

## `math`

```jmk
import math

println(math.sqrt(2), math.pi)
println(math.max(3, 8), math.sum([1, 2, 3]), math.round(2.6))

math.seed(42)
println(math.randint(1, 6), 0 <= math.random())
```

`math.seed` membuat bilangan acak selalu sama di setiap percobaan.

## `matrix`

`matrix.Matrix` berisi `float` yang rapat di memori.

```jmk
import matrix

a = matrix.from_rows([[1, 2], [3, 4]])
b = matrix.identity(2)

println(a @ b)
println(a * 10 + 1)
println(a[0, 1], a.rows, a.cols, a.sum())
println(a.transpose(), a.row(1))
```

`@` adalah perkalian matriks. `+ - * /` bekerja per elemen, juga dengan satu angka. Matrix yang besar otomatis memakai semua inti prosesor.

## Contoh: regresi linear dari nol

```jmk
x = [1.0, 2.0, 3.0, 4.0]
y = [3.1, 4.9, 7.2, 8.8]

w, b = 0.0, 0.0
for _ in range(5000):
    dw, db = 0.0, 0.0
    for xi, yi in zip(x, y):
        miss = w * xi + b - yi
        dw += miss * xi
        db += miss
    w -= 0.01 * dw
    b -= 0.01 * db

println(f"y = {w:.2f}x + {b:.2f}")
```

=== paralel | Banyak inti prosesor | Data dan AI

`parallel.map(f, items)` menjalankan `f` untuk setiap item di semua inti prosesor. Loop biasa tetap memakai satu inti.

```jmk
import parallel

func count_primes(limit: int) -> int:
    n = 0
    for i in range(2, limit):
        prime = True
        d = 2
        while d * d <= i:
            if i % d == 0:
                prime = False
                break
            d += 1
        n += 1 if prime else 0
    return n

println(parallel.map(count_primes, [1000, 5000, 10000]))
println(parallel.map(lambda x: x * x, range(8)))
```

Hasil, urutan `print`, error, dan bilangan acaknya sama berapa pun jumlah intinya.

## Aman sejak compile

Bug paling sulit di program paralel adalah dua inti yang mengubah data yang sama. Di Jamak program seperti itu tidak bisa di-compile:

```jmk-error
import parallel

func add(total: list[int], x: int) -> int:
    total[0] += x
    return x

func main():
    total = [0]
    println(parallel.map(lambda x: add(total, x), range(100)))
```

Kembalikan hasilnya, lalu gabungkan sesudahnya, misalnya dengan `math.sum`.

## Jika bisa gagal

Jika `f` menghasilkan `T or Error`, hasil akhirnya `list[T] or Error` dengan error dari item paling awal.

```jmk
import parallel

func parse(text: str) -> int or Error: return int(text)

match parallel.map(parse, ["1", "2", "x", "y"]):
    case Ok(all): println(all)
    case Error(e): println(e)
```

## Kapan dipakai

- Cocok jika setiap item butuh perhitungan yang cukup lama.
- Untuk pekerjaan sangat ringan, waktu membagi kerja bisa lebih besar dari hasilnya.
- Fungsi yang memakai library Python tidak bisa diparalelkan di sini. NumPy dan PyTorch sudah punya cara sendiri.

`parallel.cores()` memberi jumlah inti. Untuk membatasinya, isi variabel lingkungan `JMK_THREADS`.

=== python | Memakai library Python | Data dan AI

Tulis `use python`, lalu import seperti biasa. pandas, NumPy, scikit-learn, dan PyTorch bisa dipakai langsung.

```jmk-python
import math

use python
import numpy as np

func smooth(items: list[float]) -> list[float]:
    out: list[float] = []
    for i in range(len(items)):
        from_i = math.max(0, i - 1)
        part = items[from_i:i + 1]
        out.append(math.sum(part) / len(part))
    return out

data = np.arange(5) ** 2
println(smooth(data))
mean: float = data.mean()
println(mean)
```

Modul Jamak seperti `math` dan `parallel` di-import **sebelum** `use python`. Sesudahnya milik Python.

## Yang perlu diketahui

- Nilai dari Python bertipe `python.Object`, dan salah tipenya baru ketahuan saat program berjalan. Tulis tipenya, seperti `mean: float`, untuk kembali ke tipe Jamak.
- Exception Python bisa menjadi `Error` dengan `?`: `df = pd.read_csv(path)?`.
- Program seperti ini tetap butuh Python dan package-nya. `jmk build` memberi skrip, bukan program mandiri.
- Kode di dalam library berjalan secepat library itu. Yang dipercepat Jamak adalah loop buatanmu sendiri.

## Sebaliknya: Jamak dari Python

Fungsi Jamak bisa dijadikan modul Python, cocok untuk mempercepat satu bagian yang lambat.

```sh
jmk build --python fitur.jmk
```

```py
import fitur
print(fitur.smooth([1.0, 2.0, 3.0]))
```

`list`, `dict`, dan array NumPy diubah otomatis, dan `Error` menjadi exception. Di Linux dibutuhkan header Python (`python3-dev`).

=== notebook | Jupyter dan Google Colab | Data dan AI

Setelah Jamak terpasang, muat sekali di awal notebook:

```text
%load_ext jamak
```

Lalu tulis `%%jamak` di baris pertama sel:

```text
%%jamak
func add(a: int, b: int) -> int:
    return a + b
```

`add(2, 3)` langsung bisa dipanggil dari sel Python biasa. Kode di luar fungsi langsung dijalankan.

Setiap sel `%%jamak` berdiri sendiri. Fungsi Jamak di satu sel belum bisa memanggil fungsi Jamak di sel lain.

=== perintah | Perintah `jmk` | Alat

| Perintah | Gunanya |
|---|---|
| `jmk run app.jmk` | compile lalu jalankan |
| `jmk build app.jmk -o app` | buat file program |
| `jmk build --python app.jmk` | buat modul Python |
| `jmk check app.jmk` | hanya periksa kesalahan |
| `jmk test` | jalankan semua tes |
| `jmk fmt .` | rapikan semua file di folder ini |
| `jmk fmt --check .` | sebutkan file yang belum rapi |

Nilai setelah nama file diterima program lewat `os.args`:

```sh
jmk run app.jmk data.csv
```

```jmk
import os

println("jumlah argumen:", len(os.args) - 1)
```

=== tes | Menulis tes | Alat

Fungsi yang namanya diawali `test_` adalah tes. `assert` memeriksa sebuah syarat, dan pesannya boleh ditambahkan setelah koma.

```jmk-tes
func add(a: int, b: int) -> int: return a + b

func test_add():
    assert add(1, 2) == 3
    assert add(-1, 1) == 0, "harus nol"

func test_wrong():
    assert add(2, 2) == 5
```

Jalankan dengan `jmk test`. Tes yang gagal menampilkan nilai di kedua sisinya. Setiap tes berjalan sendiri, jadi satu yang gagal tidak menghentikan yang lain.

```sh
jmk test hitung.jmk add
```

Perintah ini hanya menjalankan tes di `hitung.jmk` yang namanya memuat `add`.

=== vscode | VS Code | Alat

Ekstensinya memberi warna kode, garis merah saat mengetik, tipe saat nama disorot, tombol jalankan, dan perapi kode.

1. Buka **Extensions** di VS Code.
2. Klik `...` di pojok atas panel, lalu pilih **Install from VSIX...**
3. Pilih file [jamak-vscode-0.11.1.vsix](https://github.com/SakuKamiSendiri/jamak/releases/download/v0.11.1/jamak-vscode-0.11.1.vsix) yang sudah diunduh.

`Shift+Alt+F` merapikan kode. Tes bisa dijalankan dari panah di sebelah tombol jalankan.

Saran otomatis setelah titik dan "go to definition" belum ada.

=== bawaan | Fungsi bawaan | Referensi

Bisa dipakai tanpa `import`.

| Fungsi | Hasil |
|---|---|
| `print(...)` | mencetak tanpa ganti baris |
| `println(...)` | mencetak lalu ganti baris |
| `input("Nama: ")` | `str or Error`, satu baris dari pengguna |
| `len(x)` | jumlah isi, atau jumlah karakter |
| `copy(x)` | salinan list, map, set, atau matrix |
| `int(x)`, `float(x)` | mengubah ke angka. Dari teks hasilnya `or Error` |
| `str(x)` | mengubah ke teks |
| `rune(x)` | satu karakter |
| `complex(a, b)` | bilangan kompleks |
| `Error("pesan")` | nilai error |
| `range(...)`, `enumerate(...)`, `zip(...)` | hanya di dalam `for` |

## Fungsi milik list

| Fungsi | Gunanya |
|---|---|
| `append(x)` | tambah di akhir |
| `insert(i, x)` | sisipkan di nomor `i` |
| `extend(items)` | tambah semua isi list lain |
| `pop()`, `pop(i)` | ambil dan hapus satu isi |
| `sort(key=..., reverse=...)` | urutkan |
| `reverse()`, `clear()` | balik urutan, kosongkan |
| `index(x)` | letaknya, `int or None` |
| `count(x)` | berapa kali muncul |

## Fungsi milik map dan set

| Fungsi | Gunanya |
|---|---|
| `m.get(k)` | nilainya, atau `None` |
| `m.get(k, default)` | nilainya, atau cadangan |
| `m.keys()`, `m.values()` | semua kunci atau nilai sebagai list |
| `m.remove(k)`, `m.clear()` | hapus satu atau semua |
| `s.add(x)`, `s.remove(x)`, `s.clear()` | untuk set |

## Fungsi milik teks

| Fungsi | Gunanya |
|---|---|
| `split(sep)`, `join(items)` | pisah dan gabung |
| `strip()` | buang spasi di ujung |
| `lower()`, `upper()` | huruf kecil dan besar, A sampai Z |
| `replace(a, b)` | ganti semua |
| `startswith(x)`, `endswith(x)`, `contains(x)` | memeriksa isi |
| `index(x)`, `count(x)` | letak dan jumlah |
| `runes()` | semua karakter sebagai `list[rune]` |

=== modul-bawaan | Modul bawaan | Referensi

## `math`

`pi`, `e`, `sqrt`, `exp`, `log`, `log2`, `log10`, `pow`, `hypot`, `sin`, `cos`, `tan`, `asin`, `acos`, `atan`, `atan2`, `sinh`, `cosh`, `tanh`, `floor`, `ceil`, `round`, `abs`, `min`, `max`, `sum`, `is_nan`, `seed`, `random`, `randint`, `normal`.

## `matrix`

| Fungsi | Gunanya |
|---|---|
| `zeros(rows, cols)` | berisi nol |
| `identity(n)` | matriks identitas |
| `random(rows, cols)` | acak dari 0 sampai 1 |
| `from_rows(items)` | dari `list[list[float]]` |

Milik matrix: `transpose()`, `sum()`, `row(i)`, `col(j)`, `rows`, `cols`.

## `file` dan `csv`

| Fungsi | Hasil |
|---|---|
| `file.read(path)` | `str or Error` |
| `file.write(path, text)` | `None or Error`, isi lama diganti |
| `file.append(path, text)` | `None or Error` |
| `file.exists(path)` | `bool` |
| `file.lines(path)` | baris demi baris, di dalam `for` |
| `csv.rows(path, sep)` | baris sebagai `list[str]`, di dalam `for` |
| `csv.line(values)` | satu baris CSV sebagai teks |

## `json`

| Fungsi | Hasil |
|---|---|
| `json.loads(text)` | tipe yang diminta `or Error` |
| `json.dumps(x, indent=2)` | teks JSON |

## `parallel`

| Fungsi | Hasil |
|---|---|
| `parallel.map(f, items)` | list hasil, dihitung di semua inti |
| `parallel.cores()` | jumlah inti |

## `time`

| Fungsi | Gunanya |
|---|---|
| `time.time()` | detik sejak 1970 |
| `time.perf_counter()` | mengukur lama proses |
| `time.sleep(seconds)` | menunggu |
| `time.strftime("%Y-%m-%d")` | tanggal dan jam setempat sebagai teks |

## `os`

| Isi | Gunanya |
|---|---|
| `os.args` | argumen program, nomor 0 adalah nama programnya |
| `os.env(name)` | variabel lingkungan, `str or None` |
| `os.exit(code)` | menghentikan program |

=== status | Status dan batasan | Referensi

Jamak versi 0.11 masih beta. Cocok untuk belajar dan bereksperimen, dan sintaksnya masih bisa berubah sebelum versi 1.0.

## Sudah diuji

- Linux, Windows, dan Mac (Apple Silicon). Semua tes otomatis dijalankan di ketiganya setiap kodenya berubah.

## Belum dicoba

- Mac Intel, Linux ARM, dan Google Colab sungguhan.

## Belum ada

- Tipe umum (generics), interface, dan pewarisan.
- Modul jaringan atau HTTP.
- Pemasang paket untuk pustaka Jamak.
- GPU langsung dari Jamak. Pakai PyTorch lewat `use python`.
- Tuple sebagai kunci map.

## Lisensi

Jamak memakai lisensi **MIT**, hak cipta 2026 SakuKamiSendiri dan para kontributor Jamak. Kamu bebas memakai, mengubah, dan membagikannya asal catatan lisensinya disertakan.

Program yang kamu buat dengan Jamak sepenuhnya milikmu. Lisensinya bebas, dan kamu tidak wajib mencantumkan Jamak.

## Tentang kecepatan

Pembersihan memori otomatis masih memakai satu inti, jadi `parallel.map` tidak naik penuh untuk program yang membuat sangat banyak objek. Fungsi teks Python sudah ditulis dengan C, sehingga selisihnya di sana jauh lebih kecil daripada di loop angka.
