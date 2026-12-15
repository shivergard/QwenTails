package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"php53/internal/php"
)

func replCLI(ctx context.Context, args []string) int {
	flags := flag.NewFlagSet("repl", flag.ContinueOnError)
	preload := flags.String("preload", os.Getenv("PHP53_REPL_PRELOAD"), "PHP startup file (default: PHP53_REPL_PRELOAD)")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		return cliError("usage: php53 repl [--preload file.php] (or php53 -a [--preload file.php])")
	}
	config, err := loadREPLConfig()
	if err != nil {
		return cliError(err)
	}
	info, _ := os.Stdin.Stat()
	interactive := info != nil && info.Mode()&os.ModeCharDevice != 0
	restore, terminal := prepareREPLTerminal(os.Stdin)
	defer restore()
	var history *replHistory
	if interactive {
		path, err := defaultREPLHistoryPath()
		if err == nil {
			history, err = loadREPLHistory(path)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "php53: history:", err)
		}
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	poweroff := false
	code := replWithProcessTimeout(ctx, os.Stdin, os.Stdout, os.Stderr, interactive, terminal, history, *preload, config, interrupts, func() { poweroff = true })
	restore()
	if poweroff {
		if err := requestREPLPoweroff(); err != nil {
			fmt.Fprintln(os.Stderr, "php53: inactivity:", err)
		}
	}
	return code
}
func repl(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive bool) int {
	return replWithTerminal(ctx, in, out, errOut, interactive, false)
}
func replWithTerminal(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive, terminal bool) int {
	return replWithHistory(ctx, in, out, errOut, interactive, terminal, nil)
}
func replWithHistory(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive, terminal bool, history *replHistory) int {
	return replWithPreload(ctx, in, out, errOut, interactive, terminal, history, "")
}
func replWithPreload(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive, terminal bool, history *replHistory, preload string) int {
	return replWithConfig(ctx, in, out, errOut, interactive, terminal, history, preload, nil)
}

func replWithConfig(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive, terminal bool, history *replHistory, preload string, config *replSaveConfig) int {
	return replWithInterrupts(ctx, in, out, errOut, interactive, terminal, history, preload, config, nil)
}

func replWithInterrupts(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive, terminal bool, history *replHistory, preload string, config *replSaveConfig, interrupts <-chan os.Signal) int {
	return replWithProcessTimeout(ctx, in, out, errOut, interactive, terminal, history, preload, config, interrupts, nil)
}

