package php

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
)

// A task publishes all fields through done. Only the output-once guard is
// mutable after publication. Handles can therefore safely cross VM boundaries.
type goTask struct {
	done        chan struct{}
	result      Value
	err         error
	out, errOut bytes.Buffer
	outputOnce  sync.Once
	outputErr   error
}

// Each boundary gets one snapshot graph, preserving aliases and cycles inside
// the worker while keeping mutable objects independent of the parent.
type valueSnapshot struct {
	records  map[*phpObject]*phpObject
	objects  map[*goObject]*goObject
	arrays   map[*Array]*Array
	closures map[*closure]*closure
}

func newValueSnapshot() *valueSnapshot {
	return &valueSnapshot{records: map[*phpObject]*phpObject{}, objects: map[*goObject]*goObject{}, arrays: map[*Array]*Array{}, closures: map[*closure]*closure{}}
}
func isolatedValue(v Value) Value { return newValueSnapshot().value(v) }
func isolatedValues(values map[string]Value) map[string]Value {
	return newValueSnapshot().values(values)
}
func (s *valueSnapshot) values(values map[string]Value) map[string]Value {
	copied := make(map[string]Value, len(values))
	for name, value := range values {
		copied[name] = s.value(value)
	}
	return copied
}
func (s *valueSnapshot) value(v Value) Value {
	switch v.Kind {
	case "phpstruct":
		original := v.record
		if copy, ok := s.records[original]; ok {
			v.record = copy
			return v
		}
		copy := &phpObject{definition: original.definition}
		s.records[original] = copy
		copy.fields = s.values(original.fields)
		v.record = copy
	case "gostruct":
		original := v.object
		if copy, ok := s.objects[original]; ok {
			v.object = copy
			return v
		}
		v.object = &goObject{value: copyGoData(original.value)}
		s.objects[original] = v.object
	case "array":
		if v.A != nil {
			original := v.A
			if copy, ok := s.arrays[original]; ok {
				v.A = copy
				return v
			}
			copy := &Array{Next: original.Next}
			s.arrays[original] = copy
			for _, entry := range original.Entries {
				copy.Entries = append(copy.Entries, Entry{entry.Key, s.value(entry.Value)})
			}
			v.A = copy
		}
	case "closure":
		if v.closure != nil {
			original := v.closure
			if copy, ok := s.closures[original]; ok {
				v.closure = copy
				return v
			}
			copy := &closure{name: original.name}
			s.closures[original] = copy
			copy.captures = s.values(original.captures)
			v.closure = copy
		}
	}
	return v
}

func (vm *VM) validateCallable(callee Value) error {
	if receiver, method, ok := methodCallback(callee); ok {
		if err := validateStructMethod(receiver, method); err != nil {
			return err
		}
	} else {
		name := strings.ToLower(strings.TrimPrefix(callee.Text(), "\\"))
		if callee.Kind == "closure" && callee.closure != nil {
			name = callee.closure.name
		} else if callee.Kind != "string" {
			return fmt.Errorf("first argument must be a function name or closure, or array(object, method)")
		}
		f, function := vm.program.Functions[name]
		_, builtin := arities[name]
		if !function && (!builtin || name == "boolval") {
			return fmt.Errorf("undefined function %s", callee.Text())
		}
		if f.Method && (callee.closure == nil || callee.closure.captures["this"].Kind != "phpstruct") {
			return fmt.Errorf("method %s requires a struct receiver", f.Name)
		}
	}
	return nil
}

func (vm *VM) worker(ctx context.Context, out, errOut io.Writer, callee Value, args []Value) (*VM, Value, []Value) {
	child := newVM(vm.program, Options{
		skipFunctionAutoload: true,
		ProcessTimeout:       vm.processTimeout,
		Context:              ctx, Stdout: out, Stderr: errOut, SharedTasks: vm.sharedTasks,
		MaxSteps: vm.maxSteps, MaxCallDepth: vm.maxCallDepth, Input: vm.input, WorkDir: vm.workDir,
	})
	child.functionDB = vm.functionDB
	snapshot := newValueSnapshot()
	child.globals.vars = snapshot.values(vm.globals.vars)
	child.constants = snapshot.values(vm.constants)
	if vm.response != nil {
		child.response = NewHTTPResponse()
		child.response.Status = vm.response.Status
		for name, values := range vm.response.Headers {
			child.response.Headers[name] = append([]string(nil), values...)
		}
	}
	callee = snapshot.value(callee)
	arguments := make([]Value, len(args))
	for i, arg := range args {
		arguments[i] = snapshot.value(arg)
	}
	return child, callee, arguments
}

func (vm *VM) callTask(callee Value, arguments []Value) (Value, error) {
	result, err := vm.evaluate(func() Value {
		if err := vm.ctx.Err(); err != nil {
			vm.fault(0, "%v", err)
		}
		return vm.call(callee, arguments, vm.globals, 0)
	})
	if err == nil && result.Exited {
		err = fmt.Errorf("goroutine exited with status %d", result.ExitCode)
	}
	return result.Value, err
}

func (vm *VM) spawn(callee Value, args []Value) (Value, error) {
	if err := vm.ctx.Err(); err != nil {
		return Value{}, err
	}
	if err := vm.validateCallable(callee); err != nil {
		return Value{}, err
	}
	task := &goTask{done: make(chan struct{})}
	// REPL foreground cancellation must not end independently spawned work.
	child, callee, arguments := vm.worker(vm.lifetimeCtx, &task.out, &task.errOut, callee, args)
	go func() {
		defer close(task.done)
		defer child.cancel()
		// A panic in a host adapter must not crash the hosting process.
		defer func() {
			if r := recover(); r != nil {
				task.err = fmt.Errorf("goroutine panic: %v", r)
			}
		}()
		task.result, task.err = child.callTask(callee, arguments)
	}()
	return Value{Kind: "task", task: task}, nil
}

func (vm *VM) await(value Value) (Value, error) {
	if value.Kind != "task" || value.task == nil {
		return Value{}, fmt.Errorf("expected a task returned by go_spawn()")
	}
	task := value.task
	select {
	case <-vm.ctx.Done():
		return Value{}, vm.ctx.Err()
	case <-task.done:
	}
	task.outputOnce.Do(func() {
		_, task.outputErr = io.Copy(vm.out, bytes.NewReader(task.out.Bytes()))
		if _, err := io.Copy(vm.errOut, bytes.NewReader(task.errOut.Bytes())); task.outputErr == nil {
			task.outputErr = err
		}
	})
	if task.err != nil {
		return Value{}, task.err
	}
	if task.outputErr != nil {
		return Value{}, task.outputErr
	}
	return isolatedValue(task.result), nil
}
