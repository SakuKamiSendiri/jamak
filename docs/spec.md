# Spesifikasi: Jamak v1

> Status: v1 selesai, ditambah modul Python. Draf 26, 25 Desember 2026.
> Perubahan dari draf 25: banyak inti prosesor dengan `parallel.map` (FR-090 sampai FR-092).

## 1. Ringkasan

Jamak adalah bahasa pemrograman bertipe statis yang serbaguna, dengan fokus pertama pada data dan AI. Penulisannya mirip Python, ketat dan memakai GC seperti Go, penanganan error-nya mirip Rust, dan hasilnya satu biner native.

Versi 1 membuktikan satu hal: **pengolahan data dan model kecil bisa ditulis semudah di Python, tanpa harus menghindari loop supaya cepat.**

Jamak v1 tidak berusaha menggantikan PyTorch atau NumPy. Inti keduanya sudah ditulis dengan C/C++ dan cepat. Yang digantikan adalah kode Python di sekitarnya: pembersihan data, pembuatan fitur, tokenisasi, dan algoritma buatan sendiri.

## 2. Cara kerja sistem

```
main.jmk + modul lain
   -> parser            (teks menjadi pohon sintaks)
   -> pemeriksa tipe    (salah tipe dan error yang diabaikan ditolak di sini)
   -> pembuat kode C
   -> gcc / clang       (optimasi dan pembuangan kode tak terpakai)
   -> satu file biner
```

Komputer pembuat program membutuhkan compiler C. Komputer yang menjalankan hasilnya tidak membutuhkan Jamak maupun Python.

## 3. Contoh program

Menghitung kemunculan kata di sebuah file:

```
import file
import os

func count_words(path: str) -> map[str, int] or Error:
    counts: map[str, int] = {}
    for line in file.lines(path):
        text = line?
        for word in text.split():
            counts[word] = counts.get(word, 0) + 1
    return counts

func main():
    if len(os.args) < 2:
        println("usage: count <file>")
        return
    match count_words(os.args[1]):
        case Ok(counts):
            for word, total in counts:
                println(word, total)
        case Error(e):
            println("failed:", e)
```

Struct dan nilai yang mungkin kosong:

```
struct User:
    name: str
    email: str or None

func contact(user: User) -> str:
    match user.email:
        case None: return "no email"
        case email: return email
```

## 4. Cerita pengguna

- **CP-1 (P1):** Sebagai pengolah data, saya menulis loop kustom atas data besar dengan sintaks yang akrab dan mendapat program yang jauh lebih cepat daripada Python.
- **CP-2 (P1):** Sebagai penulis program, saya diberi tahu compiler jika lupa menangani kegagalan atau nilai kosong.
- **CP-3 (P1):** Sebagai pembuat alat, saya membagikan satu file kecil yang langsung bisa dijalankan.
- **CP-4 (P1):** Sebagai pengguna baru, saya mendapat pesan error yang menunjukkan baris, penyebab, dan saran perbaikan.
- **CP-5 (P2):** Sebagai pengembang proyek yang membesar, saya memecah kode ke beberapa file.
- **CP-6 (P1):** Sebagai pelajar AI, saya menulis algoritma seperti k-means dan regresi logistik dari nol, lalu menjalankannya pada data sungguhan.

## 5. Kebutuhan fungsional

