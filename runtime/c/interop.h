/* Penghubung antara Python dan Jamak. Hanya dipakai `jmk build --python`. */
#ifndef JMK_PYTHON_H
#define JMK_PYTHON_H

#define PY_SSIZE_T_CLEAN
#include <Python.h>
#include <setjmp.h>
#include "jmk.h"

#ifdef _WIN32 /* NULL: langsung melompat, tanpa membongkar stack satu per satu */
#undef setjmp
#define setjmp(b) _setjmp(b, NULL)
#endif

static jmp_buf jmk_jump;
static PyThreadState *jmk_thread; /* tidak NULL selama GIL dilepas */
static PyThread_type_lock jmk_lock;
static unsigned long jmk_owner;
static int jmk_kind;
#define JMK_RAISED 100
static int64_t jmk_code;
static char jmk_text[600];
static PyObject *jmk_py_error;
static const char *jmk_where = ""; /* nama argumen untuk pesan error */

static void jmk_py_hook(int kind, int64_t code, const char *text) {
    jmk_kind = kind;
    jmk_code = code;
    snprintf(jmk_text, sizeof jmk_text, "%s", text);
    longjmp(jmk_jump, 1);
}

/* Runtime Jamak hanya bisa dipakai satu thread pada satu waktu. */
/* Keadaan sebelum masuk ke fungsi Jamak. nested: dipanggil Python dari dalam fungsi Jamak
 * lain di thread yang sama, misalnya lewat df.apply(f). */
typedef struct {
    bool nested;
    jmp_buf jump;
    void *readers;
    jmk_captures captures;
} jmk_py_frame;

static bool jmk_py_enter(jmk_py_frame *f, void *base) {
    unsigned long me = PyThread_get_thread_ident();
    f->nested = false;
    f->readers = NULL;
    f->captures = (jmk_captures){0, 0};
    if (!PyThread_acquire_lock(jmk_lock, NOWAIT_LOCK)) {
        if (jmk_owner == me) {
#ifdef JMK_INTEROP
            /* Awal stack tetap milik fungsi terluar, supaya nilainya ikut diperiksa GC. */
            f->nested = true;
            f->captures = jmk_capture_pause((jmk_captures){0, 0});
            f->readers = jmk_reader_mark();
            memcpy(&f->jump, &jmk_jump, sizeof jmk_jump);
            return true;
#else
            PyErr_SetString(PyExc_RuntimeError, "a Jamak function was called while another one is still running");
            return false;
#endif
        }
        Py_BEGIN_ALLOW_THREADS
        PyThread_acquire_lock(jmk_lock, WAIT_LOCK);
        Py_END_ALLOW_THREADS
    }
    jmk_owner = me;
    jmk_set_stack(base);
    return true;
}

static void jmk_py_leave(jmk_py_frame *f) {
    if (f->nested) {
        memcpy(&jmk_jump, &f->jump, sizeof jmk_jump);
        jmk_capture_pause(f->captures);
        return;
    }
#ifdef JMK_INTEROP
    jmk_drop_all(); /* tidak ada lagi nilai Jamak yang hidup */
#endif
    jmk_owner = 0;
    PyThread_release_lock(jmk_lock);
}

/* Python lain boleh berjalan selama fungsi Jamak bekerja. */
#ifdef JMK_INTEROP
/* Program ini memanggil Python kapan saja, jadi GIL tetap dipegang. */
static inline void jmk_py_begin(void) {}
static inline void jmk_py_end(void) { jmk_flush(); }
#else
static inline void jmk_py_begin(void) { jmk_thread = PyEval_SaveThread(); }

static inline void jmk_py_end(void) {
    jmk_flush();
    PyThreadState *t = jmk_thread;
    jmk_thread = NULL;
    PyEval_RestoreThread(t);
}
#endif

