#include "thread.h"

#include <inttypes.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#ifdef _WIN32
#include <io.h>
#else
#include <unistd.h>
#endif

/* Keluaran dikumpulkan dulu. jmk_sink mengirimnya ke tempat lain, misalnya sys.stdout milik Python. */
void (*jmk_sink)(const char *data, size_t len);
static char pending[1 << 16];
static size_t pending_len;
static int terminal = -1;

static void send(const char *data, size_t len) {
    if (jmk_sink != NULL) jmk_sink(data, len);
    else fwrite(data, 1, len, stdout);
}

void jmk_flush(void) {
    if (jmk_me->working) return; /* nanti ditampilkan thread utama */
    size_t n = pending_len;
    pending_len = 0;
    if (n > 0) send(pending, n);
    if (jmk_sink == NULL) fflush(stdout);
}

/* Setiap potongan berisi karakter yang utuh, jadi tidak ada karakter yang terbelah dua. */
static void collect(char **to, size_t *used, size_t *cap, const char *data, size_t len) {
    if (len > *cap - *used) {
        size_t more = (*used + len) * 2 + 256;
        char *p = realloc(*to, more);
        if (p == NULL) jmk_too_large();
        *to = p;
        *cap = more;
    }
    if (len > 0) memcpy(*to + *used, data, len);
    *used += len;
}

size_t jmk_capture(void) {
    jmk_me->captures.on++;
    return jmk_me->captures.len;
}

jmk_captures jmk_capture_pause(jmk_captures now) {
    jmk_captures before = jmk_me->captures;
    if (now.on == 0 && before.on > 0) now.len = before.len; /* isi yang sudah ditangkap jangan ditimpa */
    jmk_me->captures = now;
    return before;
}

void jmk_write(const char *data, size_t len) {
    jmk_worker *t = jmk_me;
    if (__builtin_expect(t->captures.on > 0, 0)) {
        collect(&t->captured, &t->captures.len, &t->captured_cap, data, len);
        return;
    }
    if (__builtin_expect(t->working, 0)) {
        collect(&t->out, &t->out_len, &t->out_cap, data, len);
        return;
    }
    if (pending_len + len > sizeof pending) {
        jmk_flush();
        if (len > sizeof pending) {
            send(data, len);
            return;
        }
    }
    if (len == 0) return;
    memcpy(pending + pending_len, data, len);
    pending_len += len;
    if (data[len - 1] != '\n') return;
    if (terminal < 0) terminal = isatty(1) != 0;
    if (!terminal && jmk_sink != NULL) { /* notebook: tampilkan kemajuan, tapi tidak di setiap baris */
        static int64_t last;
        struct timespec clock;
        timespec_get(&clock, TIME_UTC);
        int64_t now = (int64_t)clock.tv_sec * 10 + clock.tv_nsec / 100000000;
        if (now == last) return;
        last = now;
    } else if (!terminal) {
        return;
    }
    jmk_flush();
}

static void put_text(const char *text) { jmk_write(text, strlen(text)); }

int jmk_finish(void) {
    jmk_flush();
    if (ferror(stdout)) {
        fputs("error: could not write output\n", stderr);
        return 1;
    }
    return 0;
}

extern const char *const *jmk_files;
void (*jmk_hook)(int, int64_t, const char *);

void jmk_panic(int line, const char *msg) {
    if (jmk_me->working) jmk_abandon(JMK_PANIC, line, msg);
    jmk_flush();
    if (jmk_hook) {
        char text[2400];
        snprintf(text, sizeof text, "%s:%d: %s", jmk_files[line >> 22], line & 0x3FFFFF, msg);
        jmk_hook(JMK_PANIC, 1, text);
    }
    fprintf(stderr, "%s:%d: error: %s\n", jmk_files[line >> 22], line & 0x3FFFFF, msg);
    exit(1);
}

void jmk_print_int(int64_t v) {
    char buf[24];
    jmk_write(buf, (size_t)sprintf(buf, "%" PRId64, v));
}

void jmk_print_bool(bool v) { put_text(v ? "True" : "False"); }

void jmk_print_str(jmk_str v) { jmk_write(v.data, (size_t)v.len); }

/* Jalan cepat untuk nilai seperti 12.5 atau 0.37. Hasilnya jumlah digit, atau 0 jika tidak berlaku.
 * Bilangan dengan paling banyak 15 digit selalu punya satu bentuk, jadi hasilnya sama dengan cara biasa. */
