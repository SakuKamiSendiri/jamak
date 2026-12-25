// Package format menulis ulang kode Jamak dengan satu gaya yang sama.
package format

import (
	"errors"
	"sort"
	"strings"

	"jamak/internal/diag"
	"jamak/internal/lexer"
	"jamak/internal/parser"
)

// Source merapikan src. path hanya dipakai di pesan error. Pembagian baris tetap menurut
// penulisnya, yang berubah hanya spasi, baris kosong, dan jenis tanda kutip.
func Source(path, src string) (string, error) {
	text := strings.TrimPrefix(src, "\uFEFF")
	windows := strings.Contains(text, "\r\n")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	errs := &diag.List{}
	toks, notes := lexer.Scan(text, errs)
	parser.Parse(toks, errs)
	if errs.Any() {
		return "", errors.New(strings.TrimRight(errs.Format(path, text), "\n"))
	}
	f := &formatter{src: []rune(text)}
	out := f.format(toks, notes)
	if !same(toks, notes, out) { // lebih baik menolak daripada mengubah arti kode
		return "", errors.New(path + ": error: this file could not be formatted safely, it was not changed\nhelp: this is a bug in jmk fmt")
	}
	if windows {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return out, nil
}

// same memeriksa bahwa hasilnya terdiri dari token dan komentar yang sama.
func same(toks, notes []lexer.Token, out string) bool {
	errs := &diag.List{}
	again, notes2 := lexer.Scan(out, errs)
	if errs.Any() || len(again) != len(toks) || len(notes) != len(notes2) {
		return false
	}
	for i := range toks {
		if !equal(toks[i], again[i]) {
			return false
		}
	}
	bare := func(s string) string { return strings.TrimSpace(strings.TrimLeft(s, "#")) }
	for i := range notes {
		if bare(notes[i].Text) != bare(notes2[i].Text) {
			return false
		}
	}
	return true
}

func equal(a, b lexer.Token) bool {
	if a.Kind != b.Kind || a.Text != b.Text || a.Triple != b.Triple || len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		x, y := a.Parts[i], b.Parts[i]
		if x.Text != y.Text || x.Spec != y.Spec || len(x.Toks) != len(y.Toks) {
			return false
		}
		for k := range x.Toks {
			if !equal(x.Toks[k], y.Toks[k]) {
				return false
			}
		}
	}
	return true
}

const comment = -1 // jenis token untuk komentar, hanya dipakai di sini

type item struct {
	lexer.Token
	level int  // tingkat indentasi blok
	first bool // token pertama sebuah pernyataan
	last  int  // baris terakhir token ini
}

type bracket struct {
	text   string
	indent int  // indentasi baris tempat kurung ini dibuka
	typed  bool // sudah ada `:` sejak koma terakhir, jadi `=` adalah nilai bawaan
	lambda int  // lambda yang belum bertemu titik duanya
}

type formatter struct {
	src []rune
	b   strings.Builder
}

// items menggabungkan token dan komentar menurut urutan di file.
func (f *formatter) items(toks, notes []lexer.Token) []item {
	var out []item
	level, first := 0, true
	for _, t := range toks {
		switch t.Kind {
		case lexer.Indent:
			level++
		case lexer.Dedent:
			level--
		case lexer.Newline:
			first = true
		case lexer.EOF:
		default:
			last := t.Pos.Line
			for _, c := range f.src[t.From:t.To] {
				if c == '\n' {
					last++
				}
			}
			out = append(out, item{t, level, first, last})
			first = false
		}
	}
	for _, n := range notes {
		n.Kind = comment
		out = append(out, item{Token: n, last: n.Pos.Line})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].From < out[j].From })
	return out
}

// placeComments menentukan tingkat indentasi komentar yang berdiri sendiri.
func placeComments(items []item) {
	columns := []int{1} // kolom asli setiap tingkat, menurut pernyataan terakhir
	for i := range items {
		t := &items[i]
		if t.Kind != comment {
			if t.first {
				columns = append(columns[:min(t.level, len(columns))], t.Pos.Col)
			}
			continue
		}
		next, column := 0, 1 // pernyataan sesudahnya, atau akhir file
		for _, x := range items[i+1:] {
			if x.first {
				next, column = x.level, x.Pos.Col
				break
			}
		}
		t.level = next
		if t.Pos.Col > column { // masih milik blok sebelumnya
			for k, c := range columns {
				if c <= t.Pos.Col && k > next {
					t.level = k
				}
			}
		}
	}
}

