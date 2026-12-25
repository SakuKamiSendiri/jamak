/* GC Jamak: mark-and-sweep, tidak memindahkan objek.
 *
 * Heap adalah satu wilayah alamat besar yang dibagi menjadi halaman 64 KB. Sistem
 * operasi baru memberi RAM saat halaman disentuh. Objek kecil berbagi halaman
 * dengan objek seukuran, objek besar memakai beberapa halaman sendiri.
 *
 * Stack, register, dan isi objek diperiksa secara konservatif: nilai yang tampak
 * seperti alamat ke dalam objek dianggap menahan objek itu. Objek yang dialokasi
 * dengan scan = false tidak pernah diperiksa isinya.
 */
#define _GNU_SOURCE
#include "thread.h"

#include <fcntl.h>
#ifdef __GLIBC__
#include <malloc.h>
#endif
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <io.h>
#include <windows.h>
#include <psapi.h>
#include <shellapi.h>
#else
#include <sys/mman.h>
#include <unistd.h>
#ifndef MAP_NORESERVE
#define MAP_NORESERVE 0
#endif
#endif

#define PAGE_SHIFT 16
#define PAGE_SIZE ((size_t)1 << PAGE_SHIFT)
#define MAX_SMALL 32768
#define CLASSES JMK_CLASSES
#define WORDS 64 /* 64 * 64 = 4096 objek berukuran 16 byte */
#define MIN_HEAP ((size_t)4 << 20)

#define NO_ASAN __attribute__((no_sanitize("address")))

enum { FREE, SMALL, LARGE, INNER };

typedef struct {
    uint8_t kind;
    uint8_t scan;
    uint8_t marked; /* LARGE: masih dipakai. FREE di Windows: RAM-nya sudah dikembalikan */
    uint8_t cls;
    uint32_t span; /* LARGE: jumlah halaman. INNER: jarak ke halaman pertama */
} page_info;

typedef struct {
    uint64_t used[WORDS];
    uint64_t mark[WORDS];
} page_bits;

/* Semua halaman untuk satu ukuran. Yang sebelum next sudah diambil jmk_cursor sejak GC terakhir. */
typedef struct {
    size_t *pages, count, cap, next;
} bin;

static char *heap;
static size_t heap_pages, top;
static page_info *info;
static page_bits *bits;
static bin bins[2][CLASSES];
static uint32_t sizes[CLASSES];
static uint8_t class_of[MAX_SMALL / 16 + 1];
static size_t hint_small, hint_large;
static int64_t spent, limit = MIN_HEAP; /* yang sudah dijatahkan sejak GC terakhir, dan batasnya */
static bool wanted;                     /* ada thread yang menunggu semua thread lain berhenti */
#ifdef _WIN32
static jmk_cond world = CONDITION_VARIABLE_INIT, resumed = CONDITION_VARIABLE_INIT;
#else
static jmk_cond world = PTHREAD_COND_INITIALIZER, resumed = PTHREAD_COND_INITIALIZER;
#endif

typedef struct { char *p; size_t len; } range;
static range *queue;
static size_t queue_len, queue_cap;

static _Noreturn void out_of_memory(void) { jmk_no_memory("out of memory"); }

/* Alamat dipesan sekaligus di awal, RAM-nya menyusul saat dipakai. */
#ifdef _WIN32
static size_t ready; /* halaman yang sudah pernah disiapkan */

static void *reserve(size_t size) { return VirtualAlloc(NULL, size, MEM_RESERVE, PAGE_READWRITE); }
static void unreserve(void *p, size_t size) { VirtualFree(p, 0, MEM_RELEASE); }

static void commit(void *p, size_t size) {
    if (VirtualAlloc(p, size, MEM_COMMIT, PAGE_READWRITE) == NULL) out_of_memory();
}

