/* Modul math dan matrix. */
#define _GNU_SOURCE
#include "thread.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

/* Versi AVX2 dipilih saat program mulai. Tanpa FMA, supaya hasilnya sama di semua prosesor. */
#if defined(__x86_64__) && defined(__GLIBC__) && !defined(__SANITIZE_ADDRESS__) && !defined(__SANITIZE_THREAD__)
#define FAST __attribute__((target_clones("avx2", "default")))
#else
#define FAST
#endif

/* ---------- bilangan acak: xoshiro256++ ---------- */

/* Setiap thread punya deretannya sendiri. Di dalam parallel.map, deretan itu mengikuti nomor
 * itemnya, jadi hasilnya sama berapa pun jumlah inti prosesornya. */
void jmk_seed(int64_t seed) {
    uint64_t x = (uint64_t)seed, *state = jmk_me->state;
    for (int i = 0; i < 4; i++) { /* splitmix64 */
        uint64_t z = (x += UINT64_C(0x9E3779B97F4A7C15));
        z = (z ^ z >> 30) * UINT64_C(0xBF58476D1CE4E5B9);
        z = (z ^ z >> 27) * UINT64_C(0x94D049BB133111EB);
        state[i] = z ^ z >> 31;
    }
    jmk_me->seeded = true;
}

static inline uint64_t rotate(uint64_t x, int k) { return x << k | x >> (64 - k); }

static uint64_t next(void) {
    jmk_worker *me = jmk_me;
    uint64_t *state = me->state;
    if (!me->seeded && me->own_seed) {
        jmk_seed((int64_t)me->seed);
    } else if (!me->seeded) {
        struct timespec t;
        timespec_get(&t, TIME_UTC);
        jmk_seed((int64_t)((uint64_t)t.tv_sec * 1000000007u ^ (uint64_t)t.tv_nsec << 20 ^ (uint64_t)(uintptr_t)&t));
    }
    uint64_t result = rotate(state[0] + state[3], 23) + state[0], t = state[1] << 17;
    state[2] ^= state[0];
    state[3] ^= state[1];
    state[1] ^= state[2];
    state[0] ^= state[3];
    state[2] ^= t;
    state[3] = rotate(state[3], 45);
    return result;
}

uint64_t jmk_random_bits(void) { return next(); }

double jmk_random(void) { return (double)(next() >> 11) * 0x1p-53; }

double jmk_normal(void) {
    double u, v, s;
    do {
        u = jmk_random() * 2 - 1;
        v = jmk_random() * 2 - 1;
        s = u * u + v * v;
    } while (s >= 1 || s == 0);
    return u * sqrt(-2 * log(s) / s);
}

int64_t jmk_randint(int64_t from, int64_t to, int line) {
    if (from > to) jmk_panic(line, "randint needs the smaller number first");
    uint64_t size = (uint64_t)to - (uint64_t)from + 1;
    if (size == 0) return (int64_t)next();
    /* Nilai di sisa pembagian dibuang, supaya semua angka punya peluang yang sama. */
    uint64_t skip = -size % size, x;
    do x = next();
    while (x < skip);
    return (int64_t)((uint64_t)from + x % size);
}

/* ---------- matrix ---------- */

JMK_LIST_FUNCS(L_float, double, false)

static jmk_matrix *new_matrix(int64_t rows, int64_t cols) {
    jmk_matrix *m = jmk_alloc(sizeof *m, true);
    m->rows = rows;
    m->cols = cols;
    m->data = jmk_alloc((size_t)(rows * cols) * sizeof(double) + 1, false);
    return m;
}

static jmk_matrix *checked(int64_t rows, int64_t cols, int line) {
    int64_t n;
    if (rows < 0 || cols < 0) jmk_panic(line, "the size of a matrix cannot be negative");
    if (__builtin_mul_overflow(rows, cols, &n) || n > INT64_C(1) << 42) jmk_panic(line, "this matrix is too large");
    return new_matrix(rows, cols);
}

int64_t jmk_matrix_index(int64_t size, int64_t i, const char *what, int line) {
    if (i < 0 && i >= -size) return i + size;
    char msg[120];
    snprintf(msg, sizeof msg, "%s %" PRId64 " is out of range, the matrix has %" PRId64 " %ss", what, i, size, what);
    jmk_panic(line, msg);
}

static _Noreturn void bad_shape(const char *what, jmk_matrix *a, jmk_matrix *b, int line) {
    char msg[200];
    snprintf(msg, sizeof msg, "cannot %s a %" PRId64 "x%" PRId64 " matrix and a %" PRId64 "x%" PRId64 " matrix", what, a->rows, a->cols, b->rows, b->cols);
    jmk_panic(line, msg);
}