static void jmk_py_recover(jmk_py_frame *f) {
    if (jmk_thread != NULL) jmk_py_end();
    jmk_print_reset();
    jmk_close_readers(f->readers);
    if (jmk_kind == JMK_RAISED) {
        return; /* exception Python yang asli diteruskan */
    } else if (jmk_kind == JMK_MEMORY) {
        PyErr_SetString(PyExc_MemoryError, jmk_text);
    } else if (jmk_kind == JMK_EXIT) {
        PyObject *code = PyLong_FromLongLong(jmk_code);
        PyErr_SetObject(PyExc_SystemExit, code);
        Py_XDECREF(code);
    } else {
        PyErr_SetString(PyExc_RuntimeError, jmk_text);
    }
}

static bool jmk_py_args(const char *name, const char *const *names, Py_ssize_t n, Py_ssize_t least, PyObject *const *args, Py_ssize_t given, PyObject *kw, PyObject **out) {
    Py_ssize_t named = kw != NULL ? PyTuple_GET_SIZE(kw) : 0;
    if (given > n) {
        PyErr_Format(PyExc_TypeError, "%s() takes %zd values, but %zd given", name, n, given + named);
        return false;
    }
    for (Py_ssize_t i = 0; i < n; i++) out[i] = i < given ? args[i] : NULL;
    for (Py_ssize_t k = 0; k < named; k++) {
        PyObject *key = PyTuple_GET_ITEM(kw, k);
        Py_ssize_t i = 0;
        while (i < n && PyUnicode_CompareWithASCIIString(key, names[i]) != 0) i++;
        if (i == n || out[i] != NULL) {
            PyErr_Format(PyExc_TypeError, i == n ? "%s() has no argument '%U'" : "%s() was given '%U' twice", name, key);
            return false;
        }
        out[i] = args[given + k];
    }
    for (Py_ssize_t i = 0; i < least; i++) { /* sesudahnya punya nilai bawaan */
        if (out[i] == NULL) {
            PyErr_Format(PyExc_TypeError, "%s() is missing '%s'", name, names[i]);
            return false;
        }
    }
    return true;
}

static bool jmk_py_expected(const char *type, PyObject *got) {
    PyErr_Format(PyExc_TypeError, "%s must be %s, not %s", jmk_where, type, Py_TYPE(got)->tp_name);
    return false;
}

/* ---------- objek Python di dalam Jamak ---------- */

static void jmk_py_drop(void *o) { Py_XDECREF((PyObject *)o); }

/* Mengambil alih satu referensi. NULL diteruskan sebagai tanda gagal. */
static jmk_pyobj *jmk_py_own(PyObject *o) {
    if (o == NULL) return NULL;
    jmk_pyobj *p = jmk_alloc(sizeof *p, false);
    p->o = o;
    jmk_track(p);
    return p;
}

/* Melepas objek sementara. Pembungkusnya sendiri tetap dibersihkan GC. */
static inline void jmk_py_release(jmk_pyobj *p) {
    PyObject *o = p->o;
    p->o = NULL;
    Py_XDECREF(o);
}

static inline jmk_pyobj *jmk_py_none(void) {
    static jmk_pyobj none;
    none.o = Py_None;
    return &none;
}

static PyObject *to_py(jmk_pyobj *p) { return Py_NewRef((PyObject *)p->o); }

static bool from_py(PyObject *o, jmk_pyobj **out) {
    *out = jmk_py_own(Py_NewRef(o));
    return true;
}

/* Mengambil exception yang sedang aktif sebagai teks "ValueError: ...". */
static jmk_str jmk_py_exception(void) {
    PyObject *type, *value, *trace;
    PyErr_Fetch(&type, &value, &trace);
    PyErr_NormalizeException(&type, &value, &trace);
    PyObject *text = value != NULL ? PyObject_Str(value) : NULL;
    const char *why = text != NULL ? PyUnicode_AsUTF8(text) : NULL;
    const char *name = type != NULL ? ((PyTypeObject *)type)->tp_name : "Exception";
    const char *dot = strrchr(name, '.');
    if (dot != NULL) name = dot + 1;
    if (why == NULL) why = "";
    size_t n = strlen(name) + strlen(why) + 3;
    char *p = jmk_alloc(n, false);
    int len = snprintf(p, n, why[0] != 0 ? "%s: %s" : "%s", name, why);
    Py_XDECREF(text);
    Py_XDECREF(type);
    Py_XDECREF(value);
    Py_XDECREF(trace);
    PyErr_Clear();
    return (jmk_str){p, len};
}