### Bahasa
- **FR-001:** Tipe dasar: `int` (selalu 64-bit), `float` (selalu 64-bit), `bool`, `str` (UTF-8), `rune` (satu karakter), `complex`, `list[T]`, `map[K, V]`, dan `set[T]`. Tipe berukuran khusus: `int8`, `int16`, `int32`, `uint8`, `uint16`, `uint32`, `uint64`, dan `float32`.
- **FR-002:** Tipe variabel lokal ditebak dari nilainya, kecuali untuk `[]` dan `{}` kosong yang harus ditulis tipenya. Parameter, kembalian fungsi, dan field struct wajib ditulis tipenya.
- **FR-003:** Kata kunci: `func`, `struct`, `if`, `elif`, `else`, `for`, `in`, `while`, `break`, `continue`, `return`, `assert`, `match`, `case`, `import`, `and`, `or`, `not`, `lambda`, `True`, `False`, `None`.
- **FR-004:** Struct berisi field bertipe dan disalin saat diberikan ke variabel lain. `list` dan `map` dibagi, seperti di Python.
- **FR-005:** Struct boleh memuat dirinya sendiri lewat `list` atau `map`, sehingga pohon dan graf bisa dibuat. Memuat dirinya sendiri secara langsung ditolak, karena ukurannya tidak akan ada habisnya.
- **FR-006:** `int` otomatis menjadi `float`, dan keduanya otomatis menjadi `complex`. Konversi lain harus eksplisit, misalnya `int(pixel)`. Angka yang ditulis langsung mengikuti tipe yang dibutuhkan, dan ditolak jika tidak muat.
- **FR-007:** `import nama` memuat modul standar atau file `nama.jmk` di proyek yang sama. Import melingkar ditolak.

- **FR-023:** `/` selalu menghasilkan `float`, `//` menghasilkan `int` yang dibulatkan ke bawah, dan `%` mengikuti aturan Python.
- **FR-024:** Pembagian `int` dengan nol menghentikan program, termasuk lewat `/`. Pembagian `float` dengan nol mengikuti standar IEEE 754.
- **FR-025:** `str` tidak bisa diubah. `len()` pada `str` menghitung karakter Unicode, bukan byte. Pengambilan karakter dengan `s[i]` belum ada di v1.
- **FR-026:** `map` mempertahankan urutan masuk, seperti di Python. Kunci hanya boleh `int`, `bool`, atau `str`.
- **FR-027:** `range()` bisa dipakai di `for`.
- **FR-028:** `print()` mencetak tanpa ganti baris, `println()` mencetak lalu ganti baris. Beberapa nilai dipisahkan satu spasi. Berbeda dengan Python, `print()` tidak menambah ganti baris.
- **FR-029:** Fungsi bawaan tanpa import hanya `print`, `println`, `len`, `range`, `copy`, dan konversi tipe. Fungsi lain ada di modul yang harus di-`import`.
- **FR-030:** Variabel yang dibuat di dalam blok hanya ada di blok itu. Variabel loop tidak boleh memakai nama yang sudah ada. Tipe variabel tidak bisa berubah.
- **FR-031:** Kondisi harus `bool`. `if x:` untuk `x` bertipe `int` ditolak, tulis `if x != 0:`. Perbandingan berantai seperti `1 < x < 3` ditolak, tulis `1 < x and x < 3`.
- **FR-032:** Ekspresi selalu dihitung dari kiri ke kanan. `else if` ditolak dengan saran memakai `elif`.
- **FR-033:** Variabel lokal dan `import` yang tidak pernah dipakai menggagalkan compile. Nama yang diawali `_` dikecualikan.
- **FR-036:** Kode yang tidak mungkin dijalankan ditolak. Hasil fungsi yang tidak dipakai ditolak, kecuali ditulis `_ = f()`.
- **FR-037:** Struct dibuat dengan `User("Ana", 20)` atau `User(name="Ana", age=20)`. Field tanpa nilai bawaan wajib diisi.
- **FR-038:** Indeks negatif menghitung dari belakang, seperti di Python. `list * n` mengulang isi list.
- **FR-039:** Metode `list`: `append`, `pop`, `sort`. Metode `str`: `split`, `strip`, `lower`, `upper`, `replace`, `startswith`, `endswith`, `contains`, `join`. `lower` dan `upper` hanya mengubah huruf A sampai Z.
- **FR-040:** Dalam `for x in items`, `x` bertipe struct adalah salinan. Mengubah field-nya ditolak, karena perubahannya akan hilang.
- **FR-041:** `rune` dibuat dengan `rune("A")`, dan `text.runes()` menghasilkan `list[rune]`. `int(c)` memberi nomor Unicode-nya.
- **FR-042:** Bilangan imajiner ditulis dengan `j`, misalnya `3 + 4j`. Bagiannya dibaca lewat `z.real` dan `z.imag`.