/* Windows harus diminta menyiapkan RAM sebelum halaman disentuh. */
static void use_pages(size_t i, size_t n) {
    if (i + n > ready) {
        size_t more = (i + n + 255) & ~(size_t)255;
        if (more > heap_pages) more = heap_pages;
        commit(info + ready, (more - ready) * sizeof *info);
        commit(bits + ready, (more - ready) * sizeof *bits);
        commit(heap + (ready << PAGE_SHIFT), (more - ready) << PAGE_SHIFT);
        ready = more;
    }
    for (size_t k = i; k < i + n; k++) {
        if (info[k].marked) {
            commit(heap + (i << PAGE_SHIFT), n << PAGE_SHIFT);
            return;
        }
    }
}

static void give_back(size_t i, size_t n) {
    bool done = n >= 16 && VirtualFree(heap + (i << PAGE_SHIFT), n << PAGE_SHIFT, MEM_DECOMMIT);
    for (size_t k = i; k < i + n; k++) info[k].marked = done;
}
#else
static void *reserve(size_t size) {
    void *p = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    return p == MAP_FAILED ? NULL : p;
}

static void unreserve(void *p, size_t size) { munmap(p, size); }
static void use_pages(size_t i, size_t n) {}

static void give_back(size_t i, size_t n) {
    if (n >= 16) madvise(heap + (i << PAGE_SHIFT), n << PAGE_SHIFT, MADV_DONTNEED);
}
#endif

static void init(void) {
    int n = 0;
    for (uint32_t s = 16; s < 128; s += 16) sizes[n++] = s;
    for (uint32_t s = 128; s < MAX_SMALL; s *= 2) {
        for (uint32_t k = 0; k < 4; k++) sizes[n++] = s + k * (s / 4);
    }
    sizes[n++] = MAX_SMALL;
    for (size_t i = 0, c = 0; i <= MAX_SMALL / 16; i++) {
        while (sizes[c] < i * 16) c++;
        class_of[i] = (uint8_t)c;
    }
    for (heap_pages = (size_t)1 << 22; heap_pages >= 64; heap_pages /= 2) {
        heap = reserve((heap_pages + 1) * PAGE_SIZE);
        info = reserve(heap_pages * sizeof *info);
        bits = reserve(heap_pages * sizeof *bits);
        if (heap && info && bits) {
            heap = (char *)(((uintptr_t)heap + PAGE_SIZE - 1) & ~(uintptr_t)(PAGE_SIZE - 1));
            return;
        }
        if (heap) unreserve(heap, (heap_pages + 1) * PAGE_SIZE);
        if (info) unreserve(info, heap_pages * sizeof *info);
        if (bits) unreserve(bits, heap_pages * sizeof *bits);
    }
    out_of_memory();
}

/* Mencari n halaman kosong berurutan. Setiap halaman dilewati paling banyak sekali per siklus GC. */
static size_t take_pages(size_t n, size_t *hint) {
    size_t i = *hint, run = 0;
    while (i < top) {
        if (info[i].kind == FREE) {
            i++;
            if (++run == n) {
                *hint = i;
                use_pages(i - n, n);
                return i - n;
            }
        } else {
            i += info[i].kind == LARGE ? info[i].span : 1;
            run = 0;
        }
    }
    size_t start = top - run;
    if (n > heap_pages - start) out_of_memory();
    use_pages(start, n);
    top = start + n;
    *hint = top;
    return start;
}

static inline void mark(uintptr_t p) {
    uintptr_t offset = p - (uintptr_t)heap;
    size_t i = offset >> PAGE_SHIFT;
    if (i >= top) return;
    if (info[i].kind == INNER) i -= info[i].span;
    page_info *g = &info[i];
    range r;
    if (g->kind == SMALL) {
        uint32_t size = sizes[g->cls], k = (uint32_t)(offset & (PAGE_SIZE - 1)) / size;
        uint64_t bit = (uint64_t)1 << (k & 63);
        if (!(bits[i].used[k >> 6] & bit) || bits[i].mark[k >> 6] & bit) return;
        bits[i].mark[k >> 6] |= bit;
        r = (range){heap + (i << PAGE_SHIFT) + (size_t)k * size, size};
    } else if (g->kind == LARGE && !g->marked) {
        g->marked = 1;
        r = (range){heap + (i << PAGE_SHIFT), (size_t)g->span << PAGE_SHIFT};
    } else {
        return;
    }
    if (!g->scan) return;
    if (queue_len == queue_cap) {
        queue_cap = queue_cap ? queue_cap * 2 : 1024;
        queue = realloc(queue, queue_cap * sizeof *queue);
        if (!queue) out_of_memory();
    }
    queue[queue_len++] = r;
}

