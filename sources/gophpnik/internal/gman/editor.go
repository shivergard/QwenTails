//go:build !js && !wasip1 && !plan9

package gman

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type operation struct {
	apply  bool
	source string
	reply  chan Reply
}
type operationDone struct {
	apply bool
	reply Reply
}
type tickMsg struct{}
type clipboardMsg struct {
	focus      int
	generation uint64
	msg        tea.Msg
}

type model struct {
	pathGeneration            uint64
	saveNew                   bool
	options                   Options
	editors                   [2]textarea.Model
	command, pathInput        textarea.Model
	log                       viewport.Model
	logText                   string
	base, filePath, fileSaved string
	fileGeneration            uint64
	hasFile                   bool
	focus                     int // session, file, command
	menu, prefix, status      string
	width, height             int
	busy                      bool
	history                   []string
	historyIndex              int
	commandDraft              string
	yank                      string
	yankSet                   bool
	request                   func(bool, string) tea.Cmd
}

func Run(ctx context.Context, in io.Reader, out io.Writer, options Options) (Result, error) {
	// Do not probe /dev/tty while the REPL scanner owns terminal input.
	lipgloss.SetHasDarkBackground(true)
	// A single worker owns all VM calls. Join it before returning to the plain
	// REPL, including when a signal cancels the terminal program.
	workerCtx, cancel := context.WithCancel(ctx)
	jobs := make(chan operation)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-workerCtx.Done():
				return
			case job := <-jobs:
				if workerCtx.Err() != nil {
					return
				}
				var result Reply
				if job.apply {
					result = options.Apply(job.source)
				} else {
					result = options.Execute(job.source)
				}
				job.reply <- result
			}
		}
	}()
	defer func() { cancel(); <-done }()
	m := newModel(options)
	m.request = func(apply bool, source string) tea.Cmd {
		return func() tea.Msg {
			job := operation{apply: apply, source: source, reply: make(chan Reply, 1)}
			select {
			case jobs <- job:
			case <-workerCtx.Done():
				return nil
			}
			select {
			case reply := <-job.reply:
				return operationDone{apply: apply, reply: reply}
			case <-workerCtx.Done():
				return nil
			}
		}
	}
	// Bubble Tea 1.1.1 sends commands on an unbuffered channel after Update.
	// Canceling its context during Update can stop the receiver and deadlock.
	// Keep the program context independent and shut it down with a Quit message.
	program := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler())
	uiDone := make(chan struct{})
	defer close(uiDone)
	go func() {
		select {
		case <-ctx.Done():
			program.Quit()
		case <-uiDone:
		}
	}()
	final, err := program.Run()
	if final == nil {
		return Result{}, err
	}
	finished := final.(model)
	return Result{Draft: finished.editors[0].Value(), Command: finished.command.Value(), File: FileBuffer{Path: finished.filePath, Text: finished.editors[1].Value(), Saved: finished.fileSaved, Visible: finished.hasFile}}, err
}