_Noreturn static void jmk_py_stop(int line) {
    if (PyErr_ExceptionMatches(PyExc_SystemExit) || PyErr_ExceptionMatches(PyExc_KeyboardInterrupt)) {
        jmk_kind = JMK_RAISED; /* bukan kesalahan, jadi jangan diubah menjadi pesan */
        longjmp(jmk_jump, 1);
    }
    jmk_str s = jmk_py_exception();
    jmk_panic(line, s.data);
}

static bool jmk_py_import(jmk_pyobj *out, const char *module, const char *attr) {
    PyObject *m = PyImport_ImportModule(module);
    if (m != NULL && attr[0] != 0) {
        PyObject *a = PyObject_GetAttrString(m, attr);
        if (a == NULL && PyErr_ExceptionMatches(PyExc_AttributeError)) {
            char full[300];
            snprintf(full, sizeof full, "%s.%s", module, attr);
            PyErr_Clear();
            a = PyImport_ImportModule(full);
        }
        Py_DECREF(m);
        m = a;
    }
    out->o = m;
    return m != NULL;
}

static jmk_pyobj *jmk_py_invoke(PyObject *f, Py_ssize_t n, PyObject *const *args, Py_ssize_t named, const char *const *names) {
    jmk_flush(); /* supaya urutannya benar jika Python ikut mencetak */
    PyObject *kw = NULL;
    if (named > 0) {
        kw = PyTuple_New(named);
        for (Py_ssize_t i = 0; kw != NULL && i < named; i++) {
            PyObject *s = PyUnicode_InternFromString(names[i]);
            if (s == NULL) Py_CLEAR(kw);
            else PyTuple_SET_ITEM(kw, i, s);
        }
        if (kw == NULL) return NULL;
    }
    PyObject *result = PyObject_Vectorcall(f, args, (size_t)(n - named), kw);
    Py_XDECREF(kw);
    return jmk_py_own(result);
}

static jmk_pyobj *jmk_py_method(jmk_pyobj *x, const char *name, Py_ssize_t n, PyObject *const *args, Py_ssize_t named, const char *const *names) {
    PyObject *f = PyObject_GetAttrString(x->o, name);
    if (f == NULL) return NULL;
    jmk_pyobj *r = jmk_py_invoke(f, n, args, named, names);
    Py_DECREF(f);
    return r;
}

static jmk_pyobj *jmk_py_binary(jmk_pyobj *a, jmk_pyobj *b, const char *op) {
    PyObject *x = a->o, *y = b->o, *r = NULL;
    switch (op[0]) {
    case '+': r = PyNumber_Add(x, y); break;
    case '-': r = PyNumber_Subtract(x, y); break;
    case '*': r = op[1] ? PyNumber_Power(x, y, Py_None) : PyNumber_Multiply(x, y); break;
    case '/': r = op[1] ? PyNumber_FloorDivide(x, y) : PyNumber_TrueDivide(x, y); break;
    case '%': r = PyNumber_Remainder(x, y); break;
    case '@': r = PyNumber_MatrixMultiply(x, y); break;
    case '=': r = PyObject_RichCompare(x, y, Py_EQ); break;
    case '!': r = PyObject_RichCompare(x, y, Py_NE); break;
    case '<': r = PyObject_RichCompare(x, y, op[1] ? Py_LE : Py_LT); break;
    case '>': r = PyObject_RichCompare(x, y, op[1] ? Py_GE : Py_GT); break;
    case '&': r = PyNumber_And(x, y); break;
    case '|': r = PyNumber_Or(x, y); break;
    case '^': r = PyNumber_Xor(x, y); break;
    default: PyErr_Format(PyExc_SystemError, "unknown operator %s", op);
    }
    return jmk_py_own(r);
}

