package php

import (
	"fmt"
	"strconv"
	"strings"
)

type node struct {
	kind, text string
	source     string
	line       int
	value      Value
	kids       []*node
	names      []string
}
type parser struct {
	src string
	ts  []token
	pos int
}

func parse(src string, snippet bool) (root *node, err error) {
	ts, err := lex(src, snippet)
	if err != nil {
		return nil, err
	}
	p := &parser{ts: ts, src: src}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(parseError); ok {
				err = e
				root = nil
			} else {
				panic(r)
			}
		}
	}()
	root = &node{kind: "block"}
	for p.peek().kind != "eof" {
		root.kids = append(root.kids, p.stmt())
	}
	return root, nil
}

type parseError string

func (e parseError) Error() string { return string(e) }
func (p *parser) peek() token      { return p.ts[p.pos] }
func (p *parser) take() token {
	t := p.peek()
	if t.kind != "eof" {
		p.pos++
	}
	return t
}
func (p *parser) accept(k string) bool {
	if p.peek().kind == k {
		p.take()
		return true
	}
	return false
}
func (p *parser) fail(format string, a ...any) {
	panic(parseError(fmt.Sprintf("line %d: %s", p.peek().line, fmt.Sprintf(format, a...))))
}
func (p *parser) need(k string) token {
	if p.peek().kind != k {
		p.fail("expected %s, got %q", k, p.peek().text)
	}
	return p.take()
}
func (p *parser) semi() {
	if !p.accept(";") && p.peek().kind != "eof" && p.peek().kind != "}" {
		p.fail("expected semicolon")
	}
}
func (p *parser) stmt() *node {
	t := p.peek()
	// Contextual keyword: ordinary PHP functions named import remain valid.
	if t.kind == "name" && strings.EqualFold(t.text, "import") && p.pos+1 < len(p.ts) && (p.ts[p.pos+1].kind == "string" || p.ts[p.pos+1].kind == "dstring") {
		t.kind = "go_import"
	}
	if t.kind == "name" && strings.EqualFold(t.text, "struct") && p.pos+1 < len(p.ts) && p.ts[p.pos+1].kind == "name" {
		t.kind = "struct"
	}
	n := &node{kind: t.kind, line: t.line}
	switch t.kind {
	case "struct":
		p.take()
		n.text = p.need("name").text
		p.need("{")
		for p.peek().kind != "}" {
			if p.peek().kind == "eof" {
				p.fail("unclosed struct")
			}
			if p.peek().kind == "name" && strings.EqualFold(p.peek().text, "public") {
				p.take()
			}
			if p.accept("function") {
				method := &node{kind: "function", text: p.need("name").text, line: p.peek().line}
				p.functionTail(method)
				n.kids = append(n.kids, method)
				continue
			}
			field := &node{kind: "field", line: p.peek().line, names: []string{"mixed"}}
			if p.peek().kind == "name" || p.peek().kind == "array" {
				field.names[0] = p.take().text
			}
			field.text = p.need("var").text
			if p.accept("=") {
				field.kids = []*node{p.expr(0)}
			}
			p.need(";")
			n.kids = append(n.kids, field)
		}
		p.take()
	case "go_import":
		p.take()
		path := p.expr(0)
		if path.kind != "literal" || path.value.Kind != "string" {
			p.fail("Go import requires a literal package path")
		}
		n.text = path.value.S
		if p.accept("as") {
			n.names = []string{p.need("name").text}
		}
		p.need(";")
	case ";":
		p.take()
		n.kind = "block"
	case "{":
		p.take()
		n.kind = "block"
		for p.peek().kind != "}" {
			if p.peek().kind == "eof" {
				p.fail("unclosed block")
			}
			n.kids = append(n.kids, p.stmt())
		}
		p.take()
	case "html":
		p.take()
		n.kind = "echo"
		n.kids = []*node{{kind: "literal", value: String(t.text), line: t.line}}
	case "echo":
		p.take()
		for {
			n.kids = append(n.kids, p.expr(0))
			if !p.accept(",") {
				break
			}
		}
		p.semi()
	case "if", "elseif":
		p.take()
		n.kind = "if"
		p.need("(")
		n.kids = append(n.kids, p.expr(0))
		p.need(")")
		n.kids = append(n.kids, p.stmt())
		if p.accept("else") {
			n.kids = append(n.kids, p.stmt())
		} else if p.peek().kind == "elseif" {
			n.kids = append(n.kids, p.stmt())
		}
	case "while":
		p.take()
		p.need("(")
		n.kids = append(n.kids, p.expr(0))
		p.need(")")
		n.kids = append(n.kids, p.stmt())
	case "do":
		p.take()
		n.kids = append(n.kids, p.stmt())
		p.need("while")
		p.need("(")
		n.kids = append(n.kids, p.expr(0))
		p.need(")")
		p.semi()
	case "for":
		p.take()
		p.need("(")
		n.kids = append(n.kids, p.exprList(";"))
		p.need(";")
		n.kids = append(n.kids, p.exprList(";"))
		p.need(";")
		n.kids = append(n.kids, p.exprList(")"))
		p.need(")")
		n.kids = append(n.kids, p.stmt())
	case "foreach":
		p.take()
		p.need("(")
		n.kids = append(n.kids, p.expr(0))
		p.need("as")
		first := p.need("var").text
		n.names = []string{"", first}
		if p.accept("=>") {
			n.names = []string{first, p.need("var").text}
		}
		p.need(")")
		n.kids = append(n.kids, p.stmt())
	case "function":
		p.take()
		n.text = p.need("name").text
		p.functionTail(n)
		n.source = p.src[t.start:p.ts[p.pos-1].end]
	case "return":
		p.take()
		if p.peek().kind != ";" && p.peek().kind != "}" && p.peek().kind != "eof" {
			n.kids = append(n.kids, p.expr(0))
		}
		p.semi()
	case "break", "continue":
		p.take()
		n.text = "1"
		if p.peek().kind == "number" {
			n.text = p.take().text
		}
		p.semi()
	case "global":
		p.take()
		for {
			n.names = append(n.names, p.need("var").text)
			if !p.accept(",") {
				break
			}
		}
		p.semi()
	case "unset":
		p.take()
		p.need("(")
		for {
			n.kids = append(n.kids, p.expr(0))
			if !p.accept(",") {
				break
			}
		}
		p.need(")")
		p.semi()
	case "namespace":
		p.take()
		n.text = strings.Trim(p.need("name").text, "\\")
		p.need(";")
	case "const":
		p.take()
		n.text = p.need("name").text
		p.need("=")
		n.kids = append(n.kids, p.expr(0))
		p.semi()
	case "switch":
		p.take()
		p.need("(")
		n.kids = append(n.kids, p.expr(0))
		p.need(")")
		p.need("{")
		for p.peek().kind != "}" {
			c := &node{kind: p.take().kind, line: p.peek().line}
			if c.kind == "case" {
				c.kids = append(c.kids, p.expr(0))
			} else if c.kind != "default" {
				p.fail("expected case or default")
			}
			if !p.accept(":") {
				p.need(";")
			}
			b := &node{kind: "block"}
			for p.peek().kind != "case" && p.peek().kind != "default" && p.peek().kind != "}" {
				if p.peek().kind == "eof" {
					p.fail("unclosed switch")
				}
				b.kids = append(b.kids, p.stmt())
			}
			c.kids = append(c.kids, b)
			n.kids = append(n.kids, c)
		}
		p.take()
	case "class", "try", "throw", "use":
		p.fail("%s is not implemented by this runtime", t.text)
	default:
		n.kind = "expr"
		expression := p.expr(0)
		if expression.kind == "name" {
			expression = &node{kind: "call", kids: []*node{expression}, line: t.line}
		} else if t.kind == "string" || t.kind == "dstring" {
			call := &node{kind: "call", line: t.line, kids: []*node{{kind: "name", text: "\\printf", line: t.line}, expression}}
			for p.accept(",") {
				call.kids = append(call.kids, p.expr(0))
			}
			expression = call
		}
		n.kids = []*node{expression}
		p.semi()
	}
	return n
}
func (p *parser) exprList(end string) *node {
	n := &node{kind: "list", line: p.peek().line}
	if p.peek().kind != end {
		for {
			n.kids = append(n.kids, p.expr(0))
			if !p.accept(",") {
				break
			}
		}
	}
	return n
}

