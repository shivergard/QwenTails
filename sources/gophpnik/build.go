// Package php53 builds standalone native executables from PHP bytecode.
package php53

import (
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"php53/internal/php"
)

//go:embed internal/php/*.go go.mod go.sum all:vendor
var sources embed.FS

type BuildOptions struct {
	Output, GOOS, GOARCH string
	Log                  io.Writer
}

// Build compiles the embedded VM and already compiled bytecode with the local Go toolchain.
// Generated executables need neither a Go toolchain nor PHP at runtime.
func Build(ctx context.Context, program *php.Program, options BuildOptions) error {
	bindings, err := php.GoBindingFiles(program)
	if err != nil {
		return err
	}
	// Function definitions loaded at runtime may use any registered Go package.
	// Keep those adapters linked even when the main script has no static import.
	allBindings, err := php.GoBindingFiles(&php.Program{Version: php.BytecodeVersion, GoImports: php.GoPackages()})
	if err != nil {
		return err
	}
	for name := range allBindings {
		bindings[name] = true
	}
	for name := range bindings {
		if _, err := sources.ReadFile("internal/php/" + name); err != nil {
			return fmt.Errorf("Go binding source %s is not embedded: %w", name, err)
		}
	}
	if options.Output == "" {
		return fmt.Errorf("an output path is required")
	}
	if options.GOOS == "" {
		options.GOOS = runtime.GOOS
	}
	if options.GOARCH == "" {
		options.GOARCH = runtime.GOARCH
	}
	if !validTargetPart(options.GOOS) || !validTargetPart(options.GOARCH) {
		return fmt.Errorf("invalid target %s/%s", options.GOOS, options.GOARCH)
	}
	goTool, e := exec.LookPath("go")
	if bundled := filepath.Join(runtime.GOROOT(), "bin", "go"); runtime.GOROOT() != "" {
		if info, err := os.Stat(bundled); err == nil && !info.IsDir() {
			goTool, e = bundled, nil
		}
	}
	if e != nil {
		return fmt.Errorf("native compilation requires Go 1.26 or newer on PATH: %w", e)
	}
	output, e := filepath.Abs(options.Output)
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "php53-native-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	e = fs.WalkDir(sources, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(dir, filepath.FromSlash(path)), 0755)
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if strings.HasPrefix(path, "internal/php/gopkg_") && !bindings[entry.Name()] {
			return nil
		}
		data, err := sources.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, filepath.FromSlash(path)), data, 0644)
	})
	if e != nil {
		return e
	}
	data, e := program.Marshal()
	if e != nil {
		return e
	}
	main := `package main
import("fmt";"os";"php53/internal/php")
func main(){
 program,err:=php.Decode([]byte(` + strconv.Quote(string(data)) + `))
 if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(255)}
 result,err:=php.Run(program,php.Options{Args:os.Args})
 if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(255)}
 os.Exit(result.ExitCode)
}
`
	if e = os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0644); e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(output), 0755); e != nil {
		return e
	}
	// Build into a temporary sibling so failures never leave a partial executable.
	temp, e := os.CreateTemp(filepath.Dir(output), ".php53-output-*")
	if e != nil {
		return e
	}
	tmpOutput := temp.Name()
	if e = temp.Close(); e != nil {
		return e
	}
	defer os.Remove(tmpOutput)
	cmd := exec.CommandContext(ctx, goTool, "build", "-mod=vendor", "-p=2", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", tmpOutput, ".")
	cmd.Dir = dir
	cmd.Env = replaceEnv(os.Environ(), map[string]string{"GOOS": options.GOOS, "GOARCH": options.GOARCH, "CGO_ENABLED": "0", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOFLAGS": ""})
	log := options.Log
	if log == nil {
		log = os.Stderr
	}
	cmd.Stdout = log
	cmd.Stderr = log
	if e = cmd.Run(); e != nil {
		return fmt.Errorf("build %s/%s: %w", options.GOOS, options.GOARCH, e)
	}
	if e = os.Chmod(tmpOutput, 0755); e != nil {
		return e
	}
	if e = os.Rename(tmpOutput, output); e != nil {
		return e
	}
	return nil
}
func replaceEnv(env []string, updates map[string]string) []string {
	out := make([]string, 0, len(env)+len(updates))
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if _, ok := updates[key]; !ok {
			out = append(out, item)
		}
	}
	for key, value := range updates {
		out = append(out, key+"="+value)
	}
	return out
}
func validTargetPart(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
