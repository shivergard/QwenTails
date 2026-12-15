package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Platforms without console support retain the ordinary line reader and :save.
var replTerminalColumns = func() int { return 80 }

var prepareREPLTerminal = func(*os.File) (func(), bool) { return func() {}, false }

type replReader struct {
	tokens   chan string
	errors   chan error
	done     chan struct{}
	out      io.Writer
	terminal bool
	history  *replHistory
	prompt   string
	cursor   int
	columns  int
}

func newREPLReader(in io.Reader, out io.Writer, terminal bool) *replReader {
	return newREPLReaderWithActivity(in, out, terminal, nil)
}

func newREPLReaderWithActivity(in io.Reader, out io.Writer, terminal bool, activity func()) *replReader {
	r := &replReader{tokens: make(chan string), errors: make(chan error, 1), done: make(chan struct{}), out: out, terminal: terminal, columns: 80}
	scanner := bufio.NewScanner(&replActivityReader{Reader: in, activity: activity})
	scanner.Buffer(make([]byte, 4096), 1<<20)
	if terminal {
		scanner.Split(bufio.ScanRunes)
	}
	go func() {
		defer close(r.tokens)
		for scanner.Scan() {
			select {
			case r.tokens <- scanner.Text():
			case <-r.done:
				return
			}
		}
		r.errors <- scanner.Err()
	}()
	return r
}

// read owns line editing and echo. History is never evaluated until Enter.
// Save prompts use the same editor with history navigation disabled.
func (r *replReader) read(ctx context.Context, initial string, initialCursor int, allowSave bool) (string, bool, error) {
	line := []rune(initial)
	cursor := initialCursor
	if cursor < 0 || cursor > len(line) {
		cursor = len(line)
	}
	defer func() { r.cursor = cursor }()
	size := len(initial)
	escape := ""
	viewStart := 0
	historyIndex := 0
	if r.history != nil {
		historyIndex = len(r.history.entries)
	}
	type draft struct {
		line   string
		cursor int
	}
	drafts := map[int]draft{}
	redraw := func() {
		available := r.columns - len(r.prompt) - 1
		if available < 1 {
			available = 1
		}
		if viewStart > cursor {
			viewStart = cursor
		}
		for viewStart < cursor && replDisplayWidth(line[viewStart:cursor]) >= available {
			viewStart++
		}
		end := viewStart
		width := 0
		for end < len(line) {
			next := replRuneWidth(line[end])
			if width+next > available {
				break
			}
			width += next
			end++
		}
		fmt.Fprint(r.out, "\r", r.prompt, replDisplay(line[viewStart:end]), "\x1b[K")
		left := width - replDisplayWidth(line[viewStart:cursor])
		if left > 0 {
			fmt.Fprintf(r.out, "\x1b[%dD", left)
		}
	}
	if r.terminal && initial != "" {
		redraw()
	}
	navigate := func(delta int) {
		if !allowSave || r.history == nil {
			return
		}
		next := historyIndex + delta
		if next < 0 || next > len(r.history.entries) {
			return
		}
		drafts[historyIndex] = draft{string(line), cursor}
		historyIndex = next
		if saved, ok := drafts[next]; ok {
			line = []rune(saved.line)
			cursor = saved.cursor
		} else {
			line = []rune(r.history.entries[next])
			cursor = len(line)
		}
		size = len(string(line))
		viewStart = 0
		redraw()
	}
	erase := func(at int) {
		if at < 0 || at >= len(line) {
			return
		}
		size -= utf8.RuneLen(line[at])
		copy(line[at:], line[at+1:])
		line = line[:len(line)-1]
		if cursor > at {
			cursor--
		}
		redraw()
	}
	for {
		var token string
		select {
		case <-ctx.Done():
			return "", false, ctx.Err()
		case next, ok := <-r.tokens:
			if !ok {
				select {
				case err := <-r.errors:
					if err != nil {
						return "", false, err
					}
				default:
				}
				if len(line) > 0 {
					return string(line), false, nil
				}
				return "", false, io.EOF
			}
			token = next
		}
		if !r.terminal {
			return initial + token, false, nil
		}
		c, _ := utf8.DecodeRuneInString(token)
		if escape != "" {
			if escape == "\x1b" && (c == '[' || c == 'O') {
				escape += token
				continue
			}
			if len(escape) > 1 && c >= 0x30 && c <= 0x3f && len(escape) < 32 {
				escape += token
				continue
			}
			sequence := escape + token
			escape = ""
			switch sequence {
			case "\x1b[A", "\x1bOA":
				navigate(-1)
			case "\x1b[B", "\x1bOB":
				navigate(1)
			case "\x1b[C", "\x1bOC":
				if cursor < len(line) {
					cursor++
					redraw()
				}
			case "\x1b[D", "\x1bOD":
				if cursor > 0 {
					cursor--
					redraw()
				}
			case "\x1b[H", "\x1bOH", "\x1b[1~", "\x1b[7~":
				cursor = 0
				redraw()
			case "\x1b[F", "\x1bOF", "\x1b[4~", "\x1b[8~":
				cursor = len(line)
				redraw()
			case "\x1b[3~":
				erase(cursor)
			}
			continue
		}
		switch c {
		case '\x03':
			return "", false, context.Canceled
		case '\x1b':
			escape = "\x1b"
		case '\n', '\r':
			fmt.Fprintln(r.out)
			return string(line), false, nil
		case '\x0f':
			if allowSave {
				fmt.Fprintln(r.out)
				return string(line), true, nil
			}
		case '\x04':
			if len(line) == 0 {
				return "", false, io.EOF
			}
			erase(cursor)
		case '\x7f', '\b':
			erase(cursor - 1)
		case '\x01':
			cursor = 0
			redraw()
		case '\x05':
			cursor = len(line)
			redraw()
		case '\x15':
			line = nil
			cursor = 0
			size = 0
			viewStart = 0
			redraw()
		case '\x0b':
			line = line[:cursor]
			size = len(string(line))
			redraw()
		default:
			if c >= ' ' || c == '\t' {
				if size+len(token) > 1<<20 {
					return "", false, fmt.Errorf("REPL line exceeds 1 MiB")
				}
				atEnd := cursor == len(line)
				line = append(line, 0)
				copy(line[cursor+1:], line[cursor:])
				line[cursor] = c
				cursor++
				size += len(token)
				if atEnd && viewStart == 0 && replDisplayWidth(line)+len(r.prompt) < r.columns-1 {
					fmt.Fprint(r.out, replDisplay([]rune{c}))
				} else {
					redraw()
				}
			}
		}
	}
}