static int short_digits(double v, char *digits, int *exp) {
    static const double power[] = {1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8};
    if (!(v >= 1e-4 && v < 1e15)) return 0;
    for (int k = 0; k <= 8; k++) {
        double m = v * power[k] + 0.5;
        if (m >= 1e15) return 0;
        uint64_t w = (uint64_t)m;
        if ((double)w / power[k] != v) continue;
        int n = sprintf(digits, "%" PRIu64, w);
        *exp = n - 1 - k;
        return n;
    }
    return 0;
}

/* Bentuk terpendek yang jika dibaca lagi menghasilkan nilai yang sama, ditulis seperti Python. */
static int format_float(char *out, double v, bool small) {
    if (isnan(v)) return sprintf(out, "nan");
    if (isinf(v)) return sprintf(out, v < 0 ? "-inf" : "inf");
    char buf[40], digits[24], *o = out;
    int exp, n = small ? 0 : short_digits(fabs(v), digits, &exp);
    if (signbit(v)) *o++ = '-';
    if (n > 0) goto write;
    /* 15 digit (6 untuk float32) selalu cukup untuk nilai yang aslinya pendek, kecuali yang sangat kecil. */
    int p = fabs(v) < (small ? 0x1p-126 : 0x1p-1022) ? 1 : small ? 6 : 15;
    for (; p <= 17; p++) {
        snprintf(buf, sizeof buf, "%.*e", p - 1, v);
        if (small ? strtof(buf, NULL) == (float)v : strtod(buf, NULL) == v) break;
    }
    const char *c = buf + (*buf == '-');
    for (; *c != 'e'; c++) {
        if (*c != '.') digits[n++] = *c;
    }
    exp = atoi(c + 1);
write:
    while (n > 1 && digits[n - 1] == '0') n--;
    if (exp < -4 || exp >= 16) {
        *o++ = digits[0];
        if (n > 1) o += sprintf(o, ".%.*s", n - 1, digits + 1);
        o += sprintf(o, "e%c%02d", exp < 0 ? '-' : '+', abs(exp));
    } else if (exp < 0) {
        o += sprintf(o, "0.");
        for (int i = -1; i > exp; i--) *o++ = '0';
        o += sprintf(o, "%.*s", n, digits);
    } else {
        for (int i = 0; i <= exp || i < n; i++) {
            if (i == exp + 1) *o++ = '.';
            *o++ = i < n ? digits[i] : '0';
        }
        if (n <= exp + 1) o += sprintf(o, ".0");
    }
    return (int)(o - out);
}

void jmk_print_float(double v) {
    char buf[40];
    jmk_write(buf, (size_t)format_float(buf, v, false));
}

void jmk_print_float32(float v) {
    char buf[40];
    jmk_write(buf, (size_t)format_float(buf, v, true));
}

/* Seperti Python: (3+4j), atau 4j jika bagian realnya nol. */
static int format_complex(char *out, jmk_complex z) {
    double re = jmk_real(z), im = jmk_imag(z);
    bool both = re != 0 || signbit(re);
    char *o = out;
    if (both) {
        *o++ = '(';
        o += format_float(o, re, false);
        if (o[-2] == '.' && o[-1] == '0') o -= 2;
        if (!signbit(im) || isnan(im)) *o++ = '+';
    }
    o += format_float(o, im, false);
    if (o[-2] == '.' && o[-1] == '0') o -= 2;
    *o++ = 'j';
    if (both) *o++ = ')';
    return (int)(o - out);
}

void jmk_print_complex(jmk_complex v) {
    char buf[80];
    jmk_write(buf, (size_t)format_complex(buf, v));
}

void jmk_print_uint64(uint64_t v) {
    char buf[24];
    jmk_write(buf, (size_t)sprintf(buf, "%" PRIu64, v));
}

/* Cara Smith, sama dengan CPython. Lebih tahan terhadap angka yang sangat besar atau kecil. */
jmk_complex jmk_complex_div(jmk_complex a, jmk_complex b) {
    double ar = jmk_real(a), ai = jmk_imag(a), br = jmk_real(b), bi = jmk_imag(b);
    if (fabs(br) >= fabs(bi)) {
        double ratio = bi / br, d = br + bi * ratio;
        return jmk_make_complex((ar + ai * ratio) / d, (ai - ar * ratio) / d);
    }
    double ratio = br / bi, d = br * ratio + bi;
    return jmk_make_complex((ar * ratio + ai) / d, (ai * ratio - ar) / d);
}

