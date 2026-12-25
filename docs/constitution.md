# Konstitusi Proyek: Jamak

> Versi 0.5, 24 Desember 2026.
> Perubahan dari 0.4: fokus pertama data dan AI, memori memakai GC, compiler lebih ketat.

Dokumen ini berisi prinsip yang dipakai untuk memutuskan setiap fitur. Jika sebuah fitur melanggar prinsip, fiturnya yang berubah, bukan prinsipnya.

## Prinsip

### 1. Data dan AI lebih dulu
Jamak tetap bahasa serbaguna, tetapi keputusan diambil demi olah data dan AI lebih dulu: loop angka yang cepat, tabel besar, dan logika kustom yang lambat jika ditulis sebagai fungsi Python. Jika dua fitur sama-sama baik, yang membantu data dan AI didahulukan.

### 2. Terasa akrab bagi pengguna Python
Kata kunci berbahasa Inggris dan mengikuti Python jika artinya sama. Blok memakai indentasi. Pesan error menyebut file dan baris, menjelaskan penyebabnya, dan memberi saran jika ada.

### 3. Error adalah nilai
Tidak ada `try/except`. Fungsi yang bisa gagal menyatakannya di tipe kembaliannya. Compiler menolak program yang mengabaikan error.

### 4. Memori diurus GC
Pengguna tidak memikirkan memori. GC sederhana ikut di setiap program, dan deretan angka besar tidak boleh membebaninya. Tidak ada borrow checker dan tidak ada pilihan mode memori.

### 5. Ketat dan satu cara yang jelas
Kesalahan ditemukan saat compile, bukan saat program jalan. Variabel dan import yang tidak dipakai ditolak, seperti di Go. Hanya ada fungsi, struct, dan (nanti) interface. Tidak ada class, inheritance, decorator, atau operator overloading.

### 6. Biner native yang kecil
Hasil compile adalah satu file yang jalan tanpa interpreter. Program hanya membawa kode yang dipakainya. Interop Python bersifat opsional dan tidak boleh memperbesar program yang tidak memakainya.

### 7. Klaim cepat harus diukur
Setiap klaim performa disertai benchmark yang bisa diulang, dan pembandingnya mencakup Go serta NumPy, bukan hanya Python murni.

## Aturan pengerjaan

- Setiap fitur bahasa punya minimal satu contoh program yang valid dan satu yang harus ditolak compiler.
- Setiap pesan error compiler punya tes.
- Kode C yang dihasilkan harus lolos AddressSanitizer dan UndefinedBehaviorSanitizer.
- Perubahan sintaks mengubah spec lebih dulu, baru kodenya.
