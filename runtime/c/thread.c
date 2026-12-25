/* Menjalankan pekerjaan di banyak inti prosesor.
 *
 * Thread dibuat sekali lalu menunggu pekerjaan berikutnya. Bagian-bagian dibagikan menurut
 * urutan, jadi saat bagian ke-i gagal, semua bagian sebelum i sudah dibagikan dan tetap
 * diselesaikan. Karena itu hasil, keluaran, dan kesalahannya sama dengan mengerjakannya berurutan. */
#define _GNU_SOURCE
#include "thread.h"

#include <stdio.h>
#include <stdlib.h>
#ifdef __linux__
#include <sched.h>
#endif
#ifndef _WIN32
#include <errno.h>
#include <time.h>
#include <unistd.h>
#endif

#define STACK ((size_t)8 << 20)

jmk_worker jmk_main;
JMK_TLS jmk_worker *jmk_me = &jmk_main;
bool jmk_parallel_on;
jmk_worker *jmk_workers[JMK_MAX_THREADS] = {&jmk_main};
int jmk_worker_count = 1;

/* ---------- perbedaan sistem operasi ---------- */

#ifdef _WIN32
static jmk_mutex lock = SRWLOCK_INIT;
static jmk_cond work = CONDITION_VARIABLE_INIT, done = CONDITION_VARIABLE_INIT;

void jmk_lock_all(void) { AcquireSRWLockExclusive(&lock); jmk_me->locked = true; }
void jmk_unlock_all(void) { jmk_me->locked = false; ReleaseSRWLockExclusive(&lock); }
void jmk_wait_on(jmk_cond *c) { SleepConditionVariableSRW(c, &lock, INFINITE, 0); }
bool jmk_wait_short(jmk_cond *c, int ms) { return SleepConditionVariableSRW(c, &lock, (DWORD)ms, 0) != 0; }
void jmk_wake(jmk_cond *c) { WakeAllConditionVariable(c); }

static int cores(void) { return (int)GetActiveProcessorCount(ALL_PROCESSOR_GROUPS); }

static void body(jmk_worker *me);
static DWORD WINAPI entry(void *me) {
    ULONG spare = 1 << 16;
    SetThreadStackGuarantee(&spare);
    body(me);
    return 0;
}

static bool start(jmk_worker *w) {
    HANDLE h = CreateThread(NULL, STACK, entry, w, STACK_SIZE_PARAM_IS_A_RESERVATION, NULL);
    if (h != NULL) CloseHandle(h);
    return h != NULL;
}
static void prepare(void) {}
#else
static jmk_mutex lock = PTHREAD_MUTEX_INITIALIZER;
static jmk_cond work = PTHREAD_COND_INITIALIZER, done = PTHREAD_COND_INITIALIZER;

void jmk_lock_all(void) { pthread_mutex_lock(&lock); jmk_me->locked = true; }
void jmk_unlock_all(void) { jmk_me->locked = false; pthread_mutex_unlock(&lock); }
void jmk_wait_on(jmk_cond *c) { pthread_cond_wait(c, &lock); }
bool jmk_wait_short(jmk_cond *c, int ms) {
    struct timespec t;
    clock_gettime(CLOCK_REALTIME, &t);
    t.tv_nsec += ms * 1000000L;
    t.tv_sec += t.tv_nsec / 1000000000;
    t.tv_nsec %= 1000000000;
    return pthread_cond_timedwait(c, &lock, &t) == 0;
}
void jmk_wake(jmk_cond *c) { pthread_cond_broadcast(c); }

static int cores(void) {
#ifdef __linux__ /* menghormati batas dari taskset dan container */
    cpu_set_t set;
    if (sched_getaffinity(0, sizeof set, &set) == 0) return CPU_COUNT(&set);
#endif
    return (int)sysconf(_SC_NPROCESSORS_ONLN);
}

static void body(jmk_worker *me);
static void *entry(void *me) {
    body(me);
    return NULL;
}

static bool start(jmk_worker *w) {
    pthread_attr_t a;
    pthread_t id;
    pthread_attr_init(&a);
    pthread_attr_setstacksize(&a, STACK);
    pthread_attr_setdetachstate(&a, PTHREAD_CREATE_DETACHED);
    bool ok = pthread_create(&id, &a, entry, w) == 0;
    pthread_attr_destroy(&a);
    return ok;
}

