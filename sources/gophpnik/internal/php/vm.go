package php

import (
	"context"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"os"
	"strings"
)

type Options struct {
	// ProcessTimeout notifies an interactive host after a setting is persisted.
	ProcessTimeout func(ProcessTimeout)
	// GMan requests the interactive REPL editor. It is not inherited by workers.
	GMan                 func(string) error
	BoltDBView           func(string) error
	skipFunctionAutoload bool // Workers inherit the parent's function snapshot.
	WebSocketUpgrade     func() (*websocket.Conn, error)
	// SharedTasks allows independent runs and sessions to share background tasks.
	// The owner must Close it; nil creates a registry scoped to this run/session.
	SharedTasks    *SharedTasks
	Stdout, Stderr io.Writer
	Args           []string
	Context        context.Context
	MaxSteps       uint64
	// MaxCallDepth is 512 when zero, negative for unlimited, or a positive cap.
	MaxCallDepth   int
	Globals        map[string]Value
	Response       *HTTPResponse
	Input, WorkDir string
}
type Result struct {
	ExitCode int
	Exited   bool
	Value    Value
}
type VM struct {
	processTimeout   func(ProcessTimeout)
	gman             func(string) error
	boltDBView       func(string) error
	functionDB       string
	storedFunctions  map[string]bool
	initErr          error
	websocketUpgrade func() (*websocket.Conn, error)
	accepted         *webSocket
	files            map[*fileStream]struct{}
	sharedTasks      *SharedTasks
	publishing       *sharedTask
	program          *Program
	out, errOut      io.Writer
	globals          *environment
	constants        map[string]Value
	ctx              context.Context
	lifetimeCtx      context.Context
	cancel           context.CancelFunc
	steps, maxSteps  uint64
	depth            int
	maxCallDepth     int
	response         *HTTPResponse
	input, workDir   string
}
type environment struct {
	vars map[string]Value
	// Function bindings: true selects globals, false preserves a local binding
	// (including parameters/captures) even after unset. Unbound names are resolved
	// against existing globals on first access, or become local on assignment.
	globalNames map[string]bool
	globals     *environment
	args        []Value
}
type pathKey struct {
	key    Value
	append bool
	field  bool
}
type reference struct {
	env  *environment
	name string
	path []pathKey
	base *Value
}
type closure struct {
	name     string
	captures map[string]Value
}
type iterator struct {
	entries []Entry
	pos     int
}
type runtimeFault struct {
	line    int
	message string
}
type exitSignal struct{ code int }