NO_ASAN static void scan(char *from, char *to) {
    for (; from + sizeof(uintptr_t) <= to; from += sizeof(uintptr_t)) mark(*(uintptr_t *)from);
}

static L_str *args;

static range *roots;
static size_t roots_len, roots_cap;
static void **pins;
static size_t pins_len, pins_cap;

void jmk_root(void *from, size_t size) {
    if (roots_len == roots_cap) {
        roots_cap = roots_cap ? roots_cap * 2 : 16;
        roots = realloc(roots, roots_cap * sizeof *roots);
        if (roots == NULL) out_of_memory();
    }
    roots[roots_len++] = (range){from, size};
}

void jmk_pin(void *p) {
    if (pins_len == pins_cap) {
        pins_cap = pins_cap ? pins_cap * 2 : 16;
        pins = realloc(pins, pins_cap * sizeof *pins);
        if (pins == NULL) out_of_memory();
    }
    pins[pins_len++] = p;
}

void jmk_unpin(void *p) {
    for (size_t i = pins_len; i-- > 0;) {
        if (pins[i] == p) {
            pins[i] = pins[--pins_len];
            return;
        }
    }
}

static void scan_queue(void) {
    while (queue_len > 0) {
        range r = queue[--queue_len];
        scan(r.p, r.p + r.len);
    }
}

/* Semua yang hidup di luar stack. */
static void scan_globals(void) {
    mark((uintptr_t)args);
    for (size_t i = 0; i < roots_len; i++) scan(roots[i].p, roots[i].p + roots[i].len);
    for (size_t i = 0; i < pins_len; i++) mark((uintptr_t)pins[i]);
    scan_queue();
}

NO_ASAN __attribute__((noinline)) static void scan_stack(void) {
    volatile uintptr_t here = 0;
    scan((char *)&here, jmk_me->base);
    for (int i = 0; i < jmk_worker_count; i++) {
        jmk_worker *w = jmk_workers[i];
        if (w->top != NULL) scan(w->top, w->base);
    }
    scan_globals();
    __asm__ volatile("" : : "r"(&here) : "memory");
}

static void release(size_t i, size_t n) {
#ifdef JMK_GC_STRESS
    memset(heap + (i << PAGE_SHIFT), 0xDB, n << PAGE_SHIFT);
#endif
    for (size_t k = i; k < i + n; k++) info[k].kind = FREE;
    give_back(i, n);
}

static void reset(jmk_worker *w) {
    w->join_end = NULL; /* objeknya mungkin dibebaskan lalu dipakai teks lain */
    w->left = 0;
    for (int s = 0; s < 2; s++) {
        for (int c = 0; c < CLASSES; c++) w->cursor[s][c] = (jmk_cursor){.word = WORDS};
    }
}

static void sweep(void) {
    for (int i = 0; i < jmk_worker_count; i++) reset(jmk_workers[i]);
    size_t live = 0, last = 0;
    for (int s = 0; s < 2; s++) {
        for (int c = 0; c < CLASSES; c++) {
            bin *b = &bins[s][c];
            b->next = 0;
            size_t kept = 0;
            for (size_t k = 0; k < b->count; k++) {
                size_t i = b->pages[k], n = 0;
                page_bits *g = &bits[i];
                for (int w = 0; w < WORDS; w++) {
#ifdef JMK_GC_STRESS
                    for (uint64_t dead = g->used[w] & ~g->mark[w]; dead; dead &= dead - 1) {
                        size_t at = (size_t)w * 64 + (size_t)__builtin_ctzll(dead);
                        memset(heap + (i << PAGE_SHIFT) + at * sizes[c], 0xDB, sizes[c]);
                    }
#endif
                    g->used[w] = g->mark[w];
                    g->mark[w] = 0;
                    n += (size_t)__builtin_popcountll(g->used[w]);
                }
                live += n * sizes[c];
                if (n == 0) {
                    release(i, 1);
                } else {
                    b->pages[kept++] = i;
                }
            }
            b->count = kept;
        }
    }
    for (size_t i = 0; i < top;) {
        size_t n = 1;
        if (info[i].kind == LARGE) {
            n = info[i].span;
            if (info[i].marked) {
                info[i].marked = 0;
                live += n << PAGE_SHIFT;
            } else {
                release(i, n);
            }
        }
        i += n;
        if (info[i - n].kind != FREE) last = i;
    }
    top = last;
    spent = 0;
    hint_small = hint_large = 0;
    size_t least = jmk_parallel_on ? MIN_HEAP * 16 : MIN_HEAP;
    limit = (int64_t)(live > least ? live : least);
}