/* Setelah fork(), misalnya oleh multiprocessing di Python, thread lain tidak ikut. */
static void forked(void) {
    jmk_worker_count = 1;
    pthread_mutex_init(&lock, NULL);
    pthread_cond_init(&work, NULL);
    pthread_cond_init(&done, NULL);
}
static void prepare(void) { pthread_atfork(NULL, NULL, forked); }
#endif

int64_t jmk_cores(void) {
    static int n;
    if (n == 0) {
        const char *text = getenv("JMK_THREADS");
        int want = text != NULL ? atoi(text) : 0;
        if (want < 1) want = cores();
        n = want < 1 ? 1 : want > JMK_MAX_THREADS ? JMK_MAX_THREADS : want;
    }
    return n;
}

/* ---------- membagi pekerjaan ---------- */

#define NONE ((size_t)-1)

typedef struct {
    int64_t from;
    char *text;
    size_t len;
    bool done;
} part;

static struct {
    bool (*fn)(void *, int64_t);
    void *ctx;
    int64_t n, next;
    int64_t cut; /* nomor terkecil yang gagal, atau n. Dibaca tanpa kunci, jadi memakai __atomic */
    bool random;
    uint64_t seed;
    part *parts;
    size_t count, cap, shown;
    int kind; /* sebab cut: -1 jika fn memberi false */
    int64_t code;
    char text[2200];
    int running;
    uint64_t number; /* nomor pekerjaan, supaya setiap thread mengambilnya sekali */
} job;

_Noreturn void jmk_abandon(int kind, int64_t code, const char *text) {
    jmk_worker *t = jmk_me;
    if (t->locked) jmk_unlock_all();
    t->kind = kind;
    t->code = code;
    snprintf(t->text, sizeof t->text, "%s", text);
    longjmp(t->jump, 1);
}

static void set_seed(jmk_worker *t, int64_t i) {
    t->seed = job.seed + (uint64_t)i;
    t->seeded = false;
}

static void failed(jmk_worker *t, int64_t i, int kind) {
    jmk_lock_all();
    if (i < job.cut) {
        __atomic_store_n(&job.cut, i, __ATOMIC_RELAXED);
        job.kind = kind;
        if (kind >= 0) {
            job.code = t->code;
            memcpy(job.text, t->text, sizeof job.text);
        }
    }
    jmk_unlock_all();
}

static bool take(volatile int64_t *at, int64_t *from, int64_t *to, size_t *id) {
    jmk_lock_all();
    *at = job.next; /* jika memori habis di bawah ini, bagian inilah yang gagal */
    int64_t end = job.next < job.cut ? job.n : job.next, left = end - job.next;
    if (left <= 0) {
        jmk_unlock_all();
        return false;
    }
    int64_t size = left / (8 * (int64_t)jmk_worker_count);
    if (size < 1) size = 1;
    *from = job.next;
    *to = job.next += size;
    if (job.count == job.cap) {
        size_t cap = job.cap ? job.cap * 2 : 256;
        part *p = realloc(job.parts, cap * sizeof *p);
        if (p == NULL) jmk_abandon(JMK_MEMORY, 1, "out of memory");
        job.parts = p;
        job.cap = cap;
    }
    *id = job.count++;
    job.parts[*id] = (part){.from = *from};
    jmk_unlock_all();
    return true;
}

/* Menampilkan bagian-bagian awal yang sudah selesai. Hanya dipanggil thread utama. */
static void show(void) {
    jmk_main.working = false;
    for (;;) {
        jmk_lock_all();
        part p = {.done = false};
        if (job.shown < job.count) p = job.parts[job.shown];
        if (p.done) job.shown++;
        int64_t cut = job.cut;
        jmk_unlock_all();
        if (!p.done) break;
        if (p.text != NULL && p.from <= cut) jmk_write(p.text, p.len);
        free(p.text);
    }
}

static void finish(jmk_worker *t, size_t id) {
    char *text = NULL;
    size_t len = t->out_len;
    if (len > 0) {
        text = t->out;
        t->out = NULL;
        t->out_len = t->out_cap = 0;
    }
    jmk_lock_all();
    job.parts[id].text = text;
    job.parts[id].len = len;
    job.parts[id].done = true;
    jmk_unlock_all();
    if (t == &jmk_main && jmk_sink == NULL) {
        show();
        t->working = true;
    }
}

