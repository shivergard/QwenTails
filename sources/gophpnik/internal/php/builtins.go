package php

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

var arities = map[string][2]int{
	"timeoutprocess": {2, 2},
	"storefunction":  {1, 2}, "unstorefunction": {1, 1},
	"llm_prompt":          {1, 2},
	"bash_exec":           {1, 2},
	"http_get":            {1, 2},
	"http_request":        {2, 3},
	"http_download":       {2, 3},
	"socket_connect":      {2, 3},
	"socket_listen":       {2, 3},
	"socket_accept":       {1, 2},
	"socket_read":         {1, 3},
	"socket_write":        {2, 3},
	"socket_receive_from": {1, 3},
	"socket_send_to":      {3, 4},
	"socket_address":      {1, 1},
	"socket_close":        {1, 1},
	"tls_connect":         {1, 2},
	"tls_listen":          {1, 2},
	"ssh_connect":         {2, 3},
	"ssh_exec":            {2, 3},
	"ssh_close":           {1, 1},
	"sftp_connect":        {1, 2},
	"sftp_read":           {2, 4},
	"sftp_write":          {3, 4},
	"sftp_download":       {3, 4},
	"sftp_upload":         {3, 4},
	"sftp_list":           {2, 3},
	"sftp_stat":           {2, 3},
	"sftp_mkdir":          {2, 3},
	"sftp_remove":         {2, 3},
	"sftp_rmdir":          {2, 3},
	"sftp_rename":         {3, 4},
	"sftp_close":          {1, 1},

	"fopen": {2, 2}, "fgets": {1, 2}, "feof": {1, 1}, "fclose": {1, 1},
	"about":      {0, 1},
	"go_channel": {0, 2}, "go_channel_send": {2, 3}, "go_channel_receive": {1, 2}, "go_channel_close": {1, 1}, "go_channel_len": {1, 1},
	"websocket_accept": {0, 0}, "websocket_connect": {1, 3}, "websocket_send": {2, 4}, "websocket_receive": {1, 2}, "websocket_close": {1, 1},
	"bolt_open": {1, 1}, "bolt_close": {1, 1}, "bolt_put": {4, 4}, "bolt_get": {3, 3}, "bolt_delete": {3, 3}, "bolt_keys": {2, 4}, "bolt_buckets": {1, 1}, "bolt_delete_bucket": {2, 2}, "bolt_batch": {2, 2},
	"clear":           {0, 0},
	"gman":            {0, 1},
	"boltdbview":      {0, 1},
	"scandir":         {1, 2},
	"go_spawn_shared": {1, -1}, "go_publish": {1, 1}, "go_task_read": {1, 1},
	"go_spawn": {1, -1}, "go_await": {1, 1}, "get_all_functions": {0, 1}, "help": {0, 2},
	"header": {1, 3}, "header_remove": {0, 1}, "headers_list": {0, 0}, "headers_sent": {0, 0}, "http_response_code": {0, 1}, "setcookie": {1, 7},
	"strlen": {1, 1}, "strtolower": {1, 1}, "strtoupper": {1, 1}, "ucfirst": {1, 1}, "lcfirst": {1, 1}, "trim": {1, 2}, "ltrim": {1, 2}, "rtrim": {1, 2}, "substr": {2, 3}, "strpos": {2, 3}, "strrpos": {2, 3}, "str_replace": {3, 3}, "str_repeat": {2, 2}, "strcmp": {2, 2}, "strcasecmp": {2, 2}, "explode": {2, 3}, "implode": {1, 2}, "join": {1, 2}, "sprintf": {1, -1}, "printf": {1, -1}, "ord": {1, 1}, "chr": {1, 1},
	"count": {1, 2}, "sizeof": {1, 2}, "array_keys": {1, 1}, "array_values": {1, 1}, "array_key_exists": {2, 2}, "in_array": {2, 3}, "array_search": {2, 3}, "array_merge": {1, -1}, "array_reverse": {1, 2}, "array_slice": {2, 4}, "array_sum": {1, 1}, "range": {2, 3}, "array_map": {2, 2}, "array_filter": {1, 2},
	"is_array": {1, 1}, "is_string": {1, 1}, "is_int": {1, 1}, "is_integer": {1, 1}, "is_long": {1, 1}, "is_float": {1, 1}, "is_double": {1, 1}, "is_bool": {1, 1}, "is_null": {1, 1}, "is_numeric": {1, 1}, "is_scalar": {1, 1}, "gettype": {1, 1}, "intval": {1, 2}, "floatval": {1, 1}, "doubleval": {1, 1}, "strval": {1, 1}, "boolval": {1, 1},
	"abs": {1, 1}, "ceil": {1, 1}, "floor": {1, 1}, "round": {1, 2}, "sqrt": {1, 1}, "pow": {2, 2}, "min": {1, -1}, "max": {1, -1}, "dechex": {1, 1}, "hexdec": {1, 1},
	"var_dump": {1, -1}, "print_r": {1, 2}, "json_encode": {1, 2}, "json_decode": {1, 2}, "md5": {1, 2}, "sha1": {1, 2}, "base64_encode": {1, 1}, "base64_decode": {1, 2}, "htmlspecialchars": {1, 3},
	"define": {2, 2}, "defined": {1, 1}, "constant": {1, 1}, "function_exists": {1, 1}, "call_user_func": {1, -1}, "call_user_func_array": {2, 2}, "func_num_args": {0, 0}, "func_get_args": {0, 0}, "func_get_arg": {1, 1},
	"time": {0, 0}, "microtime": {0, 1}, "date": {1, 2}, "gmdate": {1, 2}, "getenv": {1, 1}, "getcwd": {0, 0}, "file_get_contents": {1, 1}, "file_put_contents": {2, 3}, "file_exists": {1, 1}, "is_file": {1, 1}, "is_dir": {1, 1}, "basename": {1, 2}, "dirname": {1, 1}, "phpversion": {0, 0}, "php_sapi_name": {0, 0},
}

