/* Membaca dan menulis JSON. Kode untuk setiap tipe dibuat compiler, di sini bagian bersamanya. */
#include <inttypes.h>
#include <math.h>
#include <stdio.h>
#include <string.h>

#include "jmk.h"

/* ---------- membaca ---------- */

static void spaces(jmk_json *j) {
    while (j->p < j->end && (*j->p == ' ' || *j->p == '\n' || *j->p == '\t' || *j->p == '\r')) j->p++;
}

bool jmk_json_fail(jmk_json *j, const char *why) {
    if (j->why[0] == 0) {
        snprintf(j->why, sizeof j->why, "%s", why);
        j->bad = j->p;
    }
    return false;
}

static const char *found(jmk_json *j) {
    if (j->p >= j->end) return "the end of the text";
    switch (*j->p) {
    case '"': return "text";
    case '{': return "an object";
    case '[': return "a list";
    case 't':
    case 'f': return "a bool";
    case 'n': return "null";
    }
    if (*j->p == '-' || (*j->p >= '0' && *j->p <= '9')) return "a number";
    return "something that is not JSON";
}

static bool expected(jmk_json *j, const char *what) {
    char why[120];
    snprintf(why, sizeof why, "needs %s, but this is %s", what, found(j));
    return jmk_json_fail(j, why);
}

/* Menambahkan letak kesalahan dari dalam ke luar, misalnya users[2].age. */
static bool inside(jmk_json *j, const char *part, int n) {
    char old[sizeof j->path];
    memcpy(old, j->path, sizeof old);
    snprintf(j->path, sizeof j->path, "%.*s%s%s", n, part, old[0] != 0 && old[0] != '[' ? "." : "", old);
    return false;
}

bool jmk_json_in(jmk_json *j, jmk_str name) { return inside(j, name.data, (int)(name.len > 60 ? 60 : name.len)); }

bool jmk_json_at(jmk_json *j, int64_t i) {
    char part[32];
    return inside(j, part, snprintf(part, sizeof part, "[%" PRId64 "]", i));
}

bool jmk_json_missing(jmk_json *j, const char *name) {
    char why[120];
    snprintf(why, sizeof why, "has no `%.80s`", name);
    return jmk_json_fail(j, why);
}

bool jmk_json_null(jmk_json *j) {
    spaces(j);
    if (j->end - j->p < 4 || memcmp(j->p, "null", 4) != 0) return false;
    j->p += 4;
    return true;
}

bool jmk_json_open(jmk_json *j, char c) {
    spaces(j);
    if (j->p >= j->end || *j->p != c) return expected(j, c == '{' ? "an object" : "a list");
    if (++j->depth > 1000) return jmk_json_fail(j, "is nested too deeply");
    j->p++;
    return true;
}

/* Maju ke isi berikutnya. false berarti sudah habis, atau ada kesalahan. */
bool jmk_json_next(jmk_json *j, bool *first, char close) {
    spaces(j);
    if (j->p < j->end && *j->p == close) {
        j->p++;
        j->depth--;
        return false;
    }
    if (!*first) {
        if (j->p >= j->end || *j->p != ',') return jmk_json_fail(j, close == ']' ? "needs `,` or `]` after this item" : "needs `,` or `}` after this value");
        j->p++;
        spaces(j);
        if (j->p < j->end && *j->p == close) return jmk_json_fail(j, "has an extra `,`");
    }
    *first = false;
    return true;
}

static int hex(const char *p) {
    int v = 0;
    for (int i = 0; i < 4; i++) {
        char c = p[i];
        int d = c >= '0' && c <= '9' ? c - '0' : (c | 32) >= 'a' && (c | 32) <= 'f' ? (c | 32) - 'a' + 10 : -1;
        if (d < 0) return -1;
        v = v << 4 | d;
    }
    return v;
}

