// Package ast berisi bentuk pohon sintaks.
package ast

import "jamak/internal/diag"

type Kind int

const (
	KInvalid Kind = iota
	KNone
	KInt
	KFloat
	KBool
	KStr
	KSized // int8, uint16, dan seterusnya
	KFloat32
	KRune
	KComplex
	KError
	KNoneValue // nilai None sebelum tipenya diketahui
	KOption    // Elem or None
	KResult    // Elem or Error
	KMap       // map[Key, Elem]
	KSet       // set[Elem]
	KMatrix
	KPy   // objek Python, tipenya baru diketahui saat program berjalan
	KIter // hasil file.lines() dan csv.rows(), hanya untuk `for`
	KList
	KStruct // juga tuple, lihat Struct.Tuple
	KFunc   // nilai berupa fungsi
)

// Type dibuat sekali untuk setiap tipe, sehingga cukup dibandingkan dengan ==.
type Type struct {
	Kind   Kind
	Name   string  // seperti ditulis pengguna, misalnya list[int]
	Elem   *Type   // untuk list, Option, dan Result
	Key    *Type   // untuk map
	Struct *Struct // untuk struct
	Bits   int     // untuk KSized
	Signed bool    // untuk KSized
	Params []*Type // untuk KFunc. Hasilnya di Elem
	Tag    string  // untuk KFunc, nama di C
}

func (t *Type) String() string { return t.Name }

// IsTuple berlaku untuk (int, str).
func (t *Type) IsTuple() bool { return t.Kind == KStruct && t.Struct.Tuple }

var (
	Invalid   = &Type{Kind: KInvalid, Name: "invalid"} // sudah ada error, jangan laporkan lagi
	None      = &Type{Kind: KNone, Name: "None"}
	Int       = &Type{Kind: KInt, Name: "int"}
	Float     = &Type{Kind: KFloat, Name: "float"}
	Bool      = &Type{Kind: KBool, Name: "bool"}
	Str       = &Type{Kind: KStr, Name: "str"}
	Float32   = &Type{Kind: KFloat32, Name: "float32"}
	Rune      = &Type{Kind: KRune, Name: "rune"}
	Complex   = &Type{Kind: KComplex, Name: "complex"}
	Error     = &Type{Kind: KError, Name: "Error"}
	Py        = &Type{Kind: KPy, Name: "python.Object"}
	Matrix    = &Type{Kind: KMatrix, Name: "matrix.Matrix"}
	NoneValue = &Type{Kind: KNoneValue, Name: "None"}
	Uint64    = sized("uint64", 64, false)
	Sized     = []*Type{sized("int8", 8, true), sized("int16", 16, true), sized("int32", 32, true),
		sized("uint8", 8, false), sized("uint16", 16, false), sized("uint32", 32, false), Uint64}
)

func sized(name string, bits int, signed bool) *Type {
	return &Type{Kind: KSized, Name: name, Bits: bits, Signed: signed}
}

// IsInt berlaku untuk int dan semua bilangan bulat berukuran khusus.
func (t *Type) IsInt() bool { return t.Kind == KInt || t.Kind == KSized }

func (t *Type) IsFloat() bool { return t.Kind == KFloat || t.Kind == KFloat32 }

func (t *Type) IsNumber() bool { return t.IsInt() || t.IsFloat() || t.Kind == KComplex }

// Fits menyatakan apakah nilai cukup untuk tipe bilangan bulat ini.
func (t *Type) Fits(l *IntLit) bool {
	switch {
	case l.Huge:
		return t == Uint64
	case t == Int:
		return true
	case t.Signed:
		return l.Value >= -1<<(t.Bits-1) && l.Value < 1<<(t.Bits-1)
	}
	return l.Value >= 0 && (t.Bits == 64 || l.Value < 1<<t.Bits)
}

// Node dipakai bersama oleh semua ekspresi. Type diisi oleh pemeriksa tipe.
type Node struct {
	Pos  diag.Pos
	Len  int
	Type *Type
}

func (n *Node) Base() *Node { return n }

type Expr interface{ Base() *Node }