func (e *environment) owner(name string) *environment {
	if e.globals == nil {
		return e
	}
	if global, bound := e.globalNames[name]; bound {
		if global {
			return e.globals
		}
		return e
	}
	// Compiler temporaries must never resolve to another frame's storage.
	if _, exists := e.globals.vars[name]; exists && !strings.HasPrefix(name, "\x00") {
		e.globalNames[name] = true
		return e.globals
	}
	return e
}
func (e *environment) get(name string) Value { return e.owner(name).vars[name] }
func (e *environment) set(name string, v Value) {
	owner := e.owner(name)
	owner.vars[name] = v
	if owner == e && e.globals != nil {
		e.globalNames[name] = false
	}
}
func (r *reference) root() Value {
	if r.base != nil {
		return *r.base
	}
	return r.env.get(r.name)
}
func (r *reference) get() (Value, error) {
	v := r.root()
	for _, p := range r.path {
		if p.append {
			return Value{}, nil
		}
		if p.field {
			var err error
			v, err = readField(v, p.key.S)
			if err != nil {
				return Value{}, err
			}
		} else if v.Kind == "array" {
			v, _ = v.A.Get(p.key)
		} else if v.Kind == "string" {
			i := p.key.Integer()
			if i >= 0 && i < int64(len(v.S)) {
				v = String(v.S[i : i+1])
			} else {
				return Value{}, nil
			}
		} else {
			return Value{}, nil
		}
	}
	return v, nil
}
func (r *reference) set(v Value) error {
	root := r.root()
	updated, err := setPath(root, r.path, v)
	if err != nil {
		return err
	}
	if r.base == nil {
		r.env.set(r.name, updated)
	}
	return nil
}
func setPath(root Value, path []pathKey, v Value) (Value, error) {
	if len(path) == 0 {
		return v.Clone(), nil
	}
	p := path[0]
	if p.field {
		old, err := readField(root, p.key.S)
		if err != nil {
			return Value{}, err
		}
		child, err := setPath(old, path[1:], v)
		if err != nil {
			return Value{}, err
		}
		if err := writeField(root, p.key.S, child); err != nil {
			return Value{}, err
		}
		return root, nil
	}
	if root.Kind == "" || root.Kind == "bool" && !root.Truth() {
		root = NewArray()
	}
	if root.Kind != "array" {
		return Value{}, fmt.Errorf("cannot use %s as an array", root.Kind)
	}
	root = root.Clone()
	key := p.key
	if p.append {
		key = Int(root.A.Next)
	}
	old, _ := root.A.Get(key)
	child, err := setPath(old, path[1:], v)
	if err != nil {
		return Value{}, err
	}
	root.A.Set(key, child, false)
	return root, nil
}
func (r *reference) unset() {
	if len(r.path) == 0 {
		delete(r.env.owner(r.name).vars, r.name)
		return
	}
	root := r.env.get(r.name).Clone()
	deletePath(&root, r.path)
	r.env.set(r.name, root)
}
func deletePath(v *Value, path []pathKey) {
	if v.Kind != "array" || len(path) == 0 {
		return
	}
	p := path[0]
	if len(path) == 1 {
		v.A.Delete(p.key)
		return
	}
	child, ok := v.A.Get(p.key)
	if ok {
		deletePath(&child, path[1:])
		v.A.Set(p.key, child, false)
	}
}
func Run(program *Program, options Options) (result Result, err error) {
	if program == nil || program.Version < 1 || program.Version > BytecodeVersion {
		return result, fmt.Errorf("invalid bytecode program")
	}
	vm := newVM(program, options)
	defer vm.cancel()
	return vm.run()
}

func newVM(program *Program, options Options) *VM {
	out, errOut := options.Stdout, options.Stderr
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	shared := options.SharedTasks
	if shared == nil {
		shared = NewSharedTasks()
		cancelContext := cancel
		cancel = func() { cancelContext(); shared.Close() }
	}
	globals := &environment{vars: map[string]Value{}, globalNames: map[string]bool{}}
	argv := NewArray()
	for _, a := range options.Args {
		argv.A.Set(Value{}, String(a), true)
	}
	globals.vars["argv"] = argv
	globals.vars["argc"] = Int(int64(len(options.Args)))
	for _, name := range []string{"_GET", "_POST", "_COOKIE", "_REQUEST", "_FILES", "_SESSION", "_ENV", "_SERVER"} {
		globals.vars[name] = NewArray()
	}
	globals.vars["_SERVER"].A.Set(String("argv"), argv.Clone(), false)
	globals.vars["_SERVER"].A.Set(String("argc"), Int(int64(len(options.Args))), false)
	if len(options.Args) > 0 {
		globals.vars["_SERVER"].A.Set(String("SCRIPT_FILENAME"), String(options.Args[0]), false)
	}
	for name, value := range options.Globals {
		globals.vars[name] = value.Clone()
	}
	vm := &VM{processTimeout: options.ProcessTimeout, gman: options.GMan, boltDBView: options.BoltDBView, files: make(map[*fileStream]struct{}), websocketUpgrade: options.WebSocketUpgrade, sharedTasks: shared, program: program, out: out, errOut: errOut, globals: globals, ctx: ctx, lifetimeCtx: ctx, cancel: cancel, maxSteps: options.MaxSteps, constants: initialConstants(), response: options.Response, input: options.Input, workDir: options.WorkDir}
	vm.storedFunctions = make(map[string]bool)
	vm.functionDB, vm.initErr = defaultFunctionDBPath()
	if vm.initErr == nil && !options.skipFunctionAutoload {
		vm.initErr = vm.loadStoredFunctions()
	}
	vm.maxCallDepth = options.MaxCallDepth
	if vm.maxCallDepth == 0 {
		vm.maxCallDepth = 512
	}
	if vm.response != nil {
		vm.constants["PHP_SAPI"] = String("cli-server")
	}
	cancelVM := vm.cancel
	vm.cancel = func() {
		cancelVM()
		for f := range vm.files {
			f.close()
		}
		if vm.accepted != nil {
			vm.accepted.close()
		}
	}
	return vm
}

