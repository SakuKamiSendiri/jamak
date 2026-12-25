#ifndef JMK_H
#define JMK_H

#include <math.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <string.h>

typedef struct {
    const char *data;
    int64_t len;
} jmk_str;

typedef int32_t jmk_rune;
typedef double _Complex jmk_complex;

/* Objek Python yang dipegang program Jamak. o adalah PyObject *. */
typedef struct {
    void *o;
} jmk_pyobj;

/* Setelah GC tahu jmk_pyobj ini tidak dipakai lagi, jmk_drop dipanggil dengan isinya. */
void jmk_track(jmk_pyobj *p);
void jmk_drop_all(void);
extern void (*jmk_drop)(void *o);

void jmk_clear_args(void);
void jmk_add_arg(const char *data, int64_t len);

/* Memori dari GC. scan = false untuk data tanpa alamat, isinya tidak dikosongkan. */
void *jmk_alloc(size_t size, bool scan);

/* Ukuran sebenarnya yang diberikan untuk permintaan size byte. */
size_t jmk_real_size(size_t size);

/* Membebaskan langsung objek besar yang pasti tidak dipakai lagi. */
void jmk_free_large(void *p);

/* Diisi modul Python supaya kesalahan menjadi exception, bukan menghentikan Python.
 * Fungsinya tidak pernah kembali. */
enum { JMK_PANIC, JMK_MEMORY, JMK_EXIT };
extern void (*jmk_hook)(int kind, int64_t code, const char *text);
extern void (*jmk_sink)(const char *data, size_t len);
_Noreturn void jmk_no_memory(const char *text) __attribute__((cold));

/* Banyak inti prosesor, lihat thread.c. */
int64_t jmk_cores(void);
int64_t jmk_run(int64_t n, bool (*fn)(void *ctx, int64_t i), void *ctx, bool random);

/* Dipakai modul Python: menyiapkan GC sekali, lalu mencatat stack setiap kali masuk. */
void jmk_init(const char *const *files, int argc, char **argv);
void jmk_set_stack(void *base);
void jmk_print_reset(void);
/* Menutup file yang dibuka setelah tanda itu dibuat. NULL berarti semuanya. */
void *jmk_reader_mark(void);
void jmk_close_readers(void *mark);

/* Menyiapkan GC lalu menjalankan program. */
int jmk_start(void (*program)(void), const char *const *files, int argc, char **argv);

typedef struct {
    jmk_str message;
} jmk_error;

/* main() mengembalikan Error: tampilkan lalu keluar dengan kode 1. */
_Noreturn void jmk_fail(jmk_error e);

bool jmk_parse_int(jmk_str s, int64_t *out, jmk_error *e);
bool jmk_parse_float(jmk_str s, double *out, jmk_error *e);
void jmk_print_Error(jmk_error e);

void jmk_write(const char *data, size_t len);
void jmk_flush(void);

/* Selama menangkap, semua yang dicetak menjadi teks. Dipakai f-string. */
typedef struct { int on; size_t len; } jmk_captures;
size_t jmk_capture(void);
jmk_captures jmk_capture_pause(jmk_captures now);

extern void (*jmk_sink)(const char *data, size_t len);
void jmk_print_int(int64_t v);
void jmk_print_float(double v);
void jmk_print_uint64(uint64_t v);
void jmk_print_float32(float v);
void jmk_print_rune(jmk_rune v);
void jmk_print_complex(jmk_complex v);
void jmk_print_bool(bool v);
void jmk_print_str(jmk_str v);
void jmk_print_quoted(jmk_str v); /* teks di dalam list atau struct */
bool jmk_print_enter(void);       /* false jika sudah terlalu dalam */
void jmk_print_leave(void);

int jmk_str_compare(jmk_str a, jmk_str b);
int64_t jmk_str_len(jmk_str s);
jmk_str jmk_str_add(jmk_str a, jmk_str b);
jmk_str jmk_int_to_str(int64_t v);
jmk_str jmk_float_to_str(double v);
jmk_str jmk_uint64_to_str(uint64_t v);
jmk_str jmk_float32_to_str(float v);
jmk_str jmk_rune_to_str(jmk_rune v);
jmk_str jmk_complex_to_str(jmk_complex v);
jmk_str jmk_bool_to_str(bool v);
jmk_rune jmk_str_to_rune(jmk_str s, int line);
jmk_complex jmk_complex_div(jmk_complex a, jmk_complex b);
jmk_str jmk_str_strip(jmk_str s);
jmk_str jmk_str_lower(jmk_str s);
jmk_str jmk_str_upper(jmk_str s);
jmk_str jmk_str_replace(jmk_str s, jmk_str old, jmk_str new);
bool jmk_str_startswith(jmk_str s, jmk_str part);
bool jmk_str_endswith(jmk_str s, jmk_str part);
bool jmk_str_contains(jmk_str s, jmk_str part);
double jmk_float_mod(double a, double b);

