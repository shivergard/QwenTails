package php

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const functionBucket = "gophpnik.functions.v1"

// Every operation opens and closes the database. A REPL must never retain the
// Bolt file lock and prevent another process from starting or saving functions.
var functionStoreMu sync.Mutex

type storedFunction struct {
	Version  int                 `json:"version"`
	Bytecode int                 `json:"bytecode"`
	Function Function            `json:"function"`
	Closures map[string]Function `json:"closures,omitempty"`
	Imports  []string            `json:"imports,omitempty"`
}

func defaultFunctionDBPath() (string, error) {
	path := os.Getenv("GOPHPNIK_FUNCTION_DB")
	if path == "off" {
		return "", nil
	}
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			// Programs without a home directory can run without a function store.
			return "", nil
		}
		path = filepath.Join(home, ".gophpnik", "functions.db")
	}
	return filepath.Abs(path)
}

func withFunctionStore(ctx context.Context, path string, create bool, action func(boltStore) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	functionStoreMu.Lock()
	defer functionStoreMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !create {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	db, err := openBoltStore(path)
	if err != nil {
		return err
	}
	err = action(db)
	closeErr := db.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func functionStoreName(value Value) (string, error) {
	if value.Kind != "string" {
		return "", fmt.Errorf("function name must be a nonempty string")
	}
	name := strings.TrimPrefix(value.S, "\\")
	for _, part := range strings.Split(name, "\\") {
		if part == "" || !identStart(part[0]) {
			return "", fmt.Errorf("invalid function name %q", value.S)
		}
		for i := 1; i < len(part); i++ {
			if !identPart(part[i]) {
				return "", fmt.Errorf("invalid function name %q", value.S)
			}
		}
	}
	return name, nil
}

func (vm *VM) functionStoreBuiltin(operation string, args []Value) (Value, error) {
	name, err := functionStoreName(args[0])
	if err != nil {
		return Value{}, err
	}
	key := strings.ToLower(name)
	if vm.functionDB == "" {
		return Value{}, fmt.Errorf("function storage is disabled or no home directory is available; set GOPHPNIK_FUNCTION_DB to a database path")
	}
	if operation == "unstorefunction" {
		removed := false
		err := withFunctionStore(vm.ctx, vm.functionDB, false, func(db boltStore) error {
			_, found, err := db.Get(functionBucket, key)
			if err != nil || !found {
				return err
			}
			if err := db.Update([]boltOperation{{action: "delete", bucket: functionBucket, key: key}}); err != nil {
				return err
			}
			removed = true
			return nil
		})
		return Bool(removed), err
	}
	if _, builtin := arities[key]; builtin {
		return Value{}, fmt.Errorf("cannot store a function under built-in name %q", name)
	}
	source := name
	if len(args) == 2 {
		source, err = functionStoreName(args[1])
		if err != nil {
			return Value{}, err
		}
	}
	sourceKey := strings.ToLower(source)
	f, found := vm.program.Functions[sourceKey]
	if !found || f.Method || len(f.Captures) != 0 {
		return Value{}, fmt.Errorf("%q must name a defined PHP function (not a built-in, method or closure)", source)
	}
	if vm.program.Version < 5 {
		return Value{}, fmt.Errorf("recompile this program with current GoPHPnik before storing functions")
	}
	record, err := vm.functionRecord(name, sourceKey, f)
	if err != nil {
		return Value{}, err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return Value{}, err
	}
	if len(data) > 8<<20 {
		return Value{}, fmt.Errorf("stored function exceeds 8 MiB")
	}
	err = withFunctionStore(vm.ctx, vm.functionDB, true, func(db boltStore) error {
		return db.Update([]boltOperation{{action: "put", bucket: functionBucket, key: key, value: string(data)}})
	})
	if err == nil && key == sourceKey {
		// A saved local definition can be edited and saved again in this REPL.
		vm.storedFunctions[key] = true
	}
	return Bool(err == nil), err
}

// Store only the requested named function and the anonymous functions it owns.
// Other named functions, globals, constants and struct definitions are external
// dependencies, not an implicit snapshot of the user's entire running program.
func (vm *VM) functionRecord(name, source string, f Function) (storedFunction, error) {
	record := storedFunction{Version: 1, Bytecode: BytecodeVersion, Closures: map[string]Function{}}
	imports := map[string]bool{}
	names := map[string]string{}
	digest := sha256.Sum256([]byte(strings.ToLower(name)))
	prefix := "\x00stored:" + hex.EncodeToString(digest[:]) + ":"
	var copyFunction func(Function) (Function, error)
	var copyCode func([]Instruction) ([]Instruction, error)
	copyCode = func(code []Instruction) ([]Instruction, error) {
		result := append([]Instruction(nil), code...)
		for i := range result {
			in := &result[i]
			switch in.Op {
			case "function_name":
				if strings.EqualFold(strings.TrimPrefix(in.S, "\\"), source) {
					in.S = name
				}
			case "closure":
				original := in.S
				alias, exists := names[original]
				if !exists {
					alias = fmt.Sprintf("%s%d", prefix, len(names))
					names[original] = alias
					child, found := vm.program.Functions[original]
					if !found || child.Method {
						return nil, fmt.Errorf("missing nested closure %q", original)
					}
					copied, err := copyFunction(child)
					if err != nil {
						return nil, err
					}
					copied.Name = alias
					record.Closures[alias] = copied
				}
				in.S = alias
			case "go_call", "go_constant":
				path, _, ok := strings.Cut(in.S, "\x00")
				if !ok {
					return nil, fmt.Errorf("invalid Go symbol in stored function")
				}
				imports[path] = true
			}
		}
		return result, nil
	}
	copyFunction = func(original Function) (Function, error) {
		copied := original
		copied.Params = append([]Parameter(nil), original.Params...)
		var err error
		for i := range copied.Params {
			copied.Params[i].Default, err = copyCode(original.Params[i].Default)
			if err != nil {
				return Function{}, err
			}
		}
		copied.Code, err = copyCode(original.Code)
		return copied, err
	}
	var err error
	record.Function, err = copyFunction(f)
	if err != nil {
		return record, err
	}
	record.Function.Name = name
	record.Function.Source = renameFunctionSource(f.Source, source, name)
	for path := range imports {
		record.Imports = append(record.Imports, path)
	}
	sort.Strings(record.Imports)
	return record, nil
}

func (vm *VM) loadStoredFunctions() error {
	if vm.functionDB == "" {
		return nil
	}
	var records []storedFunction
	err := withFunctionStore(vm.ctx, vm.functionDB, false, func(db boltStore) error {
		keys, err := db.Keys(functionBucket, "", int(^uint(0)>>1))
		if err != nil {
			return err
		}
		for _, key := range keys {
			// Definitions from the script win over saved definitions.
			if _, exists := vm.program.Functions[key]; exists {
				continue
			}
			data, _, err := db.Get(functionBucket, key)
			if err != nil {
				return err
			}
			var record storedFunction
			if err := json.Unmarshal([]byte(data), &record); err != nil {
				return fmt.Errorf("stored function %q: %w", key, err)
			}
			if err := record.validate(key); err != nil {
				return fmt.Errorf("stored function %q: %w", key, err)
			}
			records = append(records, record)
		}
		return nil
	})
	if err != nil {
		if vm.ctx.Err() != nil {
			return fmt.Errorf("execution cancelled: %w", vm.ctx.Err())
		}
		return fmt.Errorf("autoload functions from %s: %w (GOPHPNIK_FUNCTION_DB=off disables autoload)", vm.functionDB, err)
	}
	if len(records) == 0 {
		return nil
	}
	// Programs can be cached by the server or shared with workers. Never alter
	// their maps or slices when assembling one VM's startup definitions.
	program := *vm.program
	program.Functions = make(map[string]Function, len(vm.program.Functions))
	for key, f := range vm.program.Functions {
		program.Functions[key] = f
	}
	program.GoImports = append([]string(nil), vm.program.GoImports...)
	imports := map[string]bool{}
	for _, path := range program.GoImports {
		imports[path] = true
	}
	for _, record := range records {
		key := strings.ToLower(record.Function.Name)
		program.Functions[key] = record.Function
		vm.storedFunctions[key] = true
		for id, f := range record.Closures {
			program.Functions[id] = f
		}
		for _, path := range record.Imports {
			if !imports[path] {
				program.GoImports = append(program.GoImports, path)
				imports[path] = true
			}
		}
	}
	vm.program = &program
	return nil
}

func (record storedFunction) validate(key string) error {
	if record.Version != 1 || record.Bytecode != BytecodeVersion {
		return fmt.Errorf("unsupported stored-function format or bytecode version")
	}
	name, err := functionStoreName(String(record.Function.Name))
	if err != nil || strings.ToLower(name) != key || record.Function.Method || len(record.Function.Captures) != 0 || len(record.Function.Code) == 0 {
		return fmt.Errorf("invalid named function definition")
	}
	if _, builtin := arities[key]; builtin {
		return fmt.Errorf("stored name conflicts with a built-in")
	}
	for _, path := range record.Imports {
		if _, available := lookupGoPackage(path); !available {
			return fmt.Errorf("required Go package %q is not linked", path)
		}
	}
	digest := sha256.Sum256([]byte(key))
	prefix := "\x00stored:" + hex.EncodeToString(digest[:]) + ":"
	for id, f := range record.Closures {
		if !strings.HasPrefix(id, prefix) || f.Name != id || f.Method || len(f.Code) == 0 {
			return fmt.Errorf("invalid nested closure definition")
		}
	}
	checkCode := func(code []Instruction) error {
		for _, in := range code {
			if in.Op == "closure" {
				if _, exists := record.Closures[in.S]; !exists {
					return fmt.Errorf("missing nested closure %q", in.S)
				}
			}
		}
		return nil
	}
	functions := []Function{record.Function}
	for _, f := range record.Closures {
		functions = append(functions, f)
	}
	for _, f := range functions {
		if err := checkCode(f.Code); err != nil {
			return err
		}
		for _, p := range f.Params {
			if err := checkCode(p.Default); err != nil {
				return err
			}
		}
	}
	return nil
}