/* Membaca \uXXXX setelah huruf u. Karakter di atas U+FFFF ditulis dengan dua bagian. */
static int64_t unicode(jmk_json *j) {
    if (j->end - j->p < 4) return -1;
    int64_t v = hex(j->p);
    if (v < 0 || (v >= 0xDC00 && v <= 0xDFFF)) return -1;
    j->p += 4;
    if (v < 0xD800 || v > 0xDBFF) return v;
    if (j->end - j->p < 6 || j->p[0] != '\\' || j->p[1] != 'u') return -1;
    int64_t low = hex(j->p + 2);
    if (low < 0xDC00 || low > 0xDFFF) return -1;
    j->p += 6;
    return 0x10000 + ((v - 0xD800) << 10) + (low - 0xDC00);
}

bool jmk_json_str(jmk_json *j, jmk_str *out) {
    spaces(j);
    if (j->p >= j->end || *j->p != '"') return expected(j, "text");
    const char *from = ++j->p, *q = from;
    while (q < j->end && *q != '"') {
        if ((unsigned char)*q < 0x20) {
            j->p = q;
            return jmk_json_fail(j, "has a line break or control character inside the text");
        }
        q += *q == '\\' ? 2 : 1;
    }
    if (q >= j->end) {
        j->p = from - 1;
        return jmk_json_fail(j, "is missing its closing quote");
    }
    char *p = jmk_alloc((size_t)(q - from) + 1, false), *o = p;
    while (j->p < q) {
        const char *stop = memchr(j->p, '\\', (size_t)(q - j->p));
        size_t n = (size_t)((stop != NULL ? stop : q) - j->p);
        memcpy(o, j->p, n);
        o += n;
        j->p += n;
        if (stop == NULL) break;
        char c = j->p[1];
        j->p += 2;
        const char *plain = "\"\\/bfnrt", *at = c != 0 ? strchr(plain, c) : NULL;
        if (at != NULL) {
            *o++ = "\"\\/\b\f\n\r\t"[at - plain];
            continue;
        }
        int64_t v = c == 'u' ? unicode(j) : -1;
        if (v < 0) {
            j->p = stop;
            return jmk_json_fail(j, "has an escape that is not valid");
        }
        jmk_str s = jmk_rune_to_str((jmk_rune)v);
        memcpy(o, s.data, (size_t)s.len);
        o += s.len;
    }
    j->p = q + 1;
    *out = (jmk_str){p, o - p};
    return true;
}

/* Kunci object beserta titik duanya. */
bool jmk_json_key(jmk_json *j, bool *first, jmk_str *key) {
    if (!jmk_json_next(j, first, '}')) return false;
    spaces(j);
    if (j->p >= j->end || *j->p != '"') return jmk_json_fail(j, "needs a name in double quotes here");
    if (!jmk_json_str(j, key)) return false;
    spaces(j);
    if (j->p >= j->end || *j->p != ':') return jmk_json_fail(j, "needs `:` after the name");
    j->p++;
    return true;
}

/* Panjang bilangan menurut aturan JSON, atau 0. whole bernilai false jika ada titik atau pangkat. */
static size_t number(jmk_json *j, bool *whole) {
    const char *p = j->p, *end = j->end;
    *whole = true;
    if (p < end && *p == '-') p++;
    if (p >= end || *p < '0' || *p > '9') return 0;
    if (*p == '0') p++;
    else
        while (p < end && *p >= '0' && *p <= '9') p++;
    if (p < end && *p >= '0' && *p <= '9') return 0; /* 012 */
    if (p < end && *p == '.') {
        *whole = false;
        const char *from = ++p;
        while (p < end && *p >= '0' && *p <= '9') p++;
        if (p == from) return 0;
    }
    if (p < end && (*p | 32) == 'e') {
        *whole = false;
        p++;
        if (p < end && (*p == '-' || *p == '+')) p++;
        const char *from = p;
        while (p < end && *p >= '0' && *p <= '9') p++;
        if (p == from) return 0;
    }
    return (size_t)(p - j->p);
}