static int encode(char *out, jmk_rune c) {
    uint32_t v = (uint32_t)c;
    if (v < 0x80) {
        out[0] = (char)v;
        return 1;
    }
    int n = v < 0x800 ? 2 : v < 0x10000 ? 3 : 4;
    for (int i = n - 1; i > 0; i--, v >>= 6) out[i] = (char)(0x80 | (v & 0x3F));
    out[0] = (char)((n == 2 ? 0xC0 : n == 3 ? 0xE0 : 0xF0) | v);
    return n;
}

/* Membaca satu karakter dan memajukan *i. Byte yang rusak menjadi U+FFFD. */
jmk_rune jmk_decode(jmk_str s, int64_t *i) {
    unsigned char c = (unsigned char)s.data[(*i)++];
    if (c < 0x80) return c;
    int more = c >= 0xF0 ? 3 : c >= 0xE0 ? 2 : 1;
    if (c < 0xC2 || c > 0xF4 || *i + more > s.len) return 0xFFFD;
    uint32_t v = c & (0x3Fu >> more);
    for (int k = 0; k < more; k++) {
        unsigned char d = (unsigned char)s.data[*i + k];
        if ((d & 0xC0) != 0x80) return 0xFFFD;
        v = v << 6 | (d & 0x3F);
    }
    *i += more;
    return jmk_is_rune((jmk_rune)v) ? (jmk_rune)v : 0xFFFD;
}

void jmk_print_rune(jmk_rune v) {
    char buf[4];
    jmk_write(buf, (size_t)encode(buf, v));
}

int jmk_str_compare(jmk_str a, jmk_str b) {
    int64_t n = a.len < b.len ? a.len : b.len;
    int r = n > 0 ? memcmp(a.data, b.data, (size_t)n) : 0;
    return r != 0 ? r : (a.len > b.len) - (a.len < b.len);
}

int64_t jmk_str_len(jmk_str s) {
    int64_t n = 0;
    for (int64_t i = 0; i < s.len; i++) n += ((unsigned char)s.data[i] & 0xC0) != 0x80;
    return n;
}

/* Indeks menghitung karakter, bukan byte. Hasilnya memakai isi teks aslinya. */
jmk_str jmk_str_slice(jmk_str s, int64_t from, int64_t to) {
    int64_t len = jmk_str_len(s);
    jmk_slice_range(len, &from, &to);
    if (len == s.len) return (jmk_str){s.data + from, to - from};
    int64_t start = s.len, end = s.len, n = 0;
    for (int64_t i = 0; i < s.len; i++) {
        if (((unsigned char)s.data[i] & 0xC0) == 0x80) continue;
        if (n == from) start = i;
        if (n == to) {
            end = i;
            break;
        }
        n++;
    }
    return (jmk_str){s.data + start, end - start};
}

double jmk_float_mod(double a, double b) {
    double r = fmod(a, b);
    if (r == 0) return copysign(0.0, b);
    return (r < 0) != (b < 0) ? r + b : r;
}

bool jmk_print_enter(void) {
    if (jmk_me->depth < 50) {
        jmk_me->depth++;
        return true;
    }
    put_text("...");
    return false;
}

void jmk_print_leave(void) { jmk_me->depth--; }

void jmk_print_reset(void) {
    jmk_me->depth = 0;
    if (!jmk_me->working) jmk_me->own_seed = false;
    jmk_me->captures = (jmk_captures){0, 0};
}

void jmk_print_quoted(jmk_str s) {
    bool one = s.len > 0 && memchr(s.data, '\'', (size_t)s.len), two = s.len > 0 && memchr(s.data, '"', (size_t)s.len);
    char quote = one && !two ? '"' : '\'';
    jmk_write(&quote, 1);
    int64_t from = 0; /* awal bagian yang bisa ditulis apa adanya */
    for (int64_t i = 0; i < s.len; i++) {
        unsigned char c = (unsigned char)s.data[i];
        if (c >= 32 && c != 127 && c != quote && c != '\\') continue;
        char buf[8];
        int n;
        if (c == '\n') n = sprintf(buf, "\\n");
        else if (c == '\t') n = sprintf(buf, "\\t");
        else if (c == '\r') n = sprintf(buf, "\\r");
        else if (c < 32 || c == 127) n = sprintf(buf, "\\x%02x", c);
        else n = sprintf(buf, "\\%c", c);
        jmk_write(s.data + from, (size_t)(i - from));
        jmk_write(buf, (size_t)n);
        from = i + 1;
    }
    jmk_write(s.data + from, (size_t)(s.len - from));
    jmk_write(&quote, 1);
}

