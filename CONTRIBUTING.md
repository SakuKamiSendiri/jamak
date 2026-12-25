# Ikut mengembangkan Jamak

Terima kasih sudah mau membantu. Laporan bug, perbaikan dokumentasi, dan kode semuanya berguna.

## Lisensi kode yang dikirim

Dengan mengirim kode ke projek ini, kamu setuju kode itu memakai lisensi yang sama dengan Jamak, yaitu MIT di `LICENSE` beserta izin tambahan di `RUNTIME-EXCEPTION.md`. Hak ciptanya tetap milikmu. Kirim hanya kode yang kamu tulis sendiri atau yang memang boleh dibagikan.

## Melaporkan bug

Sertakan:

- sistem operasi dan versi Jamak
- kode sependek mungkin yang menunjukkan masalahnya
- pesan yang keluar, dan hasil yang kamu harapkan

## Mengubah kode

1. Butuh Go 1.24 atau lebih baru, serta `gcc` atau `clang`. Di Windows pakai Zig dan isi `CC` dengan letaknya.
2. Bangun dengan `go build -o jmk ./cmd/jmk`.
3. Tambahkan tes. Program yang harus berjalan ada di `tests/run`, yang harus ditolak ada di `tests/reject`, dan yang harus berhenti ada di `tests/panic`.
4. Jalankan `gofmt -l .` dan `go test ./...` sebelum mengirim.

Perubahan pada bahasanya sendiri, misalnya sintaks baru, sebaiknya dibicarakan dulu lewat issue.
