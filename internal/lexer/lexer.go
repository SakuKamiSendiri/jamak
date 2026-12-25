// Package lexer mengubah teks menjadi token, termasuk INDENT dan DEDENT.
package lexer

import (
	"strings"
	"unicode"

	"jamak/internal/diag"
)

type Kind int

const (
	EOF Kind = iota
	Newline
	Indent
	Dedent
	Ident
	Keyword
	String
	Int
	Float
	Imag // 4j
	Symbol
	FString // f"...", isinya di Parts
)

// Part adalah potongan f-string: teks biasa, atau ekspresi di dalam {}.
type Part struct {
	Text    string
	Toks    []Token // nil untuk teks biasa. Selalu diakhiri `}` dan EOF
	Spec    string  // teks setelah `:`
	SpecPos diag.Pos
}

type Token struct {
	Kind Kind
	Text string // untuk String: isi setelah escape diproses
	Pos  diag.Pos
	Len  int
	// Parts hanya untuk FString.
	Parts []Part
	// From dan To adalah letaknya di teks asli, dalam karakter.
	From, To int
	// Triple: ditulis dengan tiga tanda kutip.
	Triple bool
}

func (t Token) Describe() string {
	switch t.Kind {
	case EOF:
		return "end of file"
	case Newline:
		return "end of line"
	case Indent:
		return "extra indentation"
	case Dedent:
		return "end of block"
	case String, FString:
		return "text"
	case Keyword:
		return "keyword `" + t.Text + "`"
	}
	return "`" + t.Text + "`"
}

var keywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields("func def struct if elif else for in while break continue return assert match case import and or not lambda True False None") {
		keywords[k] = true
	}
}

type lexer struct {
	src       []rune
	i         int
	line, col int
	nested    int // f-string di dalam f-string
	comments  []Token
	depth     int // kedalaman kurung; baris baru diabaikan di dalam kurung
	stack     []int
	out       []Token
	errs      *diag.List
}

// Lex selalu mengembalikan token yang diakhiri EOF, walaupun ada error.
func Lex(src string, errs *diag.List) []Token {
	toks, _ := Scan(src, errs)
	return toks
}

// Scan sama dengan Lex, tetapi juga mengembalikan semua komentar.
func Scan(src string, errs *diag.List) (toks, comments []Token) {
	l := &lexer{src: []rune(src), line: 1, col: 1, stack: []int{0}, errs: errs}
	start := true
	for {
		if start && l.depth == 0 {
			l.indentation()
		}
		start = false
		c := l.peek()
		switch {
		case c == -1:
			if n := len(l.out); n > 0 && l.out[n-1].Kind != Newline && l.out[n-1].Kind != Dedent {
				l.emit(Newline, "", l.pos(), 1)
			}
			for len(l.stack) > 1 {
				l.stack = l.stack[:len(l.stack)-1]
				l.emit(Dedent, "", l.pos(), 1)
			}
			l.emit(EOF, "", l.pos(), 1)
			return l.out, l.comments
		case c == '\n':
			if l.depth == 0 {
				l.emit(Newline, "", l.pos(), 1)
			}
			l.next()
			start = true
		case c == ' ' || c == '\t' || c == '\r':
			l.next()
		case c == '#':
			l.comment()
		default:
			l.token(c)
		}
	}
}

// token membaca satu token yang bukan akhir baris.
func (l *lexer) token(c rune) {
	from, count := l.i, len(l.out)
	defer func() {
		if len(l.out) > count {
			l.out[count].From, l.out[count].To = from, l.i
		}
	}()
	switch {
	case c == '"' || c == '\'':
		l.str()
	case c == 'f' && (l.at(1) == '"' || l.at(1) == '\''):
		l.fstr()
	case c == '_' || unicode.IsLetter(c):
		p, from := l.pos(), l.i
		for c := l.peek(); c == '_' || c != -1 && (unicode.IsLetter(c) || unicode.IsDigit(c)); c = l.peek() {
			l.next()
		}
		word := string(l.src[from:l.i])
		kind := Ident
		if keywords[word] {
			kind = Keyword
		}
		for _, r := range word {
			if r > 127 {
				l.errs.Add(p, l.i-from, "use the letters a-z, digits and `_`", "name `%s` has a character that is not allowed", word)
				break
			}
		}
		l.emit(kind, word, p, l.i-from)
	case c >= '0' && c <= '9':
		l.number()
	default:
		if l.symbol() {
			return
		}
		help := ""
		switch c {
		case '&':
			help = "write `and`"
		case '|':
			help = "write `or`"
		case '!':
			help = "write `not`"
		case ';':
			help = "put each statement on its own line"
		}
		l.errs.Add(l.pos(), 1, help, "unexpected character `%c`", c)
		l.next()
	}
}

