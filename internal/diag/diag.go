// Package diag menyimpan posisi kode dan memformat pesan error.
package diag

import (
	"fmt"
	"sort"
	"strings"
)

// Pos adalah posisi di file. Line dan Col dimulai dari 1, Col dihitung per karakter.
type Pos struct{ Line, Col int }

type Error struct {
	Pos  Pos
	Len  int // panjang bagian yang ditandai, dalam karakter
	Msg  string
	Help string
}

const maxShown = 20

// List mengumpulkan error supaya beberapa bisa dilaporkan sekaligus.
type List struct{ Errors []Error }

func (l *List) Add(pos Pos, length int, help, format string, args ...any) {
	l.Errors = append(l.Errors, Error{pos, length, fmt.Sprintf(format, args...), help})
}

func (l *List) Any() bool { return len(l.Errors) > 0 }

// Shown memilih error yang ditampilkan, menurut urutan baris.
func (l *List) Shown() []Error {
	sort.SliceStable(l.Errors, func(i, j int) bool {
		a, b := l.Errors[i].Pos, l.Errors[j].Pos
		return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col
	})
	var out []Error
	for _, e := range l.Errors {
		// Error kedua di baris yang sama biasanya hanya akibat dari yang pertama.
		if len(out) == 0 || e.Pos.Line != out[len(out)-1].Pos.Line {
			out = append(out, e)
		}
	}
	return out
}

func (l *List) Format(path, src string) string {
	lines := strings.Split(src, "\n")
	var b strings.Builder
	for i, e := range l.Shown() {
		if i == maxShown {
			b.WriteString("\ntoo many errors, fix these first\n")
			break
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s:%d:%d: error: %s\n", path, e.Pos.Line, e.Pos.Col, e.Msg)
		if e.Pos.Line <= len(lines) {
			text := []rune(strings.TrimRight(lines[e.Pos.Line-1], "\r"))
			if strings.TrimSpace(string(text)) != "" {
				b.WriteString("    " + string(text) + "\n    ")
				for k := 0; k < e.Pos.Col-1; k++ {
					if k < len(text) && text[k] == '\t' {
						b.WriteByte('\t')
					} else {
						b.WriteByte(' ')
					}
				}
				b.WriteString(strings.Repeat("^", max(1, e.Len)) + "\n")
			}
		}
		if e.Help != "" {
			b.WriteString("help: " + e.Help + "\n")
		}
	}
	return b.String()
}