static bool starts_number(jmk_json *j, const char *what) {
    spaces(j);
    if (j->p < j->end && (*j->p == '-' || (*j->p >= '0' && *j->p <= '9'))) return true;
    return expected(j, what);
}

bool jmk_json_float(jmk_json *j, double *out) {
    bool whole;
    if (!starts_number(j, "a number")) return false;
    size_t n = number(j, &whole);
    if (n == 0) return jmk_json_fail(j, "is not a valid number");
    jmk_error e;
    if (!jmk_parse_float((jmk_str){j->p, (int64_t)n}, out, &e) || isinf(*out)) return jmk_json_fail(j, "is too large for float");
    j->p += n;
    return true;
}

/* Bilangan bulat apa pun yang muat di int64 atau uint64. */
static bool integer(jmk_json *j, uint64_t *size, bool *minus) {
    bool whole;
    if (!starts_number(j, "a whole number")) return false;
    size_t n = number(j, &whole);
    if (n == 0) return jmk_json_fail(j, "is not a valid number");
    if (!whole) return jmk_json_fail(j, "needs a whole number, but this has decimals");
    *minus = *j->p == '-';
    *size = 0;
    for (size_t i = *minus; i < n; i++) {
        if (__builtin_mul_overflow(*size, 10, size) || __builtin_add_overflow(*size, (uint64_t)(j->p[i] - '0'), size)) return jmk_json_fail(j, "is too large");
    }
    j->p += n;
    return true;
}

bool jmk_json_int(jmk_json *j, int64_t *out) {
    spaces(j);
    const char *from = j->p;
    uint64_t v;
    bool minus;
    if (!integer(j, &v, &minus)) return false;
    if (v > (uint64_t)INT64_MAX + minus) {
        j->p = from;
        return jmk_json_fail(j, "is too large");
    }
    *out = minus ? (int64_t)(0 - v) : (int64_t)v;
    return true;
}

bool jmk_json_uint64(jmk_json *j, uint64_t *out) {
    spaces(j);
    const char *from = j->p;
    bool minus;
    if (!integer(j, out, &minus)) return false;
    if (!minus || *out == 0) return true;
    j->p = from;
    return jmk_json_fail(j, "cannot be negative");
}

bool jmk_json_bool(jmk_json *j, bool *out) {
    spaces(j);
    size_t left = (size_t)(j->end - j->p);
    if (left >= 4 && memcmp(j->p, "true", 4) == 0) {
        j->p += 4;
        return *out = true;
    }
    if (left >= 5 && memcmp(j->p, "false", 5) == 0) {
        j->p += 5;
        *out = false;
        return true;
    }
    return expected(j, "a bool");
}

bool jmk_json_rune(jmk_json *j, jmk_rune *out) {
    spaces(j);
    const char *from = j->p;
    jmk_str s;
    if (!jmk_json_str(j, &s)) return false;
    int64_t i = 0;
    if (s.len > 0) *out = jmk_next_rune(s, &i);
    if (s.len > 0 && i == s.len) return true;
    j->p = from;
    return jmk_json_fail(j, "needs text with one character");
}

/* Melewati nilai yang tidak diminta, tetap dengan memeriksa bentuknya. */
bool jmk_json_skip(jmk_json *j) {
    spaces(j);
    char c = j->p < j->end ? *j->p : 0;
    bool first = true, b;
    double v;
    jmk_str s;
    if (c == '"') return jmk_json_str(j, &s);
    if (c == 't' || c == 'f') return jmk_json_bool(j, &b);
    if (c == '-' || (c >= '0' && c <= '9')) return jmk_json_float(j, &v);
    if (c == '[') {
        if (!jmk_json_open(j, '[')) return false;
        while (jmk_json_next(j, &first, ']')) {
            if (!jmk_json_skip(j)) return false;
        }
        return j->why[0] == 0;
    }
    if (c == '{') {
        if (!jmk_json_open(j, '{')) return false;
        while (jmk_json_key(j, &first, &s)) {
            if (!jmk_json_skip(j)) return false;
        }
        return j->why[0] == 0;
    }
    return jmk_json_null(j) || expected(j, "a value");
}