func (f *formatter) format(toks, notes []lexer.Token) string {
	items := f.items(toks, notes)
	placeComments(items)
	blank := f.blankLines(items)
	var stack []bracket
	indent, base := 0, 0
	for i, t := range items {
		newLine := i == 0 || t.Pos.Line > items[i-1].last
		if newLine {
			if i > 0 {
				f.b.WriteString("\n")
			}
			if blank[i] {
				f.b.WriteString("\n")
			}
			switch {
			case len(stack) == 0:
				base = t.level * 4
				indent = base
			case t.Kind == lexer.Symbol && isClose(t.Text):
				indent = stack[len(stack)-1].indent
			default:
				indent = stack[len(stack)-1].indent + 4
			}
			f.b.WriteString(strings.Repeat(" ", indent))
		} else if t.Kind == comment {
			f.b.WriteString("  ")
		} else if space(items, i, stack) {
			f.b.WriteByte(' ')
		}
		f.b.WriteString(f.text(t))
		stack = track(stack, t, indent)
	}
	if f.b.Len() > 0 {
		f.b.WriteString("\n")
	}
	return f.b.String()
}

func isOpen(s string) bool  { return s == "(" || s == "[" || s == "{" }
func isClose(s string) bool { return s == ")" || s == "]" || s == "}" }

// track mencatat kurung yang sedang terbuka.
func track(stack []bracket, t item, indent int) []bracket {
	if t.Kind == lexer.Symbol && isOpen(t.Text) {
		return append(stack, bracket{text: t.Text, indent: indent})
	}
	if len(stack) == 0 {
		return stack
	}
	top := &stack[len(stack)-1]
	switch {
	case t.Kind == lexer.Symbol && isClose(t.Text):
		return stack[:len(stack)-1]
	case t.Kind == lexer.Keyword && t.Text == "lambda":
		top.lambda++
	case t.Kind == lexer.Symbol && t.Text == ":":
		if top.lambda > 0 {
			top.lambda--
		} else {
			top.typed = true
		}
	case t.Kind == lexer.Symbol && t.Text == ",":
		top.typed = false
	}
	return stack
}

// blankLines menentukan token mana yang didahului satu baris kosong.
func (f *formatter) blankLines(items []item) []bool {
	out := make([]bool, len(items))
	big := false   // pernyataan sebelumnya func atau struct yang lebih dari satu baris
	bigLevel := 0  // tingkat indentasinya
	attached := -1 // awal komentar yang menempel di atas pernyataan
	previous := -1 // token pertama pernyataan sebelumnya
	depth := 0     // kurung yang terbuka
	for i, t := range items {
		if i > 0 && t.Pos.Line > items[i-1].last {
			before := items[i-1]
			out[i] = t.Pos.Line > before.last+1
			// Tidak ada baris kosong di awal blok atau tepat di dalam kurung.
			if before.Kind == lexer.Symbol && isOpen(before.Text) || depth > 0 && t.Kind == lexer.Symbol && isClose(t.Text) {
				out[i] = false
			}
			if depth == 0 && previous >= 0 && opens(items, i) {
				out[i] = false
			}
		}
		if t.Kind == lexer.Symbol && isOpen(t.Text) {
			depth++
		} else if t.Kind == lexer.Symbol && isClose(t.Text) {
			depth--
		}
		if t.Kind == comment {
			if depth == 0 && (i == 0 || t.Pos.Line > items[i-1].last) && attached < 0 {
				attached = i
			}
			if out[i] && attached >= 0 && attached != i {
				attached = i // hanya komentar tepat di atasnya yang ikut
			}
			continue
		}
		if !t.first {
			attached = -1
			continue
		}
		start := i
		if attached >= 0 && items[attached].level != t.level {
			attached = -1 // komentar milik blok sebelumnya
		}
		if attached >= 0 && !out[i] {
			start = attached
		}
		attached = -1
		def := t.Kind == lexer.Keyword && (t.Text == "func" || t.Text == "struct")
		long := def && multiline(items, i)
		if previous >= 0 && start > 0 && !opens(items, start) {
			if long || def && !isDef(items[previous]) || big && t.level <= bigLevel {
				out[start] = true
			}
		}
		if t.level <= bigLevel {
			big = false
		}
		if long && (!big || t.level <= bigLevel) {
			big, bigLevel = true, t.level
		}
		previous = i
	}
	return out
}