/* Mengirim sisa keluaran. Hasilnya dipakai sebagai kode keluar program. */
int jmk_finish(void);

/* line memuat nomor file di atas bit ke-22. */
_Noreturn void jmk_panic(int line, const char *msg) __attribute__((cold));

#define JMK_CHECK(bad, msg) \
    if (__builtin_expect(bad, 0)) jmk_panic(line, msg)

static inline int64_t jmk_add(int64_t a, int64_t b, int line) {
    int64_t r;
    JMK_CHECK(__builtin_add_overflow(a, b, &r), "integer overflow");
    return r;
}

static inline int64_t jmk_sub(int64_t a, int64_t b, int line) {
    int64_t r;
    JMK_CHECK(__builtin_sub_overflow(a, b, &r), "integer overflow");
    return r;
}

int64_t jmk_pow(int64_t x, int64_t n, int line);
uint64_t jmk_uint64_pow(uint64_t x, uint64_t n, int line);
_Noreturn void jmk_zip_length(int64_t a, int64_t b, int line);

static inline int64_t jmk_mul(int64_t a, int64_t b, int line) {
    int64_t r;
    JMK_CHECK(__builtin_mul_overflow(a, b, &r), "integer overflow");
    return r;
}

/* Dibulatkan ke bawah, seperti Python. C membulatkan ke arah nol. */
static inline int64_t jmk_div(int64_t a, int64_t b, int line) {
    /* Pembagian 32-bit jauh lebih cepat di banyak prosesor. Pembagi tetap sudah dioptimalkan gcc. */
    if (!__builtin_constant_p(b) && ((uint64_t)a | (uint64_t)b) >> 32 == 0 && b != 0) return (uint32_t)a / (uint32_t)b;
    JMK_CHECK(b == 0, "division by zero");
    JMK_CHECK(b == -1 && a == INT64_MIN, "integer overflow");
    int64_t q = a / b;
    return q - (a % b != 0 && (a ^ b) < 0);
}

static inline int64_t jmk_mod(int64_t a, int64_t b, int line) {
    /* Pembagian 32-bit jauh lebih cepat di banyak prosesor. Pembagi tetap sudah dioptimalkan gcc. */
    if (!__builtin_constant_p(b) && ((uint64_t)a | (uint64_t)b) >> 32 == 0 && b != 0) return (uint32_t)a % (uint32_t)b;
    JMK_CHECK(b == 0, "division by zero");
    if (b == -1) return 0;
    int64_t r = a % b;
    return r != 0 && (r ^ b) < 0 ? r + b : r;
}

/* Operasi untuk bilangan bulat berukuran khusus. Hasil yang tidak muat menghentikan program. */
#define JMK_SIZED(N, T)                                                    \
    static inline T jmk_##N##_add(T a, T b, int line) {                    \
        T r;                                                               \
        JMK_CHECK(__builtin_add_overflow(a, b, &r), #N " overflow");       \
        return r;                                                          \
    }                                                                      \
    static inline T jmk_##N##_sub(T a, T b, int line) {                    \
        T r;                                                               \
        JMK_CHECK(__builtin_sub_overflow(a, b, &r), #N " overflow");       \
        return r;                                                          \
    }                                                                      \
    static inline T jmk_##N##_mul(T a, T b, int line) {                    \
        T r;                                                               \
        JMK_CHECK(__builtin_mul_overflow(a, b, &r), #N " overflow");       \
        return r;                                                          \
    }

#define JMK_SIZED_SMALL(N, T)                                              \
    JMK_SIZED(N, T)                                                        \
    static inline T jmk_##N##_pow(T a, T b, int line) {                    \
        T r;                                                               \
        JMK_CHECK(__builtin_add_overflow(jmk_pow(a, b, line), 0, &r), #N " overflow"); \
        return r;                                                          \
    }                                                                      \
    static inline T jmk_##N##_div(T a, T b, int line) {                    \
        T r;                                                               \
        JMK_CHECK(__builtin_add_overflow(jmk_div(a, b, line), 0, &r), #N " overflow"); \
        return r;                                                          \
    }                                                                      \
    static inline T jmk_##N##_mod(T a, T b, int line) { return (T)jmk_mod(a, b, line); } \
    static inline void jmk_print_##N(T v) { jmk_print_int(v); }