func newTextarea(text string) textarea.Model {
	ed := textarea.New()
	ed.CharLimit = 0
	ed.MaxHeight = 0
	ed.MaxWidth = 0
	ed.ShowLineNumbers = false
	ed.Prompt = ""
	ed.SetWidth(80)
	ed.SetHeight(8)
	ed.SetValue(text)
	return ed
}
func newModel(options Options) model {
	m := model{options: options, editors: [2]textarea.Model{newTextarea(options.Draft), newTextarea("")},
		command: newTextarea(options.Command), pathInput: newTextarea(""), log: viewport.New(80, 3),
		base: options.Source, width: 80, height: 24, history: append([]string(nil), options.History...), status: "Ctrl+Q: switch pane | Ctrl+O: save/apply | Esc: menu | gman(): close"}
	m.filePath = options.File.Path
	m.fileSaved = options.File.Saved
	m.hasFile = options.File.Visible
	m.editors[1].SetValue(options.File.Text)
	m.command.SetPromptFunc(6, func(line int) string {
		if line == 0 {
			return "php > "
		}
		return "      "
	})
	m.historyIndex = len(m.history)
	m.resize()
	m.syncFocus()
	return m
}
func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}
func (m model) Init() tea.Cmd { return tea.Batch(textarea.Blink, tick()) }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	out := next.(model)
	if out.menu != m.menu {
		out.pathGeneration++
	}
	out.resize()
	focusCmd := out.syncFocus()
	if ed := out.input(); ed != nil {
		_ = ed.View()
		var scroll tea.Cmd
		*ed, scroll = ed.Update(nil)
		cmd = tea.Batch(cmd, scroll)
	}
	return out, tea.Batch(cmd, focusCmd)
}
func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(1, msg.Width)
		m.height = max(1, msg.Height)
		return m, nil
	case tickMsg:
		m.drain()
		return m, tick()
	case operationDone:
		m.busy = false
		m.drain()
		reply := msg.reply
		if reply.Err != nil {
			m.appendLog("Error: " + reply.Err.Error() + "\n")
			m.status = "Operation failed; environment/source retained where possible"
		} else if reply.Status != "" {
			m.status = reply.Status
		} else {
			m.status = "Ready · Ctrl+Q switches panes · Ctrl+O saves/applies · Esc opens menu"
		}
		if msg.apply && reply.Err == nil {
			m.editors[0].SetValue(reply.Source)
		} else if strings.HasPrefix(reply.Source, m.base) {
			extra := strings.TrimPrefix(reply.Source, m.base)
			if extra != "" {
				// Keep unsaved source edits when commands append to the session.
				draft := m.editors[0].Value()
				if draft != "" && !strings.HasSuffix(draft, "\n") {
					draft += "\n"
				}
				m.editors[0].SetValue(draft + extra)
			}
		} else if reply.Err == nil {
			m.editors[0].SetValue(reply.Source)
		}
		m.base = reply.Source
		if reply.Status == "clear" {
			m.logText = ""
			m.log.SetContent("")
		}
		if reply.Close {
			return m, tea.Quit
		}
		return m, nil
	case clipboardMsg:
		if m.busy || msg.focus < 0 || msg.focus > 3 {
			return m, nil
		}
		var ed *textarea.Model
		if msg.focus == 3 {
			if (m.menu != "new" && m.menu != "open") || msg.generation != m.pathGeneration {
				return m, nil
			}
			ed = &m.pathInput
		} else {
			if msg.focus == 1 && msg.generation != m.fileGeneration {
				return m, nil
			}
			ed = m.editorAt(msg.focus)
		}
		focused := ed.Focused()
		if !focused {
			ed.Focus()
		}
		var cmd tea.Cmd
		*ed, cmd = ed.Update(msg.msg)
		if !focused {
			ed.Blur()
		}
		if ed.Err != nil {
			m.status = "Clipboard: " + ed.Err.Error()
		}
		return m, cmd
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			interrupt := m.options.Interrupt
			m.status = "Interrupting foreground PHP…"
			if !m.busy {
				m.command.SetValue("")
				m.status = "Pending command discarded"
			}
			return m, func() tea.Msg {
				if interrupt != nil {
					interrupt()
				}
				return nil
			}
		}
		if m.busy {
			if msg.String() == "pgup" {
				m.log.HalfViewUp()
			}
			if msg.String() == "pgdown" {
				m.log.HalfViewDown()
			}
			return m, nil
		}
		if msg.String() == "ctrl+v" && (m.menu == "" || m.menu == "new" || m.menu == "open") {
			target := clipboardMsg{focus: m.focus, generation: m.fileGeneration}
			if m.menu != "" {
				target.focus = 3
				target.generation = m.pathGeneration
			}
			return m, func() tea.Msg { target.msg = textarea.Paste(); return target }
		}
		if m.menu != "" {
			return m.updateMenu(msg)
		}
		switch msg.String() {
		case "tab":
			// Match the textarea's four-space expansion of pasted tabs.
			m.editorAt(m.focus).InsertString("\t")
			return m, nil
		case "ctrl+q":
			m.cycle(1)
			return m, nil
		case "esc", "ctrl+h":
			m.menu = "menu"
			m.prefix = ""
			return m, nil
		case "ctrl+o":
			return m.save()
		case "pgup":
			if m.focus == 2 {
				m.log.HalfViewUp()
				return m, nil
			}
		case "pgdown":
			if m.focus == 2 {
				m.log.HalfViewDown()
				return m, nil
			}
		}
		if m.focus == 2 {
			return m.updateCommand(msg)
		}
		ed := m.editorAt(m.focus)
		switch msg.String() {
		case "ctrl+k":
			lines := strings.Split(ed.Value(), "\n")
			row := ed.Line()
			m.yank = lines[row]
			m.yankSet = true
			lines = append(lines[:row], lines[row+1:]...)
			ed.SetValue(strings.Join(lines, "\n"))
			moveCursorToLine(ed, row)
			m.status = "Line cut (Ctrl+U pastes across panes)"
			return m, nil
		case "ctrl+u":
			if m.yankSet {
				lines := strings.Split(ed.Value(), "\n")
				index := min(ed.Line()+1, len(lines))
				if ed.Value() == "" {
					lines = nil
					index = 0
				}
				lines = append(lines, "")
				copy(lines[index+1:], lines[index:])
				lines[index] = m.yank
				ed.SetValue(strings.Join(lines, "\n"))
				moveCursorToLine(ed, index)
			}
			return m, nil
		}
		var cmd tea.Cmd
		*ed, cmd = ed.Update(msg)
		return m, cmd
	}
	var cmd tea.Cmd
	if ed := m.input(); ed != nil {
		*ed, cmd = ed.Update(msg)
	}
	return m, cmd
}