// PHP 5.x: concatenation and addition have equal precedence; ternary is left associative.
var prec = map[string]int{"or": 1, "xor": 2, "and": 3, "=": 4, "+=": 4, "-=": 4, "*=": 4, "/=": 4, "%=": 4, ".=": 4, "&=": 4, "|=": 4, "^=": 4, "<<=": 4, ">>=": 4, "?": 5, "||": 6, "&&": 7, "|": 8, "^": 9, "&": 10, "==": 11, "!=": 11, "<>": 11, "===": 11, "!==": 11, "<": 12, ">": 12, "<=": 12, ">=": 12, "<<": 13, ">>": 13, "+": 14, "-": 14, ".": 14, "*": 15, "/": 15, "%": 15}

func (p *parser) expr(min int) *node {
	t := p.take()
	n := &node{kind: t.kind, text: t.text, line: t.line}
	switch t.kind {
	case "new":
		n.kind = "struct_new"
		n.text = p.need("name").text
		if p.accept("(") {
			if p.peek().kind != ")" {
				for {
					n.kids = append(n.kids, p.expr(0))
					if !p.accept(",") {
						break
					}
				}
			}
			p.need(")")
		}
	case "number":
		n.kind = "literal"
		if strings.ContainsAny(t.text, ".eE") && !strings.HasPrefix(strings.ToLower(t.text), "0x") {
			f, e := strconv.ParseFloat(t.text, 64)
			if e != nil {
				p.fail("invalid number")
			}
			n.value = Float(f)
		} else {
			base := 10
			if len(t.text) > 1 && t.text[0] == '0' {
				base = 0
			}
			v, e := strconv.ParseInt(t.text, base, 64)
			if e != nil {
				p.fail("invalid integer %q", t.text)
			}
			n.value = Int(v)
		}
	case "string":
		n.kind = "literal"
		n.value = String(decodeSingle(t.text))
	case "dstring":
		n = p.interpolated(t)
	case "true", "false":
		n.kind = "literal"
		n.value = Bool(t.kind == "true")
	case "null":
		n.kind = "literal"
	case "var", "name":
	case "(":
		if (p.peek().kind == "name" || p.peek().kind == "array" || p.peek().kind == "unset") && p.pos+1 < len(p.ts) && p.ts[p.pos+1].kind == ")" && strings.Contains("|int|integer|float|double|real|string|bool|boolean|array|unset|", "|"+strings.ToLower(p.peek().text)+"|") {
			n.kind = "cast"
			n.text = strings.ToLower(p.take().text)
			p.take()
			n.kids = []*node{p.expr(16)}
		} else {
			n = p.expr(0)
			p.need(")")
		}
	case "array", "[":
		n.kind = "array"
		end := "]"
		if t.kind == "array" {
			p.need("(")
			end = ")"
		}
		if p.peek().kind != end {
			for {
				a := p.expr(0)
				pair := &node{kind: "pair", kids: []*node{nil, a}, line: a.line}
				if p.accept("=>") {
					pair.kids = []*node{a, p.expr(0)}
				}
				n.kids = append(n.kids, pair)
				if !p.accept(",") || p.peek().kind == end {
					break
				}
			}
		}
		p.need(end)
	case "!", "~", "+", "-", "++", "--":
		n.kind = "unary"
		n.kids = []*node{p.expr(16)}
	case "print":
		n.kind = "print"
		n.kids = []*node{p.expr(4)}
	case "isset", "empty":
		p.need("(")
		n.kids = append(n.kids, p.expr(0))
		for p.accept(",") {
			n.kids = append(n.kids, p.expr(0))
		}
		p.need(")")
		if t.kind == "empty" && len(n.kids) != 1 {
			p.fail("empty expects one argument")
		}
	case "exit", "die":
		n.kind = "exit"
		if p.accept("(") {
			if p.peek().kind != ")" {
				n.kids = append(n.kids, p.expr(0))
			}
			p.need(")")
		} else if p.peek().kind != ";" && p.peek().kind != "eof" {
			n.kids = append(n.kids, p.expr(4))
		}
	case "function":
		n.kind = "closure"
		p.functionTail(n)
	case "include", "require", "include_once", "require_once":
		p.fail("%s is not implemented; compile a single source file", t.text)
	default:
		p.fail("unexpected %q in expression (feature may be unsupported)", t.text)
	}
	for {
		op := p.peek()
		if op.kind == "->" {
			p.take()
			n = &node{kind: "property", text: p.need("name").text, kids: []*node{n}, line: op.line}
			continue
		}
		if op.kind == "::" {
			p.take()
			n = &node{kind: "go_member", text: p.need("name").text, kids: []*node{n}, line: op.line}
			continue
		}
		if op.kind == "(" {
			p.take()
			call := &node{kind: "call", kids: []*node{n}, line: op.line}
			if p.peek().kind != ")" {
				for {
					call.kids = append(call.kids, p.expr(0))
					if !p.accept(",") {
						break
					}
				}
			}
			p.need(")")
			n = call
			continue
		}
		if op.kind == "[" {
			p.take()
			var idx *node
			if p.peek().kind != "]" {
				idx = p.expr(0)
			}
			p.need("]")
			n = &node{kind: "index", kids: []*node{n, idx}, line: op.line}
			continue
		}
		if op.kind == "++" || op.kind == "--" {
			p.take()
			n = &node{kind: "post", text: op.kind, kids: []*node{n}, line: op.line}
			continue
		}
		// Contextual operator: select() remains a valid ordinary function name.
		if op.kind == "name" && strings.EqualFold(op.text, "select") {
			const selectPrecedence = 16
			if selectPrecedence < min {
				break
			}
			p.take()
			n = &node{kind: "index", kids: []*node{n, p.expr(selectPrecedence + 1)}, line: op.line}
			continue
		}
		bp, ok := prec[op.kind]
		if !ok || bp < min {
			break
		}
		p.take()
		if op.kind == "?" {
			var yes *node
			if p.peek().kind != ":" {
				yes = p.expr(0)
			}
			p.need(":")
			n = &node{kind: "ternary", kids: []*node{n, yes, p.expr(bp + 1)}, line: op.line}
			continue
		}
		rightMin := bp + 1
		kind := "binary"
		if bp == 4 {
			rightMin = bp
			kind = "assign"
		}
		n = &node{kind: kind, text: op.kind, kids: []*node{n, p.expr(rightMin)}, line: op.line}
	}
	return n
}
func (p *parser) functionTail(n *node) {
	p.need("(")
	params := &node{kind: "params"}
	if p.peek().kind != ")" {
		for {
			t := p.need("var")
			a := &node{kind: "param", text: t.text, line: t.line}
			if p.accept("=") {
				a.kids = []*node{p.expr(0)}
			}
			params.kids = append(params.kids, a)
			if !p.accept(",") {
				break
			}
		}
	}
	p.need(")")
	if n.kind == "closure" && p.accept("use") {
		p.need("(")
		for {
			n.names = append(n.names, p.need("var").text)
			if !p.accept(",") {
				break
			}
		}
		p.need(")")
	}
	if p.peek().kind != "{" {
		p.fail("expected function body")
	}
	n.kids = []*node{params, p.stmt()}
}
func decodeSingle(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\\' || s[i+1] == '\'') {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
func (p *parser) interpolated(t token) *node {
	var parts []*node
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			parts = append(parts, &node{kind: "literal", value: String(b.String()), line: t.line})
			b.Reset()
		}
	}
	s := t.text
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'v':
				b.WriteByte('\v')
			case 'f':
				b.WriteByte('\f')
			case '\\', '"', '$':
				b.WriteByte(s[i])
			default:
				if s[i] >= '0' && s[i] <= '7' {
					end := i + 1
					for end < len(s) && end < i+3 && s[end] >= '0' && s[end] <= '7' {
						end++
					}
					value, _ := strconv.ParseUint(s[i:end], 8, 16)
					b.WriteByte(byte(value))
					i = end - 1
				} else if s[i] == 'x' || s[i] == 'X' {
					end := i + 1
					for end < len(s) && end < i+3 && strings.ContainsRune("0123456789abcdefABCDEF", rune(s[end])) {
						end++
					}
					if end > i+1 {
						value, _ := strconv.ParseUint(s[i+1:end], 16, 8)
						b.WriteByte(byte(value))
						i = end - 1
					} else {
						b.WriteByte('\\')
						b.WriteByte(s[i])
					}
				} else {
					b.WriteByte('\\')
					b.WriteByte(s[i])
				}
			}
			i++
			continue
		}
		brace := s[i] == '{' && i+1 < len(s) && s[i+1] == '$'
		start := i
		if brace {
			i++
		}
		if s[i] == '$' && i+1 < len(s) && identStart(s[i+1]) {
			j := i + 2
			for j < len(s) && identPart(s[j]) {
				j++
			}
			name := s[i+1 : j]
			if brace {
				if j >= len(s) || s[j] != '}' {
					p.fail("only {$variable} interpolation is supported")
				}
				j++
			}
			flush()
			parts = append(parts, &node{kind: "var", text: name, line: t.line})
			i = j
			continue
		}
		i = start
		b.WriteByte(s[i])
		i++
	}
	flush()
	if len(parts) == 0 {
		return &node{kind: "literal", value: String(""), line: t.line}
	}
	n := parts[0]
	for _, q := range parts[1:] {
		n = &node{kind: "binary", text: ".", kids: []*node{n, q}, line: t.line}
	}
	return n
}
