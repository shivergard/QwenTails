package php

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func (vm *VM) bashExec(args []Value) (Value, error) {
	command, err := requireText(args[0], "command")
	if err != nil {
		return Value{}, err
	}
	opts, err := readNetworkOptions(args, 1, "stdin", "env", "cwd", "bash_path", "timeout_ms", "max_bytes")
	if err != nil {
		return Value{}, err
	}
	bash, err := opts.text("bash_path", "bash")
	if err != nil {
		return Value{}, err
	}
	stdin, err := opts.text("stdin", "")
	if err != nil {
		return Value{}, err
	}
	cwd, err := opts.text("cwd", ".")
	if err != nil {
		return Value{}, err
	}
	cwd, err = vm.networkPath(cwd)
	if err != nil {
		return Value{}, err
	}
	limit, err := opts.number("max_bytes", 8<<20, 1, networkBufferLimit)
	if err != nil {
		return Value{}, err
	}
	ctx, cancel, err := opts.context(vm.ctx, 30000)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	// A separate cancel lets output overflow stop Bash and its children too.
	ctx, abort := context.WithCancel(ctx)
	defer abort()
	cmd := exec.CommandContext(ctx, bash, "--noprofile", "--norc", "-c", command)
	cmd.Dir = cwd
	cmd.Env = cmd.Environ()
	if env, ok := opts["env"]; ok {
		if env.Kind != "array" || env.A == nil {
			return Value{}, fmt.Errorf("env must be an associative array")
		}
		for _, entry := range env.A.Entries {
			if entry.Key.Kind != "string" || entry.Value.Kind != "string" || entry.Key.S == "" || strings.ContainsAny(entry.Key.S, "=\x00") || strings.ContainsRune(entry.Value.S, 0) {
				return Value{}, fmt.Errorf("env requires valid string names and values without NUL")
			}
			cmd.Env = append(cmd.Env, entry.Key.S+"="+entry.Value.S)
		}
	}
	configureBashProcess(cmd)
	cmd.WaitDelay = time.Second
	stdout := &limitedNetworkOutput{limit: int(limit), abort: abort}
	stderr := &limitedNetworkOutput{limit: int(limit), abort: abort}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), stdout, stderr
	err = cmd.Run()
	// Run joins the output readers before the buffers are inspected.
	if stdout.overflow || stderr.overflow {
		return Value{}, fmt.Errorf("Bash output exceeds max_bytes")
	}
	if ctx.Err() != nil {
		return Value{}, ctx.Err()
	}
	status := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Value{}, fmt.Errorf("Bash execution: %w", err)
		}
		status = exit.ExitCode()
	}
	return commandResponse(stdout.data.String(), stderr.data.String(), status), nil
}