// Simbol yang lebih panjang harus lebih dulu.
var symbols = []string{"//=", "**=", "->", "==", "!=", "<=", ">=", "+=", "-=", "*=", "/=", "%=", "//", "**",
	"(", ")", "[", "]", "{", "}", ".", "?", ":", ",", "=", "<", ">", "+", "-", "*", "/", "%", "@", "&", "|", "^", "~"}

func (l *lexer) symbol() bool {
	rest := string(l.src[l.i:min(l.i+3, len(l.src))])
	for _, s := range symbols {
		if !strings.HasPrefix(rest, s) {
			continue
		}
		if s == "&" && rest[1:min(2, len(rest))] == "&" || s == "|" && rest[1:min(2, len(rest))] == "|" {
			return false // && dan || dari bahasa lain
		}
		if s == "(" || s == "[" || s == "{" {
			l.depth++
		} else if (s == ")" || s == "]" || s == "}") && l.depth > 0 {
			l.depth--
		}
		l.emit(Symbol, s, l.pos(), len(s))
		for range s {
			l.next()
		}
		return true
	}
	return false
}

func isDigit(c rune) bool { return c >= '0' && c <= '9' }

func (l *lexer) at(n int) rune {
	if l.i+n < len(l.src) {
		return l.src[l.i+n]
	}
	return -1
}

// number membaca 12, 1_000, 1.5, dan 2e-3.
func (l *lexer) number() {
	p, from, kind := l.pos(), l.i, Int
	digits := func() {
		for isDigit(l.peek()) || l.peek() == '_' && isDigit(l.at(1)) {
			l.next()
		}
	}
	digits()
	if l.peek() == '.' && isDigit(l.at(1)) {
		kind = Float
		l.next()
		digits()
	}
	if e := l.peek(); e == 'e' || e == 'E' {
		if isDigit(l.at(1)) || (l.at(1) == '+' || l.at(1) == '-') && isDigit(l.at(2)) {
			kind = Float
			l.next()
			l.next()
			digits()
		}
	}
	if after := l.at(1); l.peek() == 'j' && after != '_' && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
		l.next()
		l.emit(Imag, strings.ReplaceAll(string(l.src[from:l.i-1]), "_", ""), p, l.i-from)
		return
	}
	bad := false
	for c := l.peek(); c == '_' || c == '.' || c != -1 && (unicode.IsLetter(c) || unicode.IsDigit(c)); c = l.peek() {
		bad = true
		l.next()
	}
	text := string(l.src[from:l.i])
	if bad {
		l.errs.Add(p, l.i-from, "", "`%s` is not a valid number", text)
		kind, text = Int, "0"
	}
	text = strings.ReplaceAll(text, "_", "")
	if kind == Int && len(text) > 1 && text[0] == '0' {
		l.errs.Add(p, l.i-from, "remove the zeros in front", "a number cannot start with 0")
		text = "0"
	}
	l.emit(kind, text, p, l.i-from)
}

func (l *lexer) pos() diag.Pos { return diag.Pos{Line: l.line, Col: l.col} }

func (l *lexer) peek() rune {
	if l.i < len(l.src) {
		return l.src[l.i]
	}
	return -1
}

func (l *lexer) next() rune {
	c := l.src[l.i]
	l.i++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *lexer) emit(k Kind, text string, p diag.Pos, n int) {
	l.out = append(l.out, Token{Kind: k, Text: text, Pos: p, Len: n})
}

func (l *lexer) comment() {
	p, from := l.pos(), l.i
	for c := l.peek(); c != -1 && c != '\n'; c = l.peek() {
		l.next()
	}
	l.comments = append(l.comments, Token{Text: string(l.src[from:l.i]), Pos: p, From: from, To: l.i})
}

