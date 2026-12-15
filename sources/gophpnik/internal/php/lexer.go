package php

import (
	"fmt"
	"strings"
	"unicode"
)

type token struct {
	kind, text string
	line       int
	start, end int
}

type lexer struct {
	src       string
	pos, line int
	inPHP     bool
	out       []token
}

func lex(src string, snippet bool) ([]token, error) {
	l := lexer{src: src, line: 1, inPHP: snippet}
	for l.pos < len(src) {
		if !l.inPHP {
			start, line := l.pos, l.line
			for l.pos < len(src) && !strings.HasPrefix(src[l.pos:], "<?") {
				l.advance()
			}
			if l.pos > start {
				l.out = append(l.out, token{"html", src[start:l.pos], line, start, l.pos})
			}
			if l.pos == len(src) {
				break
			}
			if strings.HasPrefix(src[l.pos:], "<?php") && (l.pos+5 == len(src) || unicode.IsSpace(rune(src[l.pos+5]))) {
				l.pos += 5
			} else if strings.HasPrefix(src[l.pos:], "<?=") {
				l.pos += 3
				l.out = append(l.out, token{"echo", "echo", l.line, l.pos - 3, l.pos})
			} else {
				l.pos += 2
			}
			l.inPHP = true
			continue
		}
		c := src[l.pos]
		if unicode.IsSpace(rune(c)) {
			l.advance()
			continue
		}
		if strings.HasPrefix(src[l.pos:], "?>") {
			l.pos += 2
			l.out = append(l.out, token{";", ";", l.line, l.pos - 2, l.pos})
			l.inPHP = false
			if l.pos < len(src) && src[l.pos] == '\r' {
				l.pos++
			}
			if l.pos < len(src) && src[l.pos] == '\n' {
				l.advance()
			}
			continue
		}
		if strings.HasPrefix(src[l.pos:], "//") || c == '#' {
			for l.pos < len(src) && src[l.pos] != '\n' && !strings.HasPrefix(src[l.pos:], "?>") {
				l.advance()
			}
			continue
		}
		if strings.HasPrefix(src[l.pos:], "/*") {
			line := l.line
			l.pos += 2
			for l.pos < len(src) && !strings.HasPrefix(src[l.pos:], "*/") {
				l.advance()
			}
			if l.pos == len(src) {
				return nil, fmt.Errorf("line %d: unterminated comment", line)
			}
			l.pos += 2
			continue
		}
		start, line := l.pos, l.line
		if c == '\'' || c == '"' {
			l.advance()
			for l.pos < len(src) {
				if src[l.pos] == '\\' {
					l.advance()
					if l.pos < len(src) {
						l.advance()
					}
					continue
				}
				if src[l.pos] == c {
					break
				}
				l.advance()
			}
			if l.pos == len(src) {
				return nil, fmt.Errorf("line %d: unterminated string", line)
			}
			l.pos++
			kind := "string"
			if c == '"' {
				kind = "dstring"
			}
			l.out = append(l.out, token{kind, src[start+1 : l.pos-1], line, start, l.pos})
			continue
		}
		if c == '$' {
			l.pos++
			if l.pos == len(src) || !identStart(src[l.pos]) {
				return nil, fmt.Errorf("line %d: expected variable name", line)
			}
			for l.pos < len(src) && identPart(src[l.pos]) {
				l.pos++
			}
			l.out = append(l.out, token{"var", src[start+1 : l.pos], line, start, l.pos})
			continue
		}
		if identStart(c) || c == '\\' {
			l.pos++
			for l.pos < len(src) && (identPart(src[l.pos]) || src[l.pos] == '\\') {
				l.pos++
			}
			s := src[start:l.pos]
			k := "name"
			if strings.Contains("|echo|print|if|else|elseif|while|do|for|foreach|as|function|return|break|continue|array|true|false|null|and|or|xor|isset|empty|unset|global|namespace|const|use|exit|die|switch|case|default|class|new|try|throw|include|require|include_once|require_once|", "|"+strings.ToLower(s)+"|") {
				k = strings.ToLower(s)
			}
			l.out = append(l.out, token{k, s, line, start, l.pos})
			continue
		}
		if c >= '0' && c <= '9' || c == '.' && l.pos+1 < len(src) && src[l.pos+1] >= '0' && src[l.pos+1] <= '9' {
			if strings.HasPrefix(strings.ToLower(src[l.pos:]), "0x") {
				l.pos += 2
				for l.pos < len(src) && strings.ContainsRune("0123456789abcdefABCDEF", rune(src[l.pos])) {
					l.pos++
				}
			} else {
				for l.pos < len(src) && src[l.pos] >= '0' && src[l.pos] <= '9' {
					l.pos++
				}
				if l.pos < len(src) && src[l.pos] == '.' {
					l.pos++
					for l.pos < len(src) && src[l.pos] >= '0' && src[l.pos] <= '9' {
						l.pos++
					}
				}
				if l.pos < len(src) && (src[l.pos] == 'e' || src[l.pos] == 'E') {
					l.pos++
					if l.pos < len(src) && (src[l.pos] == '+' || src[l.pos] == '-') {
						l.pos++
					}
					for l.pos < len(src) && src[l.pos] >= '0' && src[l.pos] <= '9' {
						l.pos++
					}
				}
			}
			l.out = append(l.out, token{"number", src[start:l.pos], line, start, l.pos})
			continue
		}
		found := false
		for _, op := range []string{"===", "!==", "<<=", ">>=", "=>", "==", "!=", "<=", ">=", "&&", "||", "++", "--", "+=", "-=", "*=", "/=", "%=", ".=", "&=", "|=", "^=", "<<", ">>", "->", "::", "<>"} {
			if strings.HasPrefix(src[l.pos:], op) {
				l.pos += len(op)
				l.out = append(l.out, token{op, op, line, start, l.pos})
				found = true
				break
			}
		}
		if found {
			continue
		}
		if strings.ContainsRune("{}()[];,:?+-*/%.=!<>~&|^", rune(c)) {
			l.pos++
			l.out = append(l.out, token{string(c), string(c), line, start, l.pos})
			continue
		}
		return nil, fmt.Errorf("line %d: unexpected character %q", line, c)
	}
	l.out = append(l.out, token{"eof", "", l.line, l.pos, l.pos})
	return l.out, nil
}
func (l *lexer) advance() {
	if l.src[l.pos] == '\n' {
		l.line++
	}
	l.pos++
}
func identStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 128
}
func identPart(c byte) bool { return identStart(c) || c >= '0' && c <= '9' }
