package php

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// renameFunctionSource changes declaration and direct recursive calls, never
// string literals. Keep the original namespace for other dependencies.
func renameFunctionSource(source, original, name string) string {
	if source == "" || original == name {
		return source
	}
	ts, err := lex(source, true)
	if err != nil {
		return ""
	}
	namespace := ""
	var out strings.Builder
	last := 0
	for i, t := range ts {
		if t.kind == "namespace" && i+1 < len(ts) {
			namespace = ts[i+1].text
		}
		if t.kind != "name" || i == 0 || i+1 >= len(ts) || ts[i+1].kind != "(" || ts[i-1].kind == "->" || ts[i-1].kind == "::" || ts[i-1].kind == "new" {
			continue
		}
		resolved := strings.TrimPrefix(t.text, "\\")
		if !strings.HasPrefix(t.text, "\\") && namespace != "" {
			resolved = namespace + "\\" + t.text
		}
		if strings.EqualFold(resolved, original) {
			out.WriteString(source[last:t.start])
			out.WriteString("\\" + name)
			last = t.end
		}
	}
	out.WriteString(source[last:])
	return out.String()
}

func (s *Session) storedFunction(name string) (storedFunction, error) {
	var record storedFunction
	name, err := functionStoreName(String(name))
	if err != nil {
		return record, err
	}
	if s.vm.functionDB == "" {
		return record, fmt.Errorf("function storage is disabled; set GOPHPNIK_FUNCTION_DB to a database path")
	}
	found := false
	key := strings.ToLower(name)
	err = withFunctionStore(s.vm.ctx, s.vm.functionDB, false, func(db boltStore) error {
		data, exists, err := db.Get(functionBucket, key)
		if err != nil || !exists {
			return err
		}
		found = true
		if err := json.Unmarshal([]byte(data), &record); err != nil {
			return err
		}
		return record.validate(key)
	})
	if err == nil && !found {
		err = fmt.Errorf("stored function %q not found; use storeFunction() first", name)
	}
	return record, err
}

// StoredFunctionSource reads the saved definition. Older records only contain
// bytecode: recover source from history only when its compiled definition matches.
// History is parsed and compiled, never executed.
func (s *Session) StoredFunctionSource(name string, history []string) (string, error) {
	record, err := s.storedFunction(name)
	if err != nil {
		return "", err
	}
	if record.Function.Source != "" {
		return record.Function.Source, nil
	}
	if f, ok := s.vm.program.Functions[strings.ToLower(strings.TrimPrefix(name, "\\"))]; ok && f.Source != "" {
		candidate, err := s.vm.functionRecord(record.Function.Name, strings.ToLower(f.Name), f)
		if err == nil && sameFunctionRecord(candidate, record) {
			return candidate.Function.Source, nil
		}
	}
	namespace := ""
	aliases := map[string]map[string]string{}
	pending := ""
	match := ""
	for _, entry := range history {
		if strings.HasPrefix(strings.TrimSpace(entry), ":") {
			if strings.TrimSpace(entry) == ":cancel" || strings.TrimSpace(entry) == ":reset" {
				pending = ""
				if strings.TrimSpace(entry) == ":reset" {
					namespace = ""
					aliases = map[string]map[string]string{}
				}
			}
			continue
		}
		pending += entry + "\n"
		if !InputComplete(pending) {
			continue
		}
		root, err := parse(pending, !strings.HasPrefix(strings.TrimSpace(pending), "<?"))
		pending = ""
		if err != nil {
			continue
		}
		// Imports are static within each snippet, including declarations placed
		// after a function. Repeated imports in separate REPL sessions replace
		// the recovered alias context rather than producing duplicate aliases.
		initialNamespace := namespace
		for _, n := range root.kids {
			if n.kind == "namespace" {
				namespace = n.text
			}
			if n.kind == "go_import" {
				alias := n.text[strings.LastIndex(n.text, "/")+1:]
				if len(n.names) != 0 {
					alias = n.names[0]
				}
				if aliases[namespace] == nil {
					aliases[namespace] = map[string]string{}
				}
				aliases[namespace][alias] = n.text
			}
		}
		namespace = initialNamespace
		for _, n := range root.kids {
			switch n.kind {
			case "namespace":
				namespace = n.text
			case "function":
				var context strings.Builder
				if namespace != "" {
					fmt.Fprintf(&context, "namespace %s;\n", namespace)
				}
				names := make([]string, 0, len(aliases[namespace]))
				for alias := range aliases[namespace] {
					names = append(names, alias)
				}
				sort.Strings(names)
				for _, alias := range names {
					fmt.Fprintf(&context, "import %q as %s;\n", aliases[namespace][alias], alias)
				}
				p, err := Compile(context.String()+n.source, "<function-history>", true)
				if err != nil {
					continue
				}
				vm := *s.vm
				vm.program = p
				for key, f := range p.Functions {
					if strings.HasPrefix(key, "\x00") {
						continue
					}
					candidate, err := vm.functionRecord(record.Function.Name, key, f)
					if err == nil && sameFunctionRecord(candidate, record) {
						match = candidate.Function.Source
					}
				}
			}
		}
	}
	if match != "" {
		return match, nil
	}
	return "", fmt.Errorf("stored function %q predates editable source and no matching source was found in REPL history; redefine it from the original PHP and run storeFunction() once", name)
}

