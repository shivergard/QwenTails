package php

import (
	"fmt"
	"reflect"
	"strings"
)

// Go objects own addressable data. Ordinary PHP assignment shares the object;
// goroutine boundaries and values returned by Go receive deep snapshots.
type goObject struct{ value reflect.Value }

// Deliberately exclude private state, pointers, interfaces and recursive types.
// This makes snapshots independent without copying locks or external resources.
func goDataType(t reflect.Type, depth int) bool {
	if depth > 64 {
		return false
	}
	if goScalarType(t) {
		return true
	}
	switch t.Kind() {
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" || !goDataType(f.Type, depth+1) {
				return false
			}
		}
		return true
	case reflect.Slice, reflect.Array:
		return goDataType(t.Elem(), depth+1)
	case reflect.Map:
		return t.Key().Kind() == reflect.String && goDataType(t.Elem(), depth+1)
	}
	return false
}

// Call only for values accepted by goDataType.
func copyGoData(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			out.Field(i).Set(copyGoData(v.Field(i)))
		}
	case reflect.Array, reflect.Slice:
		if v.Kind() == reflect.Slice {
			if v.IsNil() {
				return out
			}
			out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		}
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(copyGoData(v.Index(i)))
		}
	case reflect.Map:
		if v.IsNil() {
			return out
		}
		out.Set(reflect.MakeMapWithSize(v.Type(), v.Len()))
		iter := v.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), copyGoData(iter.Value()))
		}
	default:
		out.Set(v)
	}
	return out
}

func goField(v Value, name string) (reflect.Value, error) {
	if v.Kind != "gostruct" || v.object == nil {
		return reflect.Value{}, fmt.Errorf("field %s requires a Go struct object", name)
	}
	f := v.object.value.FieldByName(name)
	if !f.IsValid() || !f.CanSet() {
		return reflect.Value{}, fmt.Errorf("unknown or unexported field %s.%s", v.object.value.Type(), name)
	}
	return f, nil
}

func readGoField(v Value, name string) (Value, error) {
	f, err := goField(v, name)
	if err != nil {
		return Value{}, err
	}
	if f.Kind() == reflect.Struct {
		return Value{Kind: "gostruct", object: &goObject{value: f}}, nil
	}
	return fromGo(f, 0)
}

func writeGoField(v Value, name string, value Value) error {
	f, err := goField(v, name)
	if err != nil {
		return err
	}
	x, err := toGo(value, f.Type(), 0)
	if err != nil {
		return fmt.Errorf("field %s: %w", name, err)
	}
	f.Set(x)
	return nil
}

func goMethodSupported(t reflect.Type) bool {
	for i := 0; i < t.NumIn(); i++ {
		if !goTypeSupported(t.In(i), false) {
			return false
		}
	}
	for i := 0; i < t.NumOut(); i++ {
		if !goTypeSupported(t.Out(i), true) {
			return false
		}
	}
	return true
}

func callGoMethod(v Value, name string, args []Value) (result Value, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Go panic: %v", r)
		}
		if err != nil {
			err = fmt.Errorf("Go method %s: %w", name, err)
		}
	}()
	if v.Kind != "gostruct" || v.object == nil {
		return Value{}, fmt.Errorf("receiver must be a Go struct object")
	}
	fn := v.object.value.Addr().MethodByName(name)
	if !fn.IsValid() {
		return Value{}, fmt.Errorf("unknown or unexported method %s.%s", v.object.value.Type(), name)
	}
	if !goMethodSupported(fn.Type()) {
		return Value{}, fmt.Errorf("unsupported signature; add a custom wrapper")
	}
	return invokeGo(fn, args)
}

func goStructHelp(t reflect.Type) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s Go struct\nConstruct with package::Type([array fields]); omitted fields are zero-valued.\nFields (case-sensitive; read/write with ->):\n", t)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		fmt.Fprintf(&b, "  %s %s\n", f.Name, f.Type)
	}
	b.WriteString("Methods (case-sensitive; call with ->):\n")
	receiver := reflect.New(t)
	for i := 0; i < receiver.NumMethod(); i++ {
		fn := receiver.Method(i)
		if goMethodSupported(fn.Type()) {
			fmt.Fprintf(&b, "  %s %s\n", receiver.Type().Method(i).Name, fn.Type())
		}
	}
	b.WriteString("Assignment shares object identity; goroutines receive independent snapshots. Go outputs are snapshots; nested struct fields are live views.\n")
	return b.String()
}

func goStructFields(v Value) (Value, error) {
	fields := NewArray()
	for i := 0; i < v.object.value.NumField(); i++ {
		name := v.object.value.Type().Field(i).Name
		value, err := readGoField(v, name)
		if err != nil {
			return Value{}, err
		}
		fields.A.Set(String(name), value, false)
	}
	return fields, nil
}