func isDef(t item) bool {
	return t.Kind == lexer.Keyword && (t.Text == "func" || t.Text == "struct")
}

// opens menyatakan apakah items[i] adalah baris pertama di dalam sebuah blok.
func opens(items []item, i int) bool {
	k := i - 1
	for k >= 0 && items[k].Kind == comment {
		if k == 0 || items[k].Pos.Line > items[k-1].last {
			return false // sudah ada komentar lain di atasnya
		}
		k--
	}
	return k >= 0 && items[k].Kind == lexer.Symbol && items[k].Text == ":" && items[i].level > levelOf(items, k)
}

// levelOf adalah tingkat indentasi pernyataan yang memuat items[k].
func levelOf(items []item, k int) int {
	for k > 0 && !items[k].first {
		k--
	}
	return items[k].level
}

// multiline menyatakan apakah pernyataan di items[i] memiliki blok di baris berikutnya.
func multiline(items []item, i int) bool {
	for _, x := range items[i+1:] {
		if x.first {
			return x.level > items[i].level
		}
	}
	return false
}

// space menyatakan apakah ada spasi di antara items[i-1] dan items[i] yang berada di satu baris.
func space(items []item, i int, stack []bracket) bool {
	a, b := items[i-1], items[i]
	top := bracket{}
	if len(stack) > 0 {
		top = stack[len(stack)-1]
	}
	if a.Kind == lexer.Symbol {
		switch a.Text {
		case "(", "[", "{", ".":
			return false
		case ":":
			if top.text == "[" && !lambdaColon(items, i-1) {
				return false // x[1:3]
			}
		case "=":
			if top.text == "(" && !top.typed {
				return false // f(a=1)
			}
		case "-", "+", "~":
			if a.Text == "~" || unary(items, i-1) {
				return false
			}
		}
	}
	if b.Kind != lexer.Symbol {
		return true
	}
	switch b.Text {
	case ".":
		return a.Kind == lexer.Int || a.Kind == lexer.Float || a.Kind == lexer.Imag // 1 .x bukan bilangan 1.x
	case ")", "]", "}", ",", "?":
		return false
	case ":":
		return false
	case "=":
		return !(top.text == "(" && !top.typed)
	case "(", "[":
		return !(a.Kind == lexer.Ident || a.Kind == lexer.String || a.Kind == lexer.FString ||
			a.Kind == lexer.Symbol && (isClose(a.Text) || a.Text == "?") || a.Kind == lexer.Keyword && a.Text == "func")
	}
	return true
}

// lambdaColon menyatakan apakah titik dua di items[k] milik lambda.
func lambdaColon(items []item, k int) bool {
	depth, waiting := 0, 0
	for i := k - 1; i >= 0; i-- {
		t := items[i]
		if t.Kind == lexer.Symbol && isClose(t.Text) {
			depth++
		} else if t.Kind == lexer.Symbol && isOpen(t.Text) {
			if depth == 0 {
				return false
			}
			depth--
		} else if depth == 0 && t.Kind == lexer.Symbol && t.Text == ":" {
			waiting++
		} else if depth == 0 && t.Kind == lexer.Keyword && t.Text == "lambda" {
			if waiting == 0 {
				return true
			}
			waiting--
		}
	}
	return false
}

// unary menyatakan apakah + atau - di items[k] menempel pada satu nilai saja.
func unary(items []item, k int) bool {
	if k == 0 || items[k].first {
		return true
	}
	a := items[k-1]
	for a.Kind == comment && k > 1 {
		k--
		a = items[k-1]
	}
	switch a.Kind {
	case lexer.Symbol:
		return !isClose(a.Text) && a.Text != "?"
	case lexer.Keyword:
		return a.Text != "True" && a.Text != "False" && a.Text != "None"
	}
	return false
}

// text adalah tulisan satu token.
func (f *formatter) text(t item) string {
	raw := string(f.src[t.From:t.To])
	switch {
	case t.Kind == comment:
		raw = strings.TrimRight(raw, " \t\r")
		if len(raw) > 1 && !strings.ContainsRune(" #!\t", rune(raw[1])) {
			raw = "# " + raw[1:]
		}
	case t.Kind == lexer.String && !t.Triple && raw[0] == '\'' && !strings.ContainsAny(raw, "\"\\"):
		raw = "\"" + raw[1:len(raw)-1] + "\""
	}
	return raw
}
