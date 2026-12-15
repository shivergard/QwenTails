package php

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Session evaluates successive snippets without replaying earlier statements.
// It is owned by one REPL; use separate sessions for concurrent callers.
type Session struct {
	vm        *VM
	namespace string
	aliases   map[string]map[string]string
}

func NewSession(options Options) *Session {
	p := &Program{Version: BytecodeVersion, File: "<repl>", Functions: map[string]Function{}}
	return &Session{vm: newVM(p, options), aliases: map[string]map[string]string{}}
}

// Close cancels outstanding goroutines. Cancellation is cooperative at VM instruction
// checks; an in-progress blocking Go adapter must return before its task can stop.
func (s *Session) Close() { s.vm.cancel() }

// Err reports an initialization failure, including a corrupt function store.
func (s *Session) Err() error { return s.vm.initErr }

// Help returns documentation without evaluating PHP or changing session state.
// An empty subject lists topics; other subjects name a topic, function or type.
func (s *Session) Help(subject string) (string, error) {
	if subject == "" {
		return s.vm.help(Value{})
	}
	return s.vm.help(String(subject))
}

// InspectVariables describes all current top-level variables without executing
// PHP or changing the session. Compiler temporaries are omitted.
func (s *Session) InspectVariables() string {
	names := make([]string, 0, len(s.vm.globals.vars))
	for name := range s.vm.globals.vars {
		if !strings.HasPrefix(name, "\x00") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var text strings.Builder
	fmt.Fprintf(&text, "Variables (%d):\n", len(names))
	for _, name := range names {
		fmt.Fprintf(&text, "$%s = ", name)
		dump(&text, s.vm.globals.vars[name], 0)
	}
	return text.String()
}

func (s *Session) Eval(source string) (result Result, err error) {
	return s.EvalContext(s.vm.lifetimeCtx, source)
}

// EvalFile evaluates a complete PHP file (including opening tags) in this
// session. The caller supplies its contents and filename; no file is read here.
func (s *Session) EvalFile(source, filename string) (Result, error) {
	return s.EvalFileContext(s.vm.lifetimeCtx, source, filename)
}

// EvalContext evaluates one foreground entry. Canceling ctx stops that entry;
// session state and independently spawned workers remain available afterwards.
// Like Eval, it must not run concurrently with other Session methods.
func (s *Session) EvalContext(ctx context.Context, source string) (Result, error) {
	return s.eval(ctx, source, "<repl>", true)
}

// EvalFileContext is EvalFile with cancellation limited to this evaluation.
func (s *Session) EvalFileContext(ctx context.Context, source, filename string) (Result, error) {
	return s.eval(ctx, source, filename, false)
}

func (s *Session) eval(ctx context.Context, source, filename string, fragment bool) (result Result, err error) {
	execution, cancel := context.WithCancel(s.vm.lifetimeCtx)
	stop := context.AfterFunc(ctx, cancel)
	if ctx.Err() != nil {
		cancel()
	}
	previous := s.vm.ctx
	s.vm.ctx = execution
	defer func() {
		s.vm.ctx = previous
		stop()
		cancel()
	}()

	if s.vm.initErr != nil {
		return Result{ExitCode: 255}, s.vm.initErr
	}
	root, err := parse(source, fragment)
	if err != nil {
		return result, err
	}
	// Compilation is transactional: a malformed entry cannot corrupt live functions
	// or import aliases. Runtime side effects before an error remain visible.
	p := &Program{Version: BytecodeVersion, File: filename, Functions: map[string]Function{}, GoImports: append([]string(nil), s.vm.program.GoImports...)}
	for name, f := range s.vm.program.Functions {
		p.Functions[name] = f
	}
	p.Structs = map[string]StructType{}
	for name, definition := range s.vm.program.Structs {
		p.Structs[name] = definition
	}
	aliases := map[string]map[string]string{}
	for ns, entries := range s.aliases {
		aliases[ns] = map[string]string{}
		for name, path := range entries {
			aliases[ns][name] = path
		}
	}
	replaceable := make(map[string]bool, len(s.vm.storedFunctions))
	for name, stored := range s.vm.storedFunctions {
		replaceable[name] = stored
	}
	c := &compiler{program: p, namespace: s.namespace, goAliases: aliases, replaceableFunctions: replaceable}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(compileError); ok {
				err = e
			} else {
				panic(r)
			}
		}
	}()
	c.compileRoot(root)
	s.namespace, s.aliases = c.namespace, aliases
	s.vm.program = p
	s.vm.storedFunctions = replaceable
	return s.vm.run()
}

// InputComplete distinguishes multiline entries from entries ready to evaluate.
// Syntax errors in a completed entry are reported by Eval.
func InputComplete(source string) bool {
	ts, err := lex(source, true)
	if err != nil {
		return !strings.Contains(err.Error(), "unterminated")
	}
	var stack []string
	last := ""
	for _, t := range ts {
		switch t.kind {
		case "eof":
			continue
		case "(", "[", "{":
			stack = append(stack, t.kind)
		case ")", "]", "}":
			if len(stack) == 0 {
				return true
			}
			want := map[string]string{")": "(", "]": "[", "}": "{"}[t.kind]
			if stack[len(stack)-1] != want {
				return true
			}
			stack = stack[:len(stack)-1]
		}
		last = t.kind
	}
	if len(stack) > 0 {
		return false
	}
	if last == "}" {
		_, err := parse(source, true)
		if err != nil && strings.Contains(err.Error(), `got ""`) {
			return false
		}
	}
	return last == "" || last == ";" || last == "}"
}

// CheckInputSyntax validates REPL syntax without running code or resolving
// names/imports. Imports can come from the session's preload environment.
func CheckInputSyntax(source string) error {
	_, err := parse(source, true)
	return err
}