static bool jmk_py_set_field(jmk_pyobj *x, const char *name, jmk_pyobj *v) { return PyObject_SetAttrString(x->o, name, v->o) == 0; }
/* pandas menebak df["a"]["b"] = 1 dari sedikitnya referensi ke objeknya. Variabel di Python
 * memegang beberapa referensi, jadi variabel Jamak (named) meniru jumlah itu. */
static bool jmk_py_set_item(jmk_pyobj *x, jmk_pyobj *i, jmk_pyobj *v, bool named) {
    PyObject *o = x->o;
    for (int k = 0; named && k < 4; k++) Py_INCREF(o);
    bool ok = PyObject_SetItem(o, i->o, v->o) == 0;
    for (int k = 0; named && k < 4; k++) Py_DECREF(o);
    return ok;
}

/* false jika gagal. *out menjadi NULL jika isinya sudah habis. */
static bool jmk_py_next(jmk_pyobj *it, jmk_pyobj **out) {
    *out = jmk_py_own(PyIter_Next(it->o));
    return *out != NULL || !PyErr_Occurred();
}

static bool jmk_py_unpack(jmk_pyobj *x, jmk_pyobj **out, Py_ssize_t n) {
    PyObject *s = PySequence_Tuple(x->o);
    if (s == NULL) return false;
    bool ok = PyTuple_GET_SIZE(s) == n;
    for (Py_ssize_t i = 0; ok && i < n; i++) out[i] = jmk_py_own(Py_NewRef(PyTuple_GET_ITEM(s, i)));
    if (!ok) PyErr_Format(PyExc_ValueError, "this gives %zd values, but there are %zd variables", PyTuple_GET_SIZE(s), n);
    Py_DECREF(s);
    return ok;
}

/* Lambda yang diberikan ke Python. Nilai luar yang dibawanya dijaga sampai Python melepas fungsinya. */
static void jmk_py_unpin(PyObject *capsule) { jmk_unpin(PyCapsule_GetPointer(capsule, NULL)); }

static PyObject *jmk_py_closure(PyMethodDef *def, void *env) {
    if (env == NULL) return PyCFunction_New(def, NULL);
    PyObject *self = PyCapsule_New(env, NULL, jmk_py_unpin);
    if (self == NULL) return NULL;
    jmk_pin(env);
    PyObject *f = PyCFunction_New(def, self);
    Py_DECREF(self);
    return f;
}

static inline void *jmk_py_env(PyObject *self) { return self == NULL ? NULL : PyCapsule_GetPointer(self, NULL); }

static void jmk_py_show(PyObject *text) {
    Py_ssize_t n = 0;
    const char *p = text != NULL ? PyUnicode_AsUTF8AndSize(text, &n) : NULL;
    if (p != NULL) jmk_write(p, (size_t)n);
    else jmk_write("<?>", 3);
    PyErr_Clear();
    Py_XDECREF(text);
}

static void jmk_print_py(jmk_pyobj *p) { jmk_py_show(PyObject_Str(p->o)); }
static void jmk_print_py_repr(jmk_pyobj *p) { jmk_py_show(PyObject_Repr(p->o)); }

/* os.args mengikuti sys.argv. */
static bool jmk_py_argv(void) {
    PyObject *argv = PySys_GetObject("argv");
    jmk_clear_args();
    for (Py_ssize_t i = 0; argv != NULL && PyList_Check(argv) && i < PyList_GET_SIZE(argv); i++) {
        Py_ssize_t n;
        const char *p = PyUnicode_AsUTF8AndSize(PyList_GET_ITEM(argv, i), &n);
        if (p == NULL) return false;
        jmk_add_arg(p, n);
    }
    return true;
}

/* ---------- Python ke Jamak ---------- */