JMK_SIZED_SMALL(int8, int8_t)
JMK_SIZED_SMALL(int16, int16_t)
JMK_SIZED_SMALL(int32, int32_t)
JMK_SIZED_SMALL(uint8, uint8_t)
JMK_SIZED_SMALL(uint16, uint16_t)
JMK_SIZED_SMALL(uint32, uint32_t)
JMK_SIZED(uint64, uint64_t)

static inline uint64_t jmk_uint64_div(uint64_t a, uint64_t b, int line) {
    JMK_CHECK(b == 0, "division by zero");
    return a / b;
}

static inline uint64_t jmk_uint64_mod(uint64_t a, uint64_t b, int line) {
    JMK_CHECK(b == 0, "division by zero");
    return a % b;
}

static inline uint64_t jmk_float_to_uint64(double v, int line) {
    JMK_CHECK(!(v > -1 && v < 0x1p64), "this number does not fit in uint64");
    return (uint64_t)v;
}

static inline jmk_complex jmk_make_complex(double re, double im) {
    union { double part[2]; jmk_complex z; } u = {{re, im}};
    return u.z;
}

static inline double jmk_real(jmk_complex z) { return __real__ z; }
static inline double jmk_imag(jmk_complex z) { return __imag__ z; }

/* Tidak memakai operator * dari C, karena gcc membulatkan hasilnya berbeda saat compile. */
static inline jmk_complex jmk_complex_mul(jmk_complex a, jmk_complex b) {
    double ar = jmk_real(a), ai = jmk_imag(a), br = jmk_real(b), bi = jmk_imag(b);
    return jmk_make_complex(ar * br - ai * bi, ar * bi + ai * br);
}

static inline bool jmk_is_rune(jmk_rune v) { return v >= 0 && v <= 0x10FFFF && (v < 0xD800 || v > 0xDFFF); }

static inline double jmk_int_ratio(double a, double b, int line) {
    JMK_CHECK(b == 0, "division by zero");
    return a / b;
}

static inline int64_t jmk_float_to_int(double v, int line) {
    JMK_CHECK(!(v >= -0x1p63 && v < 0x1p63), "this float does not fit in int");
    return (int64_t)v;
}

/* Jumlah putaran range(from, to, step). Aman untuk semua nilai int. */
static inline uint64_t jmk_range_count(int64_t from, int64_t to, int64_t step, int line) {
    JMK_CHECK(step == 0, "the step of range cannot be 0");
    if (step > 0) return from < to ? ((uint64_t)to - (uint64_t)from - 1) / (uint64_t)step + 1 : 0;
    return from > to ? ((uint64_t)from - (uint64_t)to - 1) / (0 - (uint64_t)step) + 1 : 0;
}

/* Mengembalikan indeks yang benar untuk indeks negatif, atau menghentikan program. */
int64_t jmk_index(int64_t len, int64_t i, int line) __attribute__((cold));

/* Seperti Python: indeks negatif dari belakang, dan yang di luar batas dipotong. */
static inline void jmk_slice_range(int64_t len, int64_t *from, int64_t *to) {
    if (*from < 0) *from += len;
    if (*to < 0) *to += len;
    if (*from < 0) *from = 0;
    if (*to > len) *to = len;
    if (*to < *from) *to = *from;
    if (*from > len) *from = *to = len;
}

jmk_str jmk_str_slice(jmk_str s, int64_t from, int64_t to);

#define JMK_LIST_TYPE(L, T) \
    struct L {              \
        T *data;            \
        int64_t len, cap;   \
    }