void jmk_json_start(jmk_json *j, jmk_str text) {
    memset(j, 0, sizeof *j);
    j->start = j->p = text.data;
    j->end = text.data + text.len;
}

/* ok: hasil pembacaan nilai utamanya. Sesudahnya tidak boleh ada apa-apa lagi. */
bool jmk_json_end(jmk_json *j, bool ok, jmk_error *e) {
    if (ok) {
        spaces(j);
        if (j->p == j->end) return true;
        jmk_json_fail(j, "has extra text after the end");
    }
    int line = 1;
    for (const char *p = j->start; p < j->bad; p++) line += *p == '\n';
    char text[420];
    int n = snprintf(text, sizeof text, "JSON line %d: %s%s%s %s", line, j->path[0] ? "`" : "", j->path[0] ? j->path : "this", j->path[0] ? "`" : "", j->why);
    char *copy = jmk_alloc((size_t)n + 1, false);
    memcpy(copy, text, (size_t)n);
    /* Nama yang dipotong bisa terbelah di tengah karakter. */
    for (int i = 0; i < n;) {
        int64_t k = i;
        jmk_rune c = jmk_decode((jmk_str){copy, n}, &k);
        if (c == 0xFFFD && k == i + 1) copy[i] = '?';
        i = (int)k;
    }
    e->message = (jmk_str){copy, n};
    return false;
}

/* ---------- menulis ---------- */

void jmk_json_put_str(jmk_str s) {
    int64_t from = 0;
    jmk_write("\"", 1);
    for (int64_t i = 0; i < s.len; i++) {
        unsigned char c = (unsigned char)s.data[i];
        if (c >= 0x20 && c != '"' && c != '\\') continue;
        char buf[8] = {'\\', (char)c};
        size_t n = 2;
        const char *plain = "\b\f\n\r\t", *at = c != 0 ? strchr(plain, c) : NULL;
        if (at != NULL) buf[1] = "bfnrt"[at - plain];
        else if (c < 0x20) n = (size_t)snprintf(buf, sizeof buf, "\\u%04x", c);
        jmk_write(s.data + from, (size_t)(i - from));
        jmk_write(buf, n);
        from = i + 1;
    }
    jmk_write(s.data + from, (size_t)(s.len - from));
    jmk_write("\"", 1);
}

void jmk_json_put_float(double v, bool small, jmk_json_out *o) {
    if (isnan(v) || isinf(v)) jmk_panic(o->line, isnan(v) ? "nan cannot be written as JSON" : "inf cannot be written as JSON");
    if (small) jmk_print_float32((float)v);
    else jmk_print_float(v);
}

static void new_line(jmk_json_out *o) {
    static const char blank[] = "                                ";
    jmk_write("\n", 1);
    for (int64_t n = o->indent * o->depth; n > 0; n -= 32) jmk_write(blank, (size_t)(n < 32 ? n : 32));
}

void jmk_json_put_open(jmk_json_out *o, const char *c) {
    if (++o->depth > 1000) jmk_panic(o->line, "this value is nested too deeply for JSON");
    jmk_write(c, 1);
}

void jmk_json_put_next(jmk_json_out *o, bool *first) {
    if (!*first) jmk_write(", ", o->indent < 0 ? 2 : 1);
    *first = false;
    if (o->indent >= 0) new_line(o);
}

void jmk_json_put_close(jmk_json_out *o, bool empty, const char *c) {
    o->depth--;
    if (o->indent >= 0 && !empty) new_line(o);
    jmk_write(c, 1);
}

void jmk_json_indent(int64_t n, int line) {
    if (n < 0 || n > 32) jmk_panic(line, "`indent` must be between 0 and 32");
}
