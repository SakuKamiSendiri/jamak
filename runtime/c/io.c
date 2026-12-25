/* Modul os, file, dan csv. */
#define _GNU_SOURCE
#include "thread.h"

#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/stat.h>
#ifdef _WIN32
#include <io.h>
#include <windows.h>
#else
#include <unistd.h>
#endif

#define BUFFER ((size_t)256 << 10)

JMK_LIST_FUNCS(L_str, jmk_str, true)

static char *new_text(int64_t len) { return jmk_alloc((size_t)len + 1, false); }

static char *c_string(jmk_str s) {
    char *p = new_text(s.len);
    if (s.len > 0) memcpy(p, s.data, (size_t)s.len);
    p[s.len] = 0;
    return p;
}

/* ---------- perbedaan sistem operasi ---------- */

#ifdef _WIN32
#undef stat
#undef fstat
#define stat _stat64
#define fstat _fstat64
#define S_ISDIR(m) (((m) & _S_IFMT) == _S_IFDIR)
#define O_CLOEXEC _O_NOINHERIT
#define write(fd, p, n) _write(fd, p, (unsigned)((n) > 1 << 30 ? 1 << 30 : (n)))

/* Nama file dan variabel lingkungan di Windows memakai UTF-16. */
static wchar_t *wide(jmk_str s) {
    char *text = c_string(s);
    int n = MultiByteToWideChar(CP_UTF8, 0, text, -1, NULL, 0);
    wchar_t *w = jmk_alloc((size_t)(n + 1) * sizeof *w, false);
    if (n > 0) MultiByteToWideChar(CP_UTF8, 0, text, -1, w, n);
    w[n] = 0;
    return w;
}

static int open_file(jmk_str path, int flags) {
    wchar_t *w = wide(path);
    int fd = _wopen(w, flags | _O_BINARY, _S_IREAD | _S_IWRITE);
    if (fd < 0 && errno == EACCES) { /* Windows tidak membedakan folder dari file yang dilarang */
        DWORD kind = GetFileAttributesW(w);
        errno = kind != INVALID_FILE_ATTRIBUTES && (kind & FILE_ATTRIBUTE_DIRECTORY) ? EISDIR : EACCES;
    }
    return fd;
}

static ssize_t read_some(int fd, char *p, size_t n) { return _read(fd, p, (unsigned)(n > 1 << 30 ? 1 << 30 : n)); }

bool jmk_file_exists(jmk_str path) { return GetFileAttributesW(wide(path)) != INVALID_FILE_ATTRIBUTES; }

bool jmk_env(jmk_str name, jmk_str *out) {
    const wchar_t *v = _wgetenv(wide(name));
    if (v == NULL) return false;
    int n = WideCharToMultiByte(CP_UTF8, 0, v, -1, NULL, 0, NULL, NULL);
    char *p = new_text(n);
    WideCharToMultiByte(CP_UTF8, 0, v, -1, p, n, NULL, NULL);
    *out = (jmk_str){p, n - 1};
    return true;
}
#else
static int open_file(jmk_str path, int flags) { return open(c_string(path), flags, 0666); }

static ssize_t read_some(int fd, char *p, size_t n) {
    ssize_t got;
    do got = read(fd, p, n);
    while (got < 0 && errno == EINTR);
    return got;
}

bool jmk_file_exists(jmk_str path) { return access(c_string(path), F_OK) == 0; }

bool jmk_env(jmk_str name, jmk_str *out) {
    const char *v = getenv(c_string(name));
    if (v == NULL) return false;
    *out = (jmk_str){v, (int64_t)strlen(v)};
    return true;
}
#endif

static jmk_str message(const char *format, jmk_str path, const char *why) {
    int n = snprintf(NULL, 0, format, (int)path.len, path.data, why);
    char *p = new_text(n);
    snprintf(p, (size_t)n + 1, format, (int)path.len, path.data, why);
    return (jmk_str){p, n};
}

static bool failed(const char *what, jmk_str path, jmk_error *e) {
    int code = errno;
    char format[64];
    snprintf(format, sizeof format, "cannot %s `%%.*s`: %%s", what);
    e->message = message(format, path, strerror(code));
    return false;
}