/* Fungsi untuk satu tipe list. SCAN = true jika T memuat alamat. */
#define JMK_LIST_FUNCS(L, T, SCAN)                                                       \
    static inline L *L##_new(int64_t n) {                                                \
        L *l = jmk_alloc(sizeof(L), true);                                               \
        if (n > 0) l->data = jmk_alloc((size_t)n * sizeof(T), SCAN);                     \
        l->len = l->cap = n;                                                             \
        return l;                                                                        \
    }                                                                                    \
    static __attribute__((noinline)) void L##_grow(L *l) {                               \
        int64_t cap = l->cap ? l->cap * 2 : 4;                                           \
        T *data = jmk_alloc((size_t)cap * sizeof(T), SCAN);                              \
        if (l->len > 0) memcpy(data, l->data, (size_t)l->len * sizeof(T));               \
        T *old = l->data;                                                                \
        l->data = data;                                                                  \
        l->cap = cap;                                                                    \
        jmk_free_large(old);                                                             \
    }                                                                                    \
    static inline void L##_append(L *l, T v) {                                           \
        if (__builtin_expect(l->len == l->cap, 0)) L##_grow(l);                          \
        l->data[l->len++] = v;                                                           \
    }                                                                                    \
    static inline T *L##_at(L *l, int64_t i, int line) {                                 \
        if (__builtin_expect((uint64_t)i >= (uint64_t)l->len, 0))                        \
            i = jmk_index(l->len, i, line);                                    \
        return &l->data[i];                                                              \
    }                                                                                    \
    static inline T L##_pop(L *l, int line) {                                            \
        JMK_CHECK(l->len == 0, "cannot pop from an empty list");                         \
        return l->data[--l->len];                                                        \
    }                                                                                    \
    static inline L *L##_copy(L *l) {                                                    \
        L *r = L##_new(l->len);                                                          \
        if (l->len > 0) memcpy(r->data, l->data, (size_t)l->len * sizeof(T));            \
        return r;                                                                        \
    }                                                                                    \
    static inline L *L##_slice(L *l, int64_t from, int64_t to) {                         \
        jmk_slice_range(l->len, &from, &to);                                             \
        L *r = L##_new(to - from);                                                       \
        if (to > from) memcpy(r->data, l->data + from, (size_t)(to - from) * sizeof(T)); \
        return r;                                                                        \
    }                                                                                    \
    static inline L *L##_repeat(L *l, int64_t n, int line) {                             \
        int64_t total;                                                                   \
        if (n < 0) n = 0;                                                                \
        JMK_CHECK(__builtin_mul_overflow(l->len, n, &total) || total > INT64_C(1) << 42, \
                  "this list is too large");                                             \
        L *r = L##_new(total);                                                           \
        for (int64_t i = 0, k = 0; k < n; k++)                                           \
            for (int64_t j = 0; j < l->len; j++) r->data[i++] = l->data[j];              \
        return r;                                                                        \
    }                                                                                    \
    static inline void L##_insert(L *l, int64_t i, T v, int line) {                      \
        if (i < 0) i += l->len;                                                          \
        JMK_CHECK(i < 0 || i > l->len, "cannot insert outside the list");                \
        L##_append(l, v);                                                                \
        memmove(l->data + i + 1, l->data + i, (size_t)(l->len - 1 - i) * sizeof(T));     \
        l->data[i] = v;                                                                  \
    }                                                                                    \
    static inline T L##_pop_at(L *l, int64_t i, int line) {                              \
        T v = *L##_at(l, i, line);                                                       \
        if (i < 0) i += l->len;                                                          \
        memmove(l->data + i, l->data + i + 1, (size_t)(l->len - 1 - i) * sizeof(T));     \
        l->len--;                                                                        \
        return v;                                                                        \
    }                                                                                    \
    static inline void L##_reverse(L *l) {                                               \
        for (int64_t i = 0, k = l->len - 1; i < k; i++, k--) {                           \
            T v = l->data[i];                                                            \
            l->data[i] = l->data[k];                                                     \
            l->data[k] = v;                                                              \
        }                                                                                \
    }                                                                                    \
    static inline void L##_extend(L *l, L *more) {                                       \
        for (int64_t i = 0, n = more->len; i < n; i++) L##_append(l, more->data[i]);     \
    }                                                                                    \
    static inline void L##_clear(L *l) {                                                 \
        l->data = NULL;                                                                  \
        l->len = l->cap = 0;                                                             \
    }

typedef struct L_str L_str;
JMK_LIST_TYPE(L_str, jmk_str);

jmk_rune jmk_decode(jmk_str s, int64_t *i);

/* Membaca satu karakter dan memajukan *i. */
static inline jmk_rune jmk_next_rune(jmk_str s, int64_t *i) {
    unsigned char c = (unsigned char)s.data[*i];
    if (c >= 0x80) return jmk_decode(s, i);
    ++*i;
    return c;
}

typedef struct L_rune L_rune;
JMK_LIST_TYPE(L_rune, jmk_rune);

L_rune *jmk_str_runes(jmk_str s);
L_str *jmk_str_split(jmk_str s);
L_str *jmk_str_split_by(jmk_str s, jmk_str sep, int line);
jmk_str jmk_str_join(jmk_str sep, L_str *parts);

void jmk_sort_int(int64_t *data, int64_t n);
void jmk_sort_float(double *data, int64_t n);
void jmk_sort_float32(float *data, int64_t n);
void jmk_sort_rune(jmk_rune *data, int64_t n);
void jmk_sort_int8(int8_t *data, int64_t n);
void jmk_sort_int16(int16_t *data, int64_t n);
void jmk_sort_int32(int32_t *data, int64_t n);
void jmk_sort_uint8(uint8_t *data, int64_t n);
void jmk_sort_uint16(uint16_t *data, int64_t n);
void jmk_sort_uint32(uint32_t *data, int64_t n);
void jmk_sort_uint64(uint64_t *data, int64_t n);
void jmk_sort_str(jmk_str *data, int64_t n);

