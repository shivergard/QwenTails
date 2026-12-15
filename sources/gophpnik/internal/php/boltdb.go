package php

import (
	"fmt"
	"path/filepath"
	"sync"
)

type boltOperation struct{ action, bucket, key, value string }
type boltStore interface {
	Close() error
	Get(bucket, key string) (string, bool, error)
	Update([]boltOperation) error
	Keys(bucket, prefix string, limit int) ([]string, error)
	Buckets() ([]string, error)
}

type boltDB struct {
	mu     sync.RWMutex
	store  boltStore
	closed bool
}

func (d *boltDB) close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	return d.store.Close()
}

func (vm *VM) boltBuiltin(name string, args []Value) (Value, error) {
	if err := vm.ctx.Err(); err != nil {
		return Value{}, err
	}
	if name == "bolt_open" {
		if args[0].Kind != "string" || args[0].S == "" {
			return Value{}, fmt.Errorf("database path must be a nonempty string")
		}
		path, err := filepath.Abs(vm.filePath(args[0].S))
		if err != nil {
			return Value{}, err
		}
		// Resolve existing files and symlinked parent directories before pooling.
		if real, e := filepath.EvalSymlinks(path); e == nil {
			path = real
		} else if parent, e := filepath.EvalSymlinks(filepath.Dir(path)); e == nil {
			path = filepath.Join(parent, filepath.Base(path))
		}
		r := vm.sharedTasks.resources
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return Value{}, fmt.Errorf("resource registry is closed")
		}
		for key, d := range r.databases {
			d.mu.RLock()
			closed := d.closed
			d.mu.RUnlock()
			if closed {
				delete(r.databases, key)
			}
		}
		if d := r.databases[path]; d != nil {
			return Value{Kind: "boltdb", database: d}, nil
		}
		if len(r.databases) >= 64 {
			return Value{}, fmt.Errorf("open database limit reached (64)")
		}
		store, err := openBoltStore(path)
		if err != nil {
			return Value{}, err
		}
		d := &boltDB{store: store}
		r.databases[path] = d
		return Value{Kind: "boltdb", database: d}, nil
	}
	if args[0].Kind != "boltdb" || args[0].database == nil {
		return Value{}, fmt.Errorf("expected BoltDB returned by bolt_open()")
	}
	d := args[0].database
	if name == "bolt_close" {
		return Value{}, d.close()
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return Value{}, fmt.Errorf("database is closed")
	}
	stringsResult := func(values []string, err error) (Value, error) {
		v := NewArray()
		for _, s := range values {
			v.A.Set(Value{}, String(s), true)
		}
		return v, err
	}
	if name == "bolt_buckets" {
		return stringsResult(d.store.Buckets())
	}
	if name == "bolt_batch" {
		if args[1].Kind != "array" {
			return Value{}, fmt.Errorf("operations must be an array")
		}
		if len(args[1].A.Entries) > 10000 {
			return Value{}, fmt.Errorf("batch exceeds 10000 operations")
		}
		var operations []boltOperation
		size := 0
		for _, entry := range args[1].A.Entries {
			if entry.Value.Kind != "array" {
				return Value{}, fmt.Errorf("each operation must be an array")
			}
			get := func(key string) (string, error) {
				v, ok := entry.Value.A.Get(String(key))
				if !ok || v.Kind != "string" {
					return "", fmt.Errorf("operation %s must be a string", key)
				}
				return v.S, nil
			}
			var op boltOperation
			var err error
			if op.action, err = get("op"); err != nil {
				return Value{}, err
			}
			if op.bucket, err = get("bucket"); err != nil {
				return Value{}, err
			}
			switch op.action {
			case "put", "delete":
				if op.key, err = get("key"); err != nil {
					return Value{}, err
				}
			case "create_bucket", "delete_bucket":
			default:
				return Value{}, fmt.Errorf("unknown batch operation %q", op.action)
			}
			if op.action == "put" {
				if op.value, err = get("value"); err != nil {
					return Value{}, err
				}
			}
			size += len(op.bucket) + len(op.key) + len(op.value)
			if size > 8<<20 {
				return Value{}, fmt.Errorf("batch data exceeds 8 MiB")
			}
			operations = append(operations, op)
		}
		return Bool(true), d.store.Update(operations)
	}
	for i := 1; i < len(args) && i < 3; i++ {
		if args[i].Kind != "string" {
			return Value{}, fmt.Errorf("bucket/key/prefix must be strings")
		}
	}
	bucket := args[1].S
	if bucket == "" {
		return Value{}, fmt.Errorf("bucket must not be empty")
	}
	switch name {
	case "bolt_get":
		value, found, err := d.store.Get(bucket, args[2].S)
		if !found {
			return Bool(false), err
		}
		return String(value), err
	case "bolt_put":
		if args[3].Kind != "string" {
			return Value{}, fmt.Errorf("value must be a string; use json_encode() for structured data")
		}
		if len(args[3].S) > 8<<20 {
			return Value{}, fmt.Errorf("value exceeds 8 MiB")
		}
		return Bool(true), d.store.Update([]boltOperation{{"put", bucket, args[2].S, args[3].S}})
	case "bolt_delete":
		return Bool(true), d.store.Update([]boltOperation{{action: "delete", bucket: bucket, key: args[2].S}})
	case "bolt_delete_bucket":
		return Bool(true), d.store.Update([]boltOperation{{action: "delete_bucket", bucket: bucket}})
	case "bolt_keys":
		prefix := ""
		limit := int64(1000)
		if len(args) > 2 {
			prefix = args[2].S
		}
		if len(args) > 3 {
			if args[3].Kind != "int" {
				return Value{}, fmt.Errorf("limit must be an integer")
			}
			limit = args[3].I
		}
		if limit < 1 || limit > 10000 {
			return Value{}, fmt.Errorf("limit must be between 1 and 10000")
		}
		return stringsResult(d.store.Keys(bucket, prefix, int(limit)))
	}
	return Value{}, fmt.Errorf("unknown database operation")
}
