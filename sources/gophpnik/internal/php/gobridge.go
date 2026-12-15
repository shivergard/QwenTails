package php

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"sync"
)

type builtinBinding string

type goPackage struct {
	builtins map[string]string
	source   string
	exports  map[string]reflect.Value
	types    map[string]reflect.Type
}

var goRegistry = struct {
	sync.RWMutex
	packages map[string]goPackage
}{packages: make(map[string]goPackage)}

// RegisterGoPackage installs a statically linked binding. Call from init in a
// gopkg_*.go file; source must be that file's basename for standalone builds.
// Exports may be functions, scalar constants, or reflect.Type struct constructors.
// Resource types and callbacks require custom wrappers. Registration errors panic
// at startup rather than producing a partially working binding.
func RegisterGoPackage(path, source string, exports map[string]any) {
	if !strings.HasPrefix(path, "go/") || len(path) == 3 || strings.ContainsAny(path, "\x00\\") {
		panic("invalid Go binding path: " + path)
	}
	if !strings.HasPrefix(source, "gopkg_") || !strings.HasSuffix(source, ".go") || strings.HasSuffix(source, "_test.go") || strings.ContainsAny(source, "/\\") {
		panic("Go binding source must name a gopkg_*.go file")
	}
	copy := make(map[string]reflect.Value, len(exports))
	types := make(map[string]reflect.Type)
	builtins := make(map[string]string)
	for name, value := range exports {
		if name == "" || strings.ContainsAny(name, "\x00:/\\") {
			panic("invalid Go export name")
		}
		if builtin, ok := value.(builtinBinding); ok {
			if _, exists := arities[string(builtin)]; !exists {
				panic("unknown builtin binding: " + string(builtin))
			}
			builtins[name] = string(builtin)
			continue
		}
		if typ, ok := value.(reflect.Type); ok {
			if typ.Kind() != reflect.Struct || !goDataType(typ, 0) {
				panic("Go constructor requires a struct with exported data fields: " + name)
			}
			types[name] = typ
			continue
		}
		v := reflect.ValueOf(value)
		if !v.IsValid() {
			panic("nil Go export: " + name)
		}
		if v.Kind() == reflect.Func {
			if v.IsNil() {
				panic("nil Go function: " + name)
			}
			t := v.Type()
			for i := 0; i < t.NumIn(); i++ {
				if !goTypeSupported(t.In(i), false) {
					panic("unsupported Go input: " + name + " " + t.In(i).String())
				}
			}
			for i := 0; i < t.NumOut(); i++ {
				if !goTypeSupported(t.Out(i), true) {
					panic("unsupported Go output: " + name + " " + t.Out(i).String())
				}
			}
		} else if !goScalarType(v.Type()) {
			panic("Go constants must be scalars: " + name)
		}
		copy[name] = v
	}
	goRegistry.Lock()
	defer goRegistry.Unlock()
	if _, exists := goRegistry.packages[path]; exists {
		panic("duplicate Go binding: " + path)
	}
	goRegistry.packages[path] = goPackage{source: source, exports: copy, types: types, builtins: builtins}
}

var goErrorType = reflect.TypeOf((*error)(nil)).Elem()

func goScalarType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}
func goTypeSupported(t reflect.Type, output bool) bool {
	return goTypeSupportedAt(t, output, 0)
}
func goTypeSupportedAt(t reflect.Type, output bool, depth int) bool {
	if depth > 64 {
		return false
	}
	if goScalarType(t) || output && t == goErrorType {
		return true
	}
	switch t.Kind() {
	case reflect.Struct:
		return goDataType(t, depth)
	case reflect.Pointer:
		return t.Elem().Kind() == reflect.Struct && goDataType(t.Elem(), depth+1)
	case reflect.Interface:
		return t.NumMethod() == 0
	case reflect.Slice, reflect.Array:
		return goTypeSupportedAt(t.Elem(), output, depth+1)
	case reflect.Map:
		return t.Key().Kind() == reflect.String && goTypeSupportedAt(t.Elem(), output, depth+1)
	}
	return false
}
func lookupGoPackage(path string) (goPackage, bool) {
	goRegistry.RLock()
	defer goRegistry.RUnlock()
	p, ok := goRegistry.packages[path]
	return p, ok
}