### Error dan nilai kosong
- **FR-008:** Fungsi yang bisa gagal bertipe kembalian `T or Error`. Jika tidak ada nilai yang dikembalikan, tipenya `None or Error`.
- **FR-009:** `?` mengambil nilai jika berhasil dan meneruskan error ke pemanggil jika gagal. Hanya boleh dipakai di fungsi yang kembaliannya memuat `Error`.
- **FR-010:** Hasil `T or Error` yang tidak dipakai menggagalkan compile.
- **FR-011:** Nilai yang mungkin kosong bertipe `T or None`, dan harus diperiksa sebelum dipakai. Tipe biasa tidak pernah berisi `None`.
- **FR-012:** `match` wajib menangani semua kemungkinan.
- **FR-013:** Kesalahan program (indeks di luar batas, kunci `map` tidak ada saat dibaca dengan `[]`, `int` meluap, pembagian `int` dengan nol) menghentikan program dengan pesan berisi file dan baris.
- **FR-043:** Hasil `T or Error` tidak bisa diabaikan dengan `_ = f()`. Mengabaikannya harus terlihat, lewat `case Error(_):`.
- **FR-044:** `T or None or Error` boleh dipakai, dengan urutan itu. `x == None` boleh dipakai untuk memeriksa, tetapi mengambil isinya tetap lewat `match`.
- **FR-045:** `match` juga menerima bilangan bulat, `str`, `rune`, dan `bool`. Kemungkinan lain ditangani dengan `case _:`.
- **FR-046:** `int("12")` dan `float("1.5")` menghasilkan `int or Error` dan `float or Error`.
- **FR-047:** `main()` boleh ditulis `func main() -> None or Error:`. Error yang keluar ditampilkan, dan program berakhir dengan kode 1.
- **FR-048:** `a, b = b, a` menghitung semua nilai lebih dulu, baru mengisi variabelnya.
- **FR-049:** Kunci `map` dan isi `set` boleh bilangan bulat, `str`, `rune`, atau `bool`. `{"a": 1}` membuat map, `{1, 2}` membuat set, dan `{}` kosong wajib ditulis tipenya. `set` juga mempertahankan urutan masuk.
- **FR-050:** Metode `map`: `get(k)`, `get(k, default)`, `remove`, `keys`, `values`. Metode `set`: `add`, `remove`. Menghapus kunci yang tidak ada tidak dianggap kesalahan.
- **FR-051:** `x in y` dan `x not in y` berlaku untuk `list`, `map`, `set`, dan `str`.
- **FR-052:** Isi modul dipakai dengan nama modulnya, misalnya `shapes.area(b)` dan tipe `shapes.Box`. Hanya file yang dijalankan yang boleh punya `main`.
- **FR-053:** `file.lines()` dan `csv.rows()` hanya bisa dipakai di `for`, dan setiap isinya bertipe `... or Error`. File selalu ditutup saat keluar dari loop. Pemisah kolom CSV bisa diganti: `csv.rows(path, ";")`. `csv.line(values)` membuat satu baris CSV.

### Memori
- **FR-014:** `str`, `list`, dan `map` dikelola GC. Pengguna tidak pernah membebaskan memori sendiri.
- **FR-015:** GC tidak memeriksa isi `list[int]`, `list[float]`, `list[bool]`, dan `matrix`, sehingga data angka yang besar tidak memperlambatnya.
- **FR-016:** Data yang saling menunjuk tetap dibersihkan.

