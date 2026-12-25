# Rencana Teknis: Jamak v1

> Draf 11, 25 Desember 2026. Mengacu ke `spec.md` draf 20 dan `constitution.md` versi 0.5.

## 1. Keputusan utama

| Hal | Pilihan | Alasan |
|---|---|---|
| Bahasa compiler | Go, hanya library standar | Compile cepat, tidak ada dependensi, mudah dipelajari |
| Parser | Ditulis tangan: recursive descent, Pratt untuk ekspresi | Pesan error lebih mudah dibuat jelas daripada dengan generator parser |
| Keluaran | Satu file C11 | gcc/clang mengurus optimasi dan dukungan berbagai prosesor |
| Runtime | File C kecil, ditanam ke `jmk` dengan `go:embed` | Pengguna cukup memasang satu file `jmk` dan compiler C |
| `list[T]`, `map[K, V]` | Kode C dibuat khusus untuk setiap tipe yang dipakai | Cepat, tanpa pembungkusan nilai |
| Memori | GC mark-and-sweep buatan sendiri, tidak memindahkan objek | Kecil, tanpa dependensi, dan cocok dengan kode C yang dihasilkan |
| Platform | Linux, macOS, dan Windows | Di Windows, C di-compile oleh Zig dari paket pip `ziglang`, karena gcc di sana sering lama atau 32-bit |

## 2. Alur compiler

```
.jmk -> lexer -> parser -> modul -> pemeriksa tipe -> pembuat C -> gcc/clang -> biner
```

- **Lexer:** mengubah indentasi menjadi token `INDENT` dan `DEDENT`, menolak campuran tab dan spasi.
- **Parser:** menghasilkan pohon sintaks. Setelah satu error, parser lanjut ke pernyataan berikutnya supaya beberapa error bisa dilaporkan sekaligus.
- **Modul:** mencari file yang di-`import` dan menolak import melingkar.
- **Pemeriksa tipe:** menebak tipe lokal, memeriksa `?`, `match`, `None`, dan hasil yang diabaikan.
- **IR:** tidak dibutuhkan lagi, karena GC menghapus kebutuhan menyisipkan `retain` dan `release`. Pembuat C bekerja langsung dari pohon sintaks yang sudah bertipe.
- **Pembuat C:** menerjemahkan pohon bertipe apa adanya, dan menyimpan setiap operasi ke variabel sementara supaya urutan hitungnya pasti.

## 3. Susunan folder

```
jamak/
  cmd/jmk/            perintah build, run, check
  internal/
    source/           isi file dan posisi baris
    diag/             format pesan error
    lexer/  ast/  parser/
    module/
    types/  check/
    cgen/
    toolchain/        mencari dan memanggil gcc/clang
  runtime/c/          jmk.h, jmk.c
  std/                deklarasi os, file, csv
  tests/
    run/              program dan keluaran yang diharapkan
    reject/           program yang harus ditolak dan pesannya
  bench/
```

## 4. Bentuk nilai di C

| Jamak | C |
|---|---|
| `int`, `float`, `bool` | `int64_t`, `double`, `bool` |
| `str` | pointer ke objek: panjang, isi. Tidak bisa diubah |
| `list[T]` | pointer ke objek: panjang, kapasitas, isi |
| `map[K, V]` | pointer ke tabel hash yang mempertahankan urutan masuk |
| `struct` | `struct` C biasa |
| `T or None` | `{ bool ada; T nilai; }` |
| `T or Error` | `{ bool ok; T nilai; jmk_error galat; }` |

`int` dihitung dengan `__builtin_add_overflow` dan sejenisnya, supaya luapan terdeteksi dengan biaya kecil.

## 5. GC

- **Kapan jalan:** saat memori terpakai sudah dua kali lipat dari sisa pembersihan terakhir, mirip aturan bawaan Go.
- **Mencari yang masih dipakai:** isi stack dan register diperiksa secara konservatif, artinya nilai yang tampak seperti alamat dianggap alamat. Isi heap diperiksa dengan cara yang sama, tetapi hanya untuk tipe yang memang memuat alamat.
- **Data angka:** diberi tanda tanpa pointer, sehingga isinya dilewati. `list[float]` berisi 100 juta angka hanya dihitung sebagai satu objek.
- **Penandaan memakai antrean, bukan rekursi,** supaya struktur yang sangat dalam tidak menghabiskan stack.
- **Program berhenti sejenak** selama GC bekerja. Ini cukup untuk olah data. GC bertahap baru dipertimbangkan jika Jamak dipakai untuk server.

Konsekuensi yang diterima: sesekali objek yang sudah tidak dipakai bertahan lebih lama karena ada angka yang kebetulan mirip alamat.