func sameFunctionRecord(a, b storedFunction) bool {
	// Line numbers and source text are debug information, not function behavior.
	normalize := func(record storedFunction) string {
		clean := func(f Function) Function {
			f.Source = ""
			f.Code = append([]Instruction(nil), f.Code...)
			for i := range f.Code {
				f.Code[i].Line = 0
			}
			f.Params = append([]Parameter(nil), f.Params...)
			for i := range f.Params {
				f.Params[i].Default = append([]Instruction(nil), f.Params[i].Default...)
				for j := range f.Params[i].Default {
					f.Params[i].Default[j].Line = 0
				}
			}
			return f
		}
		record.Function = clean(record.Function)
		closures := map[string]Function{}
		for key, f := range record.Closures {
			closures[key] = clean(f)
		}
		record.Closures = closures
		data, _ := json.Marshal(record)
		return string(data)
	}
	return normalize(a) == normalize(b)
}

// SaveStoredFunction compiles a definition without running PHP, commits it to
// BoltDB, then installs it in this session. Failures leave the live VM intact.
func (s *Session) SaveStoredFunction(name, source string) (string, error) {
	old, err := s.storedFunction(name)
	if err != nil {
		return "", err
	}
	key := strings.ToLower(old.Function.Name)
	root, err := parse(source, true)
	if err != nil {
		return "", err
	}
	count := 0
	for _, n := range root.kids {
		switch n.kind {
		case "function":
			count++
		case "namespace", "go_import":
		default:
			return "", fmt.Errorf("edit only the function definition and its namespace/Go imports; top-level statements are not allowed")
		}
	}
	if count != 1 {
		return "", fmt.Errorf("expected exactly one named function definition")
	}
	p, err := Compile(source, "<stored-function:"+name+">", true)
	if err != nil {
		return "", err
	}
	f, ok := p.Functions[key]
	if !ok {
		return "", fmt.Errorf("keep the function name %q when editing", old.Function.Name)
	}
	for k := range p.Functions {
		if k != key && !strings.HasPrefix(k, "\x00") {
			return "", fmt.Errorf("additional named function definitions are not allowed")
		}
	}
	candidate := *s.vm
	candidate.program = p
	record, err := candidate.functionRecord(old.Function.Name, key, f)
	if err != nil {
		return "", err
	}
	if err := record.validate(key); err != nil {
		return "", err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	if len(data) > 8<<20 {
		return "", fmt.Errorf("stored function exceeds 8 MiB")
	}
	// Prepare a separate map so worker snapshots and other sessions keep their
	// existing definitions. Globals, resources, imports and unrelated functions stay.
	next := *s.vm.program
	next.Functions = make(map[string]Function, len(next.Functions)+len(record.Closures))
	for k, f := range s.vm.program.Functions {
		next.Functions[k] = f
	}
	next.Functions[key] = record.Function
	for k, f := range record.Closures {
		next.Functions[k] = f
	}
	next.GoImports = append([]string(nil), next.GoImports...)
	for _, path := range record.Imports {
		found := false
		for _, existing := range next.GoImports {
			found = found || existing == path
		}
		if !found {
			next.GoImports = append(next.GoImports, path)
		}
	}
	err = withFunctionStore(s.vm.ctx, s.vm.functionDB, true, func(db boltStore) error {
		return db.Update([]boltOperation{{action: "put", bucket: functionBucket, key: key, value: string(data)}})
	})
	if err != nil {
		return "", err
	}
	s.vm.program = &next
	s.vm.storedFunctions[key] = true
	return record.Function.Source, nil
}
