package check

import "jamak/internal/ast"

// Penanda untuk tipe yang baru dibuat saat dipakai, lihat moduleCall.
var (
	optionStr  = &ast.Type{Name: "str or None"}
	resultStr  = &ast.Type{Name: "str or Error"}
	resultNone = &ast.Type{Name: "None or Error"}
	iterStr    = &ast.Type{}
	iterRows   = &ast.Type{}
	listRows   = &ast.Type{} // list[list[float]]
	listStr    *ast.Type     // nil berarti list[str]
)

var stdModules = map[string]map[string]*ast.Std{
	"os": {
		"args": {C: "jmk_args", Result: ast.None, Value: true},
		"env":  {C: "jmk_env", Args: []*ast.Type{ast.Str}, Result: optionStr},
		"exit": {C: "jmk_exit", Args: []*ast.Type{ast.Int}, Result: ast.None, Ends: true},
	},
	"file": {
		"read":   {C: "jmk_file_read", Args: []*ast.Type{ast.Str}, Result: resultStr},
		"write":  {C: "jmk_file_write", Args: []*ast.Type{ast.Str, ast.Str}, Result: resultNone},
		"append": {C: "jmk_file_append", Args: []*ast.Type{ast.Str, ast.Str}, Result: resultNone},
		"exists": {C: "jmk_file_exists", Args: []*ast.Type{ast.Str}, Result: ast.Bool},
		"lines":  {C: "jmk_open_lines", Args: []*ast.Type{ast.Str}, Result: iterStr},
	},
	"time": {
		"time":         {C: "jmk_time", Result: ast.Float},
		"perf_counter": {C: "jmk_perf_counter", Result: ast.Float},
		"sleep":        {C: "jmk_sleep", Args: []*ast.Type{ast.Float}, Result: ast.None, Line: true},
		"strftime":     {C: "jmk_strftime", Args: []*ast.Type{ast.Str, ast.Float}, Defaults: []string{"jmk_time()"}, Result: ast.Str, Line: true},
	},
	"json": {
		"loads": {C: jsonLoads, Args: make([]*ast.Type, 1), Generic: true},
		"dumps": {C: jsonDumps, Args: make([]*ast.Type, 1), Generic: true},
	},
	"parallel": {
		"map":   {C: parallelMap, Args: make([]*ast.Type, 2), Generic: true},
		"cores": {C: "jmk_cores", Result: ast.Int},
	},
	"math": mathModule(),
	"matrix": {
		"zeros":     {C: "jmk_matrix_zeros", Args: []*ast.Type{ast.Int, ast.Int}, Result: ast.Matrix, Line: true},
		"identity":  {C: "jmk_matrix_identity", Args: []*ast.Type{ast.Int}, Result: ast.Matrix, Line: true},
		"random":    {C: "jmk_matrix_random", Args: []*ast.Type{ast.Int, ast.Int}, Result: ast.Matrix, Line: true},
		"from_rows": {C: "jmk_matrix_from_rows", Args: []*ast.Type{listRows}, Result: ast.Matrix, Line: true},
	},
	"csv": {
		"rows": {C: "jmk_open_csv", Args: []*ast.Type{ast.Str, ast.Str}, Defaults: []string{`((jmk_str){",", 1})`}, Result: iterRows},
		"line": {C: "jmk_csv_line", Args: []*ast.Type{listStr}, Result: ast.Str},
	},
}

// Std mengembalikan isi modul standar, atau nil jika tidak ada.
func Std(name string) map[string]*ast.Std { return stdModules[name] }

func mathModule() map[string]*ast.Std {
	m := map[string]*ast.Std{
		"pi":      {C: "jmk_pi", Result: ast.Float, Value: true},
		"e":       {C: "jmk_e", Result: ast.Float, Value: true},
		"floor":   {C: "jmk_floor", Args: []*ast.Type{ast.Float}, Result: ast.Int, Line: true},
		"ceil":    {C: "jmk_ceil", Args: []*ast.Type{ast.Float}, Result: ast.Int, Line: true},
		"round":   {C: "jmk_round", Args: []*ast.Type{ast.Float}, Result: ast.Int, Line: true},
		"is_nan":  {C: "jmk_is_nan", Args: []*ast.Type{ast.Float}, Result: ast.Bool},
		"seed":    {C: "jmk_seed", Args: []*ast.Type{ast.Int}, Result: ast.None},
		"random":  {C: "jmk_random", Result: ast.Float},
		"normal":  {C: "jmk_normal", Result: ast.Float},
		"randint": {C: "jmk_randint", Args: []*ast.Type{ast.Int, ast.Int}, Result: ast.Int, Line: true},
		"abs":     {Args: make([]*ast.Type, 1), Generic: true},
		"min":     {Args: make([]*ast.Type, 2), Generic: true},
		"max":     {Args: make([]*ast.Type, 2), Generic: true},
		"sum":     {Args: make([]*ast.Type, 1), Generic: true},
	}
	for _, name := range []string{"sqrt", "exp", "log", "log2", "log10", "sin", "cos", "tan", "asin", "acos", "atan", "sinh", "cosh", "tanh"} {
		m[name] = &ast.Std{C: name, Args: []*ast.Type{ast.Float}, Result: ast.Float}
	}
	for _, name := range []string{"pow", "atan2", "hypot"} {
		m[name] = &ast.Std{C: name, Args: []*ast.Type{ast.Float, ast.Float}, Result: ast.Float}
	}
	return m
}