/* ---------- objek Python ----------
 * GC tidak tahu sebesar apa data di balik objek Python, jadi RAM proses ikut dipantau. */

void (*jmk_drop)(void *o);
static jmk_pyobj **tracked;
static void **dropped;
static size_t tracked_len, tracked_cap, dropped_len, dropped_cap, ram_limit;
static bool ram_full;

static size_t ram_used(void) {
#ifdef __linux__
    static int fd = -1;
    char buf[128];
    if (fd < 0) fd = open("/proc/self/statm", O_RDONLY | O_CLOEXEC);
    ssize_t n = fd < 0 ? -1 : pread(fd, buf, sizeof buf - 1, 0);
    if (n <= 0) return 0;
    buf[n] = 0;
    char *p = strchr(buf, ' ');
    return p == NULL ? 0 : (size_t)strtoull(p, NULL, 10) * (size_t)sysconf(_SC_PAGESIZE);
#elif defined(_WIN32)
    PROCESS_MEMORY_COUNTERS_EX m;
    m.cb = sizeof m;
    return K32GetProcessMemoryInfo(GetCurrentProcess(), (PROCESS_MEMORY_COUNTERS *)&m, sizeof m) ? m.PrivateUsage : 0;
#else
    return 0;
#endif
}

void jmk_track(jmk_pyobj *p) {
    if (tracked_len == tracked_cap) {
        tracked_cap = tracked_cap ? tracked_cap * 2 : 256;
        tracked = realloc(tracked, tracked_cap * sizeof *tracked);
        if (tracked == NULL) out_of_memory();
    }
    tracked[tracked_len++] = p;
    jmk_me->left -= 240; /* objek kecil di Python juga memakai memori */
    if (tracked_len % 16 != 0) return;
    size_t now = ram_used();
    if (ram_limit == 0) ram_limit = now + now / 2 + ((size_t)256 << 20);
    if (now > ram_limit) {
        jmk_me->left = 0;
        spent = limit; /* alokasi berikutnya menjalankan GC */
        ram_full = true;
    }
}

static bool is_marked(void *p) {
    size_t offset = (size_t)((uintptr_t)p - (uintptr_t)heap), i = offset >> PAGE_SHIFT;
    uint32_t k = (uint32_t)(offset & (PAGE_SIZE - 1)) / sizes[info[i].cls];
    return bits[i].mark[k >> 6] >> (k & 63) & 1;
}

static void drop_later(void *o) {
    if (o == NULL) return;
    if (dropped_len == dropped_cap) {
        dropped_cap = dropped_cap ? dropped_cap * 2 : 256;
        dropped = realloc(dropped, dropped_cap * sizeof *dropped);
        if (dropped == NULL) out_of_memory();
    }
    dropped[dropped_len++] = o;
}

/* Dikumpulkan dulu, karena melepas objek bisa menjalankan kode Python, yang bisa memanggil
 * fungsi Jamak lagi dan menjalankan GC di dalam GC ini. */
static void find_dropped(void) {
    size_t kept = 0;
    for (size_t i = 0; i < tracked_len; i++) {
        if (is_marked(tracked[i])) tracked[kept++] = tracked[i];
        else drop_later(tracked[i]->o);
    }
    tracked_len = kept;
}