void jmk_exit(int64_t code) {
    if (jmk_me->working) jmk_abandon(JMK_EXIT, code, "");
    if (jmk_hook) jmk_hook(JMK_EXIT, code, "");
    int failed = jmk_finish();
    exit(code == 0 ? failed : (int)(code & 0xFF) == 0 ? 1 : (int)(code & 0xFF));
}

/* Teks Jamak selalu UTF-8 yang benar, jadi isi file diperiksa saat dibaca. */
static bool valid_utf8(const char *s, int64_t n) {
    const unsigned char *p = (const unsigned char *)s, *end = p + n;
    while (p < end) {
        uint64_t w;
        while (end - p >= 8 && (memcpy(&w, p, 8), (w & UINT64_C(0x8080808080808080)) == 0)) p += 8;
        if (p == end) return true;
        unsigned char c = *p++;
        if (c < 0x80) continue;
        int more = c >= 0xF0 ? 3 : c >= 0xE0 ? 2 : 1;
        if (c < 0xC2 || c > 0xF4 || end - p < more) return false;
        if ((c == 0xE0 && p[0] < 0xA0) || (c == 0xED && p[0] > 0x9F) || (c == 0xF0 && p[0] < 0x90) || (c == 0xF4 && p[0] > 0x8F)) return false;
        while (more-- > 0) {
            if ((*p++ & 0xC0) != 0x80) return false;
        }
    }
    return true;
}

bool jmk_file_read(jmk_str path, jmk_str *out, jmk_error *e) {
    int fd = open_file(path, O_RDONLY | O_CLOEXEC);
    if (fd < 0) return failed("open", path, e);
    struct stat st;
    size_t cap = fstat(fd, &st) == 0 && st.st_size > 0 ? (size_t)st.st_size + 1 : 65536, len = 0;
    char *p = new_text((int64_t)cap);
    for (;;) {
        if (len == cap) {
            char *q = new_text((int64_t)cap * 2);
            memcpy(q, p, len);
            p = q;
            cap *= 2;
        }
        ssize_t got = read_some(fd, p + len, cap - len);
        if (got < 0) {
            failed("read", path, e);
            close(fd);
            return false;
        }
        if (got == 0) break;
        len += (size_t)got;
    }
    close(fd);
    size_t skip = len >= 3 && memcmp(p, "\xEF\xBB\xBF", 3) == 0 ? 3 : 0;
    if (!valid_utf8(p + skip, (int64_t)(len - skip))) {
        e->message = message("cannot read `%.*s`: %s", path, "it is not valid UTF-8");
        return false;
    }
    *out = (jmk_str){p + skip, (int64_t)(len - skip)};
    return true;
}

static bool write_file(jmk_str path, jmk_str text, int flags, jmk_error *e) {
    int fd = open_file(path, O_WRONLY | O_CREAT | O_CLOEXEC | flags);
    if (fd < 0) return failed("open", path, e);
    for (int64_t done = 0; done < text.len;) {
        ssize_t n = write(fd, text.data + done, (size_t)(text.len - done));
        if (n < 0 && errno == EINTR) continue;
        if (n < 0) {
            failed("write", path, e);
            close(fd);
            return false;
        }
        done += n;
    }
    return close(fd) == 0 || failed("write", path, e);
}

bool jmk_file_write(jmk_str path, jmk_str text, jmk_error *e) { return write_file(path, text, O_TRUNC, e); }
bool jmk_file_append(jmk_str path, jmk_str text, jmk_error *e) { return write_file(path, text, O_APPEND, e); }

/* ---------- pembaca bertahap ---------- */

void *jmk_reader_mark(void) { return jmk_me->opened; }

void jmk_close_readers(void *mark) {
    while (jmk_me->opened != mark) {
        jmk_open *o = jmk_me->opened;
        jmk_me->opened = o->next;
        close(o->fd);
        free(o->buf);
        free(o);
    }
}