func (m model) updateCommand(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		source := m.command.Value()
		keep := ""
		if start := strings.LastIndex(source, "\n") + 1; strings.HasPrefix(strings.TrimSpace(source[start:]), ":") {
			keep = source[:start]
			source = strings.TrimSpace(source[start:])
			if source == ":cancel" || source == ":reset" {
				keep = ""
			}
		}
		trimmed := strings.TrimSpace(source)
		if trimmed == "" {
			return m, nil
		}
		if !strings.HasPrefix(trimmed, ":") && m.options.Complete != nil && !m.options.Complete(source) {
			m.command.InsertString("\n")
			return m, nil
		}
		m.appendLog("php > " + source + "\n")
		m.history = append(m.history, source)
		m.historyIndex = len(m.history)
		m.commandDraft = ""
		m.command.SetValue(keep)
		m.busy = true
		m.status = "Running PHP… Ctrl+C interrupts; session stays open"
		return m, m.request(false, source)
	case "up", "down":
		// Leave arrow navigation available within multiline commands.
		if strings.Contains(m.command.Value(), "\n") {
			break
		}
		if m.historyIndex == len(m.history) {
			m.commandDraft = m.command.Value()
		}
		if msg.String() == "up" {
			m.historyIndex = max(0, m.historyIndex-1)
		} else {
			m.historyIndex = min(len(m.history), m.historyIndex+1)
		}
		if m.historyIndex == len(m.history) {
			m.command.SetValue(m.commandDraft)
		} else {
			m.command.SetValue(m.history[m.historyIndex])
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.command, cmd = m.command.Update(msg)
	return m, cmd
}

func (m model) save() (tea.Model, tea.Cmd) {
	if m.focus == 1 {
		if m.filePath == "" {
			m.saveNew = true
			m.menu = "new"
			m.pathInput.SetValue("")
			return m, nil
		}
		if err := os.WriteFile(m.filePath, []byte(m.editors[1].Value()), 0644); err != nil {
			m.status = "Save failed: " + err.Error()
		} else {
			m.fileSaved = m.editors[1].Value()
			m.status = "Saved " + m.filePath
		}
		return m, nil
	}
	m.busy = true
	m.status = "Rebuilding environment from session source…"
	if m.options.FunctionName != "" {
		m.status = "Saving stored function and reloading…"
	}
	return m, m.request(true, m.editors[0].Value())
}
func (m model) updateMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		m.menu = ""
		m.prefix = ""
		return m, nil
	}
	if m.menu == "new" || m.menu == "open" {
		if msg.String() == "enter" {
			path := strings.TrimSpace(m.pathInput.Value())
			if path == "" {
				m.menu = "menu"
				return m, nil
			}
			if strings.ContainsAny(path, "\r\n\x00") {
				m.status = "Use a single file path"
				return m, nil
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(m.options.Directory, path)
			}
			var data []byte
			var err error
			if m.menu == "new" {
				var file *os.File
				file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
				if err == nil {
					if m.saveNew {
						data = []byte(m.editors[1].Value())
						_, err = file.Write(data)
					}
					closeErr := file.Close()
					if err == nil {
						err = closeErr
					}
				}
			} else {
				data, err = os.ReadFile(path)
			}
			if err != nil {
				m.status = err.Error()
				return m, nil
			}
			m.fileGeneration++
			m.hasFile = true
			m.filePath = path
			m.fileSaved = string(data)
			m.editors[1] = newTextarea(string(data))
			m.focus = 1
			m.menu = ""
			m.status = "Opened " + path
			return m, nil
		}
		var cmd tea.Cmd
		m.pathInput, cmd = m.pathInput.Update(msg)
		return m, cmd
	}
	switch msg.String() {
	case "n":
		if m.fileDirty() {
			m.status = "Save the file pane first, or choose d to discard its edits"
			return m, nil
		}
		m.menu = "new"
		m.saveNew = false
		m.pathInput.SetValue("")
	case "o":
		m.prefix = "o"
	case "f":
		if m.prefix == "o" {
			if m.fileDirty() {
				m.status = "Save the file pane first, or choose d to discard its edits"
				return m, nil
			}
			m.menu = "open"
			m.pathInput.SetValue("")
		}
	case "s":
		m.prefix = "s"
	case "p":
		if m.prefix == "s" {
			m.hasFile = true
			m.menu = ""
			m.prefix = ""
		}
	case "r":
		m.prefix = "r"
	case "m":
		if m.prefix == "r" {
			if m.fileDirty() {
				m.status = "Save the file pane first, or choose d to discard its edits"
				return m, nil
			}
			m.hasFile = false
			m.fileGeneration++
			m.focus = 0
			m.menu = ""
			m.prefix = ""
		}
	case "enter":
		if m.prefix == "s" {
			m.menu = ""
			return m.save()
		}
	case "e":
		m.focus = 0
		m.menu = ""
	case "d":
		m.editors[1].SetValue(m.fileSaved)
		m.status = "Discarded unsaved file edits"
		m.prefix = ""
	case "q":
		if m.fileDirty() {
			m.status = "Save the file pane first, or choose d to discard its edits"
			return m, nil
		}
		return m, tea.Quit
	}
	return m, nil
}
func (m model) fileDirty() bool { return m.hasFile && m.editors[1].Value() != m.fileSaved }

