//go:build !js && !wasip1 && !plan9

package boltview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const maxValue = 8 << 20

type clipboardResult struct {
	generation    uint64
	screen, value string
	err           error
}

type model struct {
	generation             uint64
	options                Options
	width, height          int
	screen, previousScreen string
	buckets                []string
	positions              []int
	entries                []Entry
	selected               int
	key                    string
	original, data         []byte
	hex, ascii, lowNibble  bool
	cursor, scroll         int
	text, path             textarea.Model
	textBase               string
	status                 string
}

func editor() textarea.Model {
	t := textarea.New()
	t.CharLimit = maxValue
	t.MaxHeight, t.MaxWidth = 0, 0
	t.Prompt = ""
	t.ShowLineNumbers = false
	return t
}

func newModel(options Options) model {
	m := model{options: options, width: 80, height: 24, screen: "list", text: editor(), path: editor(), status: "Enter opens · Esc goes back · Ctrl+L loads a database · Ctrl+Q closes"}
	m.reloadList()
	m.resize()
	return m
}

func Run(ctx context.Context, in io.Reader, out io.Writer, options Options) error {
	lipgloss.SetHasDarkBackground(true)
	program := tea.NewProgram(newModel(options), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler())
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			program.Quit()
		case <-done:
		}
	}()
	_, err := program.Run()
	return err
}

func (m model) Init() tea.Cmd { return textarea.Blink }

func (m *model) reloadList() {
	entries, err := m.options.List(m.options.Path, m.buckets)
	if err != nil {
		m.status = "Error: " + err.Error()
		return
	}
	m.entries = entries
	m.selected = max(0, min(m.selected, len(entries)-1))
}

func textSafe(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for _, r := range string(data) {
		// Textarea normalizes controls/tabs, so these values default to the
		// lossless hex editor instead of silently changing bytes on save.
		if unicode.IsControl(r) && r != '\n' {
			return false
		}
	}
	return true
}

func bytecode(data []byte) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false
	}
	return fields["bytecode"] != nil && fields["function"] != nil || fields["version"] != nil && fields["functions"] != nil && fields["main"] != nil
}

func (m *model) openItem(key string) {
	data, err := m.options.Read(m.options.Path, m.buckets, key)
	if err != nil {
		m.status = "Error: " + err.Error()
		return
	}
	m.generation++
	m.key, m.original, m.data = key, append([]byte{}, data...), append([]byte{}, data...)
	m.hex = !textSafe(data) || bytecode(data)
	m.ascii, m.lowNibble, m.cursor, m.scroll = false, false, 0, 0
	m.screen = "edit"
	if !m.hex {
		m.text.SetValue(string(data))
		m.textBase = m.text.Value()
	}
	m.status = "Ctrl+O saves · F4 text/hex · Esc back · Ctrl+D discards · Tab switches HEX/ASCII"
	if bytecode(data) {
		m.status = "Bytecode record: raw JSON bytes · F4 text/hex · Ctrl+O saves raw data (no PHP reload)"
	}
}

func (m model) value() []byte {
	if !m.hex && m.text.Value() != m.textBase {
		return []byte(m.text.Value())
	}
	return m.data
}

func (m model) dirty() bool { return m.screen == "edit" && !bytes.Equal(m.original, m.value()) }

func (m *model) leaveAllowed() bool {
	if m.dirty() {
		m.status = "Unsaved changes: Ctrl+O saves; Ctrl+D discards and returns to the item list"
		return false
	}
	return true
}

func (m *model) resize() tea.Cmd {
	m.text.SetWidth(max(1, m.width))
	m.text.SetHeight(max(1, m.height-5))
	m.path.SetWidth(max(1, m.width))
	m.path.SetHeight(2)
	var target *textarea.Model
	if m.screen == "path" {
		target = &m.path
	} else if m.screen == "edit" && !m.hex {
		target = &m.text
	}
	var focus tea.Cmd
	for _, ed := range []*textarea.Model{&m.path, &m.text} {
		if ed == target {
			if !ed.Focused() {
				focus = ed.Focus()
			}
		} else if ed.Focused() {
			ed.Blur()
		}
	}
	perRow, rows := m.hexDimensions()
	m.cursor = max(0, min(m.cursor, len(m.data)))
	row := m.cursor / perRow
	if row < m.scroll {
		m.scroll = row
	}
	if row >= m.scroll+rows {
		m.scroll = row - rows + 1
	}
	return focus
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	focus := next.resize()
	var ed *textarea.Model
	if next.screen == "path" {
		ed = &next.path
	} else if next.screen == "edit" && !next.hex {
		ed = &next.text
	}
	var scroll tea.Cmd
	if ed != nil {
		_ = ed.View()
		*ed, scroll = ed.Update(nil)
	}
	return next, tea.Batch(cmd, focus, scroll)
}