func replWithProcessTimeout(ctx context.Context, in io.Reader, out, errOut io.Writer, interactive, terminal bool, history *replHistory, preload string, config *replSaveConfig, interrupts <-chan os.Signal, poweroff func()) (code int) {
	if history == nil {
		history = &replHistory{}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	setting, err := php.LoadProcessTimeout(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return 130
		}
		fmt.Fprintln(errOut, "php53: timeoutProcess:", err)
		return 1
	}
	// Piped REPL input is batch work, not an interactive inactivity session.
	if !interactive {
		setting = php.ProcessTimeout{Type: "off"}
	}
	inactivity := newREPLInactivity(ctx, setting, func() { fmt.Fprint(out, "\a") }, cancel)
	defer func() {
		inactivity.stop()
		if action := inactivity.action(); action != "" {
			fmt.Fprintln(errOut, "php53: inactivity timeout reached; exiting REPL ("+action+")")
			code = 124
			if action == "poweroff" && poweroff != nil {
				poweroff()
			}
		}
	}()
	route := &replRoute{destination: out}
	errorRoute := &replRoute{destination: errOut}
	output := &replOutput{Writer: route}
	workspace := &replWorkspace{ctx: ctx, history: history, route: route, errorRoute: errorRoute, config: config}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-interrupts:
				if !ok {
					return
				}
				inactivity.touch()
				workspace.foreground.interrupt()
			}
		}
	}()
	options := php.Options{ProcessTimeout: func(setting php.ProcessTimeout) {
		if interactive {
			inactivity.configure(setting)
		}
	}, Context: ctx, Stdout: output, Stderr: errorRoute, Args: []string{"<repl>"}, MaxCallDepth: -1}
	options.GMan = func(name string) error {
		if workspace.replaying {
			return nil
		}
		if !interactive || !terminal {
			return fmt.Errorf("gman() needs an interactive terminal REPL")
		}
		return workspace.requestEditor(name)
	}
	options.BoltDBView = func(path string) error {
		if workspace.replaying {
			return nil
		}
		if !interactive || !terminal {
			return fmt.Errorf("boltDbView() needs an interactive terminal REPL")
		}
		return workspace.requestDatabase(path)
	}
	workspace.options = options
	session := php.NewSession(options)
	workspace.session = &session
	defer func() { session.Close() }()
	if ctx.Err() != nil {
		return 130
	}
	if err := session.Err(); err != nil {
		fmt.Fprintln(errOut, "php53:", err)
		return 1
	}
	if preload != "" {
		filename, err := filepath.Abs(preload)
		if err != nil {
			fmt.Fprintln(errOut, "php53: preload:", err)
			return 1
		}
		source, err := os.ReadFile(filename)
		if err != nil {
			fmt.Fprintln(errOut, "php53: preload:", err)
			return 1
		}
		workspace.preloadSource, workspace.preloadFilename = string(source), filename
		foreground, finish := workspace.foreground.begin(ctx)
		result, err := session.EvalFileContext(foreground, string(source), filename)
		interrupted := foreground.Err() != nil
		finish()
		if ctx.Err() != nil {
			return 130
		}
		if err != nil && !interrupted {
			fmt.Fprintf(errOut, "php53: preload %s: %v\n", filename, err)
			return 1
		}
		if interrupted {
			fmt.Fprintln(out, "^C (preload interrupted)")
		}
		if result.Exited {
			return result.ExitCode
		}
	}
	reader := newREPLReaderWithActivity(in, out, terminal, inactivity.touch)
	defer close(reader.done)
	reader.history = history
	reader.columns = replTerminalColumns()
	var transcript strings.Builder
	workspace.transcript = &transcript
	partialCursor := 0
	var partial string
	var pending strings.Builder
	workspace.pending = &pending
	if interactive {
		if output.takeNewline() {
			fmt.Fprintln(out)
		}
		fmt.Fprintln(out, "GoPHPnik interactive shell. Enter PHP without opening tags; :help for commands.")
	}
	for {
		if workspace.open {
			if err := workspace.run(reader, out); err != nil {
				fmt.Fprintln(errOut, "php53: editor:", err)
			}
			reader.columns = replTerminalColumns()
			if ctx.Err() != nil {
				return 130
			}
			if workspace.exited {
				return workspace.exitCode
			}
		}
		if interactive && output.takeNewline() {
			fmt.Fprintln(out)
		}
		reader.prompt = "php > "
		if pending.Len() != 0 {
			reader.prompt = "... > "
		}
		if terminal && len(reader.prompt) >= reader.columns-1 {
			reader.prompt = "> "
		}
		if interactive {
			fmt.Fprint(out, reader.prompt)
		}
		line, save, readErr := workspace.read(reader, partial, partialCursor, true)
		partial = ""
		partialCursor = 0
		if ctx.Err() != nil {
			return 130
		}
		if readErr == context.Canceled {
			pending.Reset()
			fmt.Fprintln(out, "^C")
			continue
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			fmt.Fprintln(errOut, "php53:", readErr)
			return 1
		}
		trimmed := strings.TrimSpace(line)
		if !save {
			if err := history.add(line); err != nil {
				fmt.Fprintln(errOut, "php53: history:", err)
			}
		}
		if save || trimmed == ":save" || strings.HasPrefix(trimmed, ":save ") {
			path := strings.TrimSpace(strings.TrimPrefix(trimmed, ":save"))
			source := transcript.String()
			if save {
				partial = line
				partialCursor = reader.cursor
				source += line
				path = ""
			}

			defaultPath := ""
			if path == "" && config != nil {
				defaultPath = config.pathAt(time.Now())
			}
			if path == "" && config != nil && config.AutoSave {
				path = defaultPath
			}
			if path == "" {
				reader.prompt = "Save PHP as (blank cancels): "
				if defaultPath != "" {
					fmt.Fprintf(out, "Default export: %s\n", defaultPath)
					reader.prompt = "Save PHP as (Enter=default, :cancel cancels): "
				}
				if terminal && reader.columns < 40 {
					reader.prompt = "Save as: "
				}
				fmt.Fprint(out, reader.prompt)
				path, _, readErr = workspace.read(reader, "", 0, false)
				if ctx.Err() != nil {
					return 130
				}
				if readErr == context.Canceled {
					fmt.Fprintln(out, "^C\nSave cancelled.")
					continue
				}
				if readErr != nil && readErr != io.EOF {
					fmt.Fprintln(errOut, "php53:", readErr)
					return 1
				}
				if readErr == io.EOF {
					path = ""
				} else if strings.TrimSpace(path) == "" {
					path = defaultPath
				}
			}
			path = strings.TrimSpace(path)
			if path == "" || (config != nil && path == ":cancel") {
				fmt.Fprintln(out, "Save cancelled.")
				continue
			}
			if defaultPath != "" && path == defaultPath {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					fmt.Fprintln(errOut, "php53: save:", err)
					continue
				}
			}

			name, err := saveREPLSource(path, source)
			if err != nil {
				fmt.Fprintln(errOut, "php53: save:", err)
			} else {
				fmt.Fprintf(out, "Saved PHP input to %s\n", name)
			}
			continue
		}
		// Handle help before accumulating PHP, including an unfinished entry.
		// Subjects are literal names, never PHP expressions to evaluate.
		if fields := strings.Fields(trimmed); len(fields) > 0 && fields[0] == ":help" {
			subject := strings.TrimSpace(strings.TrimPrefix(trimmed, ":help"))
			if subject == "" {
				fmt.Fprintln(out, ":help [topic/function/type]  (also works during multiline input)\n:vars (list current variables; also works during multiline input)\nboltDbView([path]); (browse and edit a BoltDB database)\n:help syntax-shortcuts (bare calls, formatted printing, array select)\ngman(); (toggle GMan session editor with bottom REPL panel)\ngman(\"functionName\"); (edit a stored function; Ctrl+O saves and reloads)\n:quit  :reset (clear session; does not reload startup file)  :cancel (discard pending input)\n:clear or clear(); (clear screen; preserve session and history)\n:save [file.php]  (Ctrl+O on supported terminals)\n~/.gophpnik.json: repl save_directory, save_filename, auto_save.\nWith a configured default: Enter accepts, :cancel cancels; otherwise blank cancels.\nCtrl+C: interrupt foreground PHP or discard pending input; keep session.\nUp/Down: history; Left/Right: cursor; Home/End and Delete also work.\nSaves all PHP input, including failed/cancelled entries; existing files are kept.\nEnd statements with ';'. Use echo or var_dump to display values.\nEnter :help on its own line; unfinished PHP is preserved.\nExamples: :help channels, :help strlen (no quotes or semicolon).")
			}
			documentation, err := session.Help(subject)
			if err != nil {
				fmt.Fprintln(errOut, "php53: help:", err)
			} else {
				fmt.Fprint(out, documentation)
			}
			continue
		}
		switch trimmed {
		case ":vars":
			fmt.Fprint(out, session.InspectVariables())
			continue
		case ":quit", ":exit":
			return 0
		case ":clear":
			fmt.Fprint(output, "\x1b[2J\x1b[H")
			continue
		case ":reset":
			workspace.preloadSource = ""
			workspace.preloadFilename = ""
			session.Close()
			session = php.NewSession(options)
			if err := session.Err(); err != nil {
				fmt.Fprintln(errOut, "php53:", err)
				return 1
			}
			pending.Reset()
			continue
		case ":cancel":
			pending.Reset()
			continue
		}
		transcript.WriteString(line)
		transcript.WriteByte('\n')
		pending.WriteString(line)
		pending.WriteByte('\n')
		if pending.Len() > 1<<20 {
			fmt.Fprintln(errOut, "php53: REPL entry exceeds 1 MiB")
			pending.Reset()
			continue
		}
		if !php.InputComplete(pending.String()) {
			continue
		}
		result, err := workspace.eval(pending.String())
		pending.Reset()
		if err != nil {
			fmt.Fprintln(errOut, "php53:", err)
		}
		if result.Exited {
			return result.ExitCode
		}
		if ctx.Err() != nil {
			return 130
		}
	}
	if strings.TrimSpace(pending.String()) != "" {
		result, err := workspace.eval(pending.String())
		if err != nil {
			fmt.Fprintln(errOut, "php53:", err)
			return 1
		}
		return result.ExitCode
	}
	return 0
}

// Keep each editable prompt on its own row even when PHP echo omits a newline.
type replOutput struct {
	mu sync.Mutex
	io.Writer
	needsNewline bool
}

func (w *replOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.Writer.Write(p)
	if n > 0 {
		w.needsNewline = p[n-1] != '\n' && !strings.HasSuffix(string(p[:n]), "\x1b[H")
	}
	return n, err
}

func (w *replOutput) takeNewline() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	needed := w.needsNewline
	w.needsNewline = false
	return needed
}