int64_t jmk_index(int64_t len, int64_t i, int line) {
    if (i < 0 && i >= -len) return i + len;
    char msg[100];
    snprintf(msg, sizeof msg, "index %" PRId64 " is out of range, the list has %" PRId64 " items", i, len);
    jmk_panic(line, msg);
}

/* Satu byte lebih, supaya alamat akhir teks tetap menunjuk ke objek yang sama. */
static char *new_text(int64_t len) { return jmk_alloc((size_t)len + 1, false); }

static jmk_str text(const char *data, int n) {
    char *p = new_text(n);
    memcpy(p, data, (size_t)n);
    return (jmk_str){p, n};
}

static char *put(char *out, jmk_str s) {
    if (s.len > 0) memcpy(out, s.data, (size_t)s.len);
    return out + s.len;
}

/* Teks tidak pernah berubah, tetapi tempat kosong di belakang hasil sambungan terakhir belum
 * dipakai siapa pun. Jadi s += x cukup menulis di sana, dan loop sambungan tidak menjadi kuadratik. */
jmk_str jmk_str_add(jmk_str a, jmk_str b) {
    if (a.len == 0) return b;
    if (b.len == 0) return a;
    jmk_worker *me = jmk_me;
    int64_t len = a.len + b.len;
    char *end = (char *)a.data + a.len;
    bool again = end == me->join_end;
    if (again && me->join_limit - end > b.len) {
        memcpy(end, b.data, (size_t)b.len);
        me->join_end = end + b.len;
        return (jmk_str){a.data, len};
    }
    size_t size = (size_t)(again ? len * 2 : len) + 1;
    char *p = jmk_alloc(size, false);
    put(put(p, a), b);
    me->join_end = p + len;
    me->join_limit = p + jmk_real_size(size);
    return (jmk_str){p, len};
}

jmk_str jmk_int_to_str(int64_t v) {
    char buf[24], *p = buf + sizeof buf;
    uint64_t u = v < 0 ? -(uint64_t)v : (uint64_t)v;
    do *--p = (char)('0' + u % 10);
    while ((u /= 10) != 0);
    if (v < 0) *--p = '-';
    return text(p, (int)(buf + sizeof buf - p));
}

jmk_str jmk_float_to_str(double v) {
    char buf[40];
    return text(buf, format_float(buf, v, false));
}

jmk_str jmk_uint64_to_str(uint64_t v) {
    char buf[24];
    return text(buf, sprintf(buf, "%" PRIu64, v));
}

jmk_str jmk_float32_to_str(float v) {
    char buf[40];
    return text(buf, format_float(buf, v, true));
}

jmk_str jmk_complex_to_str(jmk_complex v) {
    char buf[80];
    return text(buf, format_complex(buf, v));
}

static const char ascii[128] = {
    0,  1,  2,  3,  4,  5,  6,  7,  8,  9,  10, 11, 12, 13, 14, 15, 16, 17, 18,  19,  20,  21,  22,  23,  24,  25,
    26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44,  45,  46,  47,  48,  49,  50,  51,
    52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 70,  71,  72,  73,  74,  75,  76,  77,
    78, 79, 80, 81, 82, 83, 84, 85, 86, 87, 88, 89, 90, 91, 92, 93, 94, 95, 96,  97,  98,  99,  100, 101, 102, 103,
    104, 105, 106, 107, 108, 109, 110, 111, 112, 113, 114, 115, 116, 117, 118, 119, 120, 121, 122, 123, 124, 125, 126, 127};

jmk_str jmk_rune_to_str(jmk_rune v) {
    if (v < 0x80) return (jmk_str){&ascii[v], 1};
    char buf[4];
    return text(buf, encode(buf, v));
}

jmk_rune jmk_str_to_rune(jmk_str s, int line) {
    int64_t i = 0;
    jmk_rune c = s.len > 0 ? jmk_next_rune(s, &i) : 0;
    if (s.len == 0 || i != s.len) jmk_panic(line, "a rune is exactly one character");
    return c;
}

jmk_str jmk_bool_to_str(bool v) { return v ? (jmk_str){"True", 4} : (jmk_str){"False", 5}; }

static bool is_space(char c) { return c == ' ' || (c >= '\t' && c <= '\r'); }

jmk_str jmk_str_strip(jmk_str s) {
    while (s.len > 0 && is_space(s.data[0])) s.data++, s.len--;
    while (s.len > 0 && is_space(s.data[s.len - 1])) s.len--;
    return s;
}

