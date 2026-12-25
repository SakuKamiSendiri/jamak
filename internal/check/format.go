package check

import (
	"strings"

	"jamak/internal/ast"
)

const (
	maxWidth     = 1000
	maxPrecision = 100
)

// parseFormat membaca format seperti >8, 05d, dan ,.2f. Mengembalikan nil jika bentuknya salah.
// Urutannya sama dengan Python: [[isi]arah][tanda][0][lebar][pemisah][.digit][jenis].
func parseFormat(text string) *ast.Format {
	s := []rune(text)
	f := &ast.Format{Fill: ' ', Precision: -1}
	align := func(i int) bool { return i < len(s) && strings.ContainsRune("<>^=", s[i]) }
	chosen := align(1)
	if chosen {
		f.Fill, f.Align = s[0], byte(s[1])
		s = s[2:]
	} else if align(0) {
		f.Align = byte(s[0])
		s = s[1:]
	}
	take := func(set string) byte {
		if len(s) == 0 || !strings.ContainsRune(set, s[0]) {
			return 0
		}
		c := byte(s[0])
		s = s[1:]
		return c
	}
	number := func(limit int) (int, bool) {
		n, digits := 0, 0
		for ; len(s) > 0 && s[0] >= '0' && s[0] <= '9'; s = s[1:] {
			if n = n*10 + int(s[0]-'0'); n > limit {
				return 0, false
			}
			digits++
		}
		return n, digits > 0
	}
	f.Sign = take("+- ")
	if f.Sign == '-' {
		f.Sign = 0 // sudah bawaan
	}
	if take("0") != 0 {
		if !chosen {
			f.Fill = '0'
		}
		if f.Align == 0 {
			f.Align = '='
		}
	}
	if len(s) > 0 && s[0] >= '0' && s[0] <= '9' {
		ok := false
		if f.Width, ok = number(maxWidth); !ok {
			return nil
		}
	}
	f.Group = take(",_")
	if take(".") != 0 {
		ok := false
		if f.Precision, ok = number(maxPrecision); !ok {
			return nil
		}
	}
	f.Type = take("dfegxXbos%")
	if len(s) > 0 {
		return nil
	}
	return f
}

// text memeriksa f-string.
func (c *checker) text(e *ast.FString) {
	for i := range e.Parts {
		p := &e.Parts[i]
		if p.X == nil {
			continue
		}
		t := c.shown(p.X)
		if p.Spec == "" || t == ast.Invalid || t == ast.Py { // Python memeriksa format untuk objeknya sendiri
			continue
		}
		bad := func(help, format string, args ...any) {
			c.errs.Add(p.SpecPos, len([]rune(p.Spec)), help, format, args...)
		}
		f := parseFormat(p.Spec)
		if f == nil {
			bad("examples: `{x:.2f}`, `{x:,}`, `{x:>8}`, `{x:05d}`", "`%s` is not a valid format", p.Spec)
			continue
		}
		number := t.IsInt() || t.IsFloat()
		real := f.Type != 0 && strings.IndexByte("feg%", f.Type) >= 0
		switch {
		case !number && t != ast.Str && t != ast.Rune && t != ast.Bool:
			if isWrap(t) {
				c.unhandled(p.X, t)
			} else {
				bad("remove the format", "`%s` cannot have a format", t)
			}
		case number && f.Type == 's' || !number && f.Type != 0 && f.Type != 's':
			bad("", "the format `%c` cannot be used with `%s`", f.Type, t)
		case t.IsFloat() && f.Type != 0 && !real:
			bad("use `f`, or convert it with `int(...)`", "the format `%c` needs `int`, but this is `%s`", f.Type, t)
		case !number && (f.Sign != 0 || f.Group != 0 || f.Align == '='):
			bad("", "this format needs a number, but this is `%s`", t)
		case number && f.Precision >= 0 && !real:
			bad("write it like `.2f`", "the number of digits needs the format `f`, `e`, `g` or `%%`")
		case f.Group != 0 && f.Type != 0 && f.Type != 'd' && f.Type != 'f' && f.Type != '%':
			bad("", "`%c` cannot be used with the format `%c`", f.Group, f.Type)
		case f.Group != 0 && f.Fill == '0' && f.Align == '=':
			bad("remove the `0`", "zeros in front cannot be combined with `%c`", f.Group)
		default:
			p.Format = f
		}
	}
}

// shown memeriksa nilai yang akan ditampilkan sebagai teks. `None` boleh, `Error` tidak.
func (c *checker) shown(a ast.Expr) *ast.Type {
	t := c.value(a)
	switch {
	case t.Kind == ast.KResult:
		c.unhandled(a, t)
	case t.Kind == ast.KIter:
		c.at(a, "write it like `for x in ...:`", "this can only be used in `for`")
	case t == ast.NoneValue:
		c.at(a, "", "`None` cannot be used here")
	default:
		return t
	}
	return ast.Invalid
}