jmk_reader jmk_open_lines(jmk_str path) {
    jmk_reader r = {.sep = ',', .columns = 4};
    r.fd = open_file(path, O_RDONLY | O_CLOEXEC);
    struct stat st;
    if (r.fd >= 0 && fstat(r.fd, &st) == 0 && S_ISDIR(st.st_mode)) {
        close(r.fd);
        r.fd = -1;
        errno = EISDIR;
    }
    if (r.fd < 0) {
        failed("open", path, &r.error);
        return r;
    }
    r.cap = BUFFER;
    r.buf = malloc(r.cap);
    r.open = malloc(sizeof *r.open);
    if (r.buf == NULL || r.open == NULL) jmk_too_large();
    *r.open = (jmk_open){r.fd, r.buf, jmk_me->opened, NULL};
    if (r.open->next != NULL) r.open->next->prev = r.open;
    jmk_me->opened = r.open;
    return r;
}

jmk_reader jmk_open_csv(jmk_str path, jmk_str sep) {
    if (sep.len != 1 || sep.data[0] == '"' || sep.data[0] == '\n' || sep.data[0] == '\r') {
        jmk_reader r = {.fd = -1};
        r.error.message = message("`%.*s` cannot separate columns%s", sep, ", use one simple character");
        return r;
    }
    jmk_reader r = jmk_open_lines(path);
    r.sep = sep.data[0];
    return r;
}

void jmk_close_reader(jmk_reader *r) {
    jmk_open *o = r->open;
    if (o == NULL) return;
    if (o->next != NULL) o->next->prev = o->prev;
    if (o->prev != NULL) o->prev->next = o->next;
    else jmk_me->opened = o->next;
    close(o->fd);
    free(o->buf);
    free(o);
}

/* Mencari akhir baris mulai dari pos + from. Mengembalikan panjang baris tanpa '\n', atau -1 jika file habis. */
static int64_t find_line(jmk_reader *r, size_t from, bool *read_error) {
    size_t need = from; /* `from` maju saat buffer bertambah, `need` tidak */
    for (;;) {
        size_t start = r->pos + from;
        char *end = start < r->len ? memchr(r->buf + start, '\n', r->len - start) : NULL;
        if (end != NULL) return end - (r->buf + r->pos);
        if (r->ended) return r->len - r->pos > need ? (int64_t)(r->len - r->pos) : -1;
        from = r->len - r->pos;
        if (r->pos > 0) {
            memmove(r->buf, r->buf + r->pos, from);
            r->pos = 0;
            r->len = from;
        }
        if (r->len == r->cap) {
            r->cap *= 2;
            r->buf = realloc(r->buf, r->cap);
            if (r->buf == NULL) jmk_too_large();
            r->open->buf = r->buf;
        }
        ssize_t got = read_some(r->fd, r->buf + r->len, r->cap - r->len);
        if (got < 0) {
            *read_error = true;
            return -1;
        }
        if (got == 0) r->ended = true;
        bool first = r->line == 0 && r->len == 0;
        r->len += (size_t)got;
        if (first && r->len >= 3 && memcmp(r->buf, "\xEF\xBB\xBF", 3) == 0) r->pos = 3, from = 0;
    }
}

/* Setelah error, loop berhenti di putaran berikutnya. */
static bool stop(jmk_reader *r, bool *ok, jmk_error *e, const char *why) {
    r->stopped = true;
    *ok = false;
    if (why == NULL) {
        *e = r->error;
        return true;
    }
    char buf[120];
    int n = snprintf(buf, sizeof buf, "line %lld: %s", (long long)r->line, why);
    char *p = new_text(n);
    memcpy(p, buf, (size_t)n);
    e->message = (jmk_str){p, n};
    return true;
}

