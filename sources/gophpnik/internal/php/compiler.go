package php

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const BytecodeVersion = 5

// Program is portable bytecode. Native executables embed it alongside the VM.
type Program struct {
	Version   int                   `json:"version"`
	File      string                `json:"file"`
	Main      []Instruction         `json:"main"`
	Functions map[string]Function   `json:"functions"`
	GoImports []string              `json:"go_imports,omitempty"`
	Structs   map[string]StructType `json:"structs,omitempty"`
}
type Instruction struct {
	Op   string `json:"op"`
	S    string `json:"s,omitempty"`
	N    int    `json:"n,omitempty"`
	V    Value  `json:"v,omitempty"`
	Line int    `json:"line,omitempty"`
}
type Parameter struct {
	Name    string        `json:"name"`
	Default []Instruction `json:"default,omitempty"`
}
type Function struct {
	Source   string        `json:"source,omitempty"`
	Method   bool          `json:"method,omitempty"`
	Name     string        `json:"name"`
	Params   []Parameter   `json:"params"`
	Captures []string      `json:"captures,omitempty"`
	Code     []Instruction `json:"code"`
}
type compiler struct {
	program              *Program
	code                 []Instruction
	namespace            string
	loops                []*loop
	iter, closureID      int
	functionName         string
	goAliases            map[string]map[string]string
	replaceableFunctions map[string]bool
}
type loop struct {
	breaks, continues []int
	continueAt        int
}
type compileError string

func (e compileError) Error() string { return string(e) }
func Compile(source, filename string, snippet bool) (prog *Program, err error) {
	root, err := parse(source, snippet)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(compileError); ok {
				prog = nil
				err = e
			} else {
				panic(r)
			}
		}
	}()
	prog = &Program{Version: BytecodeVersion, File: filename, Functions: map[string]Function{}}
	c := &compiler{program: prog, goAliases: map[string]map[string]string{}}
	c.compileRoot(root)
	return prog, nil
}

func (c *compiler) compileRoot(root *node) {
	if c.program.Structs == nil {
		c.program.Structs = map[string]StructType{}
	}
	initialNamespace := c.namespace
	// Imports are static and visible to functions regardless of declaration order.
	for _, n := range root.kids {
		if n.kind == "namespace" {
			c.namespace = n.text
		}
		if n.kind == "go_import" {
			c.addGoImport(n)
		}
	}
	c.namespace = initialNamespace
	// Top-level named functions are available before their declaration.
	for _, n := range root.kids {
		if n.kind == "namespace" {
			c.namespace = n.text
		}
		if n.kind == "function" {
			c.function(n, false)
		}
		if n.kind == "struct" {
			c.structType(n)
		}
	}
	c.namespace = initialNamespace
	for _, n := range root.kids {
		if n.kind != "function" && n.kind != "go_import" && n.kind != "struct" {
			c.stmt(n)
		}
	}
	c.emit("push", "", 0, Value{}, 0)
	c.emit("return", "", 0, Value{}, 0)
	c.program.Main = c.code
}