### Library standar
- **FR-017:** `os`: `args`, `env`, dan `exit`.
- **FR-018:** `file`: `read`, `write`, `append`, `exists`, dan `lines` yang membaca per baris tanpa memuat seluruh isinya.
- **FR-019:** `csv`: `rows` membaca CSV bertahap menjadi `list[str]`, termasuk nilai di dalam tanda kutip dan yang memuat ganti baris. Baris kosong dilewati.
- **FR-034:** `math`: `pi`, `e`, `sqrt`, `exp`, `log`, `log2`, `log10`, `pow`, fungsi trigonometri, `floor`, `ceil`, `round`, `is_nan`, `abs`, `min`, `max`, `sum`, serta bilangan acak `seed`, `random`, `randint`, dan `normal`.
- **FR-035:** `matrix`: tipe `matrix.Matrix` berisi `float` yang rapat di memori. Dibuat dengan `zeros`, `identity`, `random`, atau `from_rows`. Metodenya `transpose`, `sum`, `row`, dan `col`, ukurannya `rows` dan `cols`.
- **FR-054:** `m[i, j]` membaca dan mengubah satu elemen. `a @ b` adalah perkalian matriks, sedangkan `+ - * /` bekerja per elemen, juga dengan satu angka. Ukuran yang tidak cocok menghentikan program.

### Alat
- **FR-020:** `jmk build main.jmk` menghasilkan biner.
- **FR-021:** `jmk run main.jmk` meng-compile lalu langsung menjalankan.
- **FR-022:** `jmk check main.jmk` memeriksa tanpa menghasilkan biner.