static jmk_str change_case(jmk_str s, char from, char to) {
    char *p = new_text(s.len);
    for (int64_t i = 0; i < s.len; i++) {
        char c = s.data[i];
        p[i] = c >= from && c <= to ? (char)(c ^ 32) : c;
    }
    return (jmk_str){p, s.len};
}

jmk_str jmk_str_lower(jmk_str s) { return change_case(s, 'A', 'Z'); }
jmk_str jmk_str_upper(jmk_str s) { return change_case(s, 'a', 'z'); }

bool jmk_str_startswith(jmk_str s, jmk_str part) {
    return s.len >= part.len && jmk_str_compare((jmk_str){s.data, part.len}, part) == 0;
}

bool jmk_str_endswith(jmk_str s, jmk_str part) {
    return s.len >= part.len && jmk_str_compare((jmk_str){s.data + s.len - part.len, part.len}, part) == 0;
}

/* Posisi part mulai dari from, atau -1. part tidak boleh kosong. */
static int64_t find(jmk_str s, jmk_str part, int64_t from) {
    while (from + part.len <= s.len) {
        const char *p = memchr(s.data + from, part.data[0], (size_t)(s.len - part.len + 1 - from));
        if (p == NULL) break;
        if (memcmp(p, part.data, (size_t)part.len) == 0) return p - s.data;
        from = p - s.data + 1;
    }
    return -1;
}

bool jmk_str_contains(jmk_str s, jmk_str part) { return part.len == 0 || find(s, part, 0) >= 0; }

jmk_str jmk_str_replace(jmk_str s, jmk_str old, jmk_str new) {
    if (old.len == 0) return s;
    int64_t n = 0;
    for (int64_t i = 0; (i = find(s, old, i)) >= 0; i += old.len) n++;
    if (n == 0) return s;
    int64_t len = s.len + n * (new.len - old.len);
    char *p = new_text(len), *o = p;
    int64_t from = 0;
    for (int64_t i; (i = find(s, old, from)) >= 0; from = i + old.len) {
        o = put(put(o, (jmk_str){s.data + from, i - from}), new);
    }
    put(o, (jmk_str){s.data + from, s.len - from});
    return (jmk_str){p, len};
}

JMK_LIST_FUNCS(L_str, jmk_str, true)

JMK_LIST_FUNCS(L_rune, jmk_rune, false)

L_rune *jmk_str_runes(jmk_str s) {
    L_rune *l = L_rune_new(jmk_str_len(s));
    l->len = 0;
    for (int64_t i = 0; i < s.len;) L_rune_append(l, jmk_next_rune(s, &i));
    return l;
}

/* Potongan memakai isi teks aslinya, tanpa menyalin. */
L_str *jmk_str_split(jmk_str s) {
    L_str *l = L_str_new(0);
    for (int64_t i = 0;;) {
        while (i < s.len && is_space(s.data[i])) i++;
        if (i == s.len) return l;
        int64_t from = i;
        while (i < s.len && !is_space(s.data[i])) i++;
        L_str_append(l, (jmk_str){s.data + from, i - from});
    }
}

L_str *jmk_str_split_by(jmk_str s, jmk_str sep, int line) {
    if (sep.len == 0) jmk_panic(line, "the separator cannot be empty");
    L_str *l = L_str_new(0);
    int64_t from = 0;
    for (int64_t i; (i = find(s, sep, from)) >= 0; from = i + sep.len) {
        L_str_append(l, (jmk_str){s.data + from, i - from});
    }
    L_str_append(l, (jmk_str){s.data + from, s.len - from});
    return l;
}

jmk_str jmk_str_join(jmk_str sep, L_str *parts) {
    int64_t len = 0;
    for (int64_t i = 0; i < parts->len; i++) len += parts->data[i].len + (i > 0 ? sep.len : 0);
    char *p = new_text(len), *o = p;
    for (int64_t i = 0; i < parts->len; i++) {
        if (i > 0) o = put(o, sep);
        o = put(o, parts->data[i]);
    }
    return (jmk_str){p, len};
}

#define JMK_SORT(N, T)                                                 \
    static int compare_##N(const void *a, const void *b) {             \
        T x = *(const T *)a, y = *(const T *)b;                        \
        return (x > y) - (x < y);                                      \
    }                                                                  \
    void jmk_sort_##N(T *data, int64_t n) {                            \
        if (n > 1) qsort(data, (size_t)n, sizeof *data, compare_##N);  \
    }