func (p *Program) Marshal() ([]byte, error) { return json.Marshal(p) }
func Decode(data []byte) (*Program, error) {
	var p Program
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	if p.Version < 1 || p.Version > BytecodeVersion {
		return nil, fmt.Errorf("unsupported bytecode version %d", p.Version)
	}
	return &p, nil
}
func (c *compiler) emit(op, s string, n int, v Value, line int) int {
	c.code = append(c.code, Instruction{op, s, n, v, line})
	return len(c.code) - 1
}
func (c *compiler) op(op string, n *node) int { return c.emit(op, n.text, 0, Value{}, n.line) }
func (c *compiler) patch(at, to int)          { c.code[at].N = to }
func (c *compiler) fail(n *node, s string) {
	panic(compileError(fmt.Sprintf("line %d: %s", n.line, s)))
}
func (c *compiler) qualify(name string) string {
	if strings.HasPrefix(name, "\\") {
		return strings.TrimPrefix(name, "\\")
	}
	if c.namespace != "" {
		return c.namespace + "\\" + name
	}
	return name
}
func (c *compiler) stmt(n *node) {
	switch n.kind {
	case "block":
		for _, k := range n.kids {
			c.stmt(k)
		}
	case "expr":
		c.expr(n.kids[0])
		c.op("pop", n)
	case "echo":
		for _, k := range n.kids {
			c.expr(k)
			c.op("echo", n)
		}
	case "if":
		c.expr(n.kids[0])
		j := c.op("jfalse", n)
		c.stmt(n.kids[1])
		if len(n.kids) > 2 {
			end := c.op("jump", n)
			c.patch(j, len(c.code))
			c.stmt(n.kids[2])
			c.patch(end, len(c.code))
		} else {
			c.patch(j, len(c.code))
		}
	case "while":
		start := len(c.code)
		c.expr(n.kids[0])
		end := c.op("jfalse", n)
		l := c.beginLoop()
		c.stmt(n.kids[1])
		c.emit("jump", "", start, Value{}, n.line)
		c.patch(end, len(c.code))
		c.endLoop(l, start)
	case "do":
		start := len(c.code)
		l := c.beginLoop()
		c.stmt(n.kids[0])
		cont := len(c.code)
		c.expr(n.kids[1])
		c.emit("jtrue", "", start, Value{}, n.line)
		c.endLoop(l, cont)
	case "for":
		c.list(n.kids[0], false)
		start := len(c.code)
		c.list(n.kids[1], true)
		end := c.op("jfalse", n)
		l := c.beginLoop()
		c.stmt(n.kids[3])
		cont := len(c.code)
		c.list(n.kids[2], false)
		c.emit("jump", "", start, Value{}, n.line)
		c.patch(end, len(c.code))
		c.endLoop(l, cont)
	case "foreach":
		for _, name := range n.names {
			if name == "this" {
				c.fail(n, "cannot assign to $this")
			}
		}
		id := c.iter
		c.iter++
		c.expr(n.kids[0])
		c.emit("iter_init", "", id, Value{}, n.line)
		start := len(c.code)
		c.emit("iter_next", strings.Join(n.names, "\x00"), id, Value{}, n.line)
		end := c.op("jfalse", n)
		l := c.beginLoop()
		c.stmt(n.kids[1])
		c.emit("jump", "", start, Value{}, n.line)
		c.patch(end, len(c.code))
		c.endLoop(l, start)
	case "break", "continue":
		depth, e := strconv.Atoi(n.text)
		if e != nil || depth < 1 || depth > len(c.loops) {
			c.fail(n, "invalid "+n.kind+" level")
		}
		l := c.loops[len(c.loops)-depth]
		j := c.op("jump", n)
		if n.kind == "break" {
			l.breaks = append(l.breaks, j)
		} else {
			l.continues = append(l.continues, j)
		}
	case "return":
		if len(n.kids) > 0 {
			c.expr(n.kids[0])
		} else {
			c.emit("push", "", 0, Value{}, n.line)
		}
		c.op("return", n)
	case "global":
		for _, name := range n.names {
			if name == "this" {
				c.fail(n, "cannot use $this as a global")
			}
			c.emit("global", name, 0, Value{}, n.line)
		}
	case "unset":
		for _, k := range n.kids {
			base := k
			for base.kind == "index" {
				base = base.kids[0]
			}
			if base.kind == "property" {
				c.fail(k, "cannot unset struct fields; assign a zero value instead")
			}
			c.lvalue(k)
			c.op("unset", n)
		}
	case "namespace":
		c.namespace = n.text
	case "const":
		c.expr(n.kids[0])
		c.emit("define", c.qualify(n.text), 0, Value{}, n.line)
	case "struct":
		c.fail(n, "struct declarations must be at file top level")
	case "function":
		c.fail(n, "conditional and nested function declarations are not implemented")
	case "go_import":
		c.fail(n, "Go imports must be at file top level")
	case "switch":
		c.expr(n.kids[0])
		id := c.iter
		c.iter++
		temp := fmt.Sprintf("\x00switch%d", id)
		c.emit("temp", temp, 0, Value{}, n.line)
		jumps := make([]int, len(n.kids)-1)
		defaultIdx := -1
		for i, k := range n.kids[1:] {
			if k.kind == "default" {
				if defaultIdx != -1 {
					c.fail(k, "duplicate default")
				}
				defaultIdx = i
				jumps[i] = -1
				continue
			}
			c.emit("load", temp, 0, Value{}, n.line)
			c.expr(k.kids[0])
			c.emit("binary", "==", 0, Value{}, k.line)
			jumps[i] = c.op("jtrue", k)
		}
		fallback := c.op("jump", n)
		l := c.beginLoop()
		for i, k := range n.kids[1:] {
			if i == defaultIdx {
				c.patch(fallback, len(c.code))
			} else {
				c.patch(jumps[i], len(c.code))
			}
			c.stmt(k.kids[len(k.kids)-1])
		}
		if defaultIdx == -1 {
			c.patch(fallback, len(c.code))
		}
		c.endLoop(l, len(c.code))
	default:
		c.fail(n, "unsupported statement "+n.kind)
	}
}
func (c *compiler) beginLoop() *loop { l := &loop{}; c.loops = append(c.loops, l); return l }
func (c *compiler) endLoop(l *loop, cont int) {
	for _, j := range l.breaks {
		c.patch(j, len(c.code))
	}
	for _, j := range l.continues {
		c.patch(j, cont)
	}
	c.loops = c.loops[:len(c.loops)-1]
}
func (c *compiler) list(n *node, keep bool) {
	if len(n.kids) == 0 && keep {
		c.emit("push", "", 0, Bool(true), n.line)
	}
	for i, k := range n.kids {
		c.expr(k)
		if !keep || i < len(n.kids)-1 {
			c.op("pop", n)
		}
	}
}
func (c *compiler) lvalue(n *node) {
	switch n.kind {
	case "property":
		if readableVariable(n.kids[0]) && !(n.kids[0].kind == "var" && n.kids[0].text == "this") {
			c.lvalue(n.kids[0])
			c.emit("ref_property", n.text, 0, Value{}, n.line)
		} else {
			c.expr(n.kids[0])
			c.emit("ref_field", n.text, 0, Value{}, n.line)
		}
	case "var":
		if n.text == "this" {
			c.fail(n, "cannot assign to $this")
		}
		c.op("ref", n)
	case "index":
		c.lvalue(n.kids[0])
		if n.kids[1] == nil {
			c.op("ref_append", n)
		} else {
			c.expr(n.kids[1])
			c.op("ref_index", n)
		}
	default:
		c.fail(n, "expression is not assignable")
	}
}
func (c *compiler) expr(n *node) {
	switch n.kind {
	case "struct_new":
		for _, arg := range n.kids {
			c.expr(arg)
		}
		c.emit("struct_new", c.qualify(n.text), len(n.kids), Value{}, n.line)
	case "property":
		c.expr(n.kids[0])
		c.emit("go_field", n.text, 0, Value{}, n.line)
	case "literal":
		c.emit("push", "", 0, n.value, n.line)
	case "var":
		c.op("load", n)
	case "name":
		switch strings.ToLower(n.text) {
		case "__file__":
			c.emit("push", "", 0, String(c.program.File), n.line)
		case "__dir__":
			c.emit("push", "", 0, String(filepath.Dir(c.program.File)), n.line)
		case "__line__":
			c.emit("push", "", 0, Int(int64(n.line)), n.line)
		case "__function__":
			c.emit("function_name", c.functionName, 0, Value{}, n.line)
		case "__namespace__":
			c.emit("push", "", 0, String(c.namespace), n.line)
		default:
			fallback := 0
			if c.namespace != "" && !strings.Contains(n.text, "\\") {
				fallback = 1
			}
			c.emit("constant", c.qualify(n.text), fallback, Value{}, n.line)
		}
	case "array":
		c.op("array", n)
		for _, pair := range n.kids {
			if pair.kids[0] == nil {
				c.expr(pair.kids[1])
				c.op("array_append", pair)
			} else {
				c.expr(pair.kids[0])
				c.expr(pair.kids[1])
				c.op("array_set", pair)
			}
		}
	case "index":
		if n.kids[1] == nil {
			c.fail(n, "cannot read an array append expression")
		}
		c.expr(n.kids[0])
		c.expr(n.kids[1])
		c.op("index", n)
	case "assign":
		c.lvalue(n.kids[0])
		if n.text != "=" {
			c.op("dup", n)
			c.op("get", n)
		}
		c.expr(n.kids[1])
		if n.text != "=" {
			c.emit("binary", strings.TrimSuffix(n.text, "="), 0, Value{}, n.line)
		}
		c.op("set", n)
	case "binary":
		if n.text == "&&" || n.text == "and" || n.text == "||" || n.text == "or" {
			c.expr(n.kids[0])
			c.emit("cast", "bool", 0, Value{}, n.line)
			c.op("dup", n)
			op := "jfalse"
			if n.text == "||" || n.text == "or" {
				op = "jtrue"
			}
			j := c.op(op, n)
			c.op("pop", n)
			c.expr(n.kids[1])
			c.emit("cast", "bool", 0, Value{}, n.line)
			c.patch(j, len(c.code))
		} else {
			c.expr(n.kids[0])
			c.expr(n.kids[1])
			c.op("binary", n)
		}
	case "unary", "post":
		if n.text == "++" || n.text == "--" {
			c.lvalue(n.kids[0])
			post := 0
			if n.kind == "post" {
				post = 1
			}
			c.emit("inc", n.text, post, Value{}, n.line)
		} else {
			c.expr(n.kids[0])
			c.op("unary", n)
		}
	case "cast":
		c.expr(n.kids[0])
		c.op("cast", n)
	case "ternary":
		c.expr(n.kids[0])
		if n.kids[1] == nil {
			c.op("dup", n)
			j := c.op("jtrue", n)
			c.op("pop", n)
			c.expr(n.kids[2])
			c.patch(j, len(c.code))
		} else {
			j := c.op("jfalse", n)
			c.expr(n.kids[1])
			end := c.op("jump", n)
			c.patch(j, len(c.code))
			c.expr(n.kids[2])
			c.patch(end, len(c.code))
		}
	case "call":
		if n.kids[0].kind == "property" {
			c.expr(n.kids[0].kids[0])
			for _, k := range n.kids[1:] {
				c.expr(k)
			}
			c.emit("go_method", n.kids[0].text, len(n.kids)-1, Value{}, n.line)
			break
		}
		if n.kids[0].kind == "go_member" {
			symbol := c.goSymbol(n.kids[0], true)
			for _, k := range n.kids[1:] {
				c.expr(k)
			}
			c.emit("go_call", symbol, len(n.kids)-1, Value{}, n.line)
			break
		}
		fallback := ""
		if n.kids[0].kind == "name" {
			if c.namespace != "" && !strings.Contains(n.kids[0].text, "\\") {
				fallback = n.kids[0].text
			}
			c.emit("function_name", c.qualify(n.kids[0].text), 0, Value{}, n.line)
		} else {
			c.expr(n.kids[0])
		}
		for _, k := range n.kids[1:] {
			c.expr(k)
		}
		c.emit("call", fallback, len(n.kids)-1, Value{}, n.line)
	case "go_member":
		c.emit("go_constant", c.goSymbol(n, false), 0, Value{}, n.line)
	case "print":
		c.expr(n.kids[0])
		c.op("echo", n)
		c.emit("push", "", 0, Int(1), n.line)
	case "isset":
		var ends []int
		for i, k := range n.kids {
			if !readableVariable(k) {
				c.fail(k, "isset requires a variable")
			}
			c.expr(k)
			c.op("is_set", n)
			if i < len(n.kids)-1 {
				c.op("dup", n)
				ends = append(ends, c.op("jfalse", n))
				c.op("pop", n)
			}
		}
		for _, j := range ends {
			c.patch(j, len(c.code))
		}
	case "empty":
		if !readableVariable(n.kids[0]) {
			c.fail(n, "empty requires a variable in PHP 5.3")
		}
		c.expr(n.kids[0])
		c.emit("unary", "!", 0, Value{}, n.line)
	case "exit":
		if len(n.kids) > 0 {
			c.expr(n.kids[0])
		} else {
			c.emit("push", "", 0, Value{}, n.line)
		}
		c.op("exit", n)
	case "closure":
		name := c.function(n, true)
		c.emit("closure", name, 0, Value{}, n.line)
	default:
		c.fail(n, "unsupported expression "+n.kind)
	}
}
func (c *compiler) function(n *node, anonymous bool) string {
	name := c.qualify(n.text)
	if anonymous {
		name = fmt.Sprintf("\x00closure%d", len(c.program.Functions))
	}
	key := strings.ToLower(name)
	if _, exists := c.program.Functions[key]; exists {
		if anonymous || !c.replaceableFunctions[key] {
			c.fail(n, "cannot redeclare function "+name)
		}
	}
	delete(c.replaceableFunctions, key)
	c.program.Functions[key] = Function{} // Reserve the ID before compiling nested closures.
	child := &compiler{program: c.program, namespace: c.namespace, functionName: name, goAliases: c.goAliases}
	f := Function{Name: name, Captures: n.names}
	if !anonymous && n.source != "" {
		var source strings.Builder
		if c.namespace != "" {
			fmt.Fprintf(&source, "namespace %s;\n", c.namespace)
		}
		aliases := c.goAliases[c.namespace]
		names := make([]string, 0, len(aliases))
		for alias := range aliases {
			names = append(names, alias)
		}
		sort.Strings(names)
		for _, alias := range names {
			fmt.Fprintf(&source, "import %q as %s;\n", aliases[alias], alias)
		}
		source.WriteString(n.source)
		source.WriteByte('\n')
		f.Source = source.String()
	}
	optional := false
	for _, p := range n.kids[0].kids {
		if p.text == "this" {
			c.fail(p, "$this cannot be a parameter")
		}
		for _, old := range f.Params {
			if old.Name == p.text {
				c.fail(p, "duplicate parameter")
			}
		}
		param := Parameter{Name: p.text}
		if len(p.kids) > 0 {
			optional = true
			d := &compiler{program: c.program, namespace: c.namespace, goAliases: c.goAliases}
			d.expr(p.kids[0])
			d.op("return", p)
			param.Default = d.code
		} else if optional {
			c.fail(p, "required parameter after optional parameter is not supported")
		}
		f.Params = append(f.Params, param)
	}
	child.stmt(n.kids[1])
	child.emit("push", "", 0, Value{}, n.line)
	child.op("return", n)
	f.Code = child.code
	c.program.Functions[key] = f
	return key
}

func readableVariable(n *node) bool {
	return n.kind == "var" || n.kind == "property" || n.kind == "index" && n.kids[1] != nil && readableVariable(n.kids[0])
}