type (
	StringLit struct {
		Node
		Value string
	}
	// IntLit juga dipakai untuk rune. Huge berarti Value adalah uint64 di atas batas int.
	IntLit struct {
		Node
		Value int64
		Huge  bool
	}
	ImagLit struct {
		Node
		Value float64
	}
	FloatLit struct {
		Node
		Value float64
	}
	BoolLit struct {
		Node
		Value bool
	}
	Name struct {
		Node
		Name string
		Py   *PyImport // diisi pemeriksa tipe untuk nama dari import Python
		// Const diisi pemeriksa tipe untuk konstanta.
		Const *Const
	}
	// Slice adalah 1:3 di dalam []. Bagian yang tidak ditulis bernilai nil.
	Slice struct {
		Node
		From, To, Step Expr
	}
	// Tuple adalah (a, b), atau a, b, c di dalam [] milik objek Python.
	Tuple struct {
		Node
		Elems []Expr
	}
	// Lambda: lambda x: x + 1. Fn dan Captures diisi pemeriksa tipe.
	Lambda struct {
		Node
		Params   []*Name
		Body     Expr
		Fn       *Func
		Captures []*Name // variabel luar yang dipakai, disalin saat lambda dibuat
	}
	// Cond adalah A if Test else B.
	Cond struct {
		Node
		Test, A, B Expr
	}
	// Sort adalah items.sort(key=..., reverse=...) selain bentuk yang paling sederhana.
	Sort struct {
		Node
		List, Key, Reverse Expr // Key dan Reverse boleh nil
	}
	// FuncRef adalah fungsi Jamak yang dipakai sebagai nilai, atau diberikan ke Python.
	FuncRef struct {
		Node
		Fn *Func
	}
	// ToPy dan FromPy disisipkan pemeriksa tipe di batas antara Jamak dan Python.
	ToPy struct {
		Node
		X Expr
	}
	FromPy struct {
		Node
		X Expr
	}
	Call struct {
		Node
		Func   string
		Args   []Expr
		Names  []*Name // nama untuk f(nama=nilai), nil jika tanpa nama. Isinya nil untuk nilai tanpa nama
		Py     Expr    // diisi pemeriksa tipe jika yang dipanggil adalah objek Python
		Target *Func   // diisi pemeriksa tipe, nil untuk fungsi bawaan dan struct
		Fn     Expr    // diisi pemeriksa tipe jika yang dipanggil adalah nilai berupa fungsi
		Recv   Expr    // u dalam u.greet(), untuk fungsi milik struct
		// Order: untuk setiap parameter atau field, nomor nilainya di Args, atau -1 untuk nilai bawaan.
		Order []int
	}
	Method struct {
		Node
		X     Expr
		Name  string
		Args  []Expr
		Names []*Name
		Call  *Call // diisi pemeriksa tipe untuk modul.fungsi()
		Sort  *Sort // diisi pemeriksa tipe
		Std   *Std  // diisi pemeriksa tipe untuk fungsi modul standar
		Want  *Type // tipe yang diminta dari json.loads
	}
	Field struct {
		Node
		X    Expr
		Name string
		Std  *Std // diisi pemeriksa tipe untuk os.args
		// Const diisi pemeriksa tipe untuk modul.NAMA.
		Const *Const
	}
	// Index: J hanya untuk matrix, m[i, j].
	Index struct {
		Node
		X, I, J Expr
	}
	ListLit struct {
		Node
		Elems []Expr
	}
	// MapLit: {"a": 1}. Bentuk kosong {} juga dipakai untuk set.
	MapLit struct {
		Node
		Keys, Values []Expr
	}
	SetLit struct {
		Node
		Elems []Expr
	}
	// Comp adalah [nilai for x in data if syarat], juga untuk set dan map.
	// Bagian for dan if menjadi For dan If biasa, dengan Collect di bagian terdalam.
	Comp struct {
		Node
		Kind       Kind // KList, KSet, atau KMap
		Key, Value Expr // Key hanya untuk map
		Loop       *For
		Want       *Type  // tipe yang diminta, diisi pemeriksa tipe
		Code       string // diisi pembuat C
	}
	// FString adalah f"teks {nilai:.2f}".
	FString struct {
		Node
		Parts []TextPart
	}
	NoneLit struct{ Node }
	// Try adalah X?
	Try struct {
		Node
		X Expr
	}
	// Wrap mengubah nilai menjadi `T or None` atau `T or Error`. X bernilai nil untuk `None or Error`.
	Wrap struct {
		Node
		X Expr
	}
	// Current adalah nilai lama sasaran dalam x += y. Code diisi pembuat C.
	Current struct {
		Node
		Code string
	}
	// Unary: Op adalah "-" atau "not".
	Unary struct {
		Node
		Op string
		X  Expr
	}
	Binary struct {
		Node
		Op   string
		X, Y Expr
	}
	// ToFloat disisipkan pemeriksa tipe saat int dipakai sebagai float, atau angka sebagai complex.
	ToFloat struct {
		Node
		X Expr
	}
)