// indentation membaca awal baris. Baris kosong dan komentar dilewati.
func (l *lexer) indentation() {
	for {
		spaces, tab := 0, diag.Pos{}
		for c := l.peek(); c == ' ' || c == '\t' || c == '\r'; c = l.peek() {
			if c == '\t' && tab.Line == 0 {
				tab = l.pos()
			}
			if c == ' ' {
				spaces++
			}
			if c == '\t' {
				spaces += 4
			}
			l.next()
		}
		switch l.peek() {
		case '#':
			l.comment()
			continue
		case '\n':
			l.next()
			continue
		case -1:
			return
		}
		if tab.Line != 0 {
			l.errs.Add(tab, 1, "use 4 spaces instead", "tabs cannot be used for indentation")
		}
		top := l.stack[len(l.stack)-1]
		if spaces > top {
			l.stack = append(l.stack, spaces)
			l.emit(Indent, "", l.pos(), 1)
			return
		}
		for spaces < l.stack[len(l.stack)-1] {
			l.stack = l.stack[:len(l.stack)-1]
			l.emit(Dedent, "", l.pos(), 1)
		}
		if spaces != l.stack[len(l.stack)-1] {
			l.errs.Add(l.pos(), 1, "line it up with the start of an earlier block", "this indentation does not match any block")
		}
		return
	}
}

// quote adalah pembatas teks: satu atau tiga tanda kutip.
type quote struct {
	char   rune
	triple bool
}

func (l *lexer) openQuote() quote {
	q := quote{char: l.next()}
	if l.peek() == q.char && l.at(1) == q.char {
		l.next()
		l.next()
		q.triple = true
	}
	return q
}

// ends menyatakan apakah teks berakhir di sini.
func (l *lexer) ends(q quote) bool {
	return l.peek() == q.char && (!q.triple || l.at(1) == q.char && l.at(2) == q.char)
}

func (l *lexer) closeQuote(q quote) {
	l.next()
	if q.triple {
		l.next()
		l.next()
	}
}

// broken menyatakan apakah teks terputus di sini.
func (l *lexer) broken(q quote) bool {
	c := l.peek()
	return c == -1 || c == '\n' && !q.triple
}

func (l *lexer) unclosed(p diag.Pos, from int, q quote) {
	help := "add the closing quote"
	if q.triple {
		help = "add three closing quotes"
	}
	l.errs.Add(p, l.width(from), help, "text is missing its closing quote")
	l.depth = 0 // kurung penutup kemungkinan ikut tertelan
}

// width adalah panjang token sejak from, paling jauh sampai akhir baris pertamanya.
func (l *lexer) width(from int) int {
	for i := from; i < l.i; i++ {
		if l.src[i] == '\n' {
			return i - from
		}
	}
	return l.i - from
}

// char menambahkan satu karakter biasa. Akhir baris selalu menjadi \n.
func (l *lexer) char(b *strings.Builder) {
	if c := l.next(); c != '\r' || l.peek() != '\n' {
		b.WriteRune(c)
	}
}

func (l *lexer) str() {
	p, from := l.pos(), l.i
	q := l.openQuote()
	var b strings.Builder
	for {
		if l.broken(q) {
			l.unclosed(p, from, q)
			break
		}
		if l.ends(q) {
			l.closeQuote(q)
			break
		}
		if at := l.pos(); l.peek() == '\\' {
			l.next()
			l.escape(&b, at)
			continue
		}
		l.char(&b)
	}
	l.out = append(l.out, Token{Kind: String, Text: b.String(), Pos: p, Len: l.width(from), Triple: q.triple})
}

// escape membaca satu escape. Garis miringnya sudah dilewati.
func (l *lexer) escape(b *strings.Builder, at diag.Pos) {
	e := l.peek()
	if e == -1 || e == '\n' {
		return
	}
	l.next()
	switch e {
	case 'n':
		b.WriteByte('\n')
	case 't':
		b.WriteByte('\t')
	case 'r':
		b.WriteByte('\r')
	case '0':
		b.WriteByte(0)
	case '\\', '"', '\'':
		b.WriteRune(e)
	default:
		l.errs.Add(at, 2, "write `\\\\` for a backslash", "unknown escape `\\%c`", e)
	}
}

