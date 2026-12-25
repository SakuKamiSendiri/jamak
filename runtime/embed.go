// Package runtime menanam kode C yang ikut di setiap program Jamak.
package runtime

import _ "embed"

//go:embed c/jmk.h
var Header string

// Python hanya dipakai oleh modul Python.
//
//go:embed c/interop.h
var Python string

//go:embed c/thread.h
var Threads string

//go:embed c/thread.c
var thread string

//go:embed c/jmk.c
var core string

//go:embed c/gc.c
var gc string

//go:embed c/io.c
var io string

//go:embed c/json.c
var json string

//go:embed c/time.c
var time string

//go:embed c/matrix.c
var matrix string

// Sources adalah file yang di-compile sekali lalu disimpan di cache.
var Sources = map[string]string{"jmk.c": core, "gc.c": gc, "io.c": io, "matrix.c": matrix, "json.c": json, "time.c": time, "thread.c": thread}
