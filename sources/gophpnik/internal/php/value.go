package php

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Value represents a PHP scalar, ordered array, closure, goroutine task, or Go struct.
// Integers are always 64 bit.
type Value struct {
	network  *networkResource
	stream   *fileStream
	channel  *goChannel
	socket   *webSocket
	database *boltDB
	Kind     string  `json:"k,omitempty"`
	I        int64   `json:"i,omitempty"`
	F        float64 `json:"f,omitempty"`
	S        string  `json:"s,omitempty"`
	A        *Array  `json:"a,omitempty"`
	closure  *closure
	ref      *reference
	task     *goTask
	object   *goObject
	record   *phpObject
}
type Entry struct {
	Key   Value `json:"key"`
	Value Value `json:"value"`
}
type Array struct {
	Entries []Entry `json:"entries"`
	Next    int64   `json:"next"`
}

func Int(i int64) Value     { return Value{Kind: "int", I: i} }
func Float(f float64) Value { return Value{Kind: "float", F: f} }
func String(s string) Value { return Value{Kind: "string", S: s} }
func Bool(b bool) Value {
	if b {
		return Value{Kind: "bool", I: 1}
	}
	return Value{Kind: "bool"}
}
func NewArray() Value { return Value{Kind: "array", A: &Array{}} }
func (v Value) Clone() Value {
	if v.Kind == "array" && v.A != nil {
		a := &Array{Next: v.A.Next}
		for _, e := range v.A.Entries {
			a.Entries = append(a.Entries, Entry{e.Key, e.Value.Clone()})
		}
		v.A = a
	}
	return v
}
func (v Value) Truth() bool {
	switch v.Kind {
	case "":
		return false
	case "bool", "int":
		return v.I != 0
	case "float":
		return v.F != 0
	case "string":
		return v.S != "" && v.S != "0"
	case "array":
		return v.A != nil && len(v.A.Entries) > 0
	}
	return true
}
func (v Value) Text() string {
	switch v.Kind {
	case "":
		return ""
	case "bool":
		if v.I != 0 {
			return "1"
		}
		return ""
	case "int":
		return strconv.FormatInt(v.I, 10)
	case "float":
		return strconv.FormatFloat(v.F, 'g', 14, 64)
	case "string":
		return v.S
	case "array":
		return "Array"
	case "closure":
		return "Closure"
	case "channel":
		return "GoChannel"
	case "network":
		return v.network.kind
	case "file":
		return "FileStream"
	case "websocket":
		return "WebSocket"
	case "boltdb":
		return "BoltDB"
	case "task":
		return "GoTask"
	case "gostruct":
		return v.object.value.Type().String()
	case "phpstruct":
		return v.record.definition.Name
	}
	return ""
}
func (v Value) Number() float64 {
	switch v.Kind {
	case "int", "bool":
		return float64(v.I)
	case "float":
		return v.F
	case "string":
		n, _ := numericString(v.S, false)
		return n.Number()
	case "array":
		if v.Truth() {
			return 1
		}
	}
	return 0
}
func (v Value) Integer() int64 {
	if v.Kind == "int" || v.Kind == "bool" {
		return v.I
	}
	return int64(v.Number())
}
func numericPrefix(s string) (float64, bool) {
	v, full := numericString(s, true)
	return v.Number(), full
}
func numericString(s string, allowHex bool) (Value, bool) {
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	if s == "" {
		return Int(0), false
	}
	if allowHex && len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		end := 2
		for end < len(s) && strings.ContainsRune("0123456789abcdefABCDEF", rune(s[end])) {
			end++
		}
		if end > 2 {
			if i, err := strconv.ParseInt(s[2:end], 16, 64); err == nil {
				return Int(i), end == len(s)
			}
			var f float64
			for _, c := range s[2:end] {
				digit := strings.IndexRune("0123456789abcdef", c)
				if digit < 0 {
					digit = strings.IndexRune("0123456789ABCDEF", c)
				}
				f = f*16 + float64(digit)
			}
			return Float(f), end == len(s)
		}
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return Int(0), false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		exponent := i
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			i = exponent
		}
	}
	part := s[:i]
	if !strings.ContainsAny(part, ".eE") {
		if n, err := strconv.ParseInt(part, 10, 64); err == nil {
			return Int(n), i == len(s)
		}
	}
	f, _ := strconv.ParseFloat(part, 64)
	return Float(f), i == len(s)
}
func arithmeticNumber(v Value) Value {
	switch v.Kind {
	case "int", "float":
		return v
	case "string":
		n, _ := numericString(v.S, true)
		return n
	default:
		return Int(v.Integer())
	}
}