static bool from_int(PyObject *o, int64_t *out) {
    if (PyBool_Check(o) || !PyIndex_Check(o)) return jmk_py_expected("int", o);
    PyObject *n = PyNumber_Index(o);
    if (n == NULL) return false;
    int overflow;
    long long v = PyLong_AsLongLongAndOverflow(n, &overflow);
    Py_DECREF(n);
    if (overflow) {
        PyErr_Format(PyExc_OverflowError, "%s does not fit in int (64-bit)", jmk_where);
        return false;
    }
    *out = v;
    return !(v == -1 && PyErr_Occurred());
}

static bool from_uint64(PyObject *o, uint64_t *out) {
    if (PyBool_Check(o) || !PyIndex_Check(o)) return jmk_py_expected("int", o);
    PyObject *n = PyNumber_Index(o);
    if (n == NULL) return false;
    *out = PyLong_AsUnsignedLongLong(n);
    Py_DECREF(n);
    if (*out == (uint64_t)-1 && PyErr_Occurred()) {
        PyErr_Format(PyExc_OverflowError, "%s does not fit in uint64", jmk_where);
        return false;
    }
    return true;
}

#define JMK_PY_SIZED(N, T)                                                             \
    static bool from_##N(PyObject *o, T *out) {                                        \
        int64_t v;                                                                     \
        if (!from_int(o, &v)) return false;                                            \
        if (__builtin_add_overflow(v, 0, out)) {                                       \
            PyErr_Format(PyExc_OverflowError, "%s does not fit in " #N, jmk_where);    \
            return false;                                                              \
        }                                                                              \
        return true;                                                                   \
    }                                                                                  \
    static PyObject *to_##N(T v) { return PyLong_FromLongLong(v); }

JMK_PY_SIZED(int8, int8_t)
JMK_PY_SIZED(int16, int16_t)
JMK_PY_SIZED(int32, int32_t)
JMK_PY_SIZED(uint8, uint8_t)
JMK_PY_SIZED(uint16, uint16_t)
JMK_PY_SIZED(uint32, uint32_t)

static bool from_float(PyObject *o, double *out) {
    PyNumberMethods *m = Py_TYPE(o)->tp_as_number;
    if (PyBool_Check(o) || PyComplex_Check(o) || m == NULL || (m->nb_float == NULL && m->nb_index == NULL)) return jmk_py_expected("float", o);
    *out = PyFloat_AsDouble(o);
    if (*out != -1 || !PyErr_Occurred()) return true;
    if (!PyErr_ExceptionMatches(PyExc_TypeError)) return false;
    PyErr_Clear(); /* misalnya array NumPy dua dimensi */
    return jmk_py_expected("float", o);
}

static bool from_float32(PyObject *o, float *out) {
    double v;
    if (!from_float(o, &v)) return false;
    *out = (float)v;
    return true;
}

static bool from_complex(PyObject *o, jmk_complex *out) {
    if (PyBool_Check(o) || PyUnicode_Check(o)) return jmk_py_expected("complex", o);
    Py_complex v = PyComplex_AsCComplex(o);
    if (v.real == -1 && PyErr_Occurred()) return false;
    *out = jmk_make_complex(v.real, v.imag);
    return true;
}

static bool from_bool(PyObject *o, bool *out) {
    if (!PyBool_Check(o) && strcmp(Py_TYPE(o)->tp_name, "numpy.bool") != 0 && strcmp(Py_TYPE(o)->tp_name, "numpy.bool_") != 0) return jmk_py_expected("bool", o);
    int v = PyObject_IsTrue(o);
    *out = v == 1;
    return v >= 0;
}

static bool from_str(PyObject *o, jmk_str *out) {
    if (!PyUnicode_Check(o)) return jmk_py_expected("str", o);
    Py_ssize_t n;
    const char *p = PyUnicode_AsUTF8AndSize(o, &n);
    if (p == NULL) return false;
    char *copy = jmk_alloc((size_t)n + 1, false);
    memcpy(copy, p, (size_t)n);
    *out = (jmk_str){copy, n};
    return true;
}

