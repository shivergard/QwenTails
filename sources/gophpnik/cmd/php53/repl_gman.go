package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"php53/internal/gman"
	"php53/internal/php"
)

var runGMan gman.Runner = gman.Run

type replWorkspace struct {
	foreground                     replForeground
	databaseMode                   bool
	databasePath                   string
	functionName, functionSource   string
	functionDrafts                 map[string]string
	draftValid                     bool
	file                           gman.FileBuffer
	ctx                            context.Context
	options                        php.Options
	session                        **php.Session
	transcript, pending            *strings.Builder
	history                        *replHistory
	route, errorRoute              *replRoute
	config                         *replSaveConfig
	open, replaying, exited        bool
	exitCode                       int
	preloadSource, preloadFilename string
	draft, base                    string
}

// requestEditor resolves stored source before changing the current editor state.
func (w *replWorkspace) requestEditor(name string) error {
	if w.open {
		if name != "" {
			return fmt.Errorf("close GMan with gman() before opening another function")
		}
		w.open = false
		return nil
	}
	source := ""
	if name != "" {
		history := append([]string(nil), w.history.entries...)
		history = append(history, w.preloadSource, w.transcript.String())
		var err error
		source, err = (*w.session).StoredFunctionSource(name, history)
		if err != nil {
			return err
		}
	}
	w.databaseMode = false
	w.functionName, w.functionSource = name, source
	w.open = true
	return nil
}

// The existing REPL scanner remains the only reader of stdin. Feeding its
// tokens to GMan avoids two terminal readers stealing each other's keystrokes.
type replTokenInput struct {
	ctx       context.Context
	reader    *replReader
	remaining []byte
}

func (r *replTokenInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.remaining) == 0 {
		select {
		case <-r.ctx.Done():
			return 0, io.EOF
		case token, ok := <-r.reader.tokens:
			if !ok {
				return 0, io.EOF
			}
			r.remaining = []byte(token)
		}
	}
	// Bubble Tea treats a short Read as an event boundary. Coalesce the
	// scanner's rune tokens so an arrow key or paste marker isn't split into
	// separate Escape and printable-key events.
	n := copy(p, r.remaining)
	r.remaining = r.remaining[n:]
	timer := time.NewTimer(10 * time.Millisecond)
	defer timer.Stop()
	for n < len(p) {
		select {
		case <-r.ctx.Done():
			return n, nil
		case <-timer.C:
			return n, nil
		case token, ok := <-r.reader.tokens:
			if !ok {
				return n, nil
			}
			r.remaining = []byte(token)
			copied := copy(p[n:], r.remaining)
			n += copied
			r.remaining = r.remaining[copied:]
		}
	}
	return n, nil
}

// Route output (including background output) into the panel while GMan owns
// the screen. No PHP output may write cursor controls into the TUI renderer.
type replRoute struct {
	mu          sync.Mutex
	destination io.Writer
	capture     *replCapture
}

func (w *replRoute) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.capture != nil {
		return w.capture.Write(p)
	}
	return w.destination.Write(p)
}
func (w *replRoute) setCapture(c *replCapture) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.capture = c
}

type replCapture struct {
	mu   sync.Mutex
	text string
}

func (c *replCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text += string(p)
	const limit = 1 << 20
	if len(c.text) > limit {
		c.text = c.text[len(c.text)-limit:]
	}
	return len(p), nil
}
func (c *replCapture) drain() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.text
	c.text = ""
	return s
}

func (w *replWorkspace) run(reader *replReader, out io.Writer) error {
	if w.databaseMode {
		return w.runDatabase(reader, out)
	}
	cwd, err := os.Getwd()
	if err != nil {
		w.open = false
		return err
	}
	source := w.transcript.String()
	draft := source
	if w.draftValid && strings.HasPrefix(source, w.base) {
		draft = w.draft
		extra := strings.TrimPrefix(source, w.base)
		if extra != "" && draft != "" && !strings.HasSuffix(draft, "\n") {
			draft += "\n"
		}
		draft += extra
	}
	if w.functionName != "" {
		source, draft = w.functionSource, w.functionSource
		if saved, ok := w.functionDrafts[strings.ToLower(w.functionName)]; ok {
			draft = saved
		}
	}
	capture := &replCapture{}
	w.route.setCapture(capture)
	w.errorRoute.setCapture(capture)
	defer w.route.setCapture(nil)
	defer w.errorRoute.setCapture(nil)
	inputCtx, cancelInput := context.WithCancel(w.ctx)
	defer cancelInput()
	result, err := runGMan(w.ctx, &replTokenInput{ctx: inputCtx, reader: reader}, out, gman.Options{
		FunctionName: w.functionName, File: w.file, Directory: cwd, Source: source, Draft: draft, Command: w.pending.String(), History: append([]string(nil), w.history.entries...),
		Complete: php.InputComplete, Execute: w.execute, Apply: w.apply, Drain: capture.drain, Interrupt: w.foreground.interrupt,
	})
	w.open = false
	w.route.setCapture(nil)
	w.errorRoute.setCapture(nil)
	if remaining := capture.drain(); remaining != "" {
		fmt.Fprint(out, remaining)
	}
	if err == nil {
		w.file = result.File
		if w.functionName != "" {
			if w.functionDrafts == nil {
				w.functionDrafts = map[string]string{}
			}
			w.functionDrafts[strings.ToLower(w.functionName)] = result.Draft
		} else {
			w.draftValid = true
			w.draft = result.Draft
			w.base = w.transcript.String()
		}
		w.pending.Reset()
		if strings.TrimSpace(result.Command) != "" {
			w.transcript.WriteString(result.Command)
			if !strings.HasSuffix(result.Command, "\n") {
				w.transcript.WriteByte('\n')
			}
			w.pending.WriteString(result.Command)
			if !strings.HasSuffix(result.Command, "\n") {
				w.pending.WriteByte('\n')
			}
		}
	}
	return err
}