/* nan selalu di akhir. */
#define JMK_SORT_FLOAT(N, T)                                           \
    static int compare_##N(const void *a, const void *b) {             \
        T x = *(const T *)a, y = *(const T *)b;                        \
        if (isnan(x) || isnan(y)) return !!isnan(x) - !!isnan(y);      \
        return (x > y) - (x < y);                                      \
    }                                                                  \
    void jmk_sort_##N(T *data, int64_t n) {                            \
        if (n > 1) qsort(data, (size_t)n, sizeof *data, compare_##N);  \
    }

JMK_SORT(int, int64_t)
JMK_SORT(int8, int8_t)
JMK_SORT(int16, int16_t)
JMK_SORT(int32, int32_t)
JMK_SORT(uint8, uint8_t)
JMK_SORT(uint16, uint16_t)
JMK_SORT(uint32, uint32_t)
JMK_SORT(uint64, uint64_t)
JMK_SORT(rune, jmk_rune)
JMK_SORT_FLOAT(float, double)
JMK_SORT_FLOAT(float32, float)

static int compare_str(const void *a, const void *b) {
    return jmk_str_compare(*(const jmk_str *)a, *(const jmk_str *)b);
}

void jmk_sort_str(jmk_str *data, int64_t n) {
    if (n > 1) qsort(data, (size_t)n, sizeof *data, compare_str);
}

void jmk_print_Error(jmk_error e) { jmk_print_str(e.message); }

void jmk_fail(jmk_error e) {
    jmk_flush();
    fputs("error: ", stderr);
    fwrite(e.message.data, 1, (size_t)e.message.len, stderr);
    fputc('\n', stderr);
    exit(1);
}

/* `teks` diikuti alasannya. Teks yang sangat panjang dipotong. */
static bool bad_text(jmk_str s, const char *why, jmk_error *e) {
    int64_t n = s.len;
    if (n > 40) {
        for (n = 40; n > 0 && ((unsigned char)s.data[n] & 0xC0) == 0x80;) n--;
    }
    char buf[120];
    e->message = text(buf, snprintf(buf, sizeof buf, "`%.*s%s` %s", (int)n, s.data, n < s.len ? "..." : "", why));
    return false;
}

bool jmk_parse_int(jmk_str s, int64_t *out, jmk_error *e) {
    jmk_str t = jmk_str_strip(s);
    int64_t i = t.len > 0 && (t.data[0] == '-' || t.data[0] == '+'), v = 0;
    bool minus = i > 0 && t.data[0] == '-';
    if (i == t.len) return bad_text(s, "is not an int", e);
    bool fits = true;
    for (; i < t.len; i++) {
        int d = t.data[i] - '0';
        if (d < 0 || d > 9) return bad_text(s, "is not an int", e);
        /* Dihitung sebagai negatif, supaya nilai terkecil juga muat. */
        fits = fits && !__builtin_mul_overflow(v, 10, &v) && !__builtin_sub_overflow(v, d, &v);
    }
    if (!minus) fits = fits && !__builtin_sub_overflow(0, v, &v);
    if (!fits) return bad_text(s, "does not fit in int", e);
    *out = v;
    return true;
}

static bool same_word(jmk_str s, const char *word) {
    int64_t n = (int64_t)strlen(word);
    if (s.len != n) return false;
    for (int64_t i = 0; i < n; i++) {
        if ((s.data[i] | 32) != word[i]) return false;
    }
    return true;
}