/* Untuk f"{x:spec}", sama seperti format(x, spec) di Python. */
static bool jmk_py_text(PyObject *o, const char *spec, jmk_str *out) {
    PyObject *s = PyUnicode_FromString(spec);
    PyObject *text = s != NULL ? PyObject_Format(o, s) : NULL;
    Py_XDECREF(s);
    bool ok = text != NULL && from_str(text, out);
    Py_XDECREF(text);
    return ok;
}

static bool from_rune(PyObject *o, jmk_rune *out) {
    if (!PyUnicode_Check(o) || PyUnicode_GET_LENGTH(o) != 1) return jmk_py_expected("one character", o);
    *out = (jmk_rune)PyUnicode_READ_CHAR(o, 0);
    return true;
}

/* Jenis isi buffer (array NumPy, array.array): 'i', 'u', 'f', '?', atau 0 jika tidak dikenal. */
static char jmk_py_format(const Py_buffer *b) {
    const char *f = b->format != NULL ? b->format : "B";
    if (*f == '@' || *f == '=' || *f == '<') f++;
    if (f[0] == 0 || f[1] != 0) return 0;
    if (strchr("bhilqn", *f)) return 'i';
    if (strchr("BHILQN", *f)) return 'u';
    if (strchr("fd", *f)) return 'f';
    return *f == '?' ? '?' : 0;
}

/* Menyalin array satu dimensi yang tipenya sama persis. 1 berhasil, 0 harus dibaca satu per satu, -1 error. */
static int jmk_py_copy(PyObject *o, char kind, size_t size, void *(*make)(int64_t n, void **data), void **out) {
    if (!PyObject_CheckBuffer(o) || PyBytes_Check(o)) return 0;
    Py_buffer b;
    if (PyObject_GetBuffer(o, &b, PyBUF_STRIDED_RO | PyBUF_FORMAT) != 0) {
        PyErr_Clear();
        return 0;
    }
    int result = 0;
    if (b.ndim == 1 && (size_t)b.itemsize == size && jmk_py_format(&b) == kind) {
        void *data;
        *out = make(b.shape[0], &data);
        const char *p = b.buf;
        if (b.strides[0] == (Py_ssize_t)size) {
            if (b.shape[0] > 0) memcpy(data, p, (size_t)b.shape[0] * size);
        } else {
            for (Py_ssize_t i = 0; i < b.shape[0]; i++) memcpy((char *)data + (size_t)i * size, p + i * b.strides[0], size);
        }
        result = 1;
    }
    PyBuffer_Release(&b);
    return result;
}

/* KIND = 0 untuk tipe yang tidak bisa disalin langsung dari array. */
#define JMK_PY_LIST(NAME, L, T, ITEM, KIND)                                                    \
    static void *make_##NAME(int64_t n, void **data) {                                         \
        L *l = L##_new(n);                                                                     \
        *data = l->data;                                                                       \
        return l;                                                                              \
    }                                                                                          \
    static bool from_##NAME(PyObject *o, L **out) {                                            \
        if (PyObject_HasAttrString(o, "to_numpy")) { /* kolom pandas dan Polars */             \
            PyObject *a = PyObject_CallMethod(o, "to_numpy", NULL);                            \
            bool ok = a != NULL && from_##NAME(a, out);                                        \
            Py_XDECREF(a);                                                                     \
            return ok;                                                                         \
        }                                                                                      \
        if (KIND) {                                                                            \
            int done = jmk_py_copy(o, KIND, sizeof(T), make_##NAME, (void **)out);             \
            if (done != 0) return done > 0;                                                    \
        }                                                                                      \
        if (PyUnicode_Check(o) || PyBytes_Check(o) || PyDict_Check(o) || PyAnySet_Check(o) || !PySequence_Check(o)) \
            return jmk_py_expected("a list", o);                                               \
        PyObject *s = PySequence_Fast(o, "expected a list");                                   \
        if (s == NULL) return false;                                                           \
        L *l = L##_new(0);                                                                     \
        for (Py_ssize_t i = 0; i < PySequence_Fast_GET_SIZE(s); i++) {                         \
            T v;                                                                               \
            memset(&v, 0, sizeof v);                                                           \
            if (!from_##ITEM(PySequence_Fast_GET_ITEM(s, i), &v)) {                            \
                Py_DECREF(s);                                                                  \
                return false;                                                                  \
            }                                                                                  \
            L##_append(l, v);                                                                  \
        }                                                                                      \
        Py_DECREF(s);                                                                          \
        *out = l;                                                                              \
        return true;                                                                           \
    }                                                                                          \
    static PyObject *to_##NAME(L *l) {                                                         \
        PyObject *r = PyList_New(l->len);                                                      \
        for (int64_t i = 0; r != NULL && i < l->len; i++) {                                    \
            PyObject *v = to_##ITEM(l->data[i]);                                               \
            if (v == NULL) Py_CLEAR(r);                                                        \
            else PyList_SET_ITEM(r, i, v);                                                     \
        }                                                                                      \
        return r;                                                                              \
    }

