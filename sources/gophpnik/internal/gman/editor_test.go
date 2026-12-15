//go:build !js && !wasip1 && !plan9

package gman

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func step(m model, msg tea.Msg) model  { next, _ := m.Update(msg); return next.(model) }
func key(m model, k tea.KeyType) model { return step(m, tea.KeyMsg{Type: k}) }
func chars(m model, s string) model {
	return step(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true})
}
func modelTest(t *testing.T) model {
	t.Helper()
	m := newModel(Options{Directory: t.TempDir(), Source: "$x=1;\n", Draft: "$x=1;\n", Complete: func(s string) bool { return strings.HasSuffix(strings.TrimSpace(s), ";") }})
	m.request = func(bool, string) tea.Cmd { return nil }
	return m
}
func TestCtrlQCyclesAndFocus(t *testing.T) {
	m := modelTest(t)
	for _, focus := range []int{0, 1, 2} {
		m.hasFile = true
		m.focus = focus
		m.syncFocus()
		ed := m.editorAt(focus)
		ed.SetValue("ab")
		ed.SetCursor(1)
		m = key(m, tea.KeyTab)
		if m.focus != focus || m.editorAt(focus).Value() != "a    b" {
			t.Fatal("Tab must indent at the cursor without changing panes")
		}
		m = key(m, tea.KeyShiftTab)
		if m.focus != focus {
			t.Fatal("Shift+Tab must not change panes")
		}
	}
	m = modelTest(t)
	m = key(m, tea.KeyCtrlQ)
	if m.focus != 2 || m.editors[0].Focused() || !m.command.Focused() {
		t.Fatal("Ctrl+Q did not focus command panel")
	}
	m = key(m, tea.KeyCtrlQ)
	if m.focus != 0 {
		t.Fatal("Ctrl+Q did not return to session")
	}
	m.hasFile = true
	m = key(m, tea.KeyCtrlQ)
	if m.focus != 1 || !m.editors[1].Focused() {
		t.Fatal("file pane omitted from Ctrl+Q cycle")
	}
	m = key(m, tea.KeyCtrlQ)
	if m.focus != 2 {
		t.Fatal("missing command panel")
	}
}

func TestCommandPanelHasOnePromptAndGrowsForInput(t *testing.T) {
	m := modelTest(t)
	for _, text := range []string{"", "echo 1;", "function f(){\nreturn 1;\n}", strings.Repeat("x", 200)} {
		m.command.SetValue(text)
		m.resize()
		_, _, rows := m.dimensions()
		if (text == "" || text == "echo 1;") && rows != 1 {
			t.Fatalf("single-line command uses %d rows", rows)
		}
		if strings.Count(m.command.View(), "php > ") > 1 {
			t.Fatal("repeated primary prompts")
		}
		if text == "" && strings.Count(m.command.View(), "php > ") != 1 {
			t.Fatal("missing primary prompt")
		}
		if strings.Contains(text, "\n") && rows != 3 {
			t.Fatal("multiline input did not grow")
		}
	}
}
func TestSessionSaveCallsApplyWithoutWritingFile(t *testing.T) {
	m := modelTest(t)
	var got string
	m.request = func(apply bool, source string) tea.Cmd {
		if !apply {
			t.Fatal("save executed command instead of applying source")
		}
		got = source
		return nil
	}
	m.editors[0].SetValue("$x=77;")
	m = key(m, tea.KeyCtrlO)
	if got != "$x=77;" || !m.busy {
		t.Fatal("save did not request environment rebuild")
	}
	entries, err := os.ReadDir(m.options.Directory)
	if err != nil || len(entries) != 0 {
		t.Fatalf("session wrote files: %v %v", entries, err)
	}
}
func TestCreateFileAndSaveUntitled(t *testing.T) {
	m := modelTest(t)
	m.hasFile = true
	m.focus = 1
	m.editors[1].SetValue("<?php echo 42;")
	m = key(m, tea.KeyCtrlO)
	m = chars(m, "new.php")
	m = key(m, tea.KeyEnter)
	data, err := os.ReadFile(filepath.Join(m.options.Directory, "new.php"))
	if err != nil || string(data) != "<?php echo 42;" {
		t.Fatalf("new file = %q %v", data, err)
	}
	if m.fileSaved != string(data) || m.fileDirty() {
		t.Fatal("new file still marked dirty")
	}
	if _, err = os.Stat(filepath.Join(m.options.Directory, ".gman-workspace.json")); !os.IsNotExist(err) {
		t.Fatal("workspace was registered")
	}
}
func TestNewFileNeverOverwritesExisting(t *testing.T) {
	m := modelTest(t)
	path := filepath.Join(m.options.Directory, "keep.php")
	os.WriteFile(path, []byte("keep"), 0600)
	m.menu = "new"
	m.pathInput.SetValue("keep.php")
	m = key(m, tea.KeyEnter)
	data, _ := os.ReadFile(path)
	if string(data) != "keep" || m.menu != "new" {
		t.Fatal("new-file action overwrote existing content")
	}
}
func TestCommandsPreserveDraftAndMultilineHelp(t *testing.T) {
	m := modelTest(t)
	m.focus = 2
	var executed string
	m.request = func(_ bool, source string) tea.Cmd { executed = source; return nil }
	m.command.SetValue("function f(){\n:help strlen")
	m = key(m, tea.KeyEnter)
	if executed != ":help strlen" || m.command.Value() != "function f(){\n" {
		t.Fatalf("inline help = %q, draft %q", executed, m.command.Value())
	}
	m.editors[0].SetValue("$x=99;\n")
	m = step(m, operationDone{reply: Reply{Source: "$x=1;\necho $x;\n"}})
	if m.editors[0].Value() != "$x=99;\necho $x;\n" {
		t.Fatal("command overwrote unsaved session edits")
	}
}
func TestFrameBoundsAndPastedText(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {40, 14}, {12, 10}, {1, 1}} {
		m := modelTest(t)
		m.hasFile = true
		m = step(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		source := strings.Repeat("界 pasted words ", 60) + "\nlast"
		m = chars(m, source)
		if !strings.Contains(m.editors[0].Value(), source) {
			t.Fatal("paste lost text")
		}
		view := m.View()
		if len(strings.Split(view, "\n")) > size[1] {
			t.Fatal("frame height overflow")
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatalf("frame width overflow: %q", line)
			}
		}
	}
}