// GoPackages lists the statically available paths in deterministic order.
func GoPackages() []string {
	goRegistry.RLock()
	defer goRegistry.RUnlock()
	paths := make([]string, 0, len(goRegistry.packages))
	for p := range goRegistry.packages {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// GoExports returns exact, case-sensitive names and their Go signatures.
func GoExports(path string) ([]string, error) {
	p, ok := lookupGoPackage(path)
	if !ok {
		return nil, fmt.Errorf("unavailable Go package %q", path)
	}
	names := make([]string, 0, len(p.exports))
	for name, builtin := range p.builtins {
		names = append(names, name+strings.SplitN(builtinHelp[builtin], "\n", 2)[0])
	}
	for name, v := range p.exports {
		names = append(names, name+" "+v.Type().String())
	}
	for name, typ := range p.types {
		names = append(names, name+"([array fields]) -> "+typ.String())
	}
	sort.Strings(names)
	return names, nil
}

// GoBindingFiles selects source files needed by a compiled application's imports.
func GoBindingFiles(program *Program) (map[string]bool, error) {
	if program == nil || program.Version < 1 || program.Version > BytecodeVersion {
		return nil, fmt.Errorf("invalid bytecode program")
	}
	files := map[string]bool{}
	for _, path := range program.GoImports {
		p, ok := lookupGoPackage(path)
		if !ok {
			return nil, fmt.Errorf("unavailable Go package %q", path)
		}
		files[p.source] = true
	}
	return files, nil
}
func (c *compiler) addGoImport(n *node) {
	if _, ok := lookupGoPackage(n.text); !ok {
		c.fail(n, "unavailable Go package "+n.text+" (see php53 go-packages)")
	}
	alias := n.text[strings.LastIndex(n.text, "/")+1:]
	if len(n.names) > 0 {
		alias = n.names[0]
	}
	if alias == "" || strings.Contains(alias, "\\") {
		c.fail(n, "Go import alias must be a simple name")
	}
	aliases := c.goAliases[c.namespace]
	if aliases == nil {
		aliases = map[string]string{}
		c.goAliases[c.namespace] = aliases
	}
	if _, exists := aliases[alias]; exists {
		c.fail(n, "duplicate Go import alias "+alias)
	}
	aliases[alias] = n.text
	for _, path := range c.program.GoImports {
		if path == n.text {
			return
		}
	}
	c.program.GoImports = append(c.program.GoImports, n.text)
}
func (c *compiler) goSymbol(n *node, call bool) string {
	if n.kids[0].kind != "name" {
		c.fail(n, "Go calls require a literal imported package alias")
	}
	path, ok := c.goAliases[c.namespace][n.kids[0].text]
	if !ok {
		c.fail(n, "unknown Go import alias "+n.kids[0].text+"; PHP class static access is not implemented")
	}
	p, _ := lookupGoPackage(path)
	if _, ok := p.builtins[n.text]; ok {
		if !call {
			c.fail(n, "Go adapter "+n.text+" requires a function call")
		}
		return path + "\x00" + n.text
	}
	if _, ok := p.types[n.text]; ok {
		if !call {
			c.fail(n, "Go struct "+n.text+" must be used as a constructor call")
		}
		return path + "\x00" + n.text
	}
	v, ok := p.exports[n.text]
	if !ok {
		c.fail(n, "unknown Go export "+path+"::"+n.text)
	}
	if call != (v.Kind() == reflect.Func) {
		kind := "function call"
		if call {
			kind = "constant"
		}
		c.fail(n, "Go export "+n.text+" must be used as a "+kind)
	}
	return path + "\x00" + n.text
}
func callGo(program *Program, symbol string, args []Value, call bool, machines ...*VM) (result Value, err error) {
	path, name, ok := strings.Cut(symbol, "\x00")
	label := path + "::" + name
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Go panic: %v", r)
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", label, err)
		}
	}()
	if !ok {
		return Value{}, fmt.Errorf("invalid Go symbol")
	}
	imported := false
	for _, p := range program.GoImports {
		if p == path {
			imported = true
			break
		}
	}
	if !imported {
		return Value{}, fmt.Errorf("package was not imported")
	}
	p, ok := lookupGoPackage(path)
	if !ok {
		return Value{}, fmt.Errorf("package not linked")
	}
	if builtin, ok := p.builtins[name]; ok {
		if !call || len(machines) != 1 {
			return Value{}, fmt.Errorf("adapter requires a VM function call")
		}
		value, _, err := machines[0].builtin(builtin, args, machines[0].globals, 0)
		return value, err
	}
	if typ, ok := p.types[name]; ok {
		if !call || len(args) > 1 {
			return Value{}, fmt.Errorf("struct constructor expects zero arguments or one field array")
		}
		fields := NewArray()
		if len(args) == 1 {
			fields = args[0]
		}
		v, e := toGo(fields, typ, 0)
		if e != nil {
			return Value{}, e
		}
		return fromGo(v, 0)
	}
	fn, ok := p.exports[name]
	if !ok {
		return Value{}, fmt.Errorf("export unavailable")
	}
	if !call {
		if fn.Kind() == reflect.Func {
			return Value{}, fmt.Errorf("expected constant")
		}
		return fromGo(fn, 0)
	}
	if fn.Kind() != reflect.Func {
		return Value{}, fmt.Errorf("export is not callable")
	}
	return invokeGo(fn, args)
}