### Modul Python
- **FR-055:** `jmk build --python nama.jmk` menghasilkan modul yang bisa di-`import` dari Python yang sama versinya. Semua fungsi di file itu terlihat, kecuali `main` dan yang namanya diawali `_`.
- **FR-056:** Tipe diubah otomatis: `list`, `dict`, `set`, dan `None` seperti namanya, struct menjadi `dict`, dan `matrix.Matrix` menjadi array NumPy. Isinya disalin, jadi data milik Python tidak pernah berubah. Array NumPy satu dimensi diterima sebagai `list`.
- **FR-057:** `Error` menjadi exception `nama.Error`. Kesalahan program menjadi `RuntimeError` berisi file dan baris, sehingga Python tidak ikut berhenti. Nilai yang salah tipe menjadi `TypeError`.
- **FR-058:** Thread Python lain tetap berjalan selama fungsi Jamak bekerja. Panggilan ke modul Jamak yang sama dari beberapa thread dikerjakan bergantian.
- **FR-059:** Setelah baris `use python`, import ditulis sama seperti di Python: `import pandas as pd`, `import os.path`, `from sklearn.cluster import KMeans, DBSCAN`. Import sebelum baris itu adalah modul Jamak atau file sendiri. `import *` dan import yang tidak dipakai ditolak.
- **FR-060:** Hasilnya bertipe `python.Object`. Nama, fungsi, nilai bernama, `[]`, operator, `in`, `for`, dan `if` bekerja seperti di Python, dan salah tipe baru diketahui saat program berjalan.
- **FR-061:** Nilai Jamak otomatis menjadi objek Python. Sebaliknya terjadi saat tipenya diminta, misalnya `mean: float = df["x"].mean()` atau `float(...)`, `int(...)`, `str(...)`.
- **FR-062:** Exception Python menghentikan program dengan file dan baris. Dengan `?` di belakang ekspresinya, exception menjadi `Error`.
- **FR-063:** Program yang memakai package Python dijalankan oleh Python. `jmk build` menghasilkan satu skrip yang membutuhkan versi Python yang sama beserta package-nya, bukan biner mandiri.
- **FR-064:** `x[1:3]`, `x[:2]`, dan `x[-2:]` mengambil potongan `list` atau `str`, dengan aturan batas seperti Python. Potongan `list` adalah salinan, dan potongan `str` menghitung karakter. Untuk objek Python, langkah dan beberapa dimensi juga bisa: `a[::2]`, `df.iloc[:, 0:2]`.
- **FR-065:** Fungsi Jamak bisa diberikan ke Python dengan menyebut namanya: `df["x"].apply(size)`. `Error` dari fungsi itu menjadi exception Python. Python hanya boleh memanggilnya dari thread yang sama.
- **FR-066:** `&`, `|`, `^`, dan `~` berlaku untuk bilangan bulat dan objek Python, dengan urutan pengerjaan seperti Python. Untuk `bool` ditolak dengan saran `and` dan `or`.
- **FR-067:** Kode boleh ditulis di luar fungsi dan jalan dari atas ke bawah. Satu file memakai kode bebas atau `func main()`, tidak keduanya. Fungsi tidak bisa memakai variabel dari kode bebas, `?` boleh dipakai di sana, dan `return` tidak. File yang di-`import` hanya boleh berisi `struct`, `func`, dan konstanta.
- **FR-068:** Di Windows 10 ke atas (64-bit), `jmk build` menghasilkan `.exe` yang tidak membutuhkan Jamak. Teks di layar, nama file, argumen, dan variabel lingkungan memakai UTF-8, dan akhir baris keluaran tetap `\n`. Program dengan `use python` menjadi skrip `.py`.
- **FR-069:** Saat berjalan di dalam Python, `print` dan `println` menulis ke `sys.stdout`, sehingga urut dengan `print` milik Python dan tampil di notebook semua sistem.
- **FR-070:** `f"nilai {x:.2f}"` memasukkan nilai ke dalam teks. `{{` dan `}}` menulis kurung kurawal. Format setelah `:` sama dengan Python, untuk bilangan, `str`, `rune`, `bool`, dan objek Python. Format yang salah ditolak compiler. f-string tanpa `{}` ditolak. `!r` dan `{x=}` tidak ada.
- **FR-071:** `struct` boleh berisi `func` dengan `self` sebagai parameter pertama, dipanggil `u.greet()`. Fungsi yang mengubah field `self` mengubah variabel aslinya, dan ditolak jika dipanggil pada salinan, misalnya item dari `for u in users`. `self` sendiri tidak bisa diganti. Fungsi ditulis setelah semua field.
- **FR-072:** Parameter dan field struct boleh punya nilai bawaan berupa nilai tetap: `func f(a: int, sep: str = ",")`. Nilai bawaan dibuat baru di setiap panggilan, jadi `[]` tidak terbagi antar panggilan seperti di Python. Semua fungsi Jamak bisa dipanggil dengan nama parameter: `f(1, sep=";")`.
- **FR-073:** `[x * 2 for x in data if x > 0]` membuat `list`. `{...}` membuat `set`, dan `{k: v for ...}` membuat `map`. Boleh berisi beberapa `for` dan `if`. Variabelnya hanya ada di dalam kurung itu.
- **FR-074:** Tuple ditulis `(1, "a")` dengan tipe `(int, str)`. Fungsi bisa mengembalikan beberapa nilai: `return a, b`, lalu diterima dengan `x, y = f()`. Isinya dibaca dengan nomor tetap, `t[0]`, dan tidak bisa diubah. Objek Python juga bisa dibagi: `x_train, x_test = split(data)`.
- **FR-075:** `func(int) -> int` adalah tipe untuk nilai berupa fungsi. Isinya nama fungsi atau `lambda x: x + n`. Tipe `lambda` harus diketahui dari tempat pemakaiannya. Variabel luar disalin saat `lambda` dibuat, jadi perubahan sesudahnya tidak terlihat, berbeda dengan Python. `list`, `map`, dan `set` tetap dibagi. `lambda` juga bisa diberikan ke Python, dan parameternya menjadi `python.Object`.
- **FR-076:** `items.sort(key=lambda p: p.age, reverse=True)`. Kuncinya bilangan, `str`, `rune`, `bool`, atau tuple dari tipe itu. Urutannya stabil.
- **FR-077:** Nama huruf besar semua dengan nilai tetap di luar fungsi, misalnya `RATE = 0.1`, adalah konstanta. Konstanta bisa dipakai di semua fungsi, dan oleh file lain lewat `config.RATE`. Konstanta tidak bisa diganti, dan isi `list`, `map`, atau `set`-nya tidak bisa diubah lewat namanya. File yang di-`import` boleh berisi konstanta.
- **FR-078:** `for i, x in enumerate(items, start=1):` dan `for a, b in zip(x, y):`, juga `for i, (a, b) in ...`. `zip` menghentikan program jika panjang listnya berbeda. Keduanya hanya bisa dipakai di `for`.
- **FR-079:** `x ** y` mengikuti urutan pengerjaan Python. Pangkat `int` menghasilkan `int`, sehingga pangkat negatif ditolak.
- **FR-080:** `a if syarat else b`. Kedua sisi harus bertipe sama, atau salah satunya `None`.
- **FR-081:** `input("Nama: ")` menghasilkan `str or Error`. Error muncul jika masukan sudah habis atau bukan UTF-8.
- **FR-082:** Teks di antara tiga tanda kutip boleh berisi beberapa baris. Di awal file, fungsi, dan `struct`, teks seperti itu menjadi keterangan dan tidak dijalankan.
- **FR-083:** `time.time()` memberi detik sejak 1970, `time.perf_counter()` untuk mengukur lama proses, `time.sleep(detik)` untuk menunggu, dan `time.strftime("%Y-%m-%d")` untuk menulis tanggal menurut waktu setempat. Detik lain bisa diberikan sebagai nilai kedua. Nama hari dan bulan selalu bahasa Inggris. Kode yang tidak dikenal ditolak compiler jika teksnya ditulis langsung.
- **FR-084:** `json.loads(text)` menghasilkan `T or Error`, dengan `T` dari tipe yang diminta: `users: list[User] = json.loads(text)?`. Field tanpa isi memakai nilai bawaannya, atau `None` jika boleh. Selain itu menjadi `Error`. Field yang tidak dikenal dilewati. Pesan `Error` menyebut baris dan letaknya, misalnya `users[2].age`. `json.dumps(x, indent=2)` menulis `struct` sebagai object, tuple dan `set` sebagai list. Kunci `map` harus `str` atau `int`. `nan` dan `inf` menghentikan program, karena tidak ada di JSON.
- **FR-085:** `list` punya `insert`, `extend`, `reverse`, `clear`, `pop(i)`, `index`, dan `count`. `index` menghasilkan `int or None`, juga pada teks. Teks punya `count`. `map` dan `set` punya `clear`.
- **FR-086:** `jmk check --json file.jmk` membaca kode dari stdin, lalu menulis semua error dan tipe setiap nama sebagai JSON untuk editor. File tanpa kode yang bisa dijalankan tidak dianggap salah di sini. Ekstensi VS Code memakainya untuk garis merah dan keterangan tipe, sehingga pesannya sama dengan di terminal.
- **FR-087:** `==` dan `!=` membandingkan isi `list`, `map`, `set`, tuple, dan `struct` bertipe sama, sampai ke bagian terdalamnya. Urutan isi `map` dan `set` tidak berpengaruh. Nilai `T or None` bisa langsung dibandingkan dengan `T`: `items.index(3) == 2`. Tipe yang memuat fungsi atau objek Python tidak bisa dibandingkan begitu. `in`, `index`, dan `count` di `list` mengikuti aturan yang sama.
- **FR-088:** `assert syarat, pesan` menghentikan program jika syaratnya salah, lalu menampilkan tulisan syarat dan nilai kedua sisinya. `jmk test [file atau folder] [nama]` menjalankan semua fungsi `test_...`, masing-masing sebagai proses sendiri. Tes tidak punya parameter, dan gagal jika program berhenti atau hasilnya `Error`. Kode di luar fungsi tidak dijalankan. Kode keluarnya 1 jika ada yang gagal.
- **FR-089:** `jmk fmt` merapikan spasi, indentasi, baris kosong, dan tanda kutip dengan satu gaya tanpa pengaturan. Pembagian baris tidak diubah. Hasilnya diperiksa berisi token dan komentar yang sama sebelum ditulis, dan file yang salah tulis tidak disentuh.
- **FR-090:** `parallel.map(f, items)` menjalankan `f` untuk setiap item di semua inti prosesor, dan hanya berjalan paralel jika ditulis seperti ini. `items` adalah list atau `range(...)`. Hasil, keluaran `print`, error, dan bilangan acaknya sama berapa pun jumlah intinya, menurut urutan item. Jika `f` menghasilkan `T or Error`, hasilnya `list[T] or Error` dengan error dari item paling awal. `parallel.cores()` adalah jumlah intinya, dan `JMK_THREADS` membatasinya.
- **FR-091:** Compiler menolak `f` yang mengubah nilai dari luar, termasuk item yang diterimanya dan lewat fungsi lain yang dipanggilnya. Yang juga ditolak: memakai Python, `input`, `math.seed`, dan fungsi yang baru diketahui saat program berjalan. Pesannya menyebut baris penyebabnya.
- **FR-092:** Operasi `matrix` yang besar memakai semua inti tanpa diminta, karena hasilnya sama persis.