func (m *model) cycle(delta int) {
	for {
		m.focus = (m.focus + delta + 3) % 3
		if m.focus != 1 || m.hasFile {
			break
		}
	}
}
func (m *model) editorAt(index int) *textarea.Model {
	if index == 2 {
		return &m.command
	}
	return &m.editors[index]
}
func (m *model) input() *textarea.Model {
	if m.menu == "new" || m.menu == "open" {
		return &m.pathInput
	}
	if m.menu != "" || m.busy {
		return nil
	}
	return m.editorAt(m.focus)
}
func (m *model) syncFocus() tea.Cmd {
	target := m.input()
	var cmd tea.Cmd
	for _, ed := range []*textarea.Model{&m.editors[0], &m.editors[1], &m.command, &m.pathInput} {
		if ed == target {
			if !ed.Focused() {
				cmd = ed.Focus()
			}
		} else if ed.Focused() {
			ed.Blur()
		}
	}
	return cmd
}
func (m model) dimensions() (top, logRows, commandRows int) {
	bottom := max(5, m.height/3)
	// Grow the command area only for actual lines or wrapped input.
	rows := 0
	width := max(1, m.width-6)
	for _, line := range strings.Split(m.command.Value(), "\n") {
		rows += max(1, (ansi.StringWidth(line)+width)/width)
	}
	commandRows = max(1, min(3, rows))
	logRows = max(1, bottom-commandRows-1)
	top = max(1, m.height-(1+logRows+commandRows)-4)
	return
}
func (m model) showSplit() bool { return m.hasFile && m.width >= 24 }
func (m *model) resize() {
	top, logRows, commandRows := m.dimensions()
	width := m.width
	if m.showSplit() {
		width = (width - 3) / 2
	}
	for i := range m.editors {
		m.editors[i].SetWidth(max(1, width))
		m.editors[i].SetHeight(top)
	}
	m.command.SetWidth(max(1, m.width))
	m.command.SetHeight(commandRows)
	m.pathInput.SetWidth(max(1, m.width))
	m.pathInput.SetHeight(2)
	wasBottom := m.log.AtBottom()
	widthChanged := m.log.Width != m.width
	m.log.Width = m.width
	m.log.Height = logRows
	if widthChanged {
		m.log.SetContent(ansi.Hardwrap(m.logText, max(1, m.width), true))
	}
	if wasBottom {
		m.log.GotoBottom()
	}
}
func (m *model) drain() {
	if m.options.Drain != nil {
		m.appendLog(m.options.Drain())
	}
}
func (m *model) appendLog(text string) {
	if text == "" {
		return
	}
	if strings.Contains(text, "\x1b[2J") {
		m.logText = ""
	}
	// PHP may emit ANSI clear-screen or arbitrary control codes. Display plain
	// output inside its viewport instead of letting it control the outer terminal.
	text = strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(text))
	m.logText += text
	lines := strings.Split(m.logText, "\n")
	if len(lines) > 1000 {
		m.logText = strings.Join(lines[len(lines)-1000:], "\n")
	}
	if len(m.logText) > 1<<20 {
		m.logText = m.logText[len(m.logText)-(1<<20):]
	}
	m.log.SetContent(ansi.Hardwrap(m.logText, max(1, m.width), true))
	m.log.GotoBottom()
}