// TextPart adalah teks biasa jika X bernilai nil.
type TextPart struct {
	Text    string
	X       Expr
	Spec    string
	SpecPos diag.Pos
	Format  *Format // diisi pemeriksa tipe jika Spec tidak kosong dan X bukan objek Python
}

// Format adalah isi Spec, dengan arti yang sama seperti di Python.
type Format struct {
	Fill               rune
	Align, Sign, Group byte // 0 jika tidak ditulis
	Type               byte
	Width, Precision   int // Precision -1 jika tidak ditulis
}

// TypeName adalah tipe yang ditulis pengguna.
type TypeName struct {
	Name   string
	Module string      // untuk modul.Tipe
	Key    *TypeName   // untuk map[Key, Elem]
	Elem   *TypeName   // untuk list[...] dan "or"
	Items  []*TypeName // isi tuple, atau parameter fungsi
	Or     string      // "None" atau "Error" untuk Elem or ...
	Pos    diag.Pos
	Len    int
	Type   *Type
}

type Stmt interface{}

type (
	ExprStmt struct{ X Expr }
	// Assign: Op kosong untuk "=", atau "+" untuk "+=", dan seterusnya.
	// Target adalah Name, Field, atau Index.
	Assign struct {
		Target Expr
		Type   *TypeName // boleh nil
		Op     string
		Value  Expr
		New    bool // diisi pemeriksa tipe: variabel baru
	}
	// MultiAssign: a, b = 1, 2
	MultiAssign struct {
		Targets, Values []Expr
		New             []bool // diisi pemeriksa tipe
		// a, b = f(): Whole adalah f(), dan Items adalah bagian-bagiannya di dalam Values.
		Whole Expr
		Items []*Current
	}
	Match struct {
		Pos   diag.Pos
		X     Expr
		Cases []*Case
	}
	Case struct {
		Pos  diag.Pos
		Len  int
		Kind CaseKind
		Name *Name // variabel yang diisi, boleh nil
		// Value hanya untuk CaseValue.
		Value Expr
		Body  []Stmt
	}
	Branch struct {
		Cond Expr
		Body []Stmt
	}
	// If: Else bernilai nil jika tidak ada.
	If struct {
		Branches []Branch
		Else     []Stmt
	}
	While struct {
		Cond Expr
		Body []Stmt
	}
	// For: Range berisi satu sampai tiga nilai dari range(), atau List berisi list, map, set, atau KIter.
	For struct {
		Var   *Name
		Value *Name // variabel kedua dalam `for k, v in map`, boleh nil
		Pos   diag.Pos
		Range []Expr
		List  Expr
		Body  []Stmt
		// Diisi pemeriksa tipe untuk enumerate() dan zip().
		Index *Name
		Start Expr
		Zip   []Expr
	}
	Return struct {
		Pos   diag.Pos
		Value Expr // boleh nil
	}
	// Collect memasukkan satu nilai ke hasil Comp.
	Collect struct{ Comp *Comp }
	// Assert: assert Cond, Msg. Untuk perbandingan, X dan Y adalah kedua sisinya, sedangkan di
	// dalam Cond letaknya digantikan Left dan Right, supaya masing-masing hanya dihitung sekali.
	Assert struct {
		Pos         diag.Pos
		To          int // kolom akhir Cond, atau 0 jika lebih dari satu baris
		Cond, Msg   Expr
		X, Y        Expr
		Left, Right *Current
	}
	Break    struct{ Pos diag.Pos }
	Continue struct{ Pos diag.Pos }
)