typedef struct L_float L_float;
JMK_LIST_TYPE(L_float, double);
typedef struct L_L_float L_L_float;
JMK_LIST_TYPE(L_L_float, L_float *);

/* ---------- in ---------- */

#define JMK_SAME(a, b) ((a) == (b))
#define JMK_SAME_STR(a, b) jmk_str_same(a, b)

static inline bool jmk_str_same(jmk_str a, jmk_str b) {
    return a.len == b.len && (a.len == 0 || memcmp(a.data, b.data, (size_t)a.len) == 0);
}

#define JMK_LIST_CONTAINS(L, T, SAME)                 \
    static inline bool L##_contains(L *l, T v) {      \
        for (int64_t i = 0; i < l->len; i++)          \
            if (SAME(l->data[i], v)) return true;     \
        return false;                                 \
    }                                                 \
    static inline int64_t L##_index(L *l, T v) {      \
        for (int64_t i = 0; i < l->len; i++)          \
            if (SAME(l->data[i], v)) return i;        \
        return -1;                                    \
    }                                                 \
    static inline int64_t L##_count(L *l, T v) {      \
        int64_t n = 0;                                \
        for (int64_t i = 0; i < l->len; i++)          \
            if (SAME(l->data[i], v)) n++;             \
        return n;                                     \
    }

/* ---------- map dan set ----------
 * entries menyimpan isi menurut urutan masuk. index adalah tabel hash: 32 bit atas berisi
 * potongan hash, 32 bit bawah berisi nomor entry + 1. Entry yang dihapus punya hash 0. */

typedef struct {
} jmk_unit; /* nilai untuk set, berukuran nol */

static inline uint64_t jmk_mix(uint64_t h) {
    h *= UINT64_C(0x9E3779B97F4A7C15);
    return h ^ h >> 32;
}

static inline uint64_t jmk_hash_int(int64_t v) { return jmk_mix((uint64_t)v) | UINT64_C(1) << 63; }

static inline uint64_t jmk_hash_str(jmk_str s) {
    uint64_t h = (uint64_t)s.len, w;
    const char *p = s.data;
    int64_t n = s.len;
    for (; n >= 8; n -= 8, p += 8) {
        memcpy(&w, p, 8);
        h = jmk_mix(h ^ w);
    }
    if (n >= 4) {
        uint32_t a, b;
        memcpy(&a, p, 4);
        memcpy(&b, p + n - 4, 4);
        h = jmk_mix(h ^ ((uint64_t)a << 32 | b));
    } else if (n > 0) {
        w = (uint64_t)(unsigned char)p[0] << 16 | (uint64_t)(unsigned char)p[n / 2] << 8 | (unsigned char)p[n - 1];
        h = jmk_mix(h ^ w);
    }
    return jmk_mix(h) | UINT64_C(1) << 63;
}

_Noreturn void jmk_missing_int(int64_t k, int line) __attribute__((cold));
_Noreturn void jmk_missing_str(jmk_str k, int line) __attribute__((cold));
_Noreturn void jmk_too_large(void) __attribute__((cold));

