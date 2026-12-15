package php

import (
	"fmt"
	"net/textproto"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HTTPResponse collects a buffered script response. Each request owns one.
type HTTPResponse struct {
	Handled bool
	Headers map[string][]string
	Status  int
}

func NewHTTPResponse() *HTTPResponse {
	return &HTTPResponse{Headers: map[string][]string{}, Status: 200}
}
func validHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", r)) {
			return false
		}
	}
	return true
}
func (r *HTTPResponse) setStatus(code int) error {
	if code < 200 || code > 599 {
		return fmt.Errorf("response status must be between 200 and 599")
	}
	r.Status = code
	return nil
}
func (r *HTTPResponse) header(line string, replace bool, code int) error {
	for _, b := range []byte(line) {
		if b < 32 && b != '\t' || b == 127 {
			return fmt.Errorf("invalid response header")
		}
	}
	if strings.HasPrefix(strings.ToUpper(line), "HTTP/") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return fmt.Errorf("invalid status line")
		}
		status, err := strconv.Atoi(fields[1])
		if err != nil {
			return err
		}
		return r.setStatus(status)
	}
	name, value, ok := strings.Cut(line, ":")
	if !ok || !validHeaderName(name) {
		return fmt.Errorf("invalid response header name")
	}
	if code != 0 {
		if err := r.setStatus(code); err != nil {
			return err
		}
	}
	name = textproto.CanonicalMIMEHeaderKey(name)
	value = strings.TrimSpace(value)
	if name == "Location" && r.Status == 200 {
		r.Status = 302
	}
	if r.Headers == nil {
		r.Headers = map[string][]string{}
	}
	if replace {
		r.Headers[name] = []string{value}
	} else {
		r.Headers[name] = append(r.Headers[name], value)
	}
	return nil
}
func (vm *VM) httpBuiltin(name string, args []Value) (Value, error) {
	r := vm.response
	if r == nil {
		if name == "headers_sent" || name == "http_response_code" {
			return Bool(false), nil
		}
		if name == "headers_list" {
			return NewArray(), nil
		}
		if name == "setcookie" {
			return Bool(true), nil
		}
		return Value{}, nil
	}
	switch name {
	case "header":
		replace := true
		if len(args) > 1 {
			replace = args[1].Truth()
		}
		code := 0
		if len(args) > 2 {
			value := args[2].Integer()
			if value != 0 && (value < 200 || value > 599) {
				return Value{}, fmt.Errorf("response status must be between 200 and 599")
			}
			code = int(value)
		}
		return Value{}, r.header(args[0].Text(), replace, code)
	case "header_remove":
		if len(args) == 0 {
			r.Headers = map[string][]string{}
		} else {
			delete(r.Headers, textproto.CanonicalMIMEHeaderKey(args[0].Text()))
		}
	case "headers_sent":
		return Bool(r.Handled), nil
	case "headers_list":
		keys := make([]string, 0, len(r.Headers))
		for k := range r.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := NewArray()
		for _, k := range keys {
			for _, v := range r.Headers[k] {
				out.A.Set(Value{}, String(k+": "+v), true)
			}
		}
		return out, nil
	case "http_response_code":
		old := r.Status
		if len(args) > 0 {
			value := args[0].Integer()
			if value < 200 || value > 599 {
				return Value{}, fmt.Errorf("response status must be between 200 and 599")
			}
			if err := r.setStatus(int(value)); err != nil {
				return Value{}, err
			}
		}
		return Int(int64(old)), nil
	case "setcookie":
		name := args[0].Text()
		if !validHeaderName(name) {
			return Value{}, fmt.Errorf("invalid cookie name")
		}
		value := ""
		if len(args) > 1 {
			value = args[1].Text()
		}
		cookie := name + "=" + url.QueryEscape(value)
		if len(args) > 2 && args[2].Integer() != 0 {
			cookie += "; Expires=" + time.Unix(args[2].Integer(), 0).UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")
		}
		for offset, label := range []string{"Path", "Domain"} {
			i := offset + 3
			if len(args) > i && args[i].Text() != "" {
				v := args[i].Text()
				if strings.ContainsAny(v, ";\r\n\x00") {
					return Value{}, fmt.Errorf("invalid cookie %s", label)
				}
				cookie += "; " + label + "=" + v
			}
		}
		if len(args) > 5 && args[5].Truth() {
			cookie += "; Secure"
		}
		if len(args) > 6 && args[6].Truth() {
			cookie += "; HttpOnly"
		}
		return Bool(true), r.header("Set-Cookie: "+cookie, false, 0)
	}
	return Value{}, nil
}
func (vm *VM) filePath(name string) string {
	if vm.workDir != "" && !filepath.IsAbs(name) {
		return filepath.Join(vm.workDir, name)
	}
	return name
}
