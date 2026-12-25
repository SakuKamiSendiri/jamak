package ast

import "reflect"

// Walk memanggil visit untuk setiap pernyataan dan ekspresi di dalam x, termasuk x sendiri.
// Hanya untuk pohon yang belum diperiksa tipenya, karena setelah itu pohonnya bisa melingkar.
func Walk(x any, visit func(any)) { walk(reflect.ValueOf(x), visit) }

func walk(v reflect.Value, visit func(any)) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			walk(v.Elem(), visit)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			walk(v.Index(i), visit)
		}
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		switch v.Interface().(type) {
		case *Collect: // menunjuk balik ke Comp
			return
		case *Type, *TypeName, *Func, *Struct, *PyImport, *Std, *Format, *Const:
			return
		}
		visit(v.Interface())
		walk(v.Elem(), visit)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			walk(v.Field(i), visit)
		}
	}
}