func (vm *VM) run() (Result, error) {
	return vm.evaluate(func() Value { return vm.execute(vm.program.Main, vm.globals) })
}

func (vm *VM) evaluate(body func() Value) (result Result, err error) {
	if vm.initErr != nil {
		return Result{ExitCode: 255}, vm.initErr
	}
	vm.steps, vm.depth = 0, 0
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case runtimeFault:
				err = fmt.Errorf("%s:%d: %s", vm.program.File, x.line, x.message)
				result.ExitCode = 255
			case exitSignal:
				result.ExitCode = x.code
				result.Exited = true
			default:
				panic(r)
			}
		}
	}()
	result.Value = body()
	return result, nil
}
func (vm *VM) fault(line int, format string, args ...any) {
	panic(runtimeFault{line, fmt.Sprintf(format, args...)})
}
func (vm *VM) execute(code []Instruction, env *environment) Value {
	var stack []Value
	iters := map[int]*iterator{}
	line := 0
	pop := func() Value {
		if len(stack) == 0 {
			vm.fault(line, "invalid bytecode: stack underflow")
		}
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		return v
	}
	push := func(v Value) { stack = append(stack, v) }
	for pc := 0; pc < len(code); pc++ {
		in := code[pc]
		line = in.Line
		vm.steps++
		if vm.maxSteps > 0 && vm.steps > vm.maxSteps {
			vm.fault(line, "instruction limit exceeded")
		}
		if vm.steps%1024 == 1 {
			select {
			case <-vm.ctx.Done():
				vm.fault(line, "execution cancelled: %v", vm.ctx.Err())
			default:
			}
		}
		switch in.Op {
		case "push":
			push(in.V.Clone())
		case "function_name":
			push(String(in.S))
		case "pop":
			pop()
		case "dup":
			v := pop()
			push(v)
			push(v)
		case "load":
			push(env.get(in.S))
		case "ref":
			push(Value{Kind: "ref", ref: &reference{env: env, name: in.S}})
		case "ref_field":
			v := pop()
			if _, err := readField(v, in.S); err != nil {
				vm.fault(line, "%v", err)
			}
			push(Value{Kind: "ref", ref: &reference{base: &v, path: []pathKey{{key: String(in.S), field: true}}}})
		case "ref_property":
			r := pop()
			if r.ref == nil {
				vm.fault(line, "invalid reference")
			}
			nr := *r.ref
			nr.path = append(append([]pathKey(nil), nr.path...), pathKey{key: String(in.S), field: true})
			push(Value{Kind: "ref", ref: &nr})
		case "ref_index":
			key := pop()
			r := pop()
			if r.ref == nil {
				vm.fault(line, "invalid reference")
			}
			nr := *r.ref
			nr.path = append(append([]pathKey(nil), nr.path...), pathKey{key: key})
			push(Value{Kind: "ref", ref: &nr})
		case "ref_append":
			r := pop()
			if r.ref == nil {
				vm.fault(line, "invalid reference")
			}
			nr := *r.ref
			nr.path = append(append([]pathKey(nil), nr.path...), pathKey{append: true})
			push(Value{Kind: "ref", ref: &nr})
		case "get":
			r := pop()
			v, err := r.ref.get()
			if err != nil {
				vm.fault(line, "%v", err)
			}
			push(v)
		case "set":
			v := pop()
			r := pop()
			if err := r.ref.set(v); err != nil {
				vm.fault(line, "%v", err)
			}
			push(v)
		case "unset":
			r := pop()
			r.ref.unset()
		case "temp":
			env.set(in.S, pop())
		case "array":
			push(NewArray())
		case "array_append":
			v := pop()
			a := pop()
			a.A.Set(Value{}, v.Clone(), true)
			push(a)
		case "array_set":
			v, k, a := pop(), pop(), pop()
			if k.Kind == "array" || k.Kind == "closure" || k.Kind == "task" || k.Kind == "gostruct" || k.Kind == "phpstruct" {
				vm.fault(line, "illegal offset type")
			}
			a.A.Set(k, v.Clone(), false)
			push(a)
		case "index":
			k, a := pop(), pop()
			if a.Kind == "array" {
				v, _ := a.A.Get(k)
				push(v)
			} else if a.Kind == "string" {
				i := k.Integer()
				if i >= 0 && i < int64(len(a.S)) {
					push(String(a.S[i : i+1]))
				} else {
					push(Value{})
				}
			} else {
				push(Value{})
			}
		case "binary":
			b, a := pop(), pop()
			v, e := binary(in.S, a, b)
			if e != nil {
				vm.fault(line, "%v", e)
			}
			push(v)
		case "cast":
			push(cast(in.S, pop()))
		case "unary":
			v := pop()
			switch in.S {
			case "!":
				push(Bool(!v.Truth()))
			case "+":
				push(arithmeticNumber(v))
			case "-":
				v = arithmeticNumber(v)
				if v.Kind == "int" && v.I != -9223372036854775808 {
					push(Int(-v.I))
				} else {
					push(Float(-v.Number()))
				}
			case "~":
				if v.Kind == "string" {
					b := []byte(v.S)
					for i := range b {
						b[i] = ^b[i]
					}
					push(String(string(b)))
				} else {
					push(Int(^v.Integer()))
				}
			}
		case "inc":
			r := pop()
			old, err := r.ref.get()
			if err != nil {
				vm.fault(line, "%v", err)
			}
			delta := int64(1)
			if in.S == "--" {
				delta = -1
			}
			v, e := increment(old, delta)
			if e != nil {
				vm.fault(line, "%v", e)
			}
			if e = r.ref.set(v); e != nil {
				vm.fault(line, "%v", e)
			}
			if in.N == 1 {
				push(old)
			} else {
				push(v)
			}
		case "is_set":
			push(Bool(pop().Kind != ""))
		case "echo":
			if _, e := io.WriteString(vm.out, pop().Text()); e != nil {
				vm.fault(line, "output: %v", e)
			}
		case "jump":
			pc = in.N - 1
		case "jfalse":
			if !pop().Truth() {
				pc = in.N - 1
			}
		case "jtrue":
			if pop().Truth() {
				pc = in.N - 1
			}
		case "return":
			return pop()
		case "exit":
			v := pop()
			code := 0
			if v.Kind == "int" {
				code = int(v.I)
			} else {
				if _, e := io.WriteString(vm.out, v.Text()); e != nil {
					vm.fault(line, "output: %v", e)
				}
			}
			panic(exitSignal{code})
		case "go_field":
			v, err := readField(pop(), in.S)
			if err != nil {
				vm.fault(line, "%v", err)
			}
			push(v)
		case "go_method":
			args := make([]Value, in.N)
			for i := len(args) - 1; i >= 0; i-- {
				args[i] = pop()
			}
			push(vm.callMethod(pop(), in.S, args, env, line))
		case "struct_new":
			args := make([]Value, in.N)
			for i := len(args) - 1; i >= 0; i-- {
				args[i] = pop()
			}
			push(vm.newStruct(in.S, args, env, line))
		case "go_call", "go_constant":
			args := make([]Value, in.N)
			for i := len(args) - 1; i >= 0; i-- {
				args[i] = pop()
			}
			v, err := callGo(vm.program, in.S, args, in.Op == "go_call", vm)
			if err != nil {
				vm.fault(line, "%v", err)
			}
			push(v)
		case "call":
			args := make([]Value, in.N)
			for i := len(args) - 1; i >= 0; i-- {
				args[i] = pop().Clone()
			}
			callee := pop()
			if in.S != "" && callee.Kind == "string" {
				if _, exists := vm.program.Functions[strings.ToLower(callee.S)]; !exists {
					callee = String(in.S)
				}
			}
			push(vm.call(callee, args, env, line))
		case "closure":
			f, ok := vm.program.Functions[in.S]
			if !ok {
				vm.fault(line, "unknown closure")
			}
			cl := &closure{name: in.S, captures: map[string]Value{}}
			for _, name := range f.Captures {
				cl.captures[name] = env.get(name).Clone()
			}
			push(Value{Kind: "closure", closure: cl})
		case "global":
			if env != vm.globals {
				env.globalNames[in.S] = true
			}
		case "constant":
			v, ok := vm.constants[in.S]
			if !ok && in.N == 1 {
				if i := strings.LastIndex(in.S, "\\"); i >= 0 {
					v, ok = vm.constants[in.S[i+1:]]
				}
			}
			if !ok {
				vm.fault(line, "undefined constant %s", in.S)
			}
			push(v)
		case "define":
			if _, ok := vm.constants[in.S]; ok {
				vm.fault(line, "constant %s already defined", in.S)
			}
			vm.constants[in.S] = pop().Clone()
		case "iter_init":
			a := pop()
			if a.Kind != "array" {
				vm.fault(line, "foreach expects an array")
			}
			iters[in.N] = &iterator{entries: a.Clone().A.Entries}
		case "iter_next":
			it := iters[in.N]
			if it == nil {
				vm.fault(line, "invalid iterator")
			}
			if it.pos >= len(it.entries) {
				push(Bool(false))
				continue
			}
			e := it.entries[it.pos]
			it.pos++
			names := strings.Split(in.S, "\x00")
			if names[0] != "" {
				env.set(names[0], e.Key)
			}
			env.set(names[1], e.Value.Clone())
			push(Bool(true))
		default:
			vm.fault(line, "unknown bytecode instruction %s", in.Op)
		}
	}
	return Value{}
}
func (vm *VM) call(callee Value, args []Value, caller *environment, line int) Value {
	if receiver, method, ok := methodCallback(callee); ok {
		return vm.callMethod(receiver, method, args, caller, line)
	}
	vm.depth++
	defer func() { vm.depth-- }()
	if vm.maxCallDepth > 0 && vm.depth > vm.maxCallDepth {
		vm.fault(line, "maximum call depth exceeded")
	}
	name := callee.Text()
	var captures map[string]Value
	if callee.Kind == "closure" {
		name = callee.closure.name
		captures = callee.closure.captures
	} else if callee.Kind != "string" {
		vm.fault(line, "value is not callable")
	}
	key := strings.ToLower(strings.TrimPrefix(name, "\\"))
	f, ok := vm.program.Functions[key]
	if !ok {
		short := key
		if v, found, e := vm.builtin(short, args, caller, line); found {
			if e != nil {
				vm.fault(line, "%s(): %v", short, e)
			}
			return v
		}
		vm.fault(line, "call to undefined function %s()", name)
	}
	env := &environment{vars: map[string]Value{}, globalNames: map[string]bool{}, globals: vm.globals, args: args}
	if f.Method && captures["this"].Kind != "phpstruct" {
		vm.fault(line, "method %s requires a struct receiver", f.Name)
	}
	for name, v := range captures {
		env.globalNames[name] = false
		env.vars[name] = v.Clone()
	}
	for i, p := range f.Params {
		env.globalNames[p.Name] = false
		if i < len(args) {
			env.vars[p.Name] = args[i].Clone()
		} else if p.Default != nil {
			env.vars[p.Name] = vm.execute(p.Default, env)
		} else {
			vm.fault(line, "missing argument %d for %s()", i+1, name)
		}
	}
	return vm.execute(f.Code, env)
}
func increment(v Value, delta int64) (Value, error) {
	if v.Kind == "bool" {
		return v, nil
	}
	if v.Kind == "" && delta < 0 {
		return v, nil
	}
	if v.Kind == "string" {
		if _, numeric := numericPrefix(v.S); !numeric {
			if delta < 0 {
				return v, nil
			}
			if v.S == "" {
				return String("1"), nil
			}
			b := []byte(v.S)
			carry := byte('1')
			for i := len(b) - 1; i >= 0; i-- {
				switch {
				case b[i] >= '0' && b[i] < '9', b[i] >= 'a' && b[i] < 'z', b[i] >= 'A' && b[i] < 'Z':
					b[i]++
					return String(string(b)), nil
				case b[i] == '9':
					b[i] = '0'
					carry = '1'
				case b[i] == 'z':
					b[i] = 'a'
					carry = 'a'
				case b[i] == 'Z':
					b[i] = 'A'
					carry = 'A'
				default:
					return v, nil
				}
			}
			return String(string(carry) + string(b)), nil
		}
	}
	return binary("+", v, Int(delta))
}
