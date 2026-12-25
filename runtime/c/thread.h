/* Keadaan setiap thread, dan alat untuk bekerja dengan banyak thread. Hanya untuk runtime. */
#ifndef JMK_THREAD_H
#define JMK_THREAD_H

#include <setjmp.h>
#include "jmk.h"

#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN /* tanpa ini, nama seperti send ikut terpakai */
#include <windows.h>
#define JMK_TLS _Thread_local
typedef SRWLOCK jmk_mutex;
typedef CONDITION_VARIABLE jmk_cond;
/* NULL: langsung melompat, tanpa membongkar stack satu per satu */
#undef setjmp
#define setjmp(b) _setjmp(b, NULL)
#else
#include <pthread.h>
#ifdef __ELF__ /* jauh lebih cepat di dalam modul Python */
#define JMK_TLS _Thread_local __attribute__((tls_model("initial-exec")))
#else
#define JMK_TLS _Thread_local
#endif
typedef pthread_mutex_t jmk_mutex;
typedef pthread_cond_t jmk_cond;
#endif

#define JMK_CLASSES 40
#define JMK_MAX_THREADS 256

/* Tempat alokasi berikutnya untuk satu ukuran. Halamannya hanya dipakai satu thread. */
typedef struct {
    uint64_t free; /* slot kosong di kata yang sedang dipakai */
    uint64_t *used;
    char *base;
    size_t page, word;
} jmk_cursor;

typedef struct {
    /* GC */
    int64_t left; /* yang masih boleh dialokasi sebelum bertanya ke jmk_more */
    jmk_cursor cursor[2][JMK_CLASSES];
    char *base, *top; /* stack yang diperiksa GC, top hanya selama thread ini berhenti */
    bool active, locked;
    bool called; /* mendapat bagian dari pekerjaan yang sekarang */
    /* teks */
    char *join_end, *join_limit; /* akhir teks sambungan terakhir dan batas tempat kosongnya */
    jmk_captures captures;
    char *captured;
    size_t captured_cap;
    int depth;
    jmk_open *opened;
    /* bilangan acak */
    uint64_t state[4], seed;
    bool seeded, own_seed;
    /* parallel */
    bool working; /* sedang mengerjakan bagian dari jmk_run */
    jmp_buf jump;
    int kind;
    int64_t code;
    char text[2200];
    char *out; /* yang dicetak selama bekerja */
    size_t out_len, out_cap;
} jmk_worker;

extern JMK_TLS jmk_worker *jmk_me;
extern jmk_worker jmk_main;

/* Satu kunci untuk halaman GC dan pembagian kerja. Hanya dipakai selama jmk_parallel_on. */
extern bool jmk_parallel_on;
extern jmk_worker *jmk_workers[JMK_MAX_THREADS];
extern int jmk_worker_count;

void jmk_lock_all(void);
void jmk_unlock_all(void);
void jmk_wait_on(jmk_cond *c);
bool jmk_wait_short(jmk_cond *c, int ms);
void jmk_wake(jmk_cond *c);

/* GC: mulai dan selesai memakai banyak thread, dan menunggu tanpa menahan GC. */
void jmk_gc_new(jmk_worker *w);
void jmk_gc_begin(void);
void jmk_gc_end(void);
void jmk_gc_enter(void *base);
void jmk_gc_leave(void);
void jmk_gc_wait(jmk_cond *c, const int *until_zero);

/* Kesalahan di dalam bagian: berhenti, lalu dilaporkan thread utama. */
_Noreturn void jmk_abandon(int kind, int64_t code, const char *text);

/* Menjalankan fn untuk 0 sampai n - 1. Mengembalikan nomor terkecil yang fn-nya memberi false, atau -1. */
int64_t jmk_run(int64_t n, bool (*fn)(void *ctx, int64_t i), void *ctx, bool random);

#endif