jmk_matrix *jmk_matrix_zeros(int64_t rows, int64_t cols, int line) {
    jmk_matrix *m = checked(rows, cols, line);
    memset(m->data, 0, (size_t)(rows * cols) * sizeof(double));
    return m;
}

jmk_matrix *jmk_matrix_identity(int64_t n, int line) {
    jmk_matrix *m = jmk_matrix_zeros(n, n, line);
    for (int64_t i = 0; i < n; i++) m->data[i * n + i] = 1;
    return m;
}

jmk_matrix *jmk_matrix_random(int64_t rows, int64_t cols, int line) {
    jmk_matrix *m = checked(rows, cols, line);
    for (int64_t i = 0; i < rows * cols; i++) m->data[i] = jmk_random();
    return m;
}

jmk_matrix *jmk_matrix_from_rows(L_L_float *rows, int line) {
    int64_t cols = rows->len > 0 ? rows->data[0]->len : 0;
    jmk_matrix *m = checked(rows->len, cols, line);
    for (int64_t i = 0; i < rows->len; i++) {
        L_float *r = rows->data[i];
        if (r->len != cols) {
            char msg[160];
            snprintf(msg, sizeof msg, "row %" PRId64 " has %" PRId64 " values, but the first row has %" PRId64, i, r->len, cols);
            jmk_panic(line, msg);
        }
        if (cols > 0) memcpy(m->data + i * cols, r->data, (size_t)cols * sizeof(double));
    }
    return m;
}

jmk_matrix *jmk_matrix_transpose(jmk_matrix *m) {
    enum { BLOCK = 32 };
    jmk_matrix *t = new_matrix(m->cols, m->rows);
    for (int64_t ib = 0; ib < m->rows; ib += BLOCK) {
        for (int64_t jb = 0; jb < m->cols; jb += BLOCK) {
            for (int64_t i = ib; i < ib + BLOCK && i < m->rows; i++)
                for (int64_t j = jb; j < jb + BLOCK && j < m->cols; j++) t->data[j * m->rows + i] = m->data[i * m->cols + j];
        }
    }
    return t;
}

/* Perkalian matriks: b dan a disalin per blok ke tempat yang rapat, lalu dihitung oleh inti
 * kecil yang menahan MR x (NV * W) hasil di register. Memakai FMA jika prosesornya punya,
 * sehingga digit terakhir bisa berbeda di prosesor lama. */

#if defined(__x86_64__)
#include <immintrin.h>
#elif defined(__aarch64__)
#include <arm_neon.h>
#endif

enum { INNER = 256, ROWS = 96, COLS = 2040 }; /* kelipatan semua MR dan NV * W */

typedef void kernel(int64_t n, const double *a, const double *b, double *c, int64_t stride);

#define KERNEL(NAME, TARGET, VEC, W, MR, NV, LOAD, STORE, SET, FMA)                                        \
    TARGET static void NAME(int64_t n, const double *a, const double *b, double *c, int64_t stride) {      \
        VEC r[MR][NV];                                                                                     \
        for (int i = 0; i < MR; i++)                                                                       \
            for (int v = 0; v < NV; v++) r[i][v] = LOAD(c + i * stride + v * W);                           \
        for (; n > 0; n--, a += MR, b += NV * W) {                                                         \
            VEC x[NV];                                                                                     \
            _Pragma("GCC unroll 8") for (int v = 0; v < NV; v++) x[v] = LOAD(b + v * W);                   \
            _Pragma("GCC unroll 8") for (int i = 0; i < MR; i++) {                                         \
                VEC y = SET(a[i]);                                                                         \
                _Pragma("GCC unroll 8") for (int v = 0; v < NV; v++) r[i][v] = FMA(y, x[v], r[i][v]);      \
            }                                                                                              \
        }                                                                                                  \
        for (int i = 0; i < MR; i++)                                                                       \
            for (int v = 0; v < NV; v++) STORE(c + i * stride + v * W, r[i][v]);                           \
    }

#if defined(__x86_64__)
#define MUL_ADD(a, b, c) _mm_add_pd(_mm_mul_pd(a, b), c)
KERNEL(kernel_sse, , __m128d, 2, 4, 2, _mm_loadu_pd, _mm_storeu_pd, _mm_set1_pd, MUL_ADD)
KERNEL(kernel_avx2, __attribute__((target("avx2,fma"))), __m256d, 4, 4, 3, _mm256_loadu_pd, _mm256_storeu_pd, _mm256_set1_pd, _mm256_fmadd_pd)
KERNEL(kernel_avx512, __attribute__((target("avx512f"))), __m512d, 8, 8, 3, _mm512_loadu_pd, _mm512_storeu_pd, _mm512_set1_pd, _mm512_fmadd_pd)
#elif defined(__aarch64__)
#define NEON_FMA(a, b, c) vfmaq_f64(c, a, b)
KERNEL(kernel_neon, , float64x2_t, 2, 4, 4, vld1q_f64, vst1q_f64, vdupq_n_f64, NEON_FMA)
#else
#define PLAIN(p) (*(p))
#define PUT(p, v) (*(p) = (v))
#define SAME_VALUE(v) (v)
#define PLAIN_FMA(a, b, c) ((a) * (b) + (c))
KERNEL(kernel_plain, , double, 1, 4, 4, PLAIN, PUT, SAME_VALUE, PLAIN_FMA)
#endif