#define JMK_MAP(M, K, V, SCAN, HASH, SAME, MISSING)                                          \
    typedef struct {                                                                         \
        uint64_t hash;                                                                       \
        K key;                                                                               \
        V value;                                                                             \
    } M##_entry;                                                                             \
    struct M {                                                                               \
        M##_entry *entries;                                                                  \
        uint64_t *index;                                                                     \
        int64_t len, used, cap;                                                              \
        uint64_t mask;                                                                       \
    };                                                                                       \
    static inline M *M##_new(void) { return jmk_alloc(sizeof(M), true); }                    \
    static __attribute__((noinline)) void M##_rebuild(M *m, int64_t cap) {                   \
        if (cap > INT64_C(1) << 31) jmk_too_large();                                         \
        M##_entry *e = jmk_alloc((size_t)cap * sizeof *e, SCAN);                             \
        uint64_t *index = jmk_alloc((size_t)cap * 2 * sizeof *index, false);                 \
        memset(index, 0, (size_t)cap * 2 * sizeof *index);                                   \
        uint64_t mask = (uint64_t)cap * 2 - 1;                                               \
        int64_t n = 0;                                                                       \
        for (int64_t i = 0; i < m->used; i++) {                                              \
            uint64_t h = m->entries[i].hash;                                                 \
            if (h == 0) continue;                                                            \
            e[n++] = m->entries[i];                                                          \
            uint64_t at = h & mask;                                                          \
            while (index[at] != 0) at = (at + 1) & mask;                                     \
            index[at] = h >> 32 << 32 | (uint64_t)n;                                         \
        }                                                                                    \
        M##_entry *old = m->entries;                                                         \
        uint64_t *old_index = m->index;                                                      \
        m->entries = e;                                                                      \
        m->index = index;                                                                    \
        m->mask = mask;                                                                      \
        m->cap = cap;                                                                        \
        m->used = n;                                                                         \
        jmk_free_large(old);                                                                 \
        jmk_free_large(old_index);                                                           \
    }                                                                                        \
    static inline M##_entry *M##_find(M *m, K k, uint64_t h) {                               \
        if (m->cap == 0) return NULL;                                                        \
        for (uint64_t at = h & m->mask;; at = (at + 1) & m->mask) {                          \
            uint64_t x = m->index[at];                                                       \
            if (x == 0) return NULL;                                                         \
            if (x >> 32 != h >> 32) continue;                                                \
            M##_entry *e = &m->entries[(uint32_t)x - 1];                                     \
            if (e->hash != 0 && SAME(e->key, k)) return e;                                   \
        }                                                                                    \
    }                                                                                        \
    static inline bool M##_contains(M *m, K k) { return M##_find(m, k, HASH(k)) != NULL; }   \
    static inline V *M##_slot(M *m, K k) {                                                   \
        uint64_t h = HASH(k);                                                                \
        M##_entry *e = M##_find(m, k, h);                                                    \
        if (e != NULL) return &e->value;                                                     \
        if (m->used == m->cap)                                                               \
            M##_rebuild(m, m->cap == 0 ? 8 : m->len > m->cap / 2 ? m->cap * 2 : m->cap);     \
        uint64_t at = h & m->mask;                                                           \
        while (m->index[at] != 0) at = (at + 1) & m->mask;                                   \
        e = &m->entries[m->used++];                                                          \
        m->index[at] = h >> 32 << 32 | (uint64_t)m->used;                                    \
        m->len++;                                                                            \
        memset(e, 0, sizeof *e);                                                             \
        e->hash = h;                                                                         \
        e->key = k;                                                                          \
        return &e->value;                                                                    \
    }                                                                                        \
    static inline V *M##_at(M *m, K k, int line) {                                           \
        M##_entry *e = M##_find(m, k, HASH(k));                                              \
        if (__builtin_expect(e == NULL, 0)) MISSING;                                         \
        return &e->value;                                                                    \
    }                                                                                        \
    static inline V M##_get_or(M *m, K k, V other) {                                         \
        M##_entry *e = M##_find(m, k, HASH(k));                                              \
        return e != NULL ? e->value : other;                                                 \
    }                                                                                        \
    static inline void M##_remove(M *m, K k) {                                               \
        M##_entry *e = M##_find(m, k, HASH(k));                                              \
        if (e == NULL) return;                                                               \
        memset(e, 0, sizeof *e);                                                             \
        m->len--;                                                                            \
    }                                                                                        \
    static inline void M##_clear(M *m) { memset(m, 0, sizeof *m); }                          \
    static inline M *M##_copy(M *m) {                                                        \
        M *r = M##_new();                                                                    \
        r->entries = m->entries;                                                             \
        r->used = m->used;                                                                   \
        r->len = m->len;                                                                     \
        int64_t cap = m->cap;                                                                \
        if (cap == 0) return r;                                                              \
        M##_entry *shared = r->entries;                                                      \
        M##_entry *e = jmk_alloc((size_t)cap * sizeof *e, SCAN);                             \
        memcpy(e, shared, (size_t)m->used * sizeof *e);                                      \
        r->entries = e;                                                                      \
        M##_rebuild(r, cap);                                                                 \
        return r;                                                                            \
    }

#define JMK_MAP_KEYS(M, L)                                                      \
    static inline L *M##_keys(M *m) {                                           \
        L *l = L##_new(m->len);                                                 \
        for (int64_t i = 0, n = 0; i < m->used; i++)                            \
            if (m->entries[i].hash != 0) l->data[n++] = m->entries[i].key;      \
        return l;                                                               \
    }

#define JMK_MAP_VALUES(M, V, L)                                                 \
    static inline L *M##_values(M *m) {                                         \
        L *l = L##_new(m->len);                                                 \
        for (int64_t i = 0, n = 0; i < m->used; i++)                            \
            if (m->entries[i].hash != 0) l->data[n++] = m->entries[i].value;    \
        return l;                                                               \
    }

#define JMK_MAP_GET(M, K, O)                                                    \
    static inline O M##_get(M *m, K k) {                                        \
        O r = {0};                                                              \
        if (M##_contains(m, k)) {                                               \
            r.has = true;                                                       \
            r.value = *M##_slot(m, k);                                          \
        }                                                                       \
        return r;                                                               \
    }

/* ---------- os, file, csv ---------- */