bool jmk_next_line(jmk_reader *r, bool *ok, jmk_str *out, jmk_error *e) {
    if (r->stopped) return false;
    if (r->fd < 0) return stop(r, ok, e, NULL);
    bool bad = false;
    int64_t n = find_line(r, 0, &bad);
    r->line++;
    if (bad) return stop(r, ok, e, strerror(errno));
    if (n < 0) return false;
    const char *p = r->buf + r->pos;
    r->pos += (size_t)n + (r->pos + (size_t)n < r->len);
    if (n > 0 && p[n - 1] == '\r') n--;
    if (!valid_utf8(p, n)) return stop(r, ok, e, "this is not valid UTF-8");
    char *copy = new_text(n);
    memcpy(copy, p, (size_t)n);
    *ok = true;
    *out = (jmk_str){copy, n};
    return true;
}

/* Membagi baris tanpa tanda kutip. Delapan byte diperiksa sekaligus. */
static L_str *split_simple(jmk_reader *r, const char *p, int64_t n) {
    L_str *l = L_str_new(r->columns);
    l->len = 0;
    const uint64_t ones = UINT64_C(0x0101010101010101), high = ones << 7, sep = ones * (unsigned char)r->sep;
    int64_t from = 0, i = 0;
    for (; i + 8 <= n; i += 8) {
        uint64_t w;
        memcpy(&w, p + i, 8);
        w ^= sep;
        /* Tepat untuk setiap byte, tidak hanya untuk yang pertama. */
        for (uint64_t hit = ~(((w & ~high) + ~high) | w | ~high); hit; hit &= hit - 1) {
            int64_t at = i + __builtin_ctzll(hit) / 8;
            L_str_append(l, (jmk_str){p + from, at - from});
            from = at + 1;
        }
    }
    for (; i < n; i++) {
        if (p[i] == r->sep) {
            L_str_append(l, (jmk_str){p + from, i - from});
            from = i + 1;
        }
    }
    L_str_append(l, (jmk_str){p + from, n - from});
    r->columns = l->len;
    return l;
}

/* Membagi baris yang memuat tanda kutip, sambil membuang kutipnya di tempat.
 * Mengembalikan NULL jika kutip belum ditutup. */
static L_str *split_quoted(char *p, int64_t n, char sep) {
    L_str *l = L_str_new(0);
    int64_t i = 0;
    for (;;) {
        char *start = p + i, *o = start;
        if (i < n && p[i] == '"') {
            i++;
            for (;; i++) {
                if (i >= n) return NULL;
                if (p[i] != '"') {
                    *o++ = p[i];
                } else if (i + 1 < n && p[i + 1] == '"') {
                    *o++ = '"';
                    i++;
                } else {
                    i++;
                    break;
                }
            }
        }
        for (; i < n && p[i] != sep; i++) *o++ = p[i];
        L_str_append(l, (jmk_str){start, o - start});
        if (i >= n) return l;
        i++;
    }
}

/* Kutip terbuka di akhir baris berarti isinya berlanjut ke baris berikutnya. */
static bool open_quote(const char *p, int64_t from, int64_t n, char sep, bool inside) {
    bool start = !inside && from == 0;
    for (int64_t i = from; i < n; i++) {
        if (inside) {
            const char *q = memchr(p + i, '"', (size_t)(n - i));
            if (q == NULL) return true;
            i = q - p;
            if (i + 1 < n && p[i + 1] == '"') i++;
            else inside = false;
            start = false;
        } else if (start && p[i] == '"') {
            inside = true;
        } else {
            start = p[i] == sep;
        }
    }
    return inside;
}

bool jmk_next_row(jmk_reader *r, bool *ok, L_str **out, jmk_error *e) {
    if (r->stopped) return false;
    if (r->fd < 0) return stop(r, ok, e, NULL);
    for (;;) {
        bool bad = false;
        int64_t n = find_line(r, 0, &bad);
        r->line++;
        if (bad) return stop(r, ok, e, strerror(errno));
        if (n < 0) return false;
        const char *p = r->buf + r->pos;
        bool quoted = memchr(p, '"', (size_t)n) != NULL;
        int64_t first = r->line;
        for (int64_t from = 0; quoted;) {
            bool inside = open_quote(r->buf + r->pos, from, n, r->sep, from > 0);
            if (!inside) break;
            from = n;
            int64_t more = find_line(r, (size_t)n + 1, &bad);
            if (bad) return stop(r, ok, e, strerror(errno));
            if (more < 0) {
                r->line = first;
                return stop(r, ok, e, "the quote is never closed");
            }
            r->line++;
            n = more;
        }
        p = r->buf + r->pos;
        r->pos += (size_t)n + (r->pos + (size_t)n < r->len);
        if (n > 0 && p[n - 1] == '\r') n--;
        if (n == 0) continue; /* baris kosong dilewati */
        if (!valid_utf8(p, n)) return stop(r, ok, e, "this is not valid UTF-8");
        char *copy = new_text(n);
        memcpy(copy, p, (size_t)n);
        *ok = true;
        *out = quoted ? split_quoted(copy, n, r->sep) : split_simple(r, copy, n);
        return true;
    }
}