func (m model) update(message tea.Msg) (model, tea.Cmd) {
	if paste, ok := message.(clipboardResult); ok {
		if paste.generation != m.generation || paste.screen != m.screen {
			return m, nil
		}
		if paste.err != nil {
			m.status = "Clipboard: " + paste.err.Error()
			return m, nil
		}
		if len(paste.value) > 2*maxValue {
			m.status = "Clipboard exceeds editor limit"
			return m, nil
		}
		if m.screen == "path" {
			m.path.InsertString(paste.value)
		} else if m.screen == "edit" {
			if m.hex {
				m.typeBytes([]rune(paste.value))
			} else {
				m.text.InsertString(paste.value)
			}
		}
		return m, nil
	}

	if size, ok := message.(tea.WindowSizeMsg); ok {
		m.width, m.height = max(1, size.Width), max(1, size.Height)
		return m, nil
	}
	msg, isKey := message.(tea.KeyMsg)
	if !isKey {
		var cmd tea.Cmd
		if m.screen == "path" {
			m.path, cmd = m.path.Update(message)
		} else if m.screen == "edit" && !m.hex {
			m.text, cmd = m.text.Update(message)
		}
		return m, cmd
	}
	key := msg.String()
	if key == "ctrl+v" && (m.screen == "path" || m.screen == "edit") {
		target := clipboardResult{generation: m.generation, screen: m.screen}
		return m, func() tea.Msg { target.value, target.err = clipboard.ReadAll(); return target }
	}
	if key == "ctrl+c" {
		m.status = "No foreground PHP is running; Ctrl+Q closes the viewer"
		return m, func() tea.Msg {
			if m.options.Interrupt != nil {
				m.options.Interrupt()
			}
			return nil
		}
	}
	if key == "ctrl+q" {
		if m.leaveAllowed() {
			return m, tea.Quit
		}
		return m, nil
	}
	if m.screen == "path" {
		switch key {
		case "esc":
			m.screen = m.previousScreen
			return m, nil
		case "enter":
			path, err := m.options.Open(m.path.Value())
			if err != nil {
				m.status = "Error: " + err.Error()
				return m, nil
			}
			m.options.Path, m.screen, m.buckets, m.positions, m.selected = path, "list", nil, nil, 0
			m.entries = nil
			m.status = "Loaded " + strconv.Quote(path)
			m.reloadList()
			return m, nil
		}
		var cmd tea.Cmd
		m.path, cmd = m.path.Update(msg)
		return m, cmd
	}
	if key == "ctrl+l" {
		if m.leaveAllowed() {
			m.previousScreen = m.screen
			m.generation++
			m.screen = "path"
			m.path.SetValue(m.options.Path)
		}
		return m, nil
	}
	if key == "ctrl+r" {
		if m.screen == "list" {
			m.reloadList()
		} else if m.leaveAllowed() {
			m.openItem(m.key)
		}
		return m, nil
	}
	if m.screen == "list" {
		switch key {
		case "up":
			m.selected--
		case "down":
			m.selected++
		case "pgup":
			m.selected -= max(1, m.height-6)
		case "pgdown":
			m.selected += max(1, m.height-6)
		case "home":
			m.selected = 0
		case "end":
			m.selected = len(m.entries) - 1
		case "enter":
			if len(m.entries) != 0 {
				e := m.entries[m.selected]
				if e.Bucket {
					m.positions = append(m.positions, m.selected)
					m.buckets = append(m.buckets, e.Key)
					m.selected = 0
					m.entries = nil
					m.reloadList()
				} else {
					m.openItem(e.Key)
				}
			}
		case "esc", "backspace":
			if len(m.buckets) == 0 {
				return m, tea.Quit
			}
			m.buckets = m.buckets[:len(m.buckets)-1]
			m.selected = m.positions[len(m.positions)-1]
			m.positions = m.positions[:len(m.positions)-1]
			m.entries = nil
			m.reloadList()
		}
		m.selected = max(0, min(m.selected, len(m.entries)-1))
		return m, nil
	}
	switch key {
	case "esc":
		if m.leaveAllowed() {
			m.screen = "list"
			m.reloadList()
		}
		return m, nil
	case "ctrl+d":
		m.screen = "list"
		m.reloadList()
		m.status = "Draft discarded"
		return m, nil
	case "ctrl+o":
		if !m.dirty() {
			m.status = "Unchanged"
			return m, nil
		}
		data := append([]byte{}, m.value()...)
		if err := m.options.Save(m.options.Path, m.buckets, m.key, m.original, data); err != nil {
			m.status = "Save failed: " + err.Error()
			return m, nil
		}
		m.original, m.data = append([]byte{}, data...), data
		if !m.hex {
			m.textBase = m.text.Value()
		}
		m.status = "Saved to BoltDB (raw value; PHP functions are not reloaded)"
		return m, nil
	case "f4":
		data := append([]byte{}, m.value()...)
		if m.hex && !textSafe(data) {
			m.status = "Value contains binary/control bytes; use HEX or ASCII editing"
			return m, nil
		}
		m.generation++
		m.data, m.hex, m.lowNibble = data, !m.hex, false
		if !m.hex {
			m.text.SetValue(string(data))
			m.textBase = m.text.Value()
		}
		return m, nil
	case "tab":
		if m.hex {
			m.ascii = !m.ascii
			m.generation++
			m.lowNibble = false
		} else {
			m.text.InsertString("    ")
		}
		return m, nil
	}
	if !m.hex {
		var cmd tea.Cmd
		m.text, cmd = m.text.Update(msg)
		return m, cmd
	}
	perRow, rows := m.hexDimensions()
	switch key {
	case "left":
		m.cursor--
		m.lowNibble = false
	case "right":
		m.cursor++
		m.lowNibble = false
	case "up":
		m.cursor -= perRow
		m.lowNibble = false
	case "down":
		m.cursor += perRow
		m.lowNibble = false
	case "pgup":
		m.cursor -= perRow * rows
		m.lowNibble = false
	case "pgdown":
		m.cursor += perRow * rows
		m.lowNibble = false
	case "home":
		m.cursor = (m.cursor / perRow) * perRow
		m.lowNibble = false
	case "end":
		m.cursor = min(len(m.data), (m.cursor/perRow+1)*perRow-1)
		m.lowNibble = false
	case "ctrl+home":
		m.cursor = 0
		m.lowNibble = false
	case "ctrl+end":
		m.cursor = len(m.data)
		m.lowNibble = false
	case "insert":
		if len(m.data) >= maxValue {
			m.status = "Value exceeds 8 MiB"
			break
		}
		m.data = append(m.data, 0)
		copy(m.data[m.cursor+1:], m.data[m.cursor:len(m.data)-1])
		m.data[m.cursor] = 0
		m.lowNibble = false
	case "backspace", "delete":
		if key == "backspace" {
			if m.cursor == 0 {
				break
			}
			m.cursor--
		}
		if m.cursor < len(m.data) {
			m.data = append(m.data[:m.cursor], m.data[m.cursor+1:]...)
		}
		m.lowNibble = false
	default:
		if msg.Type == tea.KeyRunes {
			m.typeBytes(msg.Runes)
		}
	}
	return m, nil
}