func arrayKey(v Value) Value {
	switch v.Kind {
	case "int":
		return v
	case "float", "bool":
		return Int(v.Integer())
	case "":
		return String("")
	case "string":
		i, e := strconv.ParseInt(v.S, 10, 64)
		if e == nil && strconv.FormatInt(i, 10) == v.S {
			return Int(i)
		}
		return v
	}
	return String(v.Text())
}
func keyEqual(a, b Value) bool { return a.Kind == b.Kind && a.I == b.I && a.S == b.S }
func (a *Array) Get(k Value) (Value, bool) {
	k = arrayKey(k)
	for _, e := range a.Entries {
		if keyEqual(e.Key, k) {
			return e.Value, true
		}
	}
	return Value{}, false
}
func (a *Array) Set(k, v Value, appendKey bool) {
	if appendKey {
		k = Int(a.Next)
	} else {
		k = arrayKey(k)
	}
	if k.Kind == "int" && k.I >= a.Next {
		a.Next = k.I + 1
	}
	for i := range a.Entries {
		if keyEqual(a.Entries[i].Key, k) {
			a.Entries[i].Value = v
			return
		}
	}
	a.Entries = append(a.Entries, Entry{k, v})
}
func (a *Array) Delete(k Value) {
	k = arrayKey(k)
	for i, e := range a.Entries {
		if keyEqual(e.Key, k) {
			a.Entries = append(a.Entries[:i], a.Entries[i+1:]...)
			return
		}
	}
}
func strictEqual(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case "":
		return true
	case "int", "bool":
		return a.I == b.I
	case "float":
		return a.F == b.F
	case "string":
		return a.S == b.S
	case "closure":
		return a.closure == b.closure
	case "channel":
		return a.channel == b.channel
	case "network":
		return a.network == b.network
	case "file":
		return a.stream == b.stream
	case "websocket":
		return a.socket == b.socket
	case "boltdb":
		return a.database == b.database
	case "task":
		return a.task == b.task
	case "gostruct":
		return a.object.value.Type() == b.object.value.Type() && a.object.value.Addr().Pointer() == b.object.value.Addr().Pointer()
	case "phpstruct":
		return a.record == b.record
	case "array":
		if len(a.A.Entries) != len(b.A.Entries) {
			return false
		}
		for i, e := range a.A.Entries {
			f := b.A.Entries[i]
			if !keyEqual(e.Key, f.Key) || !strictEqual(e.Value, f.Value) {
				return false
			}
		}
		return true
	}
	return false
}
func looseEqual(a, b Value) bool {
	if a.Kind == "bool" || b.Kind == "bool" {
		return a.Truth() == b.Truth()
	}
	if a.Kind == "" || b.Kind == "" {
		if a.Kind == "string" || b.Kind == "string" {
			return a.Text() == b.Text()
		}
		return a.Truth() == b.Truth()
	}
	if a.Kind == "array" || b.Kind == "array" {
		if a.Kind != b.Kind || len(a.A.Entries) != len(b.A.Entries) {
			return false
		}
		for _, e := range a.A.Entries {
			v, ok := b.A.Get(e.Key)
			if !ok || !looseEqual(e.Value, v) {
				return false
			}
		}
		return true
	}
	if a.Kind == "network" || b.Kind == "network" || a.Kind == "file" || b.Kind == "file" || a.Kind == "channel" || b.Kind == "channel" || a.Kind == "websocket" || b.Kind == "websocket" || a.Kind == "boltdb" || b.Kind == "boltdb" || a.Kind == "closure" || b.Kind == "closure" || a.Kind == "task" || b.Kind == "task" || a.Kind == "gostruct" || b.Kind == "gostruct" || a.Kind == "phpstruct" || b.Kind == "phpstruct" {
		return strictEqual(a, b)
	}
	if a.Kind == "string" && b.Kind == "string" {
		af, an := numericPrefix(a.S)
		bf, bn := numericPrefix(b.S)
		if an && bn {
			return af == bf
		}
		return a.S == b.S
	}
	if a.Kind == "int" && b.Kind == "int" {
		return a.I == b.I
	}
	return a.Number() == b.Number()
}
func binary(op string, a, b Value) (Value, error) {
	switch op {
	case ".":
		return String(a.Text() + b.Text()), nil
	case "===":
		return Bool(strictEqual(a, b)), nil
	case "!==":
		return Bool(!strictEqual(a, b)), nil
	case "==":
		return Bool(looseEqual(a, b)), nil
	case "!=", "<>":
		return Bool(!looseEqual(a, b)), nil
	case "xor":
		return Bool(a.Truth() != b.Truth()), nil
	case "<", ">", "<=", ">=":
		cmp := 0
		if looseEqual(a, b) {
			cmp = 0
		} else if a.Kind == "string" && b.Kind == "string" {
			_, an := numericPrefix(a.S)
			_, bn := numericPrefix(b.S)
			if an && bn {
				if a.Number() < b.Number() {
					cmp = -1
				} else {
					cmp = 1
				}
			} else {
				cmp = strings.Compare(a.S, b.S)
			}
		} else if a.Number() < b.Number() {
			cmp = -1
		} else {
			cmp = 1
		}
		switch op {
		case "<":
			return Bool(cmp < 0), nil
		case ">":
			return Bool(cmp > 0), nil
		case "<=":
			return Bool(cmp <= 0), nil
		default:
			return Bool(cmp >= 0), nil
		}
	case "&", "|", "^":
		if a.Kind == "string" && b.Kind == "string" {
			n := len(a.S)
			if op == "|" {
				if len(b.S) > n {
					n = len(b.S)
				}
			} else if len(b.S) < n {
				n = len(b.S)
			}
			out := make([]byte, n)
			for i := range out {
				var x, y byte
				if i < len(a.S) {
					x = a.S[i]
				}
				if i < len(b.S) {
					y = b.S[i]
				}
				switch op {
				case "&":
					out[i] = x & y
				case "|":
					out[i] = x | y
				case "^":
					out[i] = x ^ y
				}
			}
			return String(string(out)), nil
		}
		switch op {
		case "&":
			return Int(a.Integer() & b.Integer()), nil
		case "|":
			return Int(a.Integer() | b.Integer()), nil
		default:
			return Int(a.Integer() ^ b.Integer()), nil
		}
	case "<<", ">>":
		if b.Integer() < 0 {
			return Value{}, fmt.Errorf("negative shift count")
		}
		if op == "<<" {
			return Int(a.Integer() << uint64(b.Integer())), nil
		}
		return Int(a.Integer() >> uint64(b.Integer())), nil
	case "%":
		if b.Integer() == 0 {
			return Value{}, fmt.Errorf("division by zero")
		}
		return Int(a.Integer() % b.Integer()), nil
	case "+":
		if a.Kind == "array" && b.Kind == "array" {
			r := a.Clone()
			for _, e := range b.A.Entries {
				if _, ok := r.A.Get(e.Key); !ok {
					r.A.Set(e.Key, e.Value.Clone(), false)
				}
			}
			return r, nil
		}
	}
	if (a.Kind == "array" || b.Kind == "array") && (op == "+" || op == "-" || op == "*" || op == "/") {
		return Value{}, fmt.Errorf("unsupported operand types for %s", op)
	}
	a, b = arithmeticNumber(a), arithmeticNumber(b)
	x, y := a.Number(), b.Number()
	var z float64
	switch op {
	case "+":
		z = x + y
	case "-":
		z = x - y
	case "*":
		z = x * y
	case "/":
		if y == 0 {
			return Value{}, fmt.Errorf("division by zero")
		}
		z = x / y
	default:
		return Value{}, fmt.Errorf("unknown operator %s", op)
	}
	if a.Kind == "int" && b.Kind == "int" && op != "/" {
		switch op {
		case "+":
			r := a.I + b.I
			if (b.I >= 0 && r >= a.I) || (b.I < 0 && r < a.I) {
				return Int(r), nil
			}
		case "-":
			r := a.I - b.I
			if (b.I >= 0 && r <= a.I) || (b.I < 0 && r > a.I) {
				return Int(r), nil
			}
		case "*":
			if a.I == 0 || b.I == 0 {
				return Int(0), nil
			}
			r := a.I * b.I
			if !(a.I == math.MinInt64 && b.I == -1) && !(b.I == math.MinInt64 && a.I == -1) && r/b.I == a.I {
				return Int(r), nil
			}
		}
	}
	if a.Kind != "float" && b.Kind != "float" && z == math.Trunc(z) && z >= -9223372036854775808.0 && z < 9223372036854775808.0 {
		return Int(int64(z)), nil
	}
	return Float(z), nil
}
func cast(kind string, v Value) Value {
	switch kind {
	case "int", "integer":
		return Int(v.Integer())
	case "float", "double", "real":
		return Float(v.Number())
	case "string":
		return String(v.Text())
	case "bool", "boolean":
		return Bool(v.Truth())
	case "unset":
		return Value{}
	case "array":
		if v.Kind == "array" {
			return v
		}
		r := NewArray()
		if v.Kind != "" {
			r.A.Set(Value{}, v, true)
		}
		return r
	}
	return v
}

// MarshalJSON preserves arbitrary PHP byte strings, including invalid UTF-8.
func (v Value) MarshalJSON() ([]byte, error) {
	type wire struct {
		Kind  string  `json:"k,omitempty"`
		I     int64   `json:"i,omitempty"`
		F     float64 `json:"f,omitempty"`
		Bytes []byte  `json:"s,omitempty"`
		A     *Array  `json:"a,omitempty"`
	}
	return json.Marshal(wire{v.Kind, v.I, v.F, []byte(v.S), v.A})
}
func (v *Value) UnmarshalJSON(data []byte) error {
	type wire struct {
		Kind  string  `json:"k"`
		I     int64   `json:"i"`
		F     float64 `json:"f"`
		Bytes []byte  `json:"s"`
		A     *Array  `json:"a"`
	}
	var w wire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*v = Value{Kind: w.Kind, I: w.I, F: w.F, S: string(w.Bytes), A: w.A}
	return nil
}