func TestClipboardTargetAndPathPromptCancellation(t *testing.T) {
	m := modelTest(t)
	m = key(m, tea.KeyCtrlQ)
	// A delayed paste belongs to the original session pane, not the command box.
	m = step(m, clipboardMsg{focus: 0, msg: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("echo 1;"), Paste: true}})
	if !strings.Contains(m.editors[0].Value(), "echo 1;") || m.command.Value() != "" {
		t.Fatal("paste changed target")
	}
	m.menu = "new"
	m = step(m, nil)
	result := clipboardMsg{focus: 3, generation: m.pathGeneration, msg: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("example.php"), Paste: true}}
	m = step(m, result)
	if m.pathInput.Value() != "example.php" {
		t.Fatal("path prompt lost paste")
	}
	m = key(m, tea.KeyEsc)
	m = step(m, result)
	if m.command.Value() != "" {
		t.Fatal("canceled path paste entered command panel")
	}
}

func TestOutputControlSequencesCannotEscapePanel(t *testing.T) {
	m := modelTest(t)
	m.appendLog("old\n")
	m.appendLog("\x1b[2J\x1b[Hnew\x1b]0;title\x07\n")
	if strings.Contains(m.logText, "\x1b") || strings.Contains(m.logText, "old") || !strings.Contains(m.logText, "new") {
		t.Fatalf("unsafe output: %q", m.logText)
	}
}

func TestLongOutputKeepsResultVisible(t *testing.T) {
	m := modelTest(t)
	m.appendLog(strings.Repeat("界x", 2000) + "\nRESULT=42")
	if !strings.Contains(m.log.View(), "RESULT=42") {
		t.Fatal("wrapped output hid final result")
	}
	m = step(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	if !strings.Contains(m.log.View(), "RESULT=42") {
		t.Fatal("resize hid final result")
	}
}

func TestInterruptRunsAfterUpdateReturns(t *testing.T) {
	m := modelTest(t)
	called := false
	m.options.Interrupt = func() { called = true }
	_, cmd := m.update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if called || cmd == nil {
		t.Fatal("interrupt must be scheduled after Update returns")
	}
	if _, quits := cmd().(tea.QuitMsg); quits {
		t.Fatal("Ctrl+C must keep the editor and REPL open")
	}
	if !called {
		t.Fatal("interrupt callback was not called")
	}
}