func hexDigit(r rune) (byte, bool) {
	switch {
	case r >= '0' && r <= '9':
		return byte(r - '0'), true
	case r >= 'a' && r <= 'f':
		return byte(r - 'a' + 10), true
	case r >= 'A' && r <= 'F':
		return byte(r - 'A' + 10), true
	}
	return 0, false
}

func (m *model) typeBytes(runes []rune) {
	filtered := make([]rune, 0, len(runes))
	for _, r := range runes {
		if !m.ascii && unicode.IsSpace(r) {
			continue
		}
		if m.ascii {
			if r < 32 || r > 126 {
				m.status = "ASCII editing accepts printable ASCII; use HEX for other bytes"
				return
			}
		} else if _, ok := hexDigit(r); !ok {
			m.status = "HEX editing accepts 0–9 and A–F"
			return
		}
		filtered = append(filtered, r)
	}
	needed := len(filtered)
	if !m.ascii {
		needed = (needed + 1) / 2
		if m.lowNibble && len(filtered)%2 == 0 {
			needed++
		}
	}
	if len(filtered) != 0 && m.cursor+needed > maxValue {
		m.status = "Value exceeds 8 MiB"
		return
	}
	for _, r := range filtered {
		if m.cursor == len(m.data) {
			m.data = append(m.data, 0)
		}
		if m.ascii {
			m.data[m.cursor] = byte(r)
			m.cursor++
			continue
		}
		n, _ := hexDigit(r)
		if m.lowNibble {
			m.data[m.cursor] = m.data[m.cursor]&0xf0 | n
			m.cursor++
		} else {
			m.data[m.cursor] = m.data[m.cursor]&0x0f | n<<4
		}
		m.lowNibble = !m.lowNibble
	}
}