static kernel *choose(int *mr, int *nr) {
    *mr = 4;
#if defined(__x86_64__)
    __builtin_cpu_init();
    if (__builtin_cpu_supports("avx512f")) return *mr = 8, *nr = 24, kernel_avx512;
    if (__builtin_cpu_supports("avx2") && __builtin_cpu_supports("fma")) return *nr = 12, kernel_avx2;
    return *nr = 4, kernel_sse;
#elif defined(__aarch64__)
    return *nr = 8, kernel_neon;
#else
    return *nr = 4, kernel_plain;
#endif
}

/* Satu blok baris. Setiap blok menulis ke baris hasil yang berbeda, jadi bisa dikerjakan bersamaan. */
typedef struct {
    const jmk_matrix *a;
    jmk_matrix *c;
    const double *pb;
    double *pa; /* NULL: setiap blok menyiapkan sendiri */
    int64_t kb, jb, inner, cols;
    int mr, nr;
    kernel *run;
} product;

static bool multiply_rows(void *ctx, int64_t block) {
    const product *p = ctx;
    const jmk_matrix *a = p->a;
    jmk_matrix *c = p->c;
    int64_t ib = block * ROWS, inner = p->inner, cols = p->cols, jb = p->jb;
    int mr = p->mr, nr = p->nr;
    int64_t rows = a->rows - ib < ROWS ? a->rows - ib : ROWS;
    double *pa = p->pa != NULL ? p->pa : malloc((size_t)((ROWS + 8) * inner) * sizeof(double));
    if (pa == NULL) jmk_no_memory("out of memory");
    for (int64_t i = 0; i < rows; i += mr) {
        double *o = pa + i * inner;
        int64_t h = rows - i < mr ? rows - i : mr;
        for (int64_t k = 0; k < inner; k++, o += mr) {
            for (int64_t v = 0; v < h; v++) o[v] = a->data[(ib + i + v) * a->cols + p->kb + k];
            for (int64_t v = h; v < mr; v++) o[v] = 0;
        }
    }
    for (int64_t j = 0; j < cols; j += nr) {
        for (int64_t i = 0; i < rows; i += mr) {
            double *out = c->data + (ib + i) * c->cols + jb + j;
            int64_t w = cols - j < nr ? cols - j : nr, h = rows - i < mr ? rows - i : mr;
            if (w == nr && h == mr) {
                p->run(inner, pa + i * inner, p->pb + j * inner, out, c->cols);
                continue;
            }
            double edge[8 * 24] = {0};
            for (int64_t y = 0; y < h; y++)
                for (int64_t x = 0; x < w; x++) edge[y * nr + x] = out[y * c->cols + x];
            p->run(inner, pa + i * inner, p->pb + j * inner, edge, nr);
            for (int64_t y = 0; y < h; y++)
                for (int64_t x = 0; x < w; x++) out[y * c->cols + x] = edge[y * nr + x];
        }
    }
    if (p->pa == NULL) free(pa);
    return true;
}

jmk_matrix *jmk_matrix_multiply(jmk_matrix *a, jmk_matrix *b, int line) {
    if (a->cols != b->rows) bad_shape("multiply", a, b, line);
    jmk_matrix *c = jmk_matrix_zeros(a->rows, b->cols, line);
    int mr, nr;
    kernel *run = choose(&mr, &nr);
    int64_t width = b->cols < COLS ? b->cols + nr : COLS, depth = a->cols < INNER ? a->cols : INNER;
    int64_t blocks = (a->rows + ROWS - 1) / ROWS;
    bool wide = blocks > 1 && (double)a->rows * (double)a->cols * (double)b->cols > 4e6;
    double *pb = jmk_alloc((size_t)(width * depth + 1) * sizeof(double), false);
    double *pa = wide ? NULL : jmk_alloc((size_t)((ROWS + 8) * depth + 1) * sizeof(double), false);
    for (int64_t jb = 0; jb < b->cols; jb += COLS) {
        int64_t cols = b->cols - jb < COLS ? b->cols - jb : COLS;
        for (int64_t kb = 0; kb < a->cols; kb += INNER) {
            int64_t inner = a->cols - kb < INNER ? a->cols - kb : INNER;
            for (int64_t j = 0; j < cols; j += nr) { /* kolom yang kurang diisi nol */
                double *o = pb + j * inner;
                int64_t w = cols - j < nr ? cols - j : nr;
                for (int64_t k = 0; k < inner; k++, o += nr) {
                    const double *row = b->data + (kb + k) * b->cols + jb + j;
                    for (int64_t v = 0; v < w; v++) o[v] = row[v];
                    for (int64_t v = w; v < nr; v++) o[v] = 0;
                }
            }
            product p = {a, c, pb, pa, kb, jb, inner, cols, mr, nr, run};
            if (wide) jmk_run(blocks, multiply_rows, &p, false);
            else
                for (int64_t i = 0; i < blocks; i++) multiply_rows(&p, i);
        }
    }
    return c;
}