## 6. Kasus tepi

- File kosong, tidak ditemukan, atau tanpa izin baca.
- Teks yang bukan UTF-8 valid: menjadi `Error`.
- Akhir baris Windows (CRLF) dan penanda BOM di awal file.
- Campuran tab dan spasi pada indentasi: ditolak dengan pesan yang jelas.
- `?` dipakai di `main()` yang tidak mengembalikan `Error`: ditolak compiler.
- Mengubah `list` atau `map` saat sedang di-loop: menghentikan program dengan pesan.
- Nama modul proyek sama dengan modul standar: ditolak compiler.

## 7. Kriteria sukses

Pembanding dijalankan di komputer yang sama. Hasil lengkap ada di `plan.md`.

- **SC-001:** Benchmark komputasi (loop angka) minimal 20x lebih cepat daripada CPython.
- **SC-002:** Benchmark yang sama tidak lebih dari 2x waktu versi Go.
- **SC-003:** Merangkum CSV 1 GB minimal 5x lebih cepat daripada Python dengan modul `csv`.
- **SC-004:** Biner perangkum CSV, termasuk GC, berukuran di bawah 1 MB di Linux.
- **SC-005:** Semua program yang harus ditolak menghasilkan pesan dengan file dan nomor baris.
- **SC-006:** Semua tes lolos AddressSanitizer, dan program yang terus membuat data sementara memakai RAM yang stabil.
- **SC-007:** Tiga program nyata selesai ditulis dengan Jamak: perangkum CSV, k-means, dan regresi logistik.
- **SC-008:** k-means di SC-007 minimal 20x lebih cepat daripada Python murni. Hasilnya juga dicatat terhadap NumPy, tanpa target.