func invokeGo(fn reflect.Value, args []Value) (result Value, err error) {
	typ := fn.Type()
	min := typ.NumIn()
	if typ.IsVariadic() {
		min--
	}
	if len(args) < min || !typ.IsVariadic() && len(args) != min {
		suffix := ""
		if typ.IsVariadic() {
			suffix = " or more"
		}
		return Value{}, fmt.Errorf("expected %d%s arguments, got %d", min, suffix, len(args))
	}
	in := make([]reflect.Value, len(args))
	for i, arg := range args {
		var target reflect.Type
		if typ.IsVariadic() && i >= min {
			target = typ.In(min).Elem()
		} else {
			target = typ.In(i)
		}
		in[i], err = toGo(arg, target, 0)
		if err != nil {
			return Value{}, fmt.Errorf("argument %d: %w", i+1, err)
		}
	}
	out := fn.Call(in)
	if len(out) == 0 {
		return Value{}, nil
	}
	if len(out) == 1 {
		return fromGo(out[0], 0)
	}
	result = NewArray()
	for _, v := range out {
		converted, e := fromGo(v, 0)
		if e != nil {
			return Value{}, e
		}
		result.A.Set(Value{}, converted, true)
	}
	return result, nil
}
func toGo(v Value, t reflect.Type, depth int) (reflect.Value, error) {
	if depth > 64 {
		return reflect.Value{}, fmt.Errorf("Go conversion nesting exceeds 64")
	}
	out := reflect.New(t).Elem()
	bad := func() (reflect.Value, error) {
		kind := v.Kind
		if kind == "" {
			kind = "null"
		}
		return reflect.Value{}, fmt.Errorf("cannot convert PHP %s to Go %s", kind, t)
	}
	switch t.Kind() {
	case reflect.Struct:
		if !goDataType(t, depth) {
			return bad()
		}
		if v.Kind == "gostruct" && v.object != nil && v.object.value.Type() == t {
			return copyGoData(v.object.value), nil
		}
		if v.Kind != "array" || v.A == nil {
			return bad()
		}
		for _, entry := range v.A.Entries {
			if entry.Key.Kind != "string" {
				return reflect.Value{}, fmt.Errorf("struct fields must have string names")
			}
			field := out.FieldByName(entry.Key.S)
			if !field.IsValid() || !field.CanSet() {
				return reflect.Value{}, fmt.Errorf("unknown or unexported field %s.%s", t, entry.Key.S)
			}
			x, e := toGo(entry.Value, field.Type(), depth+1)
			if e != nil {
				return reflect.Value{}, fmt.Errorf("field %s: %w", entry.Key.S, e)
			}
			field.Set(x)
		}
	case reflect.Pointer:
		if t.Elem().Kind() != reflect.Struct || !goDataType(t.Elem(), depth+1) {
			return bad()
		}
		if v.Kind == "" {
			return out, nil
		}
		if v.Kind != "gostruct" || v.object == nil || v.object.value.Type() != t.Elem() {
			return bad()
		}
		return v.object.value.Addr(), nil
	case reflect.String:
		if v.Kind != "string" {
			return bad()
		}
		out.SetString(v.S)
	case reflect.Bool:
		if v.Kind != "bool" {
			return bad()
		}
		out.SetBool(v.I != 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if v.Kind != "int" || out.OverflowInt(v.I) {
			return bad()
		}
		out.SetInt(v.I)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if v.Kind != "int" || v.I < 0 || out.OverflowUint(uint64(v.I)) {
			return bad()
		}
		out.SetUint(uint64(v.I))
	case reflect.Float32, reflect.Float64:
		if v.Kind != "float" && v.Kind != "int" {
			return bad()
		}
		f := v.F
		if v.Kind == "int" {
			f = float64(v.I)
		}
		if out.OverflowFloat(f) {
			return bad()
		}
		out.SetFloat(f)
	case reflect.Interface:
		if t.NumMethod() != 0 {
			return bad()
		}
		if v.Kind == "" {
			return out, nil
		}
		var target reflect.Type
		switch v.Kind {
		case "gostruct":
			if v.object == nil {
				return bad()
			}
			out.Set(copyGoData(v.object.value))
			return out, nil
		case "string":
			target = reflect.TypeOf("")
		case "bool":
			target = reflect.TypeOf(false)
		case "int":
			target = reflect.TypeOf(int64(0))
		case "float":
			target = reflect.TypeOf(float64(0))
		case "array":
			if goList(v) {
				target = reflect.TypeOf([]any{})
			} else {
				target = reflect.TypeOf(map[string]any{})
			}
		default:
			return bad()
		}
		converted, e := toGo(v, target, depth+1)
		if e != nil {
			return reflect.Value{}, e
		}
		out.Set(converted)
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 && v.Kind == "string" {
			if t.Kind() == reflect.Array && t.Len() != len(v.S) {
				return bad()
			}
			if t.Kind() == reflect.Slice {
				out = reflect.MakeSlice(t, len(v.S), len(v.S))
			}
			for i, b := range []byte(v.S) {
				out.Index(i).SetUint(uint64(b))
			}
			return out, nil
		}
		if v.Kind == "" && t.Kind() == reflect.Slice {
			return out, nil
		}
		if v.Kind != "array" || !goList(v) {
			return bad()
		}
		size := 0
		if v.A != nil {
			size = len(v.A.Entries)
		}
		if t.Kind() == reflect.Array && t.Len() != size {
			return bad()
		}
		if t.Kind() == reflect.Slice {
			out = reflect.MakeSlice(t, size, size)
		}
		for i := 0; i < size; i++ {
			x, e := toGo(v.A.Entries[i].Value, t.Elem(), depth+1)
			if e != nil {
				return reflect.Value{}, e
			}
			out.Index(i).Set(x)
		}
	case reflect.Map:
		if v.Kind == "" {
			return out, nil
		}
		if v.Kind != "array" || t.Key().Kind() != reflect.String {
			return bad()
		}
		out = reflect.MakeMap(t)
		if v.A != nil {
			for _, entry := range v.A.Entries {
				x, e := toGo(entry.Value, t.Elem(), depth+1)
				if e != nil {
					return reflect.Value{}, e
				}
				key := reflect.New(t.Key()).Elem()
				key.SetString(entry.Key.Text())
				out.SetMapIndex(key, x)
			}
		}
	default:
		return bad()
	}
	return out, nil
}
func goList(v Value) bool {
	if v.A == nil {
		return true
	}
	for i, e := range v.A.Entries {
		if e.Key.Kind != "int" || e.Key.I != int64(i) {
			return false
		}
	}
	return true
}
func fromGo(v reflect.Value, depth int) (Value, error) {
	if depth > 64 {
		return Value{}, fmt.Errorf("Go conversion nesting exceeds 64 (possible cyclic result)")
	}
	if !v.IsValid() {
		return Value{}, nil
	}
	if (v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer) && v.IsNil() {
		return Value{}, nil
	}
	if e, ok := v.Interface().(error); ok {
		return String(e.Error()), nil
	}
	if v.Kind() == reflect.Interface {
		return fromGo(v.Elem(), depth+1)
	}
	switch v.Kind() {
	case reflect.Struct:
		if goDataType(v.Type(), depth) {
			return Value{Kind: "gostruct", object: &goObject{value: copyGoData(v)}}, nil
		}
	case reflect.Pointer:
		if v.Type().Elem().Kind() == reflect.Struct && goDataType(v.Type().Elem(), depth+1) {
			return fromGo(v.Elem(), depth+1)
		}
	case reflect.String:
		return String(v.String()), nil
	case reflect.Bool:
		return Bool(v.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Int(v.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if v.Uint() > math.MaxInt64 {
			return Value{}, fmt.Errorf("Go unsigned result overflows PHP signed 64-bit integer")
		}
		return Int(int64(v.Uint())), nil
	case reflect.Float32, reflect.Float64:
		return Float(v.Float()), nil
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			data := make([]byte, v.Len())
			for i := range data {
				data[i] = byte(v.Index(i).Uint())
			}
			return String(string(data)), nil
		}
		out := NewArray()
		for i := 0; i < v.Len(); i++ {
			x, e := fromGo(v.Index(i), depth+1)
			if e != nil {
				return Value{}, e
			}
			out.A.Set(Value{}, x, true)
		}
		return out, nil
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			break
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
		out := NewArray()
		for _, key := range keys {
			x, e := fromGo(v.MapIndex(key), depth+1)
			if e != nil {
				return Value{}, e
			}
			out.A.Set(String(key.String()), x, false)
		}
		return out, nil
	}
	return Value{}, fmt.Errorf("unsupported Go result %s; add a custom wrapper", v.Type())
}
