package php

import (
	"fmt"
	"sort"
	"strings"
)

// Struct definitions are immutable bytecode metadata, shared by VM snapshots.
type StructField struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Default Value  `json:"default"`
}
type StructType struct {
	Name    string            `json:"name"`
	Fields  []StructField     `json:"fields"`
	Methods map[string]string `json:"methods"`
}
type phpObject struct {
	definition *StructType
	fields     map[string]Value
}

func (c *compiler) structType(n *node) {
	name := c.qualify(n.text)
	key := strings.ToLower(name)
	if _, exists := c.program.Structs[key]; exists {
		c.fail(n, "cannot redeclare struct "+name)
	}
	d := StructType{Name: name, Methods: map[string]string{}}
	seen := map[string]bool{}
	for _, member := range n.kids {
		if member.kind == "function" {
			method := strings.ToLower(member.text)
			if _, exists := d.Methods[method]; exists {
				c.fail(member, "duplicate method "+member.text)
			}
			copy := *member
			copy.text = "\\" + name + "::" + member.text
			function := c.function(&copy, false)
			f := c.program.Functions[function]
			f.Method = true
			c.program.Functions[function] = f
			d.Methods[method] = function
			continue
		}
		if seen[member.text] {
			c.fail(member, "duplicate field "+member.text)
		}
		seen[member.text] = true
		typ := strings.ToLower(member.names[0])
		var zero Value
		switch typ {
		case "int", "integer":
			typ, zero = "int", Int(0)
		case "float", "double":
			typ, zero = "float", Float(0)
		case "string":
			zero = String("")
		case "bool", "boolean":
			typ, zero = "bool", Bool(false)
		case "array":
			zero = NewArray()
		case "mixed":
		default:
			typ = c.qualify(member.names[0])
		}
		if len(member.kids) > 0 {
			zero = c.structDefault(member.kids[0])
		}
		value, err := checkStructField(typ, zero)
		if err != nil {
			c.fail(member, "field "+member.text+": "+err.Error())
		}
		d.Fields = append(d.Fields, StructField{Name: member.text, Type: typ, Default: value})
	}
	c.program.Structs[key] = d
}

func (c *compiler) structDefault(n *node) Value {
	switch n.kind {
	case "literal":
		return n.value
	case "unary":
		v := c.structDefault(n.kids[0])
		if (n.text == "-" || n.text == "+") && (v.Kind == "int" || v.Kind == "float") {
			if n.text == "+" {
				return v
			}
			result, err := binary("-", Int(0), v)
			if err == nil {
				return result
			}
		}
	case "array":
		v := NewArray()
		for _, pair := range n.kids {
			key := Value{}
			if pair.kids[0] != nil {
				key = c.structDefault(pair.kids[0])
				if key.Kind == "array" {
					c.fail(pair, "invalid field default array key")
				}
			}
			v.A.Set(key, c.structDefault(pair.kids[1]), pair.kids[0] == nil)
		}
		return v
	}
	c.fail(n, "struct field defaults must be literals or literal arrays")
	return Value{}
}

func checkStructField(typ string, v Value) (Value, error) {
	switch typ {
	case "mixed":
		return v.Clone(), nil
	case "int", "bool", "string", "array":
		if v.Kind == typ {
			return v.Clone(), nil
		}
	case "float":
		if v.Kind == "float" {
			return v, nil
		}
		if v.Kind == "int" {
			return Float(float64(v.I)), nil
		}
	default:
		if v.Kind == "" || v.Kind == "phpstruct" && strings.EqualFold(v.record.definition.Name, typ) {
			return v, nil
		}
	}
	return Value{}, fmt.Errorf("expected %s, got %s", typ, valueTypeName(v))
}

func valueTypeName(v Value) string {
	if v.Kind == "" {
		return "null"
	}
	if v.Kind == "phpstruct" {
		return v.record.definition.Name
	}
	return v.Kind
}