static void drop_now(void) {
    while (dropped_len > 0) {
        void *o = dropped[--dropped_len];
        jmk_drop(o);
    }
}

void jmk_drop_all(void) {
    if (pins_len > 0) { /* fungsi yang masih dipegang Python boleh membawa objek Python */
        scan_globals();
        find_dropped();
        sweep();
    } else {
        for (size_t i = 0; i < tracked_len; i++) drop_later(tracked[i]->o);
        tracked_len = 0;
    }
    drop_now();
}

__attribute__((noinline)) static void collect(void) {
    /* Menyimpan semua register yang mungkin berisi alamat ke stack. */
    __builtin_unwind_init();
    scan_stack();
    find_dropped();
    sweep();
    if (jmk_parallel_on) return; /* objek Python hanya boleh dilepas thread utama */
    drop_now();
    if (ram_full) {
#ifdef __GLIBC__
        malloc_trim(0); /* tanpa ini, sisa memori kosong ikut terhitung dan batasnya naik terus */
#elif defined(_WIN32)
        HeapCompact(GetProcessHeap(), 0);
#endif
        ram_full = false;
        size_t now = ram_used();
        ram_limit = now + now / 2 + ((size_t)256 << 20);
    }
}

/* ---------- banyak thread ----------
 * GC hanya berjalan saat semua thread lain berhenti di jmk_more atau jmk_gc_wait. Thread yang lama
 * menghitung tanpa mengalokasi tidak ditunggu terus: batasnya dinaikkan, lalu dicoba lagi nanti. */

static inline void lock(void) {
    if (jmk_parallel_on) jmk_lock_all();
}

static inline void unlock(void) {
    if (jmk_parallel_on) jmk_unlock_all();
}

static bool all_stopped(void) {
    for (int i = 0; i < jmk_worker_count; i++) {
        jmk_worker *w = jmk_workers[i];
        if (w != jmk_me && w->active && w->top == NULL) return false;
    }
    return true;
}

/* Menunggu sambil membolehkan GC memeriksa stack thread ini. */
__attribute__((noinline)) static void park(jmk_cond *c, const int *until_zero) {
    __builtin_unwind_init();
    volatile uintptr_t here = 0;
    jmk_worker *t = jmk_me;
    t->top = (char *)&here;
    jmk_wake(&world);
    while (until_zero != NULL ? *until_zero != 0 : wanted) jmk_wait_on(c);
    t->top = NULL;
    __asm__ volatile("" : : "r"(&here) : "memory");
}

void jmk_gc_wait(jmk_cond *c, const int *until_zero) { park(c, until_zero); }

void jmk_gc_begin(void) {
    jmk_parallel_on = true;
    jmk_main.active = true;
    if (limit < (int64_t)MIN_HEAP * 16) limit = MIN_HEAP * 16;
    spent -= jmk_main.left;
    jmk_main.left = 0;
}

void jmk_gc_end(void) {
    jmk_main.active = false;
    jmk_parallel_on = false;
}

void jmk_gc_new(jmk_worker *w) {
    reset(w);
    w->active = false;
    w->top = NULL;
}

void jmk_gc_enter(void *base) {
    jmk_lock_all();
    while (wanted) jmk_wait_on(&resumed);
    jmk_me->base = base;
    jmk_me->active = true;
    jmk_unlock_all();
}

void jmk_gc_leave(void) {
    jmk_lock_all();
    spent -= jmk_me->left;
    jmk_me->left = 0;
    jmk_me->active = false;
    jmk_wake(&world);
    jmk_unlock_all();
}

/* Menghentikan thread lain lalu menjalankan GC. */
static void collect_all(jmk_worker *t, int64_t size) {
    int64_t hard = limit + (limit > (int64_t)1 << 30 ? limit : (int64_t)1 << 30);
    wanted = true;
    bool ok = true;
    while (ok && !all_stopped()) {
        if (spent + size > hard) jmk_wait_on(&world);
        else ok = jmk_wait_short(&world, 2) || all_stopped();
    }
    if (ok) collect();
    else limit += limit / 2;
    wanted = false;
    jmk_wake(&resumed);
}