type CaseKind int

const (
	CaseValue CaseKind = iota // case 1:
	CaseNone                  // case None:
	CaseOk                    // case Ok(x):
	CaseError                 // case Error(e):
	CaseName                  // case x: atau case _:
)

// Param adalah parameter fungsi atau field struct.
type Param struct {
	Name    *Name
	Type    *TypeName
	Default Expr // boleh nil
}

type Func struct {
	// Implicit: main yang dibuat dari kode di luar fungsi.
	Implicit bool
	Tests    []*Func // hanya untuk main buatan `jmk test`
	// Struct diisi untuk fungsi milik struct. Parameter pertamanya self.
	Struct *Struct
	// Mutates: fungsi ini mengubah self, jadi menerima alamatnya.
	Mutates bool
	// Snap: memanggil fungsi yang mengubah struct, jadi nilai lama perlu disalin saat dibaca.
	Snap   bool
	Lambda *Lambda // diisi untuk lambda
	Name   string
	Tag    string // nama di C
	Pos    diag.Pos
	Params []Param
	Result *TypeName // nil jika tidak mengembalikan nilai
	Body   []Stmt
}

type StructField = Param

type Struct struct {
	Name   string
	Tag    string // nama di C
	Pos    diag.Pos
	Tuple  bool // tuple disimpan seperti struct dengan field 0, 1, dan seterusnya
	Fields []StructField
	Funcs  []*Func
	Type   *Type
}

// Func mencari fungsi milik struct menurut namanya.
func (s *Struct) Func(name string) *Func {
	for _, fn := range s.Funcs {
		if fn.Name == name {
			return fn
		}
	}
	return nil
}

// Const adalah nilai tetap di luar fungsi, namanya huruf besar semua.
type Const struct {
	Name  *Name
	Type  *TypeName // boleh nil
	Value Expr
	Tag   string // nama di C
	Used  bool
}

type Import struct {
	Name string
	Pos  diag.Pos
	File *File // nil untuk modul standar
}

// PyImport adalah satu nama dari import setelah `use python`.
type PyImport struct {
	Name   string // nama di program ini
	Module string // yang di-import
	Attr   string // diambil dari modulnya, boleh kosong
	Root   bool   // `import a.b` memberi nama a, seperti di Python
	Pos    diag.Pos
	Len    int
	Index  int
	Used   bool
}

type File struct {
	UsePython bool
	PyImports []*PyImport
	Path      string
	Index     int // urutan di Program.Files
	Imports   []*Import
	Funcs     []*Func
	Structs   []*Struct
	Consts    []*Const
	Errs      *diag.List
	Src       string
}

// Program berisi semua file. File yang di-import selalu lebih dulu, file utama paling akhir.
type Program struct {
	Files   []*File
	Library bool // modul Python, tidak perlu main
	Part    bool // file dibuka di editor dan hanya berisi fungsi, untuk di-import file lain
	// Diisi pemeriksa tipe: tipe yang dipakai di seluruh program.
	Lists, Maps, Wraps []*Type
	Tuples             []*Struct
	FuncTypes          []*Type
	JSONIn, JSONOut    []*Type // tipe yang dibaca atau ditulis sebagai JSON
	EqTypes            []*Type // list, struct, dan lainnya yang dibandingkan dengan ==
	PyTypes            []*Type // tipe yang diubah dari atau ke objek Python
	PyImports          []*PyImport
	Callbacks          []*Func // fungsi yang diberikan ke Python
}

// Std adalah fungsi di modul standar.
type Std struct {
	C        string // nama di C
	Args     []*Type
	Defaults []string // kode C untuk nilai terakhir yang tidak ditulis
	Result   *Type
	Value    bool // dipakai tanpa kurung, seperti os.args
	Ends     bool // program berhenti di sini
	Line     bool // fungsi C menerima nomor baris, karena bisa menghentikan program
	Generic  bool // tipenya mengikuti nilai, lihat generic()
}

// Func mencari fungsi menurut namanya.
func (f *File) Func(name string) *Func {
	for _, fn := range f.Funcs {
		if fn.Name == name {
			return fn
		}
	}
	return nil
}
