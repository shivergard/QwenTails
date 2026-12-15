package php

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

const (
	sharedTaskLimit = 128
	sharedDataLimit = 1 << 20
	sharedRetention = time.Hour
)

// SharedTasks owns tasks independently of individual requests or sessions.
// Close cancels workers cooperatively; it does not wait for blocking host calls.
// A registry must not be copied after construction.
type SharedTasks struct {
	resources *runtimeResources
	mu        sync.Mutex
	ctx       context.Context
	cancel    context.CancelFunc
	tasks     map[string]*sharedTask
}

type sharedTask struct {
	mu                  sync.Mutex
	done                chan struct{}
	id, status, failure string
	data, result        Value
	out, errOut         bytes.Buffer
	finished            time.Time
}

func NewSharedTasks() *SharedTasks {
	ctx, cancel := context.WithCancel(context.Background())
	return &SharedTasks{resources: newResources(), ctx: ctx, cancel: cancel, tasks: make(map[string]*sharedTask)}
}

func (r *SharedTasks) Close() {
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	r.resources.close()
}

// Expiration is lazy: access or admission removes expired completed tasks.
func (r *SharedTasks) prune(now time.Time) {
	for id, task := range r.tasks {
		task.mu.Lock()
		expired := !task.finished.IsZero() && now.Sub(task.finished) >= sharedRetention
		task.mu.Unlock()
		if expired {
			delete(r.tasks, id)
		}
	}
}

func (r *SharedTasks) add() (*sharedTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	r.prune(time.Now())
	if len(r.tasks) >= sharedTaskLimit {
		var oldest string
		var finished time.Time
		for id, task := range r.tasks {
			task.mu.Lock()
			when := task.finished
			task.mu.Unlock()
			if !when.IsZero() && (oldest == "" || when.Before(finished)) {
				oldest, finished = id, when
			}
		}
		if oldest == "" {
			return nil, fmt.Errorf("shared task limit reached (%d active tasks)", sharedTaskLimit)
		}
		delete(r.tasks, oldest)
	}
	for {
		var random [24]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, err
		}
		id := hex.EncodeToString(random[:])
		if _, exists := r.tasks[id]; exists {
			continue
		}
		task := &sharedTask{id: id, status: "running", done: make(chan struct{})}
		r.tasks[id] = task
		return task, nil
	}
}

func (r *SharedTasks) read(id string) Value {
	r.mu.Lock()
	r.prune(time.Now())
	task := r.tasks[id]
	r.mu.Unlock()
	if task == nil {
		return Bool(false)
	}
	task.mu.Lock()
	defer task.mu.Unlock()
	value := NewArray()
	for _, field := range []struct {
		name  string
		value Value
	}{
		{"id", String(task.id)}, {"status", String(task.status)},
		{"data", task.data.Clone()}, {"output", String(task.out.String())},
		{"stderr", String(task.errOut.String())}, {"result", task.result.Clone()},
		{"error", Value{}},
	} {
		value.A.Set(String(field.name), field.value, false)
	}
	if task.failure != "" {
		value.A.Set(String("error"), String(task.failure), false)
	}
	return value
}

type sharedWriter struct {
	task   *sharedTask
	stderr bool
}

func (w sharedWriter) Write(data []byte) (int, error) {
	w.task.mu.Lock()
	defer w.task.mu.Unlock()
	b := &w.task.out
	if w.stderr {
		b = &w.task.errOut
	}
	if len(data) > sharedDataLimit-b.Len() {
		n, _ := b.Write(data[:sharedDataLimit-b.Len()])
		return n, fmt.Errorf("shared task output exceeds 1 MiB per stream")
	}
	return b.Write(data)
}

func (vm *VM) spawnShared(callee Value, args []Value) (Value, error) {
	if err := vm.ctx.Err(); err != nil {
		return Value{}, err
	}
	if err := vm.validateCallable(callee); err != nil {
		return Value{}, err
	}
	task, err := vm.sharedTasks.add()
	if err != nil {
		return Value{}, err
	}
	child, callee, arguments := vm.worker(vm.sharedTasks.ctx, sharedWriter{task, false}, sharedWriter{task, true}, callee, args)
	child.publishing = task
	go func() {
		defer close(task.done)
		defer child.cancel()
		var result Value
		var err error
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("goroutine panic: %v", p)
			}
			task.mu.Lock()
			defer task.mu.Unlock()
			task.status = "completed"
			if child.ctx.Err() != nil {
				task.status, task.failure = "cancelled", child.ctx.Err().Error()
			} else if err != nil {
				task.status, task.failure = "failed", err.Error()
			} else {
				task.result = result
			}
			task.finished = time.Now()
		}()
		result, err = child.callTask(callee, arguments)
		if err == nil {
			result, err = sharedData(result)
		}
	}()
	return String(task.id), nil
}

func (vm *VM) publish(value Value) error {
	if vm.publishing == nil {
		return fmt.Errorf("only available inside a go_spawn_shared() worker")
	}
	if err := vm.ctx.Err(); err != nil {
		return err
	}
	data, err := sharedData(value)
	if err != nil {
		return err
	}
	vm.publishing.mu.Lock()
	vm.publishing.data = data
	vm.publishing.mu.Unlock()
	return nil
}

// Shared results are data, not code or live handles. Structs become field arrays
// so readers do not need the originating program's method definitions. Bound
// depth and storage while copying, including cyclic and exponentially aliased data.
func sharedData(value Value) (Value, error) {
	remaining := sharedDataLimit
	return sharedDataDepth(value, 0, &remaining)
}

func sharedDataDepth(value Value, depth int, remaining *int) (Value, error) {
	*remaining -= 64 + len(value.S)
	if *remaining < 0 {
		return Value{}, fmt.Errorf("shared task data exceeds 1 MiB storage budget")
	}
	if depth > 64 {
		return Value{}, fmt.Errorf("shared task data nesting exceeds 64 (possible cycle)")
	}
	switch value.Kind {
	case "", "bool", "int", "float", "string":
		return value, nil
	case "gostruct":
		fields, err := goStructFields(value)
		if err != nil {
			return Value{}, err
		}
		return sharedDataDepth(fields, depth+1, remaining)
	case "phpstruct":
		fields := NewArray()
		for _, field := range value.record.definition.Fields {
			fields.A.Set(String(field.Name), value.record.fields[field.Name], false)
		}
		return sharedDataDepth(fields, depth+1, remaining)
	case "array":
		copy := NewArray()
		for _, entry := range value.A.Entries {
			*remaining -= 32 + len(entry.Key.S)
			v, err := sharedDataDepth(entry.Value, depth+1, remaining)
			if err != nil {
				return Value{}, err
			}
			copy.A.Entries = append(copy.A.Entries, Entry{entry.Key, v})
		}
		copy.A.Next = value.A.Next
		return copy, nil
	default:
		return Value{}, fmt.Errorf("shared task data cannot contain %s values", value.Kind)
	}
}