/* Meminta jatah baru. */
__attribute__((noinline)) static void more(jmk_worker *t, int64_t size) {
    lock();
    while (wanted) park(&resumed, NULL);
    spent -= t->left;
    t->left = 0;
    if (spent < 0) spent = 0;
#ifndef JMK_GC_STRESS
    if (spent + size > limit)
#endif
    {
        if (jmk_parallel_on) collect_all(t, size);
        else collect();
    }
    int64_t give = limit - spent;
    if (jmk_parallel_on && give > 1 << 18) give = 1 << 18;
    if (give < size) give = size;
    spent += give;
    t->left = give;
    unlock();
}

static void *alloc_large(jmk_worker *t, size_t size, bool scan) {
    size_t n = (size + PAGE_SIZE - 1) >> PAGE_SHIFT;
    lock();
    size_t i = take_pages(n, n == 1 ? &hint_small : &hint_large);
    info[i] = (page_info){LARGE, scan, 0, 0, (uint32_t)n};
    for (size_t k = 1; k < n; k++) info[i + k] = (page_info){INNER, 0, 0, 0, (uint32_t)k};
    unlock();
    t->left -= (int64_t)(n << PAGE_SHIFT);
    void *p = heap + (i << PAGE_SHIFT);
    if (scan) memset(p, 0, n << PAGE_SHIFT);
    return p;
}

/* Mengambil satu halaman untuk ukuran ini. */
static void next_page(jmk_cursor *b, int cls, bool scan) {
    bin *all = &bins[scan][cls];
    lock();
    if (all->next < all->count) {
        b->page = all->pages[all->next++];
    } else {
        size_t i = take_pages(1, &hint_small);
        info[i] = (page_info){SMALL, scan, 0, (uint8_t)cls, 1};
        memset(&bits[i], 0, sizeof bits[i]);
        if (all->count == all->cap) {
            all->cap = all->cap ? all->cap * 2 : 16;
            all->pages = realloc(all->pages, all->cap * sizeof *all->pages);
            if (!all->pages) out_of_memory();
        }
        all->pages[all->count++] = i;
        all->next = all->count;
        b->page = i;
    }
    unlock();
    b->word = 0;
}

/* Menyiapkan kata berikutnya yang masih punya slot kosong. */
static void refill(jmk_cursor *b, int cls, bool scan) {
    uint32_t count = (uint32_t)(PAGE_SIZE / sizes[cls]);
    for (;; next_page(b, cls, scan)) {
        for (; b->word < (count + 63) / 64; b->word++) {
            uint64_t valid = ~(uint64_t)0;
            if (count - b->word * 64 < 64) valid = ((uint64_t)1 << (count - b->word * 64)) - 1;
            uint64_t *used = &bits[b->page].used[b->word];
            if ((~*used & valid) != 0) {
                b->free = ~*used & valid;
                b->used = used;
                b->base = heap + (b->page << PAGE_SHIFT) + b->word * 64 * sizes[cls];
                b->word++;
                return;
            }
        }
    }
}

size_t jmk_real_size(size_t size) {
    return size > MAX_SMALL ? (size + PAGE_SIZE - 1) & ~(PAGE_SIZE - 1) : sizes[class_of[(size + 15) / 16]];
}

void *jmk_alloc(size_t size, bool scan) {
    jmk_worker *t = jmk_me;
    if (size > ((size_t)1 << 46)) out_of_memory();
#ifndef JMK_GC_STRESS
    if (__builtin_expect((int64_t)size > t->left, 0))
#endif
        more(t, (int64_t)size);
    if (size > MAX_SMALL) return alloc_large(t, size, scan);
    int cls = class_of[(size + 15) / 16];
    jmk_cursor *b = &t->cursor[scan][cls];
    if (__builtin_expect(b->free == 0, 0)) refill(b, cls, scan);
    size_t k = (size_t)__builtin_ctzll(b->free);
    *b->used |= b->free & -b->free;
    b->free &= b->free - 1;
    t->left -= sizes[cls];
    void *p = b->base + k * sizes[cls];
    if (scan) memset(p, 0, sizes[cls]);
    return p;
}