func (m model) View() string {
	if m.width < 12 || m.height < 10 {
		return fit("Resize terminal to at least 12×10", m.width, m.height)
	}
	title := "GMan · GoPHPnik | cwd: " + m.options.Directory
	var content string
	if m.menu != "" {
		if m.menu == "new" || m.menu == "open" {
			content = "File path (relative to current directory; Enter accepts, Esc cancels)\n" + m.pathInput.View()
		} else {
			saveHelp := "Session Ctrl+O: replay edited PHP into memory.\nExternal effects can run again; no session file is written."
			if m.options.FunctionName != "" {
				saveHelp = "Function Ctrl+O: save to BoltDB and reload in this session.\nOther session state is preserved; no PHP statements are executed."
			}
			content = "GMan menu\n\nn    New file in current directory\nof   Open file in other pane\nsp   Show file split     rm   Remove file split\ns + Enter   Save active buffer\ne    Session pane       d    Discard file edits\nq    Close GMan          Esc  Return\n\n" + saveHelp
		}
	} else {
		sessionHeader := "REPL session [memory]"
		if m.options.FunctionName != "" {
			sessionHeader = "Stored function: " + m.options.FunctionName + " [BoltDB]"
		}
		if m.editors[0].Value() != m.base {
			sessionHeader += " *"
		}
		fileHeader := m.filePath
		if fileHeader == "" {
			fileHeader = "[new file]"
		}
		if m.fileDirty() {
			fileHeader += " *"
		}
		if m.focus == 0 {
			sessionHeader = "> " + sessionHeader
		}
		if m.focus == 1 {
			fileHeader = "> " + fileHeader
		}
		if m.showSplit() {
			content = sideBySide(sessionHeader+"\n"+m.editors[0].View(), fileHeader+"\n"+m.editors[1].View(), m.width)
		} else if m.focus == 1 {
			content = fileHeader + "\n" + m.editors[1].View()
		} else {
			content = sessionHeader + "\n" + m.editors[0].View()
		}
		label := "REPL commands · Enter runs · Ctrl+Q switches · PgUp/PgDn output"
		if m.focus == 2 {
			label = "> " + label
		}
		content += "\n" + strings.Repeat("─", m.width) + "\n" + label + "\n" + m.log.View() + "\n" + m.command.View()
	}
	title = lipgloss.NewStyle().Bold(true).Render(title)
	return fit(title+"\n"+content+"\n"+m.status, m.width, m.height)
}
func fit(text string, width, height int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > height {
		lines = append(lines[:height-1], lines[len(lines)-1])
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], width, "")
	}
	return strings.Join(lines, "\n")
}

// Adapted from GMan's fixed split renderer: measure terminal cells, not bytes
// or ANSI escape sequence lengths, and never slice a style sequence in half.
func padRight(text string, width int) string {
	text = ansi.Truncate(text, width, "")
	return text + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}
func sideBySide(left, right string, width int) string {
	a, b := strings.Split(left, "\n"), strings.Split(right, "\n")
	rows := make([]string, max(len(a), len(b)))
	paneWidth := (width - 3) / 2
	for i := range rows {
		l, r := "", ""
		if i < len(a) {
			l = a[i]
		}
		if i < len(b) {
			r = b[i]
		}
		rows[i] = padRight(l, paneWidth) + " | " + padRight(r, paneWidth)
	}
	return strings.Join(rows, "\n")
}
func moveCursorToLine(ed *textarea.Model, target int) {
	target = min(max(0, target), strings.Count(ed.Value(), "\n"))
	for ed.Line() > target {
		ed.CursorStart()
		ed.CursorUp()
	}
	for ed.Line() < target {
		ed.CursorEnd()
		ed.CursorDown()
	}
	ed.SetCursor(0)
}