/* Mengerjakan bagian demi bagian sampai habis. */
__attribute__((noinline)) static void help(void) {
    jmk_worker *t = jmk_me;
    jmk_open *mark = t->opened;
    volatile int64_t at = -1;
    volatile size_t part_id = NONE;
    t->working = true;
    if (setjmp(t->jump) != 0) {
        jmk_print_reset();
        jmk_close_readers(mark);
        failed(t, at, t->kind);
        if (part_id != NONE) finish(t, part_id);
    }
    int64_t from, to;
    size_t id;
    for (;;) {
        part_id = NONE;
        if (!take(&at, &from, &to, &id)) break;
        part_id = id;
        for (int64_t i = from; i < to; i++) {
            if (i > __atomic_load_n(&job.cut, __ATOMIC_RELAXED)) break;
            at = i;
            if (job.random) set_seed(t, i);
            if (!job.fn(job.ctx, i)) {
                failed(t, i, -1);
                break;
            }
        }
        finish(t, id);
    }
    t->working = false;
}

static void body(jmk_worker *me) {
    jmk_me = me;
    me->own_seed = true;
    uint64_t last = 0;
    jmk_lock_all();
    for (;;) {
        while (job.running == 0 || job.number == last || !me->called) jmk_wait_on(&work);
        last = job.number;
        jmk_unlock_all();
        jmk_gc_enter(__builtin_frame_address(0));
        help();
        jmk_gc_leave();
        jmk_lock_all();
        me->called = false;
        if (--job.running == 0) jmk_wake(&done);
    }
}

static void add_threads(void) {
    static bool prepared;
    if (!prepared) prepare();
    prepared = true;
    while (jmk_worker_count < jmk_cores()) {
        jmk_worker *w = jmk_workers[jmk_worker_count];
        if (w == NULL) w = calloc(1, sizeof *w);
        if (w == NULL) return;
        jmk_gc_new(w); /* mungkin bekas thread sebelum fork() */
        w->called = false;
        if (!start(w)) {
            free(w);
            jmk_workers[jmk_worker_count] = NULL;
            return;
        }
        jmk_workers[jmk_worker_count++] = w;
    }
}

/* Berurutan, dengan bilangan acak yang sama seperti jika dibagi ke banyak inti. */
static int64_t alone(int64_t n, bool (*fn)(void *, int64_t), void *ctx, bool random, uint64_t seed) {
    jmk_worker *t = jmk_me;
    for (int64_t i = 0; i < n; i++) {
        if (random) {
            t->seed = seed + (uint64_t)i;
            t->seeded = false;
        }
        if (!fn(ctx, i)) return i;
    }
    return -1;
}

int64_t jmk_run(int64_t n, bool (*fn)(void *, int64_t), void *ctx, bool random) {
    jmk_worker *t = jmk_me;
    uint64_t seed = random && n > 0 ? jmk_random_bits() : 0, state[4], old_seed = t->seed;
    bool own = t->own_seed;
    memcpy(state, t->state, sizeof state);
    if (random) t->own_seed = true;
    int64_t bad;
    bool wide = n > 1 && !t->working && jmk_cores() > 1;
    if (wide) {
        add_threads();
        wide = jmk_worker_count > 1;
    }
    if (!wide) {
        bad = alone(n, fn, ctx, random, seed);
    } else {
        jmk_lock_all();
        job.fn = fn;
        job.ctx = ctx;
        job.n = job.cut = n;
        job.next = 0;
        job.random = random;
        job.seed = seed;
        job.count = job.shown = 0;
        job.kind = -1;
        jmk_gc_begin();
        job.running = 0;
        for (int i = 1; i < jmk_worker_count && i < n; i++) {
            jmk_workers[i]->called = true;
            job.running++;
        }
        job.number++;
        jmk_wake(&work);
        jmk_unlock_all();
        help();
        jmk_lock_all();
        jmk_gc_wait(&done, &job.running);
        jmk_gc_end();
        jmk_unlock_all();
        show();
        if (job.cap > 65536) {
            free(job.parts);
            job.parts = NULL;
            job.cap = 0;
        }
        bad = job.cut < n ? job.cut : -1;
    }
    if (random) {
        memcpy(t->state, state, sizeof state);
        t->seed = old_seed;
        t->seeded = true;
        t->own_seed = own;
    }
    if (wide && bad >= 0) {
        if (job.kind == JMK_PANIC) jmk_panic((int)job.code, job.text);
        if (job.kind == JMK_EXIT) jmk_exit(job.code);
        if (job.kind == JMK_MEMORY) jmk_no_memory(job.text);
    }
    return bad;
}