void jmk_free_large(void *p) {
    size_t i = ((uintptr_t)p - (uintptr_t)heap) >> PAGE_SHIFT;
    if (p == NULL || i >= heap_pages) return;
    lock();
    if (i < top && info[i].kind == LARGE) {
        size_t n = info[i].span;
        release(i, n);
        jmk_me->left += (int64_t)(n << PAGE_SHIFT);
        if (jmk_me->left > limit) jmk_me->left = limit;
        if (i < hint_large) hint_large = i;
    }
    unlock();
}

const char *const *jmk_files;

L_str *jmk_args(void) { return args; }

JMK_LIST_FUNCS(L_str, jmk_str, true)

void jmk_clear_args(void) { args = L_str_new(0); }

void jmk_add_arg(const char *data, int64_t len) {
    char *copy = jmk_alloc((size_t)len + 1, false);
    memcpy(copy, data, (size_t)len);
    L_str_append(args, (jmk_str){copy, len});
}

void jmk_set_stack(void *base) { jmk_main.base = base; }

void jmk_init(const char *const *files, int argc, char **argv) {
    jmk_files = files;
    init();
    reset(&jmk_main);
    args = L_str_new(argc);
    /* argv harus tetap hidup, karena teksnya tidak disalin. */
    for (int i = 0; i < argc; i++) args->data[i] = (jmk_str){argv[i], (int64_t)strlen(argv[i])};
}

#ifdef _WIN32
static UINT old_page;

static void restore_console(void) { SetConsoleOutputCP(old_page); }

/* Tanpa ini, program yang kehabisan stack di Windows berhenti tanpa pesan apa pun. */
static LONG WINAPI crashed(EXCEPTION_POINTERS *e) {
    if (e->ExceptionRecord->ExceptionCode != EXCEPTION_STACK_OVERFLOW) return EXCEPTION_CONTINUE_SEARCH;
    static const char text[] = "error: a function called itself too many times\n";
    DWORD n;
    jmk_flush();
    WriteFile(GetStdHandle(STD_ERROR_HANDLE), text, sizeof text - 1, &n, NULL);
    TerminateProcess(GetCurrentProcess(), 1);
    return EXCEPTION_CONTINUE_SEARCH;
}

/* Teks Jamak selalu UTF-8 dengan akhir baris \n, sedangkan bawaan Windows bukan. */
static void prepare(int *argc, char ***argv) {
    ULONG spare = 1 << 16;
    SetThreadStackGuarantee(&spare);
    AddVectoredExceptionHandler(1, crashed);
    _setmode(1, _O_BINARY);
    _setmode(2, _O_BINARY);
    old_page = GetConsoleOutputCP();
    if (old_page != 0 && old_page != CP_UTF8 && SetConsoleOutputCP(CP_UTF8)) atexit(restore_console);
    int n = 0;
    wchar_t **wide = CommandLineToArgvW(GetCommandLineW(), &n);
    char **out = wide == NULL ? NULL : calloc((size_t)n + 1, sizeof *out);
    if (out == NULL) return;
    for (int i = 0; i < n; i++) {
        int size = WideCharToMultiByte(CP_UTF8, 0, wide[i], -1, NULL, 0, NULL, NULL);
        out[i] = calloc((size_t)size + 1, 1);
        if (out[i] == NULL) out_of_memory();
        WideCharToMultiByte(CP_UTF8, 0, wide[i], -1, out[i], size, NULL, NULL);
    }
    *argc = n;
    *argv = out;
}
#else
static void prepare(int *argc, char ***argv) {}
#endif

int jmk_start(void (*program)(void), const char *const *files, int argc, char **argv) {
    jmk_main.base = __builtin_frame_address(0);
    prepare(&argc, &argv);
    jmk_init(files, argc, argv);
    program();
    return jmk_finish();
}

#if defined(__SANITIZE_ADDRESS__)
/* Pemeriksa ini memindahkan variabel keluar dari stack, sehingga GC tidak bisa melihatnya. */
const char *__asan_default_options(void) { return "detect_stack_use_after_return=0"; }
#endif