bool jmk_parse_float(jmk_str s, double *out, jmk_error *e) {
    static const double power[] = {1e0,  1e1,  1e2,  1e3,  1e4,  1e5,  1e6,  1e7,  1e8,  1e9,  1e10, 1e11,
                                   1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22};
    jmk_str t = jmk_str_strip(s);
    int64_t i = t.len > 0 && (t.data[0] == '-' || t.data[0] == '+');
    bool minus = i > 0 && t.data[0] == '-';
    jmk_str word = {t.data + i, t.len - i};
    if (same_word(word, "inf") || same_word(word, "infinity") || same_word(word, "nan")) {
        double v = (word.data[0] | 32) == 'n' ? (double)NAN : (double)INFINITY;
        *out = minus ? -v : v;
        return true;
    }
    uint64_t m = 0;
    int digits = 0, exp = 0;
    bool seen = false, simple = true;
    for (bool dot = false; i < t.len; i++) {
        char c = t.data[i];
        if (c == '.' && !dot) {
            dot = true;
            continue;
        }
        if (c < '0' || c > '9') break;
        seen = true;
        if (m > 0 || c != '0') digits++;
        if (digits <= 18) {
            m = m * 10 + (uint64_t)(c - '0');
            exp -= dot;
        }
    }
    if (!seen) return bad_text(s, "is not a float", e);
    if (i < t.len) {
        if ((t.data[i] | 32) != 'e') return bad_text(s, "is not a float", e);
        i++;
        if (i < t.len && (t.data[i] == '-' || t.data[i] == '+')) i++;
        if (i == t.len) return bad_text(s, "is not a float", e);
        for (; i < t.len; i++) {
            if (t.data[i] < '0' || t.data[i] > '9') return bad_text(s, "is not a float", e);
        }
        simple = false;
    }
    /* Kedua angka bisa disimpan persis, jadi satu operasi sudah memberi pembulatan yang benar. */
    if (simple && digits <= 18 && m <= (uint64_t)1 << 53 && exp >= -22) {
        double v = (double)m / power[-exp];
        *out = minus ? -v : v;
        return true;
    }
    char *copy = new_text(t.len);
    memcpy(copy, t.data, (size_t)t.len);
    copy[t.len] = 0;
    *out = strtod(copy, NULL);
    return true;
}

void jmk_missing_int(int64_t k, int line) {
    char msg[80];
    snprintf(msg, sizeof msg, "key %" PRId64 " is not in the map", k);
    jmk_panic(line, msg);
}

void jmk_missing_str(jmk_str k, int line) {
    char msg[120];
    snprintf(msg, sizeof msg, "key `%.*s%s` is not in the map", (int)(k.len > 60 ? 60 : k.len), k.data, k.len > 60 ? "..." : "");
    jmk_panic(line, msg);
}

void jmk_no_memory(const char *text) {
    if (jmk_me->working) jmk_abandon(JMK_MEMORY, 1, text);
    if (jmk_me->locked) jmk_unlock_all();
    jmk_flush();
    if (jmk_hook) jmk_hook(JMK_MEMORY, 1, text);
    fprintf(stderr, "error: %s\n", text);
    exit(1);
}

void jmk_too_large(void) { jmk_no_memory("this map is too large"); }

/* ---------- format ---------- */

jmk_str jmk_captured(size_t from) {
    jmk_worker *t = jmk_me;
    size_t len = t->captures.len - from;
    char *p = new_text((int64_t)len);
    if (len > 0) memcpy(p, t->captured + from, len);
    t->captures.len = from;
    t->captures.on--;
    if (t->captures.on == 0 && from == 0 && t->captured_cap > (size_t)1 << 20) { /* teks besar jarang berulang */
        free(t->captured);
        t->captured = NULL;
        t->captured_cap = 0;
    }
    return (jmk_str){p, (int64_t)len};
}

/* sign adalah bagian depan yang tetap di kiri jika arahnya '='. */
static jmk_str pad(const char *sign, jmk_str body, jmk_format f, char align) {
    if (f.align != 0) align = f.align;
    int64_t n = (int64_t)strlen(sign), more = f.width - n - jmk_str_len(body);
    if (more < 0) more = 0;
    int64_t left = align == '>' ? more : align == '^' ? more / 2 : 0, middle = align == '=' ? more : 0;
    char fill[4];
    int size = encode(fill, f.fill);
    char *p = new_text(n + body.len + more * size), *o = p;
    for (int64_t i = 0; i < left; i++, o += size) memcpy(o, fill, (size_t)size);
    memcpy(o, sign, (size_t)n);
    o += n;
    for (int64_t i = 0; i < middle; i++, o += size) memcpy(o, fill, (size_t)size);
    o = put(o, body);
    for (int64_t i = left + middle; i < more; i++, o += size) memcpy(o, fill, (size_t)size);
    return (jmk_str){p, o - p};
}

/* digits berisi angka tanpa tanda. */
static jmk_str format_number(const char *digits, int n, bool negative, jmk_format f) {
    char grouped[1024], sign[2] = {negative ? '-' : f.sign, 0};
    if (f.group != 0) {
        int whole = 0, m = 0;
        while (whole < n && digits[whole] >= '0' && digits[whole] <= '9') whole++;
        for (int i = 0; i < n; i++) {
            if (i > 0 && i < whole && (whole - i) % 3 == 0) grouped[m++] = f.group;
            grouped[m++] = digits[i];
        }
        digits = grouped;
        n = m;
    }
    return pad(sign, (jmk_str){digits, n}, f, '>');
}