static PyObject *jmk_numpy(void) {
    PyObject *np = PyImport_ImportModule("numpy");
    if (np == NULL && PyErr_ExceptionMatches(PyExc_ImportError)) PyErr_SetString(PyExc_ImportError, "a matrix needs NumPy: pip install numpy");
    return np;
}

static bool from_matrix(PyObject *o, jmk_matrix **out) {
    PyObject *np = jmk_numpy();
    if (np == NULL) return false;
    PyObject *a = PyObject_CallMethod(np, "ascontiguousarray", "Os", o, "float64");
    Py_DECREF(np);
    if (a == NULL) return false;
    Py_buffer b;
    if (PyObject_GetBuffer(a, &b, PyBUF_C_CONTIGUOUS) != 0) {
        Py_DECREF(a);
        return false;
    }
    bool ok = b.ndim == 2;
    if (ok) {
        jmk_matrix *m = jmk_matrix_zeros(b.shape[0], b.shape[1], 0);
        if (b.len > 0) memcpy(m->data, b.buf, (size_t)b.len);
        *out = m;
    } else {
        PyErr_Format(PyExc_ValueError, "%s must have 2 dimensions, not %d", jmk_where, b.ndim);
    }
    PyBuffer_Release(&b);
    Py_DECREF(a);
    return ok;
}

/* str(x), int(x), float(x), dan len(x) untuk objek Python. */
static bool jmk_py_str(PyObject *o, jmk_str *out) {
    PyObject *t = PyObject_Str(o);
    bool ok = t != NULL && from_str(t, out);
    Py_XDECREF(t);
    return ok;
}

static bool jmk_py_int(PyObject *o, int64_t *out) {
    PyObject *t = PyNumber_Long(o);
    bool ok = t != NULL && from_int(t, out);
    Py_XDECREF(t);
    return ok;
}

static bool jmk_py_float(PyObject *o, double *out) {
    PyObject *t = PyNumber_Float(o);
    bool ok = t != NULL && from_float(t, out);
    Py_XDECREF(t);
    return ok;
}

static bool jmk_py_len(PyObject *o, int64_t *out) { return (*out = PyObject_Size(o)) >= 0; }

/* ---------- Jamak ke Python ---------- */

static PyObject *to_int(int64_t v) { return PyLong_FromLongLong(v); }
static PyObject *to_uint64(uint64_t v) { return PyLong_FromUnsignedLongLong(v); }
static PyObject *to_float(double v) { return PyFloat_FromDouble(v); }
static PyObject *to_float32(float v) { return PyFloat_FromDouble(v); }
static PyObject *to_complex(jmk_complex v) { return PyComplex_FromDoubles(jmk_real(v), jmk_imag(v)); }
static PyObject *to_bool(bool v) { return PyBool_FromLong(v); }
static PyObject *to_str(jmk_str v) { return PyUnicode_DecodeUTF8(v.len > 0 ? v.data : "", v.len, "replace"); }
static PyObject *to_rune(jmk_rune v) { return PyUnicode_FromOrdinal(v); }