func initialConstants() map[string]Value {
	return map[string]Value{"PHP_VERSION": String("5.3.0-go-dev"), "PHP_VERSION_ID": Int(50300), "PHP_MAJOR_VERSION": Int(5), "PHP_MINOR_VERSION": Int(3), "PHP_RELEASE_VERSION": Int(0), "PHP_INT_SIZE": Int(8), "PHP_INT_MAX": Int(math.MaxInt64), "PHP_OS": String(runtime.GOOS), "PHP_SAPI": String("cli"), "PHP_EOL": String(platformEOL()), "DIRECTORY_SEPARATOR": String(string(filepath.Separator)), "PATH_SEPARATOR": String(string(os.PathListSeparator)), "FILE_APPEND": Int(8), "LOCK_EX": Int(2), "COUNT_NORMAL": Int(0), "COUNT_RECURSIVE": Int(1), "ENT_COMPAT": Int(2), "ENT_QUOTES": Int(3), "ENT_NOQUOTES": Int(0), "JSON_HEX_TAG": Int(1), "JSON_HEX_AMP": Int(2), "JSON_HEX_APOS": Int(4), "JSON_HEX_QUOT": Int(8), "JSON_FORCE_OBJECT": Int(16), "TRUE": Bool(true), "FALSE": Bool(false), "NULL": Value{}}
}
func platformEOL() string {
	if runtime.GOOS == "windows" {
		return "\r\n"
	}
	return "\n"
}
func (vm *VM) builtin(name string, args []Value, env *environment, line int) (v Value, found bool, err error) {
	limits, found := arities[name]
	if !found {
		return Value{}, false, nil
	}
	if len(args) < limits[0] || limits[1] >= 0 && len(args) > limits[1] {
		return Value{}, true, fmt.Errorf("expects %d..%d arguments, got %d", limits[0], limits[1], len(args))
	}
	a := func(i int) Value {
		if i < len(args) {
			return args[i]
		}
		return Value{}
	}
	s := func(i int) string { return a(i).Text() }
	num := func(i int) int64 { return a(i).Integer() }
	bad := func(message string) (Value, bool, error) { return Value{}, true, fmt.Errorf("%s", message) }
	switch name {
	case "storefunction", "unstorefunction":
		v, err = vm.functionStoreBuiltin(name, args)
	case "llm_prompt":
		v, err = vm.llmPrompt(args)
	case "bash_exec":
		v, err = vm.bashExec(args)
	case "http_get", "http_request", "http_download":
		v, err = vm.httpClientBuiltin(name, args)
	case "socket_connect", "socket_listen", "socket_accept", "socket_read", "socket_write", "socket_receive_from", "socket_send_to", "socket_address", "socket_close", "tls_connect", "tls_listen":
		v, err = vm.socketBuiltin(name, args)
	case "ssh_connect", "ssh_exec", "ssh_close":
		v, err = vm.sshBuiltin(name, args)
	case "sftp_connect", "sftp_read", "sftp_write", "sftp_download", "sftp_upload", "sftp_list", "sftp_stat", "sftp_mkdir", "sftp_remove", "sftp_rmdir", "sftp_rename", "sftp_close":
		v, err = vm.sftpBuiltin(name, args)

	case "fopen", "fgets", "feof", "fclose":
		v, err = vm.fileBuiltin(name, args)
	case "about":
		if len(args) == 0 || a(0).Truth() {
			_, err = io.WriteString(vm.out, aboutText)
		} else {
			v = String(aboutText)
		}
	case "go_channel", "go_channel_send", "go_channel_receive", "go_channel_close", "go_channel_len":
		v, err = vm.channelBuiltin(name, args)
	case "websocket_accept", "websocket_connect", "websocket_send", "websocket_receive", "websocket_close":
		v, err = vm.websocketBuiltin(name, args)
	case "bolt_open", "bolt_close", "bolt_put", "bolt_get", "bolt_delete", "bolt_keys", "bolt_buckets", "bolt_delete_bucket", "bolt_batch":
		v, err = vm.boltBuiltin(name, args)
	case "timeoutprocess":
		v, err := vm.processTimeoutBuiltin(args)
		return v, true, err
	case "boltdbview":
		if vm.boltDBView == nil {
			return bad("available only in the interactive REPL")
		}
		path := ""
		if len(args) != 0 {
			if args[0].Kind != "string" {
				return bad("database path must be a string")
			}
			path = args[0].S
		}
		err = vm.boltDBView(path)
		v = Bool(err == nil)
	case "gman":
		if vm.gman == nil {
			return bad("available only in the interactive REPL")
		}
		subject := ""
		if len(args) != 0 {
			subject, err = functionStoreName(args[0])
			if err != nil {
				return bad(err.Error())
			}
		}
		err = vm.gman(subject)
		v = Bool(err == nil)
	case "clear":
		_, err = io.WriteString(vm.out, "\x1b[2J\x1b[H")
	case "go_spawn_shared":
		v, err = vm.spawnShared(a(0), args[1:])
	case "go_publish":
		err = vm.publish(a(0))
	case "go_task_read":
		if a(0).Kind != "string" {
			return bad("task ID must be a string")
		}
		v = vm.sharedTasks.read(s(0))
	case "go_spawn":
		v, err = vm.spawn(a(0), args[1:])
	case "go_await":
		v, err = vm.await(a(0))
	case "get_all_functions":
		if len(args) > 0 && a(0).Kind != "string" {
			return bad("filter must be a string")
		}
		v = NewArray()
		for _, function := range Builtins() {
			if strings.Contains(function, strings.ToLower(s(0))) {
				v.A.Set(Value{}, String(function), true)
			}
		}
	case "help":
		var description string
		description, err = vm.help(a(0))
		if err == nil {
			if len(args) < 2 || a(1).Truth() {
				_, err = io.WriteString(vm.out, description)
			} else {
				v = String(description)
			}
		}
	case "header", "header_remove", "headers_list", "headers_sent", "http_response_code", "setcookie":
		v, err = vm.httpBuiltin(name, args)
	case "strlen":
		v = Int(int64(len(s(0))))
	case "strtolower":
		v = String(asciiCase(s(0), false))
	case "strtoupper":
		v = String(asciiCase(s(0), true))
	case "ucfirst", "lcfirst":
		str := s(0)
		if len(str) > 0 {
			str = asciiCase(str[:1], name == "ucfirst") + str[1:]
		}
		v = String(str)
	case "trim", "ltrim", "rtrim":
		cut := " \t\n\r\x00\x0b"
		if len(args) > 1 {
			cut = s(1)
		}
		str := s(0)
		switch name {
		case "trim":
			str = strings.Trim(str, cut)
		case "ltrim":
			str = strings.TrimLeft(str, cut)
		case "rtrim":
			str = strings.TrimRight(str, cut)
		}
		v = String(str)
	case "substr":
		str := s(0)
		start := num(1)
		if start < 0 {
			start += int64(len(str))
			if start < 0 {
				start = 0
			}
		}
		if start > int64(len(str)) {
			v = Bool(false)
			break
		}
		end := int64(len(str))
		if len(args) > 2 {
			n := num(2)
			if n < 0 {
				end += n
			} else if n < end-start {
				end = start + n
			}
		}
		if end < start {
			v = Bool(false)
		} else {
			v = String(str[start:end])
		}
	case "strpos", "strrpos":
		str, needle := s(0), s(1)
		offset := num(2)
		if needle == "" || offset < 0 || offset > int64(len(str)) {
			v = Bool(false)
			break
		}
		i := strings.Index(str[offset:], needle)
		if name == "strrpos" {
			i = strings.LastIndex(str[offset:], needle)
		}
		if i < 0 {
			v = Bool(false)
		} else {
			v = Int(offset + int64(i))
		}
	case "str_replace":
		search, repl := []Value{a(0)}, []Value{a(1)}
		if a(0).Kind == "array" {
			search = arrayValues(a(0))
		}
		if a(1).Kind == "array" {
			repl = arrayValues(a(1))
		}
		replace := func(str string) string {
			for i, old := range search {
				r := ""
				if a(1).Kind != "array" {
					r = s(1)
				} else if i < len(repl) {
					r = repl[i].Text()
				}
				if old.Text() != "" {
					str = strings.ReplaceAll(str, old.Text(), r)
				}
			}
			return str
		}
		if a(2).Kind == "array" {
			v = a(2).Clone()
			for i := range v.A.Entries {
				v.A.Entries[i].Value = String(replace(v.A.Entries[i].Value.Text()))
			}
		} else {
			v = String(replace(s(2)))
		}
	case "str_repeat":
		if num(1) < 0 || num(1) > 64*1024*1024 || len(s(0)) > 0 && num(1) > 64*1024*1024/int64(len(s(0))) {
			return bad("result exceeds 64 MiB limit or negative multiplier")
		}
		v = String(strings.Repeat(s(0), int(num(1))))
	case "strcmp":
		v = Int(int64(strings.Compare(s(0), s(1))))
	case "strcasecmp":
		v = Int(int64(strings.Compare(asciiCase(s(0), false), asciiCase(s(1), false))))
	case "explode":
		// Extension: an empty delimiter splits UTF-8 characters (Go SplitN).
		limit := -1
		if len(args) > 2 && num(2) >= 0 {
			limit = int(num(2))
			if limit == 0 {
				limit = 1
			}
		}
		parts := strings.SplitN(s(1), s(0), limit)
		if len(args) > 2 && num(2) < 0 {
			end := int64(len(parts)) + num(2)
			if end < 0 {
				end = 0
			}
			parts = parts[:end]
		}
		v = NewArray()
		for _, part := range parts {
			v.A.Set(Value{}, String(part), true)
		}
	case "implode", "join":
		sep := ""
		arr := a(0)
		if len(args) == 2 {
			sep = s(0)
			arr = a(1)
			if a(0).Kind == "array" {
				arr = a(0)
				sep = s(1)
			}
		}
		if arr.Kind != "array" {
			return bad("expected array")
		}
		parts := []string{}
		for _, e := range arr.A.Entries {
			parts = append(parts, e.Value.Text())
		}
		v = String(strings.Join(parts, sep))
	case "sprintf", "printf":
		str, e := phpFormat(s(0), args[1:])
		if e != nil {
			return Value{}, true, e
		}
		v = String(str)
		if name == "printf" {
			n, e := io.WriteString(vm.out, str)
			if e != nil {
				return Value{}, true, e
			}
			v = Int(int64(n))
		}
	case "ord":
		if s(0) == "" {
			v = Int(0)
		} else {
			v = Int(int64(s(0)[0]))
		}
	case "chr":
		v = String(string([]byte{byte(num(0))}))
	case "count", "sizeof":
		if a(0).Kind == "array" {
			v = Int(countArray(a(0), a(1).Truth()))
		} else if a(0).Kind == "" {
			v = Int(0)
		} else {
			v = Int(1)
		}
	case "array_keys", "array_values":
		if a(0).Kind != "array" {
			return bad("expected array")
		}
		v = NewArray()
		for _, e := range a(0).A.Entries {
			item := e.Value
			if name == "array_keys" {
				item = e.Key
			}
			v.A.Set(Value{}, item.Clone(), true)
		}
	case "array_key_exists":
		if a(1).Kind != "array" {
			return bad("expected array")
		}
		_, ok := a(1).A.Get(a(0))
		v = Bool(ok)
	case "in_array", "array_search":
		if a(1).Kind != "array" {
			return bad("expected array")
		}
		v = Bool(false)
		for _, e := range a(1).A.Entries {
			equal := looseEqual(a(0), e.Value)
			if a(2).Truth() {
				equal = strictEqual(a(0), e.Value)
			}
			if equal {
				if name == "array_search" {
					v = e.Key
				} else {
					v = Bool(true)
				}
				break
			}
		}
	case "array_merge":
		v = NewArray()
		for _, arr := range args {
			if arr.Kind != "array" {
				return bad("expected arrays")
			}
			for _, e := range arr.A.Entries {
				v.A.Set(e.Key, e.Value.Clone(), e.Key.Kind == "int")
			}
		}
	case "array_reverse":
		if a(0).Kind != "array" {
			return bad("expected array")
		}
		v = NewArray()
		entries := a(0).A.Entries
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			v.A.Set(e.Key, e.Value.Clone(), e.Key.Kind == "int" && !a(1).Truth())
		}
	case "array_slice":
		if a(0).Kind != "array" {
			return bad("expected array")
		}
		entries := a(0).A.Entries
		start := num(1)
		if start < 0 {
			start += int64(len(entries))
		}
		if start < 0 {
			start = 0
		}
		if start > int64(len(entries)) {
			start = int64(len(entries))
		}
		end := int64(len(entries))
		if len(args) > 2 && a(2).Kind != "" {
			if num(2) < 0 {
				end += num(2)
			} else if num(2) < end-start {
				end = start + num(2)
			}
		}
		v = NewArray()
		if end >= start {
			for _, e := range entries[start:end] {
				v.A.Set(e.Key, e.Value.Clone(), e.Key.Kind == "int" && !a(3).Truth())
			}
		}
	case "array_sum":
		if a(0).Kind != "array" {
			return bad("expected array")
		}
		v = Int(0)
		for _, e := range a(0).A.Entries {
			if e.Value.Kind != "array" && e.Value.Kind != "closure" {
				v, _ = binary("+", v, e.Value)
			}
		}
	case "range":
		step := float64(1)
		if len(args) > 2 {
			step = math.Abs(a(2).Number())
		}
		start, end := a(0).Number(), a(1).Number()
		chars := a(0).Kind == "string" && a(1).Kind == "string" && len(s(0)) == 1 && len(s(1)) == 1
		if chars {
			_, x := numericPrefix(s(0))
			_, y := numericPrefix(s(1))
			chars = !(x && y)
		}
		if chars {
			start = float64(s(0)[0])
			end = float64(s(1)[0])
		}
		if step == 0 || math.IsNaN(step) || math.IsInf(step, 0) || math.IsNaN(start) || math.IsNaN(end) || math.IsInf(start, 0) || math.IsInf(end, 0) || math.Abs(end-start)/step > 1000000 {
			return bad("invalid step or range exceeds 1000000 elements")
		}
		v = NewArray()
		count := int(math.Floor(math.Abs(end-start)/step)) + 1
		if end < start {
			step = -step
		}
		for index := 0; index < count; index++ {
			x := start + float64(index)*step
			item := Float(x)
			if chars {
				item = String(string([]byte{byte(x)}))
			} else if x == math.Trunc(x) {
				item = Int(int64(x))
			}
			v.A.Set(Value{}, item, true)
		}
	case "array_map", "array_filter":
		arr := a(1)
		if name == "array_filter" {
			arr = a(0)
		}
		if arr.Kind != "array" {
			return bad("expected array")
		}
		v = NewArray()
		for _, e := range arr.A.Entries {
			item := e.Value.Clone()
			if name == "array_map" {
				if a(0).Kind != "" {
					item = vm.call(a(0), []Value{item}, env, line)
				}
				v.A.Set(e.Key, item, false)
			} else {
				keep := item.Truth()
				if len(args) > 1 {
					keep = vm.call(a(1), []Value{item}, env, line).Truth()
				}
				if keep {
					v.A.Set(e.Key, item, false)
				}
			}
		}
	case "is_array":
		v = Bool(a(0).Kind == "array")
	case "is_string":
		v = Bool(a(0).Kind == "string")
	case "is_int", "is_integer", "is_long":
		v = Bool(a(0).Kind == "int")
	case "is_float", "is_double":
		v = Bool(a(0).Kind == "float")
	case "is_bool":
		v = Bool(a(0).Kind == "bool")
	case "is_null":
		v = Bool(a(0).Kind == "")
	case "is_numeric":
		_, ok := numericPrefix(s(0))
		v = Bool(a(0).Kind == "int" || a(0).Kind == "float" || a(0).Kind == "string" && ok)
	case "is_scalar":
		v = Bool(a(0).Kind == "int" || a(0).Kind == "float" || a(0).Kind == "bool" || a(0).Kind == "string")
	case "gettype":
		typ := map[string]string{"": "NULL", "int": "integer", "float": "double", "bool": "boolean", "string": "string", "array": "array", "closure": "object", "task": "object", "gostruct": "object", "phpstruct": "object", "channel": "object", "websocket": "object", "boltdb": "object", "file": "resource", "network": "object"}
		v = String(typ[a(0).Kind])
	case "intval":
		v = Int(num(0))
		if len(args) > 1 && a(0).Kind == "string" {
			base := int(num(1))
			if base != 0 && (base < 2 || base > 36) {
				return bad("invalid base")
			}
			i, e := strconv.ParseInt(strings.TrimSpace(s(0)), base, 64)
			if e != nil {
				i = 0
			}
			v = Int(i)
		}
	case "floatval", "doubleval":
		v = Float(a(0).Number())
	case "strval":
		v = String(s(0))
	case "boolval":
		return bad("boolval is a PHP 5.5 feature, unavailable in PHP 5.3 mode")
	case "abs":
		if a(0).Kind == "int" && num(0) != math.MinInt64 {
			i := num(0)
			if i < 0 {
				i = -i
			}
			v = Int(i)
		} else {
			v = Float(math.Abs(a(0).Number()))
		}
	case "ceil":
		v = Float(math.Ceil(a(0).Number()))
	case "floor":
		v = Float(math.Floor(a(0).Number()))
	case "round":
		factor := math.Pow10(int(num(1)))
		v = Float(math.Round(a(0).Number()*factor) / factor)
	case "sqrt":
		v = Float(math.Sqrt(a(0).Number()))
	case "pow":
		v = Float(math.Pow(a(0).Number(), a(1).Number()))
		if a(0).Kind == "int" && a(1).Kind == "int" && v.F == math.Trunc(v.F) && v.F < 9223372036854775808.0 && v.F >= -9223372036854775808.0 {
			v = Int(int64(v.F))
		}
	case "min", "max":
		values := args
		if len(args) == 1 {
			if a(0).Kind != "array" {
				return bad("single argument must be an array")
			}
			values = arrayValues(a(0))
		}
		if len(values) == 0 {
			return bad("empty array")
		}
		v = values[0]
		for _, item := range values[1:] {
			op := "<"
			if name == "max" {
				op = ">"
			}
			cmp, _ := binary(op, item, v)
			if cmp.Truth() {
				v = item
			}
		}
	case "dechex":
		v = String(strconv.FormatUint(uint64(num(0)), 16))
	case "hexdec":
		i, _ := strconv.ParseUint(s(0), 16, 64)
		v = Int(int64(i))
	case "var_dump":
		var b strings.Builder
		for _, item := range args {
			dump(&b, item, 0)
		}
		_, err = io.WriteString(vm.out, b.String())
	case "print_r":
		str := printR(a(0), 0)
		if a(1).Truth() {
			v = String(str)
		} else {
			_, err = io.WriteString(vm.out, str)
			v = Bool(true)
		}
	case "json_encode":
		if num(1) != 0 {
			return bad("JSON flags are not implemented")
		}
		var b bytes.Buffer
		err = encodeJSON(&b, a(0))
		if err != nil {
			v = Bool(false)
			err = nil
		} else {
			v = String(b.String())
		}
	case "json_decode":
		if len(args) < 2 || !a(1).Truth() {
			return bad("only associative decoding is supported; pass true as argument 2")
		}
		d := json.NewDecoder(strings.NewReader(s(0)))
		d.UseNumber()
		v, err = decodeJSON(d)
		if err == nil {
			_, e := d.Token()
			if e != io.EOF {
				err = fmt.Errorf("trailing JSON")
			}
		}
		if err != nil {
			v = Value{}
			err = nil
		}
	case "md5", "sha1":
		var sum []byte
		if name == "md5" {
			h := md5.Sum([]byte(s(0)))
			sum = h[:]
		} else {
			h := sha1.Sum([]byte(s(0)))
			sum = h[:]
		}
		if a(1).Truth() {
			v = String(string(sum))
		} else {
			v = String(hex.EncodeToString(sum))
		}
	case "base64_encode":
		v = String(base64.StdEncoding.EncodeToString([]byte(s(0))))
	case "base64_decode":
		str := s(0)
		if !a(1).Truth() {
			str = strings.Map(func(r rune) rune {
				if r > 127 || !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=", r) {
					return -1
				}
				return r
			}, str)
		}
		decoded, e := base64.StdEncoding.DecodeString(str)
		if e != nil {
			decoded, e = base64.RawStdEncoding.DecodeString(strings.TrimRight(str, "="))
		}
		if e != nil {
			v = Bool(false)
		} else {
			v = String(string(decoded))
		}
	case "htmlspecialchars":
		str := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s(0))
		flags := int64(2)
		if len(args) > 1 {
			flags = num(1)
		}
		if flags&2 != 0 {
			str = strings.ReplaceAll(str, "\"", "&quot;")
		}
		if flags&1 != 0 {
			str = strings.ReplaceAll(str, "'", "&#039;")
		}
		if len(args) > 2 && !strings.EqualFold(s(2), "UTF-8") && !strings.EqualFold(s(2), "ISO-8859-1") {
			return bad("unsupported encoding")
		}
		v = String(str)
	case "define":
		if _, ok := vm.constants[s(0)]; ok {
			v = Bool(false)
		} else {
			vm.constants[s(0)] = a(1).Clone()
			v = Bool(true)
		}
	case "defined":
		_, ok := vm.constants[s(0)]
		v = Bool(ok)
	case "constant":
		var ok bool
		v, ok = vm.constants[s(0)]
		if !ok {
			return bad("undefined constant")
		}
	case "function_exists":
		key := strings.ToLower(strings.TrimPrefix(s(0), "\\"))
		function, fn := vm.program.Functions[key]
		fn = fn && !function.Method
		_, builtin := arities[key]
		v = Bool(fn || builtin && key != "boolval")
	case "call_user_func":
		v = vm.call(a(0), args[1:], env, line)
	case "call_user_func_array":
		if a(1).Kind != "array" {
			return bad("expected argument array")
		}
		v = vm.call(a(0), arrayValues(a(1)), env, line)
	case "func_num_args":
		v = Int(int64(len(env.args)))
	case "func_get_args":
		v = NewArray()
		for _, arg := range env.args {
			v.A.Set(Value{}, arg.Clone(), true)
		}
	case "func_get_arg":
		if num(0) < 0 || num(0) >= int64(len(env.args)) {
			v = Bool(false)
		} else {
			v = env.args[num(0)].Clone()
		}
	case "time":
		v = Int(time.Now().Unix())
	case "microtime":
		now := time.Now()
		if a(0).Truth() {
			v = Float(float64(now.UnixNano()) / 1e9)
		} else {
			v = String(fmt.Sprintf("%.8f %d", float64(now.Nanosecond())/1e9, now.Unix()))
		}
	case "date", "gmdate":
		t := time.Now()
		if len(args) > 1 {
			t = time.Unix(num(1), 0)
		}
		if name == "gmdate" {
			t = t.UTC()
		}
		str, e := phpDate(s(0), t)
		if e != nil {
			return Value{}, true, e
		}
		v = String(str)
	case "getenv":
		str, ok := os.LookupEnv(s(0))
		if ok {
			v = String(str)
		} else {
			v = Bool(false)
		}
	case "getcwd":
		if vm.workDir != "" {
			v = String(vm.workDir)
			break
		}
		str, e := os.Getwd()
		if e != nil {
			v = Bool(false)
		} else {
			v = String(str)
		}
	case "file_get_contents":
		if s(0) == "php://input" && vm.response != nil {
			v = String(vm.input)
			break
		}
		data, e := os.ReadFile(vm.filePath(s(0)))
		if e != nil {
			v = Bool(false)
		} else {
			v = String(string(data))
		}
	case "file_put_contents":
		flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		if num(2)&8 != 0 {
			flags = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		}
		if num(2)&^int64(8) != 0 {
			return bad("only FILE_APPEND is supported")
		}
		f, e := os.OpenFile(vm.filePath(s(0)), flags, 0666)
		if e != nil {
			v = Bool(false)
			break
		}
		data := s(1)
		if a(1).Kind == "array" {
			data = ""
			for _, item := range arrayValues(a(1)) {
				data += item.Text()
			}
		}
		n, e := io.WriteString(f, data)
		ce := f.Close()
		if e != nil || ce != nil {
			v = Bool(false)
		} else {
			v = Int(int64(n))
		}
	case "scandir":
		// PHP 5.3 uses ascending order for zero and descending for any
		// nonzero sorting flag. The later SCANDIR_SORT_NONE mode is absent.
		if s(0) == "" {
			v = Bool(false)
			break
		}
		entries, e := os.ReadDir(vm.filePath(s(0)))
		if e != nil {
			v = Bool(false)
			break
		}
		names := []string{".", ".."}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		sort.Strings(names)
		if num(1) != 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(names)))
		}
		v = NewArray()
		for _, name := range names {
			v.A.Set(Value{}, String(name), true)
		}
	case "file_exists", "is_file", "is_dir":
		st, e := os.Stat(vm.filePath(s(0)))
		ok := e == nil
		if ok && name == "is_file" {
			ok = st.Mode().IsRegular()
		} else if ok && name == "is_dir" {
			ok = st.IsDir()
		}
		v = Bool(ok)
	case "basename":
		str := filepath.Base(s(0))
		if len(args) > 1 {
			str = strings.TrimSuffix(str, s(1))
		}
		v = String(str)
	case "dirname":
		v = String(filepath.Dir(s(0)))
	case "phpversion":
		v = vm.constants["PHP_VERSION"]
	case "php_sapi_name":
		v = vm.constants["PHP_SAPI"]
	}
	return v, true, err
}
func asciiCase(s string, upper bool) string {
	b := []byte(s)
	for i, c := range b {
		if upper && c >= 'a' && c <= 'z' {
			b[i] -= 32
		} else if !upper && c >= 'A' && c <= 'Z' {
			b[i] += 32
		}
	}
	return string(b)
}
func arrayValues(v Value) []Value {
	var result []Value
	for _, e := range v.A.Entries {
		result = append(result, e.Value)
	}
	return result
}
func countArray(v Value, recursive bool) int64 {
	n := int64(len(v.A.Entries))
	if recursive {
		for _, e := range v.A.Entries {
			if e.Value.Kind == "array" {
				n += countArray(e.Value, true)
			}
		}
	}
	return n
}
func phpFormat(format string, args []Value) (string, error) {
	var b strings.Builder
	arg := 0
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			b.WriteByte(format[i])
			continue
		}
		i++
		if i >= len(format) {
			return "", fmt.Errorf("incomplete format")
		}
		if format[i] == '%' {
			b.WriteByte('%')
			continue
		}
		start := i
		for i < len(format) && strings.ContainsRune("-+ 0.123456789", rune(format[i])) {
			i++
		}
		if i >= len(format) || arg >= len(args) {
			return "", fmt.Errorf("invalid format or too few arguments")
		}
		spec := format[i]
		prefix := format[start:i]
		if len(prefix) > 10 {
			return "", fmt.Errorf("format width too large")
		}
		for _, part := range strings.Split(strings.TrimLeft(prefix, "-+ "), ".") {
			width, _ := strconv.Atoi(part)
			if width > 1000000 {
				return "", fmt.Errorf("format width too large")
			}
		}
		v := args[arg]
		arg++
		var item any
		switch spec {
		case 's':
			item = v.Text()
		case 'd':
			item = v.Integer()
		case 'u':
			item = uint64(v.Integer())
			spec = 'd'
		case 'x', 'X', 'o', 'b':
			item = uint64(v.Integer())
		case 'c':
			item = rune(v.Integer())
		case 'f', 'F', 'e', 'E', 'g', 'G':
			item = v.Number()
			if spec == 'F' {
				spec = 'f'
			}
		default:
			return "", fmt.Errorf("unsupported format %%%c", spec)
		}
		b.WriteString(fmt.Sprintf("%"+prefix+string(spec), item))
	}
	return b.String(), nil
}
func dump(b *strings.Builder, v Value, indent int) {
	dumpSeen(b, v, indent, map[*phpObject]bool{})
}
func dumpSeen(b *strings.Builder, v Value, indent int, seen map[*phpObject]bool) {
	if indent > 128 {
		b.WriteString("*RECURSION OR DEPTH LIMIT*\n")
		return
	}
	pad := strings.Repeat(" ", indent)
	switch v.Kind {
	case "":
		b.WriteString("NULL\n")
	case "bool":
		fmt.Fprintf(b, "bool(%t)\n", v.Truth())
	case "int":
		fmt.Fprintf(b, "int(%d)\n", v.I)
	case "float":
		fmt.Fprintf(b, "float(%s)\n", v.Text())
	case "string":
		fmt.Fprintf(b, "string(%d) \"%s\"\n", len(v.S), v.S)
	case "closure":
		b.WriteString("object(Closure)\n")
	case "file":
		fmt.Fprintln(b, "resource(stream)")
	case "channel", "websocket", "boltdb", "network":
		fmt.Fprintf(b, "object(%s)\n", v.Text())
	case "task":
		b.WriteString("object(GoTask)\n")
	case "gostruct":
		fmt.Fprintf(b, "object(%s) ", v.Text())
		fields, err := goStructFields(v)
		if err != nil {
			fmt.Fprintf(b, "<%v>\n", err)
			return
		}
		dumpSeen(b, fields, indent, seen)
	case "phpstruct":
		if seen[v.record] {
			b.WriteString("*RECURSION*\n")
			return
		}
		seen[v.record] = true
		defer delete(seen, v.record)
		fmt.Fprintf(b, "object(%s) ", v.Text())
		dumpSeen(b, phpStructFields(v), indent+2, seen)
	case "array":
		fmt.Fprintf(b, "array(%d) {\n", len(v.A.Entries))
		for _, e := range v.A.Entries {
			b.WriteString(pad + "  [")
			if e.Key.Kind == "string" {
				fmt.Fprintf(b, "\"%s\"", e.Key.S)
			} else {
				b.WriteString(e.Key.Text())
			}
			b.WriteString("]=>\n" + pad + "  ")
			dumpSeen(b, e.Value, indent+2, seen)
		}
		b.WriteString(pad + "}\n")
	}
}
func printR(v Value, indent int) string {
	return printRSeen(v, indent, map[*phpObject]bool{})
}
func printRSeen(v Value, indent int, seen map[*phpObject]bool) string {
	if indent > 512 {
		return "*RECURSION OR DEPTH LIMIT*"
	}
	if v.Kind == "phpstruct" {
		if seen[v.record] {
			return "*RECURSION*"
		}
		seen[v.record] = true
		defer delete(seen, v.record)
		return v.Text() + " Object\n" + printRSeen(phpStructFields(v), indent+8, seen)
	}
	if v.Kind == "gostruct" {
		fields, err := goStructFields(v)
		if err != nil {
			return fmt.Sprintf("%s Object <%v>", v.Text(), err)
		}
		return v.Text() + " Object\n" + printRSeen(fields, indent, seen)
	}
	if v.Kind != "array" {
		return v.Text()
	}
	pad := strings.Repeat(" ", indent)
	var b strings.Builder
	b.WriteString("Array\n" + pad + "(\n")
	for _, e := range v.A.Entries {
		fmt.Fprintf(&b, "%s    [%s] => %s\n", pad, e.Key.Text(), printRSeen(e.Value, indent+8, seen))
	}
	b.WriteString(pad + ")\n")
	return b.String()
}
func encodeJSON(b *bytes.Buffer, v Value) error {
	return encodeJSONDepth(b, v, 0)
}
func encodeJSONDepth(b *bytes.Buffer, v Value, depth int) error {
	if depth > 64 {
		return fmt.Errorf("JSON nesting exceeds 64 (possible cyclic object)")
	}
	switch v.Kind {
	case "phpstruct":
		b.WriteByte('{')
		for i, f := range v.record.definition.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			key, _ := json.Marshal(f.Name)
			b.Write(key)
			b.WriteByte(':')
			if err := encodeJSONDepth(b, v.record.fields[f.Name], depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case "gostruct":
		data, err := json.Marshal(v.object.value.Interface())
		if err != nil {
			return err
		}
		b.Write(data)
	case "":
		b.WriteString("null")
	case "bool":
		if v.Truth() {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case "int":
		b.WriteString(v.Text())
	case "float":
		data, e := json.Marshal(v.F)
		if e != nil {
			return e
		}
		b.Write(data)
	case "string":
		data, _ := json.Marshal(v.S)
		b.Write(data)
	case "array":
		list := true
		for i, e := range v.A.Entries {
			if e.Key.Kind != "int" || e.Key.I != int64(i) {
				list = false
				break
			}
		}
		if list {
			b.WriteByte('[')
		} else {
			b.WriteByte('{')
		}
		for i, e := range v.A.Entries {
			if i > 0 {
				b.WriteByte(',')
			}
			if !list {
				key, _ := json.Marshal(e.Key.Text())
				b.Write(key)
				b.WriteByte(':')
			}
			if err := encodeJSONDepth(b, e.Value, depth+1); err != nil {
				return err
			}
		}
		if list {
			b.WriteByte(']')
		} else {
			b.WriteByte('}')
		}
	default:
		return fmt.Errorf("unsupported JSON value")
	}
	return nil
}
func decodeJSON(d *json.Decoder) (Value, error) {
	t, e := d.Token()
	if e != nil {
		return Value{}, e
	}
	switch x := t.(type) {
	case nil:
		return Value{}, nil
	case bool:
		return Bool(x), nil
	case string:
		return String(x), nil
	case json.Number:
		i, e := x.Int64()
		if e == nil {
			return Int(i), nil
		}
		f, e := x.Float64()
		return Float(f), e
	case json.Delim:
		if x != '[' && x != '{' {
			return Value{}, fmt.Errorf("unexpected delimiter")
		}
		v := NewArray()
		for d.More() {
			key := Value{}
			if x == '{' {
				k, e := d.Token()
				if e != nil {
					return Value{}, e
				}
				str, ok := k.(string)
				if !ok {
					return Value{}, fmt.Errorf("invalid object key")
				}
				key = String(str)
			}
			item, e := decodeJSON(d)
			if e != nil {
				return Value{}, e
			}
			v.A.Set(key, item, x == '[')
		}
		_, e := d.Token()
		return v, e
	}
	return Value{}, fmt.Errorf("invalid JSON")
}
func phpDate(format string, t time.Time) (string, error) {
	layouts := map[byte]string{'Y': "2006", 'y': "06", 'm': "01", 'n': "1", 'd': "02", 'j': "2", 'H': "15", 'h': "03", 'g': "3", 'i': "04", 's': "05", 'a': "pm", 'A': "PM", 'l': "Monday", 'D': "Mon", 'F': "January", 'M': "Jan", 'O': "-0700", 'P': "-07:00", 'T': "MST", 'c': time.RFC3339, 'r': time.RFC1123Z}
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c == '\\' && i+1 < len(format) {
			i++
			b.WriteByte(format[i])
			continue
		}
		if layout, ok := layouts[c]; ok {
			b.WriteString(t.Format(layout))
			continue
		}
		switch c {
		case 'U':
			b.WriteString(strconv.FormatInt(t.Unix(), 10))
		case 'w':
			b.WriteString(strconv.Itoa(int(t.Weekday())))
		case 'N':
			d := int(t.Weekday())
			if d == 0 {
				d = 7
			}
			b.WriteString(strconv.Itoa(d))
		case 'z':
			b.WriteString(strconv.Itoa(t.YearDay() - 1))
		case 'G':
			b.WriteString(strconv.Itoa(t.Hour()))
		default:
			if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
				return "", fmt.Errorf("unsupported date format %c", c)
			}
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}

// Builtins returns implemented function names for diagnostics and tooling.
func Builtins() []string {
	names := make([]string, 0, len(arities))
	for name := range arities {
		if name != "boolval" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