#define EACH(EXPR) \
    for (int64_t i = 0; i < n; i++) o[i] = EXPR; \
    break

FAST static void combine(double *restrict o, const double *a, const double *b, int64_t n, char op) {
    switch (op) {
    case '+': EACH(a[i] + b[i]);
    case '-': EACH(a[i] - b[i]);
    case '*': EACH(a[i] * b[i]);
    default: EACH(a[i] / b[i]);
    }
}

FAST static void scale(double *restrict o, const double *a, double x, int64_t n, char op, bool swap) {
    switch (op) {
    case '+': EACH(a[i] + x);
    case '*': EACH(a[i] * x);
    case '-':
        if (swap) { EACH(x - a[i]); }
        EACH(a[i] - x);
    default:
        if (swap) { EACH(x / a[i]); }
        EACH(a[i] / x);
    }
}

/* Operasi per isi untuk matrix besar dibagi per potongan. */
enum { PIECE = 1 << 16, WIDE = 1 << 19 };

typedef struct {
    double *o;
    const double *a, *b; /* b NULL: dengan satu angka, x */
    double x;
    int64_t n;
    char op;
    bool swap;
} cells;

static bool work_cells(void *ctx, int64_t i) {
    const cells *c = ctx;
    int64_t from = i * PIECE, n = c->n - from < PIECE ? c->n - from : PIECE;
    if (c->b != NULL) combine(c->o + from, c->a + from, c->b + from, n, c->op);
    else scale(c->o + from, c->a + from, c->x, n, c->op, c->swap);
    return true;
}

static void each_cell(cells c) {
    if (c.n >= WIDE) jmk_run((c.n + PIECE - 1) / PIECE, work_cells, &c, false);
    else if (c.b != NULL) combine(c.o, c.a, c.b, c.n, c.op);
    else scale(c.o, c.a, c.x, c.n, c.op, c.swap);
}

jmk_matrix *jmk_matrix_combine(jmk_matrix *a, jmk_matrix *b, char op, int line) {
    if (a->rows != b->rows || a->cols != b->cols) bad_shape("combine", a, b, line);
    jmk_matrix *m = new_matrix(a->rows, a->cols);
    each_cell((cells){m->data, a->data, b->data, 0, a->rows * a->cols, op, false});
    return m;
}

jmk_matrix *jmk_matrix_scale(jmk_matrix *a, double x, char op, bool swap) {
    jmk_matrix *m = new_matrix(a->rows, a->cols);
    each_cell((cells){m->data, a->data, NULL, x, a->rows * a->cols, op, swap});
    return m;
}

double jmk_matrix_sum(jmk_matrix *m) {
    double total = 0;
    for (int64_t i = 0; i < m->rows * m->cols; i++) total += m->data[i];
    return total;
}

L_float *jmk_matrix_row(jmk_matrix *m, int64_t i, int line) {
    if ((uint64_t)i >= (uint64_t)m->rows) i = jmk_matrix_index(m->rows, i, "row", line);
    L_float *l = L_float_new(m->cols);
    if (m->cols > 0) memcpy(l->data, m->data + i * m->cols, (size_t)m->cols * sizeof(double));
    return l;
}

L_float *jmk_matrix_col(jmk_matrix *m, int64_t j, int line) {
    if ((uint64_t)j >= (uint64_t)m->cols) j = jmk_matrix_index(m->cols, j, "column", line);
    L_float *l = L_float_new(m->rows);
    for (int64_t i = 0; i < m->rows; i++) l->data[i] = m->data[i * m->cols + j];
    return l;
}

void jmk_print_matrix(jmk_matrix *m) {
    jmk_write("[", 1);
    for (int64_t i = 0; i < m->rows; i++) {
        jmk_write(i > 0 ? ",\n [" : "[", i > 0 ? 4 : 1);
        for (int64_t j = 0; j < m->cols; j++) {
            if (j > 0) jmk_write(", ", 2);
            jmk_print_float(m->data[i * m->cols + j]);
        }
        jmk_write("]", 1);
    }
    jmk_write("]", 1);
}