static PyObject *to_matrix(jmk_matrix *m) {
    PyObject *np = jmk_numpy();
    if (np == NULL) return NULL;
    PyObject *a = PyObject_CallMethod(np, "empty", "((LL)s)", (long long)m->rows, (long long)m->cols, "float64");
    Py_DECREF(np);
    if (a == NULL) return NULL;
    Py_buffer b;
    if (PyObject_GetBuffer(a, &b, PyBUF_C_CONTIGUOUS | PyBUF_WRITABLE) != 0) {
        Py_DECREF(a);
        return NULL;
    }
    if (b.len > 0) memcpy(b.buf, m->data, (size_t)b.len);
    PyBuffer_Release(&b);
    return a;
}

static PyObject *jmk_py_fail(jmk_error e) {
    PyObject *text = to_str(e.message);
    if (text != NULL) PyErr_SetObject(jmk_py_error, text);
    Py_XDECREF(text);
    return NULL;
}

/* Keluaran Jamak lewat sys.stdout, supaya tampil di notebook dan urut dengan print milik Python. */
static void jmk_py_sink(const char *data, size_t len) {
    PyGILState_STATE state = PyGILState_Ensure();
    PyObject *type, *value, *trace;
    PyErr_Fetch(&type, &value, &trace);
    PyObject *out = PySys_GetObject("stdout");
    PyObject *text = PyUnicode_DecodeUTF8(data, (Py_ssize_t)len, "replace");
    if (out != NULL && out != Py_None && text != NULL) {
        Py_INCREF(out);
        PyFile_WriteObject(text, out, Py_PRINT_RAW);
        Py_DECREF(out);
    }
    Py_XDECREF(text);
    PyErr_Clear();
    PyErr_Restore(type, value, trace);
    PyGILState_Release(state);
}

/* input() milik Python, supaya kotak isian notebook tetap muncul. */
static bool jmk_py_input(jmk_str prompt, jmk_str *out, jmk_error *e) {
    PyGILState_STATE state = PyGILState_Ensure();
    PyObject *builtins = PyImport_ImportModule("builtins");
    PyObject *line = builtins != NULL ? PyObject_CallMethod(builtins, "input", "s#", prompt.data, (Py_ssize_t)prompt.len) : NULL;
    bool ok = line != NULL && from_str(line, out);
    Py_XDECREF(line);
    Py_XDECREF(builtins);
    if (!ok) {
        const char *why = PyErr_ExceptionMatches(PyExc_EOFError) ? "there is no more input" : "cannot read the input";
        PyErr_Clear();
        e->message = (jmk_str){why, (int64_t)strlen(why)};
    }
    PyGILState_Release(state);
    return ok;
}

static PyObject *jmk_py_module(PyModuleDef *def, const char *name, const char *error_name, const char *const *files) {
    static char *argv[1];
    jmk_lock = PyThread_allocate_lock();
    if (jmk_lock == NULL) return PyErr_NoMemory();
    jmk_hook = jmk_py_hook;
    jmk_sink = jmk_py_sink;
    jmk_ask = jmk_py_input;
#ifdef JMK_INTEROP
    jmk_drop = jmk_py_drop;
#endif
    argv[0] = (char *)name;
    if (setjmp(jmk_jump) != 0) return PyErr_NoMemory();
    jmk_set_stack(__builtin_frame_address(0));
    jmk_init(files, 1, argv);
    PyObject *m = PyModule_Create(def);
    if (m == NULL) return NULL;
    jmk_py_error = PyErr_NewException(error_name, NULL, NULL);
    if (jmk_py_error == NULL || PyModule_AddObjectRef(m, "Error", jmk_py_error) != 0) {
        Py_DECREF(m);
        return NULL;
    }
    return m;
}

#endif