jmk_str jmk_format_int(uint64_t v, bool negative, jmk_format f) {
    char buf[72];
    int n;
    if (f.type == 'x' || f.type == 'X' || f.type == 'b' || f.type == 'o') {
        int shift = f.type == 'b' ? 1 : f.type == 'o' ? 3 : 4, i = sizeof buf;
        do buf[--i] = (f.type == 'X' ? "0123456789ABCDEF" : "0123456789abcdef")[v & ((1u << shift) - 1)];
        while ((v >>= shift) != 0);
        n = (int)sizeof buf - i;
        memmove(buf, buf + i, (size_t)n);
    } else {
        n = sprintf(buf, "%" PRIu64, v);
    }
    return format_number(buf, n, negative, f);
}

jmk_str jmk_format_float(double v, bool small, jmk_format f) {
    char buf[512];
    bool negative = !isnan(v) && signbit(v);
    double x = isnan(v) ? v : fabs(v);
    int n, digits = f.precision < 0 ? 6 : f.precision;
    if (f.type == '%') x *= 100;
    if (isnan(x) || isinf(x) || f.type == 0) n = format_float(buf, x, small);
    else if (f.type == 'e') n = snprintf(buf, sizeof buf, "%.*e", digits, x);
    else if (f.type == 'g') n = snprintf(buf, sizeof buf, "%.*g", digits, x);
    else n = snprintf(buf, sizeof buf, "%.*f", digits, x);
    if (f.type == '%') buf[n++] = '%';
    return format_number(buf, n, negative, f);
}

jmk_str jmk_format_str(jmk_str s, jmk_format f) {
    if (f.precision >= 0 && jmk_str_len(s) > f.precision) s = jmk_str_slice(s, 0, f.precision);
    return pad("", s, f, '<');
}

/* ---------- pangkat ---------- */

int64_t jmk_pow(int64_t x, int64_t n, int line) {
    if (n < 0) jmk_panic(line, "a negative power of int is not a whole number");
    int64_t r = 1;
    for (;;) {
        if (n & 1) r = jmk_mul(r, x, line);
        if ((n >>= 1) == 0) return r;
        x = jmk_mul(x, x, line);
    }
}

uint64_t jmk_uint64_pow(uint64_t x, uint64_t n, int line) {
    uint64_t r = 1;
    for (;;) {
        if (n & 1) r = jmk_uint64_mul(r, x, line);
        if ((n >>= 1) == 0) return r;
        x = jmk_uint64_mul(x, x, line);
    }
}

void jmk_zip_length(int64_t a, int64_t b, int line) {
    char msg[120];
    snprintf(msg, sizeof msg, "zip needs lists of the same length, but these have %" PRId64 " and %" PRId64 " items", a, b);
    jmk_panic(line, msg);
}

/* ---------- mencari teks ---------- */

/* Letak byte dari part mulai dari `from`, atau -1. */
static int64_t find_from(jmk_str s, jmk_str part, int64_t from) {
    if (part.len == 0) return from;
    while (from + part.len <= s.len) {
        const char *p = memchr(s.data + from, part.data[0], (size_t)(s.len - part.len - from + 1));
        if (p == NULL) return -1;
        from = p - s.data;
        if (memcmp(p, part.data, (size_t)part.len) == 0) return from;
        from++;
    }
    return -1;
}

/* Hasilnya menghitung karakter, bukan byte. */
int64_t jmk_str_index(jmk_str s, jmk_str part) {
    int64_t at = find_from(s, part, 0);
    return at < 0 ? -1 : jmk_str_len((jmk_str){s.data, at});
}

int64_t jmk_str_count(jmk_str s, jmk_str part, int line) {
    if (part.len == 0) jmk_panic(line, "cannot count empty text");
    int64_t n = 0;
    for (int64_t at = find_from(s, part, 0); at >= 0; at = find_from(s, part, at + part.len)) n++;
    return n;
}

/* Pesan yang terlalu panjang dipotong, di batas karakter. */
void jmk_panic_str(int line, jmk_str msg) {
    char text[2048];
    int64_t n = msg.len;
    bool cut = n > 2000;
    if (cut) {
        n = 2000;
        while (n > 0 && ((unsigned char)msg.data[n] & 0xC0) == 0x80) n--;
    }
    memcpy(text, msg.data, (size_t)n);
    strcpy(text + n, cut ? "..." : "");
    jmk_panic(line, text);
}