L_str *jmk_args(void);
bool jmk_env(jmk_str name, jmk_str *out);
_Noreturn void jmk_exit(int64_t code);

bool jmk_file_read(jmk_str path, jmk_str *out, jmk_error *e);
bool jmk_file_write(jmk_str path, jmk_str text, jmk_error *e);
bool jmk_file_append(jmk_str path, jmk_str text, jmk_error *e);
bool jmk_file_exists(jmk_str path);

/* Membaca file bertahap. Buffer tidak dikelola GC, ditutup oleh jmk_close_reader. */
typedef struct jmk_open {
    int fd;
    char *buf;
    struct jmk_open *next, *prev;
} jmk_open;

typedef struct {
    jmk_open *open; /* didaftarkan, supaya bisa ditutup saat terjadi kesalahan di modul Python */
    int fd;
    char *buf;
    size_t cap, pos, len;
    bool ended, stopped;
    char sep;
    int64_t line, columns;
    jmk_error error; /* gagal dibuka: diberikan sebagai isi pertama */
} jmk_reader;

jmk_reader jmk_open_lines(jmk_str path);
jmk_reader jmk_open_csv(jmk_str path, jmk_str sep);
bool jmk_next_line(jmk_reader *r, bool *ok, jmk_str *out, jmk_error *e);
bool jmk_next_row(jmk_reader *r, bool *ok, L_str **out, jmk_error *e);
void jmk_close_reader(jmk_reader *r);
jmk_str jmk_csv_line(L_str *values);

/* ---------- math ---------- */

static inline double jmk_pi(void) { return 3.141592653589793; }
static inline double jmk_e(void) { return 2.718281828459045; }
static inline int64_t jmk_floor(double v, int line) { return jmk_float_to_int(floor(v), line); }
static inline int64_t jmk_ceil(double v, int line) { return jmk_float_to_int(ceil(v), line); }
static inline int64_t jmk_round(double v, int line) { return jmk_float_to_int(nearbyint(v), line); }
static inline bool jmk_is_nan(double v) { return v != v; }

void jmk_seed(int64_t seed);
uint64_t jmk_random_bits(void);
double jmk_random(void); /* 0 <= x < 1 */
double jmk_normal(void);
int64_t jmk_randint(int64_t from, int64_t to, int line); /* termasuk to */

/* ---------- matrix ---------- */

typedef struct {
    double *data; /* baris demi baris */
    int64_t rows, cols;
} jmk_matrix;

int64_t jmk_matrix_index(int64_t size, int64_t i, const char *what, int line) __attribute__((cold));

static inline double *jmk_matrix_at(jmk_matrix *m, int64_t i, int64_t j, int line) {
    if (__builtin_expect((uint64_t)i >= (uint64_t)m->rows, 0)) i = jmk_matrix_index(m->rows, i, "row", line);
    if (__builtin_expect((uint64_t)j >= (uint64_t)m->cols, 0)) j = jmk_matrix_index(m->cols, j, "column", line);
    return &m->data[i * m->cols + j];
}

jmk_matrix *jmk_matrix_zeros(int64_t rows, int64_t cols, int line);
jmk_matrix *jmk_matrix_identity(int64_t n, int line);
jmk_matrix *jmk_matrix_random(int64_t rows, int64_t cols, int line);
jmk_matrix *jmk_matrix_from_rows(L_L_float *rows, int line);
jmk_matrix *jmk_matrix_transpose(jmk_matrix *m);
jmk_matrix *jmk_matrix_multiply(jmk_matrix *a, jmk_matrix *b, int line);
/* op: + - * / untuk setiap elemen. swap = true berarti x op m. */
jmk_matrix *jmk_matrix_combine(jmk_matrix *a, jmk_matrix *b, char op, int line);
jmk_matrix *jmk_matrix_scale(jmk_matrix *m, double x, char op, bool swap);
double jmk_matrix_sum(jmk_matrix *m);
L_float *jmk_matrix_row(jmk_matrix *m, int64_t i, int line);
L_float *jmk_matrix_col(jmk_matrix *m, int64_t j, int line);
void jmk_print_matrix(jmk_matrix *m);

/* ---------- format ---------- */

jmk_str jmk_captured(size_t from);

/* Isi {x:...} di f-string. Nilai 0 berarti tidak ditulis, kecuali precision yang memakai -1. */
typedef struct {
    uint32_t fill;
    char align, sign, group, type;
    int width, precision;
} jmk_format;

jmk_str jmk_format_int(uint64_t size, bool negative, jmk_format f);
jmk_str jmk_format_float(double v, bool small, jmk_format f);
jmk_str jmk_format_str(jmk_str s, jmk_format f);

/* ---------- sort dengan kunci ---------- */