// A horizontally scrolling view keeps cursor motion on one terminal row.
// Widths cover combining marks and common East Asian/emoji wide characters.
func replRuneWidth(c rune) int {
	if c == '\t' {
		return 4
	}
	if unicode.Is(unicode.Mn, c) || unicode.Is(unicode.Me, c) || unicode.Is(unicode.Cf, c) {
		return 0
	}
	if c >= 0x1100 && (c <= 0x115f || c == 0x2329 || c == 0x232a || c >= 0x2e80 && c <= 0xa4cf && c != 0x303f || c >= 0xac00 && c <= 0xd7a3 || c >= 0xf900 && c <= 0xfaff || c >= 0xfe10 && c <= 0xfe19 || c >= 0xfe30 && c <= 0xfe6f || c >= 0xff00 && c <= 0xff60 || c >= 0xffe0 && c <= 0xffe6 || c >= 0x1f300 && c <= 0x1faff || c >= 0x20000 && c <= 0x3fffd) {
		return 2
	}
	return 1
}
func replDisplayWidth(line []rune) int {
	width := 0
	for _, c := range line {
		width += replRuneWidth(c)
	}
	return width
}
func replDisplay(line []rune) string {
	var b strings.Builder
	for _, c := range line {
		switch {
		case c == '\t':
			b.WriteString("    ")
		case c < 32 || c == 127:
			b.WriteByte('?')
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func saveREPLSource(path, source string) (string, error) {
	path = strings.TrimSpace(path)
	if !strings.HasSuffix(strings.ToLower(path), ".php") {
		path += ".php"
	}
	// Never overwrite an existing file or follow a destination symlink.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return path, err
	}
	_, writeErr := io.WriteString(file, "<?php\n"+source)
	if writeErr == nil && source != "" && !strings.HasSuffix(source, "\n") {
		_, writeErr = io.WriteString(file, "\n")
	}
	closeErr := file.Close()
	if writeErr != nil {
		return path, writeErr
	}
	return path, closeErr
}

// Observe input at the sole terminal reader, including GMan, the database
// viewer, multiline edits, history navigation and export/path prompts.
type replActivityReader struct {
	io.Reader
	activity func()
}

func (r *replActivityReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 && r.activity != nil {
		r.activity()
	}
	return n, err
}