jmk_str jmk_csv_line(L_str *values) {
    int64_t len = values->len;
    for (int64_t i = 0; i < values->len; i++) len += values->data[i].len * 2 + 2;
    char *p = new_text(len), *o = p;
    for (int64_t i = 0; i < values->len; i++) {
        jmk_str v = values->data[i];
        if (i > 0) *o++ = ',';
        bool quote = values->len == 1 && v.len == 0;
        for (int64_t k = 0; k < v.len; k++) {
            char c = v.data[k];
            if (c == ',' || c == '"' || c == '\n' || c == '\r') quote = true;
        }
        if (quote) *o++ = '"';
        for (int64_t k = 0; k < v.len; k++) {
            if (v.data[k] == '"') *o++ = '"';
            *o++ = v.data[k];
        }
        if (quote) *o++ = '"';
    }
    return (jmk_str){p, o - p};
}

/* ---------- input ---------- */

bool (*jmk_ask)(jmk_str prompt, jmk_str *out, jmk_error *e);

static bool input_failed(const char *why, jmk_error *e) {
    e->message = (jmk_str){why, (int64_t)strlen(why)};
    return false;
}

#ifdef _WIN32
/* Terminal Windows hanya memberi huruf selain ASCII dengan benar lewat UTF-16. */
static bool console_line(jmk_str *out, bool *end) {
    HANDLE h = GetStdHandle(STD_INPUT_HANDLE);
    wchar_t w[4096];
    DWORD mode, n = 0;
    if (!GetConsoleMode(h, &mode) || !ReadConsoleW(h, w, 4096, &n, NULL)) return false;
    *end = n == 0 || w[0] == 26; /* Ctrl+Z */
    while (n > 0 && (w[n - 1] == '\n' || w[n - 1] == '\r')) n--;
    int size = n == 0 ? 0 : WideCharToMultiByte(CP_UTF8, 0, w, (int)n, NULL, 0, NULL, NULL);
    char *p = new_text(size);
    if (size > 0) WideCharToMultiByte(CP_UTF8, 0, w, (int)n, p, size, NULL, NULL);
    *out = (jmk_str){p, size};
    return true;
}
#endif

bool jmk_input(jmk_str prompt, jmk_str *out, jmk_error *e) {
    static const char over[] = "there is no more input";
    if (jmk_ask != NULL) {
        jmk_flush();
        return jmk_ask(prompt, out, e);
    }
    jmk_write(prompt.data, (size_t)prompt.len);
    jmk_flush();
#ifdef _WIN32
    bool end = false;
    if (console_line(out, &end)) return !end || input_failed(over, e);
#endif
    size_t len = 0, cap = 128;
    char *p = new_text((int64_t)cap);
    int c;
    while ((c = getchar()) != EOF && c != '\n') {
        if (len == cap) {
            char *q = new_text((int64_t)cap * 2);
            memcpy(q, p, len);
            p = q;
            cap *= 2;
        }
        p[len++] = (char)c;
    }
    if (c == EOF && len == 0) return input_failed(over, e);
    if (len > 0 && p[len - 1] == '\r') len--;
    if (!valid_utf8(p, (int64_t)len)) return input_failed("the input is not valid UTF-8", e);
    *out = (jmk_str){p, (int64_t)len};
    return true;
}
