package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"php53"
	"php53/internal/php"
)

const version = "0.15.0"

func main() { os.Exit(mainCLI(os.Args[1:])) }
func mainCLI(args []string) int {
	// The REPL owns SIGINT: it cancels only the current foreground operation.
	if len(args) > 0 && (args[0] == "repl" || args[0] == "-a") {
		return replCLI(context.Background(), args[1:])
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if len(args) == 0 {
		usage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "help", "--help", "-h":
		usage(os.Stdout)
		return 0
	case "version", "--version", "-v":
		fmt.Printf("GoPHPnik %s (php53) — experimental PHP 5.3 subset in Go (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "targets":
		cmd := exec.CommandContext(ctx, "go", "tool", "dist", "list")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "targets requires Go on PATH:", err)
			return 1
		}
		return 0
	case "builtins":
		fmt.Println(strings.Join(php.Builtins(), "\n"))
		return 0
	case "go-packages":
		if len(args) == 1 {
			fmt.Println(strings.Join(php.GoPackages(), "\n"))
			return 0
		}
		if len(args) != 2 {
			return cliError("usage: php53 go-packages [go/package]")
		}
		exports, err := php.GoExports(args[1])
		if err != nil {
			return cliError(err)
		}
		fmt.Println(strings.Join(exports, "\n"))
		return 0
	case "serve", "server":
		return serverCLI(ctx, args[1:], false)
	case "-S":
		return serverCLI(ctx, args[1:], true)
	case "compile", "build":
		return compileCLI(ctx, args[1:])
	case "-r":
		if len(args) < 2 {
			return cliError("-r needs PHP code without opening tags")
		}
		p, err := php.Compile(args[1], "<command line>", true)
		if err != nil {
			return cliError(err)
		}
		return run(ctx, p, append([]string{"<command line>"}, args[2:]...), 0)
	case "-l", "lint":
		if len(args) != 2 {
			return cliError("lint needs one source file")
		}
		p, err := readProgram(args[1])
		if err != nil {
			return cliError(err)
		}
		fmt.Println("No syntax errors in", p.File)
		return 0
	case "run":
		args = args[1:]
	}
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	max := flags.Uint64("max-steps", 0, "maximum bytecode instructions (0 = unlimited)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	args = flags.Args()
	if len(args) == 0 {
		return cliError("missing PHP source file")
	}
	p, err := readProgram(args[0])
	if err != nil {
		return cliError(err)
	}
	return run(ctx, p, args, *max)
}
func run(ctx context.Context, p *php.Program, args []string, max uint64) int {
	result, err := php.Run(p, php.Options{Args: args, Context: ctx, MaxSteps: max})
	if err != nil {
		return cliError(err)
	}
	return result.ExitCode
}
func readProgram(path string) (*php.Program, error) {
	var data []byte
	var err error
	filename := path
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
		filename = "<stdin>"
	} else {
		data, err = os.ReadFile(path)
		if absolute, e := filepath.Abs(path); e == nil {
			filename = absolute
		}
	}
	if err != nil {
		return nil, err
	}
	return php.Compile(string(data), filename, false)
}
func compileCLI(ctx context.Context, args []string) int {
	flags := flag.NewFlagSet("compile", flag.ContinueOnError)
	output := flags.String("o", "", "output executable")
	target := flags.String("target", runtime.GOOS+"/"+runtime.GOARCH, "Go OS/architecture target")
	emit := flags.Bool("emit-bytecode", false, "write portable JSON bytecode instead of a native executable")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		return cliError("usage: php53 compile [-o output] [-target os/arch] source.php")
	}
	p, err := readProgram(flags.Arg(0))
	if err != nil {
		return cliError(err)
	}
	parts := strings.Split(*target, "/")
	if len(parts) != 2 {
		return cliError("target must be GOOS/GOARCH")
	}
	if *output == "" {
		*output = strings.TrimSuffix(filepath.Base(flags.Arg(0)), filepath.Ext(flags.Arg(0)))
		if *emit {
			*output += ".phpbc"
		} else if parts[0] == "windows" {
			*output += ".exe"
		} else if parts[1] == "wasm" {
			*output += ".wasm"
		} else {
			*output += ".bin"
		}
	}
	if flags.Arg(0) != "-" {
		sourceAbs, _ := filepath.Abs(flags.Arg(0))
		outputAbs, _ := filepath.Abs(*output)
		if sourceAbs == outputAbs {
			return cliError("output must not overwrite the input source")
		}
		if sourceInfo, e := os.Stat(sourceAbs); e == nil {
			if outputInfo, e := os.Stat(outputAbs); e == nil && os.SameFile(sourceInfo, outputInfo) {
				return cliError("output must not overwrite the input source")
			}
		}
	}
	if *emit {
		data, e := p.Marshal()
		if e != nil {
			return cliError(e)
		}
		if e = os.WriteFile(*output, data, 0644); e != nil {
			return cliError(e)
		}
	} else if err = php53.Build(ctx, p, php53.BuildOptions{Output: *output, GOOS: parts[0], GOARCH: parts[1]}); err != nil {
		return cliError(err)
	}
	fmt.Fprintln(os.Stderr, "Created", *output)
	return 0
}
func cliError(err any) int { fmt.Fprintln(os.Stderr, "php53:", err); return 255 }
func usage(w io.Writer) {
	fmt.Fprint(w, `GoPHPnik (php53) — experimental PHP 5.3 subset in Go

Usage:
  php53 [run] [--max-steps N] script.php [arguments...]
  php53 -r 'echo "Hello\n";'
  php53 -l script.php
  php53 repl [--preload file.php]   (also: php53 -a)
  php53 -S 127.0.0.1:8000 -t public [router.php]
  php53 serve [-addr 127.0.0.1:8000] [-t public] [router.php]
  php53 compile [-o app] [-target linux/arm64] script.php
  php53 compile -emit-bytecode -o app.phpbc script.php
  php53 targets
  php53 builtins
  php53 go-packages [go/package]
  php53 version

Flags precede the source filename. Use '-' to read PHP source from stdin.
Native compilation needs Go 1.26+; execution does not need Go or PHP.
See README.md for supported syntax and compatibility limitations.
`)
}