func readField(v Value, name string) (Value, error) {
	if v.Kind != "phpstruct" {
		return readGoField(v, name)
	}
	value, ok := v.record.fields[name]
	if !ok {
		return Value{}, fmt.Errorf("unknown field %s.%s", v.record.definition.Name, name)
	}
	return value, nil
}
func writeField(v Value, name string, value Value) error {
	if v.Kind != "phpstruct" {
		return writeGoField(v, name, value)
	}
	for _, f := range v.record.definition.Fields {
		if f.Name != name {
			continue
		}
		x, err := checkStructField(f.Type, value)
		if err != nil {
			return fmt.Errorf("field %s.%s: %w", v.record.definition.Name, name, err)
		}
		v.record.fields[name] = x
		return nil
	}
	return fmt.Errorf("unknown field %s.%s", v.record.definition.Name, name)
}

func (vm *VM) newStruct(name string, args []Value, caller *environment, line int) Value {
	d, ok := vm.program.Structs[strings.ToLower(name)]
	if !ok {
		vm.fault(line, "unknown struct %s", name)
	}
	v := Value{Kind: "phpstruct", record: &phpObject{definition: &d, fields: map[string]Value{}}}
	for _, f := range d.Fields {
		v.record.fields[f.Name] = f.Default.Clone()
	}
	if _, ok := d.Methods["__construct"]; ok {
		vm.callMethod(v, "__construct", args, caller, line)
	} else if len(args) != 0 {
		vm.fault(line, "struct %s has no constructor; expected zero arguments", name)
	}
	return v
}

func (vm *VM) callMethod(receiver Value, name string, args []Value, caller *environment, line int) Value {
	if receiver.Kind == "phpstruct" {
		function, ok := receiver.record.definition.Methods[strings.ToLower(name)]
		if !ok {
			vm.fault(line, "unknown method %s::%s", receiver.record.definition.Name, name)
		}
		callee := Value{Kind: "closure", closure: &closure{name: function, captures: map[string]Value{"this": receiver}}}
		return vm.call(callee, args, caller, line)
	}
	v, err := callGoMethod(receiver, name, args)
	if err != nil {
		vm.fault(line, "%v", err)
	}
	return v
}

func methodCallback(v Value) (Value, string, bool) {
	if v.Kind != "array" || v.A == nil || len(v.A.Entries) != 2 {
		return Value{}, "", false
	}
	obj, ok := v.A.Get(Int(0))
	if !ok {
		return Value{}, "", false
	}
	method, ok := v.A.Get(Int(1))
	if !ok || method.Kind != "string" || (obj.Kind != "phpstruct" && obj.Kind != "gostruct") {
		return Value{}, "", false
	}
	return obj, method.S, true
}

func validateStructMethod(v Value, name string) error {
	if v.Kind == "phpstruct" {
		if _, ok := v.record.definition.Methods[strings.ToLower(name)]; !ok {
			return fmt.Errorf("unknown method %s::%s", v.record.definition.Name, name)
		}
		return nil
	}
	if v.Kind == "gostruct" {
		fn := v.object.value.Addr().MethodByName(name)
		if !fn.IsValid() {
			return fmt.Errorf("unknown Go method %s", name)
		}
		if !goMethodSupported(fn.Type()) {
			return fmt.Errorf("unsupported Go method signature: %s", name)
		}
		return nil
	}
	return fmt.Errorf("method receiver must be a struct")
}

func phpStructFields(v Value) Value {
	fields := NewArray()
	for _, f := range v.record.definition.Fields {
		fields.A.Set(String(f.Name), v.record.fields[f.Name], false)
	}
	return fields
}

func (vm *VM) phpStructHelp(d StructType) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s PHP-defined struct\nConstruct with new %s(...); fields and methods are public.\nFields:\n", d.Name, d.Name)
	for _, f := range d.Fields {
		fmt.Fprintf(&b, "  %s $%s\n", f.Type, f.Name)
	}
	b.WriteString("Methods:\n")
	names := make([]string, 0, len(d.Methods))
	for name := range d.Methods {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		description, err := vm.help(String(d.Methods[name]))
		if err == nil {
			b.WriteString("  " + strings.SplitN(description, "\n", 2)[0] + "\n")
		}
	}
	b.WriteString("Assignments share object identity. Goroutines receive independent copies.\n")
	return b.String()
}