| Kriteria | Hasil | |
|---|---|---|
| SC-001 | 18x sampai 48x. `fib` dan `sieve` berada di sekitar batas 20x | Sebagian |
| SC-002 | 0,6x sampai 1,6x waktu Go | Terpenuhi |
| SC-003 | 8,3x | Terpenuhi |
| SC-004 | 31 KB | Terpenuhi |
| SC-005 | Diperiksa oleh tes `reject` | Terpenuhi |
| SC-006 | Lolos, RAM sekitar 5 MB untuk 20 juta teks sementara | Terpenuhi |
| SC-007 | `bench/csv`, `examples/kmeans.jmk`, `examples/logistic.jmk` | Terpenuhi |
| SC-008 | 32x lebih cepat daripada Python murni, setara NumPy | Terpenuhi |

## 8. Di luar v1

Urutan rencana setelah v1:

1. Mengirim list angka ke Python sebagai array NumPy tanpa membuat `list`, dan paket yang bisa dipasang dengan `pip`.
2. Perkalian matriks lewat BLAS.
3. Format Parquet dan Apache Arrow, JSON.
4. Interface dan generic buatan pengguna.
5. HTTP dan pengelola package.

Pelatihan model di GPU belum direncanakan.

## 9. Keputusan yang masih terbuka

Belum ada.

Sudah diputuskan: compiler ditulis dengan Go (lihat `plan.md`), dan memori selalu memakai GC.