#define JMK_LESS(a, b) ((a) < (b))
#define JMK_LESS_STR(a, b) (jmk_str_compare(a, b) < 0)

/* Merge sort yang stabil: nilai dengan kunci sama tetap menurut urutan awalnya, juga jika dibalik. */
#define JMK_SORT_BY(N, K, T, SCAN, LESS)                                                 \
    typedef struct { K key; T value; } N##_pair;                                         \
    static void N(N##_pair *a, int64_t n, bool reverse) {                                \
        for (int64_t from = 0; from < n; from += 8) {                                    \
            for (int64_t i = from + 1; i < n && i < from + 8; i++) {                     \
                N##_pair x = a[i];                                                       \
                int64_t j = i;                                                           \
                for (; j > from && (reverse ? LESS(a[j - 1].key, x.key) : LESS(x.key, a[j - 1].key)); j--) a[j] = a[j - 1]; \
                a[j] = x;                                                                \
            }                                                                            \
        }                                                                                \
        if (n <= 8) return;                                                              \
        N##_pair *all = a, *b = jmk_alloc((size_t)n * sizeof *b, SCAN);                  \
        for (int64_t width = 8; width < n; width *= 2) {                                 \
            for (int64_t from = 0; from < n; from += 2 * width) {                        \
                int64_t i = from, mid = from + width < n ? from + width : n;             \
                int64_t j = mid, end = from + 2 * width < n ? from + 2 * width : n;      \
                for (int64_t k = from; k < end; k++) {                                   \
                    bool right = i == mid || (j < end && (reverse ? LESS(a[i].key, a[j].key) : LESS(a[j].key, a[i].key))); \
                    b[k] = right ? a[j++] : a[i++];                                      \
                }                                                                        \
            }                                                                            \
            N##_pair *t = a;                                                             \
            a = b;                                                                       \
            b = t;                                                                       \
        }                                                                                \
        if (a != all) memcpy(all, a, (size_t)n * sizeof *a);                             \
    }

/* ---------- lainnya ---------- */

/* Alamat variabel global yang isinya harus dijaga GC. */
void jmk_root(void *from, size_t size);
/* Objek yang dipegang dari luar Jamak. */
void jmk_pin(void *p);
void jmk_unpin(void *p);

bool jmk_input(jmk_str prompt, jmk_str *out, jmk_error *e);
extern bool (*jmk_ask)(jmk_str prompt, jmk_str *out, jmk_error *e);

int64_t jmk_str_index(jmk_str s, jmk_str part);
int64_t jmk_str_count(jmk_str s, jmk_str part, int line);

/* ---------- time ---------- */

double jmk_time(void);
double jmk_perf_counter(void);
void jmk_sleep(double seconds, int line);
jmk_str jmk_strftime(jmk_str format, double seconds, int line);

/* ---------- json ---------- */

typedef struct {
    const char *start, *p, *end, *bad;
    int depth;
    char why[160], path[200];
} jmk_json;

void jmk_json_start(jmk_json *j, jmk_str text);
bool jmk_json_end(jmk_json *j, bool ok, jmk_error *e);
bool jmk_json_fail(jmk_json *j, const char *why);
bool jmk_json_in(jmk_json *j, jmk_str name);
bool jmk_json_at(jmk_json *j, int64_t i);
bool jmk_json_missing(jmk_json *j, const char *name);
bool jmk_json_null(jmk_json *j);
bool jmk_json_open(jmk_json *j, char c);
bool jmk_json_next(jmk_json *j, bool *first, char close);
bool jmk_json_key(jmk_json *j, bool *first, jmk_str *key);
bool jmk_json_str(jmk_json *j, jmk_str *out);
bool jmk_json_float(jmk_json *j, double *out);
bool jmk_json_int(jmk_json *j, int64_t *out);
bool jmk_json_uint64(jmk_json *j, uint64_t *out);
bool jmk_json_bool(jmk_json *j, bool *out);
bool jmk_json_rune(jmk_json *j, jmk_rune *out);
bool jmk_json_skip(jmk_json *j);

/* indent -1 berarti semuanya dalam satu baris. */
typedef struct {
    int64_t indent;
    int depth, line;
} jmk_json_out;

void jmk_json_put_str(jmk_str s);
void jmk_json_put_float(double v, bool small, jmk_json_out *o);
void jmk_json_put_open(jmk_json_out *o, const char *c);
void jmk_json_put_next(jmk_json_out *o, bool *first);
void jmk_json_put_close(jmk_json_out *o, bool empty, const char *c);
void jmk_json_indent(int64_t n, int line);

_Noreturn void jmk_panic_str(int line, jmk_str msg) __attribute__((cold));

#endif