func (m model) hexDimensions() (int, int) {
	return max(1, min(16, ((m.width-3)/2-10)/3)), max(1, m.height-6)
}

func (m model) hexView() string {
	perRow, rows := m.hexDimensions()
	half := max(1, (m.width-3)/2)
	left, right := "HEX", "ASCII"
	if m.ascii {
		right = "> ASCII"
	} else {
		left = "> HEX"
	}
	lines := []string{pair(left, right, half, m.width)}
	for row := m.scroll; row < m.scroll+rows; row++ {
		var hex, ascii strings.Builder
		fmt.Fprintf(&hex, "%08X  ", row*perRow)
		ascii.WriteString("          ")
		for i := 0; i < perRow; i++ {
			index := row*perRow + i
			h, a := "  ", " "
			if index < len(m.data) {
				b := m.data[index]
				h = fmt.Sprintf("%02X", b)
				a = "."
				if b >= 32 && b <= 126 {
					a = string([]byte{b})
				}
			} else if index == len(m.data) {
				h, a = "__", "_"
			}
			if index == m.cursor {
				style := lipgloss.NewStyle().Reverse(true)
				if m.ascii {
					a = style.Render(a)
				} else {
					h = style.Render(h)
				}
			}
			hex.WriteString(h + " ")
			ascii.WriteString(a + "  ")
		}
		lines = append(lines, pair(hex.String(), ascii.String(), half, m.width))
	}
	return strings.Join(lines, "\n")
}

func pair(left, right string, half, width int) string {
	left = ansi.Truncate(left, half, "")
	return left + strings.Repeat(" ", max(0, half-ansi.StringWidth(left))) + " │ " + ansi.Truncate(right, max(1, width-half-3), "")
}

func (m model) View() string {
	if m.width < 32 || m.height < 8 {
		return fit("Resize terminal to at least 32×8", m.width, m.height)
	}
	title := "BoltDB viewer · " + strconv.Quote(m.options.Path)
	parts := make([]string, len(m.buckets))
	for i, s := range m.buckets {
		parts[i] = strconv.QuoteToASCII(s)
	}
	location := "Buckets"
	if len(parts) != 0 {
		location = "Items in " + strings.Join(parts, " / ")
	}
	var content string
	switch m.screen {
	case "path":
		content = "Load existing database path · Enter opens · Esc cancels\n" + m.path.View()
	case "edit":
		location += " / " + strconv.QuoteToASCII(m.key)
		if m.dirty() {
			location += " *"
		}
		location += fmt.Sprintf(" · %d bytes", len(m.value()))
		if m.hex {
			content = m.hexView()
		} else {
			content = "TEXT · F4 switches to HEX/ASCII\n" + m.text.View()
		}
	case "list":
		rows := max(1, m.height-5)
		start := max(0, m.selected-rows+1)
		var lines []string
		for i := start; i < min(len(m.entries), start+rows); i++ {
			e := m.entries[i]
			kind := "item  "
			if e.Bucket {
				kind = "bucket"
			}
			mark := "  "
			if i == m.selected {
				mark = "> "
			}
			lines = append(lines, mark+kind+"  "+strconv.QuoteToASCII(e.Key))
		}
		if len(lines) == 0 {
			lines = append(lines, "(empty)")
		}
		content = strings.Join(lines, "\n")
	}
	status := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(m.status))
	footer := "Enter open · Esc back · Ctrl+L database · Ctrl+R refresh · Ctrl+Q close"
	if m.screen == "edit" {
		footer = "Ctrl+O save · F4 text/hex · Tab HEX/ASCII · Insert/Delete bytes · Ctrl+D discard"
	}
	return fit(title+"\n"+location+"\n"+content+"\n"+footer+"\n"+status, m.width, m.height)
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
