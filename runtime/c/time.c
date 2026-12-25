/* Waktu dan tanggal. */
#define _GNU_SOURCE
#include <math.h>
#include <stdio.h>
#include <string.h>
#include <time.h>
#ifdef _WIN32
#include <windows.h>
#else
#include <errno.h>
#endif

#include "jmk.h"

double jmk_time(void) {
    struct timespec t;
    timespec_get(&t, TIME_UTC);
    return (double)t.tv_sec + (double)t.tv_nsec / 1e9;
}

/* Jam yang tidak pernah mundur, untuk mengukur lama proses. */
double jmk_perf_counter(void) {
#ifdef _WIN32
    LARGE_INTEGER now, each;
    QueryPerformanceCounter(&now);
    QueryPerformanceFrequency(&each);
    return (double)now.QuadPart / (double)each.QuadPart;
#else
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (double)t.tv_sec + (double)t.tv_nsec / 1e9;
#endif
}

void jmk_sleep(double seconds, int line) {
    if (!(seconds >= 0)) jmk_panic(line, "cannot sleep for a negative time");
    if (seconds > 1e9) seconds = 1e9;
    jmk_flush();
    double end = jmk_perf_counter() + seconds;
    for (double left = seconds; left > 0; left = end - jmk_perf_counter()) {
#ifdef _WIN32
        Sleep((DWORD)ceil((left < 1e6 ? left : 1e6) * 1000));
#else
        struct timespec t = {(time_t)left, (long)((left - floor(left)) * 1e9)};
        if (nanosleep(&t, NULL) != 0 && errno != EINTR) return;
#endif
    }
}

/* Selisih dengan UTC dalam detik, dihitung dari tanggalnya karena tidak semua sistem menyediakannya. */
static long offset(time_t t, const struct tm *local) {
    struct tm utc;
#ifdef _WIN32
    if (gmtime_s(&utc, &t) != 0) return 0;
#else
    if (gmtime_r(&t, &utc) == NULL) return 0;
#endif
    int day = local->tm_year != utc.tm_year ? (local->tm_year > utc.tm_year ? 1 : -1) : local->tm_yday - utc.tm_yday;
    return ((day * 24L + local->tm_hour - utc.tm_hour) * 60 + local->tm_min - utc.tm_min) * 60 + local->tm_sec - utc.tm_sec;
}

/* Nama hari dan bulan selalu bahasa Inggris, supaya hasilnya sama di semua komputer. */
jmk_str jmk_strftime(jmk_str format, double seconds, int line) {
    static const char *const days[] = {"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"};
    static const char *const months[] = {"January", "February", "March", "April", "May", "June", "July",
                                         "August", "September", "October", "November", "December"};
    if (!(seconds >= 0 && seconds < 253402300800.0 - 86400)) jmk_panic(line, "this time is out of range");
    time_t t = (time_t)seconds;
    struct tm d;
#ifdef _WIN32
    if (localtime_s(&d, &t) != 0) jmk_panic(line, "this time is out of range");
#else
    if (localtime_r(&t, &d) == NULL) jmk_panic(line, "this time is out of range");
#endif
    size_t from = jmk_capture();
    for (int64_t i = 0; i < format.len; i++) {
        const char *p = format.data + i;
        if (*p != '%') {
            jmk_write(p, 1);
            continue;
        }
        char c = ++i < format.len ? format.data[i] : 0, buf[80];
        int hour = d.tm_hour % 12 == 0 ? 12 : d.tm_hour % 12, n = 0;
        long away = offset(t, &d), size = away < 0 ? -away : away;
        switch (c) {
        case 'Y': n = sprintf(buf, "%d", d.tm_year + 1900); break;
        case 'y': n = sprintf(buf, "%02d", d.tm_year % 100); break;
        case 'm': n = sprintf(buf, "%02d", d.tm_mon + 1); break;
        case 'd': n = sprintf(buf, "%02d", d.tm_mday); break;
        case 'H': n = sprintf(buf, "%02d", d.tm_hour); break;
        case 'I': n = sprintf(buf, "%02d", hour); break;
        case 'M': n = sprintf(buf, "%02d", d.tm_min); break;
        case 'S': n = sprintf(buf, "%02d", d.tm_sec); break;
        case 'f': n = sprintf(buf, "%06d", (int)((seconds - floor(seconds)) * 1e6)); break;
        case 'j': n = sprintf(buf, "%03d", d.tm_yday + 1); break;
        case 'A': n = sprintf(buf, "%s", days[d.tm_wday]); break;
        case 'a': n = sprintf(buf, "%.3s", days[d.tm_wday]); break;
        case 'B': n = sprintf(buf, "%s", months[d.tm_mon]); break;
        case 'b': n = sprintf(buf, "%.3s", months[d.tm_mon]); break;
        case 'p': n = sprintf(buf, "%s", d.tm_hour < 12 ? "AM" : "PM"); break;
        case 'z': n = sprintf(buf, "%c%02ld%02ld", away < 0 ? '-' : '+', size / 3600, size / 60 % 60); break;
        case '%': n = sprintf(buf, "%%"); break;
        default: jmk_panic(line, "the time format has an unknown code after `%`");
        }
        jmk_write(buf, (size_t)n);
    }
    return jmk_captured(from);
}