// fstr membaca f"teks {nilai} {angka:.2f}".
func (l *lexer) fstr() {
	p, from := l.pos(), l.i
	l.next()
	q := l.openQuote()
	var b strings.Builder
	var parts []Part
	values := 0
	for {
		c, at := l.peek(), l.pos()
		if l.broken(q) {
			l.unclosed(p, from, q)
			break
		}
		if l.ends(q) {
			l.closeQuote(q)
			break
		}
		if c != '\\' && c != '{' && c != '}' {
			l.char(&b)
			continue
		}
		l.next()
		switch {
		case c == '\\':
			l.escape(&b, at)
		case (c == '{' || c == '}') && l.peek() == c:
			l.next()
			b.WriteRune(c)
		case c == '}':
			l.errs.Add(at, 1, "write `}}` for a `}` in the text", "this `}` has no matching `{`")
		case c == '{':
			if b.Len() > 0 {
				parts = append(parts, Part{Text: b.String()})
				b.Reset()
			}
			values++
			part, ok := l.value(at, q)
			if !ok {
				l.skipText(q)
				parts = nil
				l.emit(String, "", p, l.width(from))
				return
			}
			parts = append(parts, part)
		}
	}
	if b.Len() > 0 {
		parts = append(parts, Part{Text: b.String()})
	}
	if values == 0 && !l.errs.Any() {
		l.errs.Add(p, l.width(from), "remove the `f`, or write a value like `{name}`", "this text has no `{}`")
	}
	l.out = append(l.out, Token{Kind: FString, Pos: p, Len: l.width(from), Parts: parts, Triple: q.triple})
}

// skipText melewati sisa teks yang salah, supaya satu kesalahan tidak menimbulkan banyak pesan.
func (l *lexer) skipText(q quote) {
	for !l.broken(q) {
		if l.ends(q) {
			l.closeQuote(q)
			return
		}
		l.next()
	}
}

// maxNested membatasi f-string di dalam f-string.
const maxNested = 20

// value membaca isi {} setelah kurung bukanya.
func (l *lexer) value(open diag.Pos, q quote) (Part, bool) {
	out, depth := l.out, l.depth
	l.out, l.depth = nil, 1
	l.nested++
	defer func() { l.out, l.depth = out, depth; l.nested-- }()
	missing := func() (Part, bool) {
		l.errs.Add(open, 1, "add the closing `}`", "this `{` is not closed")
		return Part{}, false
	}
	if l.nested > maxNested {
		l.errs.Add(open, 1, "put the inner text in a variable first", "text is nested too deeply")
		return Part{}, false
	}
	part := Part{}
	for {
		c, at := l.peek(), l.pos()
		if c == ' ' || c == '\t' || c == '\r' {
			l.next()
			continue
		}
		if c == -1 || c == '\n' || c == '#' {
			return missing()
		}
		if l.ends(q) && l.depth <= 1 && len(l.out) > 0 && endsValue(l.out[len(l.out)-1]) {
			return missing()
		}
		if l.depth <= 1 && c == '!' && l.at(1) != '=' {
			l.errs.Add(at, 1, "", "`!` cannot be used inside `{}`")
			return part, false
		}
		if l.depth <= 1 && (c == '}' || c == ':') {
			l.next()
			if len(l.out) == 0 {
				l.errs.Add(open, 1, "write a value like `{name}`, or `{{` for a `{` in the text", "there is no value inside `{}`")
				return part, false
			}
			part.SpecPos = l.pos()
			if c == ':' {
				var spec strings.Builder
				for c = l.peek(); c != '}'; c = l.peek() {
					if c == -1 || c == '\n' || l.ends(q) {
						return missing()
					}
					if c == '{' {
						l.errs.Add(l.pos(), 1, "write the number itself, like `{x:.2f}`", "a format cannot contain `{`")
						return part, false
					}
					spec.WriteRune(l.next())
				}
				l.next()
				if part.Spec = spec.String(); part.Spec == "" {
					l.errs.Add(at, 1, "remove the `:`, or write a format like `:.2f`", "the format is empty")
					return part, false
				}
			}
			l.emit(Symbol, "}", at, 1)
			l.emit(EOF, "", at, 1)
			part.Toks = l.out
			return part, true
		}
		l.token(c)
	}
}

// endsValue menyatakan apakah token ini bisa menjadi akhir sebuah nilai.
func endsValue(t Token) bool {
	switch t.Kind {
	case Ident, String, FString, Int, Float, Imag:
		return true
	}
	return t.Kind == Symbol && (t.Text == ")" || t.Text == "]" || t.Text == "}" || t.Text == "?")
}