## 6. Data dan AI

- `list[float]` dan `matrix` disimpan rapat, sehingga gcc bisa memakai instruksi vektor.
- Pemeriksaan batas indeks tetap ada. Biayanya diukur di T6 sebelum dioptimalkan.
- Perkalian matriks di v1 ditulis sendiri dengan pembagian blok. BLAS menyusul setelah v1.

## 7. Pesan error

```
main.jmk:4:12: error: this result may be an Error and is not handled
    file.write("out.txt", text)
    ^^^^^^^^^^^^^^^^^^^^^^^^^^^
help: add `?` to pass the error on, or use `match`
```

Kesalahan dari gcc/clang tidak boleh sampai ke pengguna. Jika terjadi, itu bug `jmk` dan ditampilkan sebagai bug internal.

## 8. Ukuran biner

Dibuat dengan `-O2 -ffunction-sections -fdata-sections` dan `--gc-sections` (di macOS `-dead_strip`), lalu simbol dibuang. Target 1 MB dihitung dengan libc sistem yang di-link dinamis.

## 9. Tahapan

Setiap tahap menghasilkan sesuatu yang bisa dijalankan.

Status: **semua tahap (T1 sampai T6) selesai** pada 24 Desember 2026, ditambah tipe angka berukuran khusus, `rune`, dan `complex`. IR dibatalkan karena memori memakai GC.

Hasil ukur T2 (mesin cloud 2 inti, gcc 13.3, Go 1.27.5, Python 3.13, ulangi dengan `python3 bench/run.py`):

| Program | Jamak | Go | Python | Dibanding Python | Waktu dibanding Go |
|---|---|---|---|---|---|
| collatz | 0,314 s | 0,303 s | 8,77 s | 28x lebih cepat | 1,03x |
| mandelbrot | 0,030 s | 0,032 s | 1,01 s | 33x lebih cepat | 0,93x |
| fib | 0,045 s | 0,049 s | 0,94 s | 21x lebih cepat | 0,91x |
| primes | 0,083 s | 0,084 s | 1,43 s | 17x lebih cepat | 0,99x |

SC-002 terpenuhi. SC-001 terpenuhi di tiga dari empat program: `primes` hanya 17x, di bawah target 20x, dan Go di program yang sama juga 17x.

Hasil ukur T3, mesin yang sama:

| Program | Jamak | Go | Python | Dibanding Python | Waktu dibanding Go |
|---|---|---|---|---|---|
| sieve (list besar) | 0,072 s | 0,062 s | 1,22 s | 17x lebih cepat | 1,16x |
| trees (banyak objek kecil) | 0,069 s | 0,041 s | 1,39 s | 20x lebih cepat | 1,68x |
| words (olah teks) | 0,077 s | 0,086 s | 0,21 s | 3x lebih cepat | 0,89x |

Olah teks hanya 3x lebih cepat, karena fungsi teks Python sudah ditulis dengan C.

Hasil ukur T5, merangkum CSV 1 GB per kota, mesin yang sama:

| | Waktu | RAM puncak |
|---|---|---|
| Jamak | 2,84 s | 6 MB |
| Go (`encoding/csv`) | 5,62 s | 7 MB |
| Python (`csv`) | 23,55 s | 12 MB |
| pandas | 11,63 s | tidak diukur |
| Polars, 1 inti | 1,81 s | tidak diukur |
| Polars, 2 inti | 1,43 s | tidak diukur |

SC-003 terpenuhi (8,3x, target 5x). SC-004 terpenuhi (biner 31 KB, target 1 MB). Polars tetap lebih cepat untuk rangkuman yang bisa ditulis dengan fungsi bawaannya. Ulangi dengan `bench/csv/make.py` dan program di folder yang sama.

Hasil ukur T6, mesin yang sama:

| | Jamak | Go | Python | NumPy |
|---|---|---|---|---|
| k-means, 100.000 titik, 10 putaran | 0,19 s | 0,14 s | 5,93 s | 0,23 s |
| 10x perkalian matriks 1000x1000, 1 inti | 1,48 s | tidak diukur | tidak diukur | 0,54 s |

Waktu k-means untuk NumPy tidak termasuk pembuatan data, sedangkan yang lain termasuk. Hasil `kmeans.jmk` pada data Iris sama dengan scikit-learn, dan bobot `logistic.jmk` sama dengan NumPy sampai 13 digit. Perkalian matriks masih kalah dari BLAS, sesuai perkiraan.

Perbaikan setelah v1, mesin yang sama:

| | Sebelum | Sesudah | Cara |
|---|---|---|---|
| `jmk run` program kecil | 1,2 s | 0,07 s | Runtime C di-compile sekali lalu disimpan di cache |
| 10x perkalian matriks 1000x1000 | 1,48 s | 0,68 s | Data dirapatkan per blok, AVX2/AVX-512/NEON (NumPy: 0,54 s) |
| `primes` dibanding Python | 17x sampai 24x | 30x sampai 33x | Pembagian 32-bit jika nilainya cukup kecil |
| `words` | 0,075 s | 0,054 s | Sambungan teks memakai tempat kosong di belakangnya |
| Modul `fitur` (contoh Python) | 0,45 s | 0,17 s | Sama, ditambah `for c in text.runes()` tanpa list |

Objek Python di dalam Jamak dibungkus objek GC. Objek sementara dilepas segera setelah dipakai, variabel yang tidak dibagikan dilepas di akhir bloknya (`internal/cgen/owners.go`), sisanya oleh GC. RAM proses ikut dipantau, karena GC tidak tahu ukuran data milik Python. Uji 3.000 array NumPy berisi 2 juta angka memakai 115 MB.

Runtime bisa di-compile untuk ARM (Linux dan macOS), tetapi belum pernah dijalankan di ARM.

Perkalian matriks sekarang memakai FMA jika ada, sehingga digit terakhirnya bisa berbeda di prosesor lama.

| Tahap | Isi | Selesai jika |
|---|---|---|
| **T1. Kerangka** | `println("hello")` melewati seluruh alur | `jmk run hello.jmk` jalan, tes otomatis aktif |
| **T2. Angka** | `int`, `float`, `bool`, fungsi, `if`, `while`, `for` atas `range` | SC-001 dan SC-002 diukur |
| **T3. Heap** | GC, `str`, `list`, `struct`, aturan ketat FR-033 | Tes lolos dengan GC dipaksa jalan di setiap alokasi, RAM stabil |
| **T4. Kegagalan** | `T or Error`, `T or None`, `?`, `match` | Program yang mengabaikan error ditolak |
| **T5. Data nyata** | `map`, `import`, `os`, `file`, `csv` | Perangkum CSV jalan, SC-003 dan SC-004 diukur |
| **T6. AI dasar** | `math`, `matrix`, perapian pesan error | k-means dan regresi logistik jalan, SC-008 diukur |

T2 sengaja mengukur kecepatan lebih awal. Jika targetnya meleset, rancangan masih murah untuk diubah.

## 10. Pengujian

- `tests/run`: keluaran program dibandingkan dengan file `.out`.
- `tests/reject`: komentar `# error: ...` di baris yang salah dibandingkan dengan pesan compiler.
- Semua tes `run` diulang dengan AddressSanitizer dan UndefinedBehaviorSanitizer.
- Mode uji GC: pembersihan dipaksa di setiap alokasi, dan memori yang dibebaskan diisi nilai sampah. Objek yang salah dibebaskan langsung ketahuan.
- Fuzzing bawaan Go untuk lexer dan parser: masukan apa pun tidak boleh membuat `jmk` crash.
- Benchmark disimpan di `bench/` beserta versi Python dan Go-nya.

## 10a. Banyak thread

- Thread dibuat sekali, lalu menunggu pekerjaan berikutnya. Item dibagikan menurut urutan, jadi saat satu item gagal, semua item sebelumnya tetap selesai dan error yang dilaporkan selalu yang paling awal.
- GC tetap satu untuk semua thread. Setiap thread mengalokasi dari halamannya sendiri tanpa kunci. GC berjalan saat semua thread berhenti di alokasi. Thread yang lama menghitung tanpa mengalokasi tidak ditunggu: batas memorinya dinaikkan dulu. Memberi tanda alamat (marking) masih memakai satu inti.
- Pemeriksaan keamanan ada di `internal/check/parallel.go`. Asal setiap nilai yang bisa diubah dilacak di dalam dan antarfungsi. Jika tidak pasti, programnya ditolak.
- Diuji dengan ThreadSanitizer, juga dengan GC dipaksa di setiap alokasi.

## 11. Risiko

| Risiko | Penanganan |
|---|---|
| GC membebaskan objek yang masih dipakai | Mode uji GC di atas, dijalankan pada semua tes |
| GC lambat untuk banyak objek kecil | Diukur di T3 terhadap Go dan Python |
| Jamak kalah dari NumPy untuk operasi matriks | Diakui sejak awal. Fokusnya logika kustom, dan BLAS menyusul |
| Cakupan membengkak | Fitur baru masuk daftar setelah v1, bukan ke tahap yang sedang berjalan |

## 12. Kesesuaian dengan konstitusi

Semua prinsip terpenuhi. Prinsip 7 (klaim harus diukur) ditangani di T2, T5, dan T6. Belum ada angka performa yang boleh diklaim sebelum itu.