func (w *replWorkspace) reply(status string, err error) gman.Reply {
	source := w.transcript.String()
	if w.functionName != "" {
		source = w.functionSource
	}
	return gman.Reply{Source: source, Status: status, Err: err, Close: !w.open || w.exited}
}
func (w *replWorkspace) execute(source string) gman.Reply {
	if err := w.history.add(source); err != nil {
		return w.reply("", err)
	}
	trimmed := strings.TrimSpace(source)
	switch {
	case trimmed == ":quit" || trimmed == ":exit":
		w.exited = true
		return w.reply("", nil)
	case trimmed == ":cancel":
		return w.reply("Pending input discarded", nil)
	case trimmed == ":vars":
		fmt.Fprint(w.route, (*w.session).InspectVariables())
		return w.reply("", nil)
	case trimmed == ":clear":
		return w.reply("clear", nil)
	case trimmed == ":help" || strings.HasPrefix(trimmed, ":help "):
		subject := strings.TrimSpace(strings.TrimPrefix(trimmed, ":help"))
		text, err := (*w.session).Help(subject)
		if err == nil {
			fmt.Fprint(w.route, text)
		}
		return w.reply("", err)
	case trimmed == ":reset":
		fresh := php.NewSession(w.options)
		if err := fresh.Err(); err != nil {
			fresh.Close()
			return w.reply("", err)
		}
		(*w.session).Close()
		*w.session = fresh
		w.preloadSource = ""
		w.preloadFilename = ""
		w.transcript.Reset()
		return w.reply("Environment reset", nil)
	case trimmed == ":save" || strings.HasPrefix(trimmed, ":save "):
		path := strings.TrimSpace(strings.TrimPrefix(trimmed, ":save"))
		if path == "" && w.config != nil {
			path = w.config.pathAt(time.Now())
		}
		if path == "" {
			return w.reply("", fmt.Errorf("use :save filename.php to explicitly export session source"))
		}
		name, err := saveREPLSource(path, w.transcript.String())
		return w.reply("Exported to "+name, err)
	}
	w.transcript.WriteString(source)
	if !strings.HasSuffix(source, "\n") {
		w.transcript.WriteByte('\n')
	}
	result, err := w.eval(source)
	if result.Exited {
		w.exited = true
		w.exitCode = result.ExitCode
	}
	return w.reply("", err)
}

// Saving the virtual session rebuilds a candidate environment, then swaps it
// in on success. A rejected edit leaves the previous live VM usable. Executing
// PHP can still have external effects; these cannot be rolled back.
func (w *replWorkspace) apply(source string) gman.Reply {
	ctx, finish := w.foreground.begin(w.ctx)
	defer finish()
	if w.functionName != "" {
		saved, err := (*w.session).SaveStoredFunction(w.functionName, source)
		if err != nil {
			return w.reply("", err)
		}
		w.functionSource = saved
		return w.reply("Stored "+w.functionName+" in BoltDB and reloaded in this session", nil)
	}
	if source != "" && !strings.HasSuffix(source, "\n") {
		source += "\n"
	}
	// Reject malformed syntax before replaying the preload. Names and Go
	// import aliases are resolved later, in the preloaded candidate session.
	if err := php.CheckInputSyntax(source); err != nil {
		return w.reply("", err)
	}
	fresh := php.NewSession(w.options)
	if err := fresh.Err(); err != nil {
		fresh.Close()
		return w.reply("", err)
	}
	keep := false
	defer func() {
		if !keep {
			fresh.Close()
		}
	}()
	w.replaying = true
	defer func() { w.replaying = false }()
	if w.preloadSource != "" {
		result, err := fresh.EvalFileContext(ctx, w.preloadSource, w.preloadFilename)
		if err != nil {
			return w.reply("", err)
		}
		if result.Exited {
			return w.reply("", fmt.Errorf("preload exited; environment was not replaced"))
		}
	}
	result, err := fresh.EvalContext(ctx, source)
	if err != nil {
		return w.reply("", err)
	}
	if result.Exited {
		return w.reply("", fmt.Errorf("edited source exited; environment was not replaced"))
	}
	(*w.session).Close()
	*w.session = fresh
	keep = true
	w.transcript.Reset()
	w.transcript.WriteString(source)
	return w.reply("Environment updated in memory; no session file written", nil)
}
