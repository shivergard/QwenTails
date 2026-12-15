//go:build !js && !wasip1 && !plan9

package boltview

import (
	"bytes"
	"fmt"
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

func fixture(value []byte) (model, *[]byte) {
	stored := append([]byte{}, value...)
	m := newModel(Options{Path: "default.db",
		Open: func(path string) (string, error) {
			if path == "missing" {
				return "", fmt.Errorf("missing database")
			}
			return path, nil
		},
		List: func(_ string, path []string) ([]Entry, error) {
			if len(path) == 0 {
				return []Entry{{Key: "bucket", Bucket: true}}, nil
			}
			return []Entry{{Key: "item"}}, nil
		},
		Read: func(string, []string, string) ([]byte, error) { return append([]byte{}, stored...), nil },
		Save: func(_ string, _ []string, _ string, expected, value []byte) error {
			if !bytes.Equal(expected, stored) {
				return fmt.Errorf("changed")
			}
			stored = append([]byte{}, value...)
			return nil
		},
	})
	m = key(m, tea.KeyEnter)
	m = key(m, tea.KeyEnter)
	return m, &stored
}

func TestHexAndASCIIEditingSaveAndConflict(t *testing.T) {
	m, stored := fixture([]byte{0, 255, 1})
	if !m.hex {
		t.Fatal("binary value opened as text")
	}
	m = chars(m, "41")
	m = key(m, tea.KeyTab)
	m = chars(m, "B")
	m = key(m, tea.KeyDelete)
	if !bytes.Equal(m.data, []byte("AB")) {
		t.Fatal(m.data)
	}
	m = key(m, tea.KeyEsc)
	if m.screen != "edit" {
		t.Fatal("lost unsaved changes")
	}
	m = key(m, tea.KeyCtrlO)
	if string(*stored) != "AB" || m.dirty() {
		t.Fatal(*stored, m.status)
	}
	m = chars(m, "C")
	*stored = []byte("external")
	m = key(m, tea.KeyCtrlO)
	if !m.dirty() || !strings.Contains(m.status, "changed") || string(*stored) != "external" {
		t.Fatal(m.status, *stored)
	}
	m = key(m, tea.KeyCtrlD)
	if m.screen != "list" {
		t.Fatal("discard did not leave editor")
	}
}

func TestHexInsertEmptyDeleteAndAtomicPaste(t *testing.T) {
	m, _ := fixture([]byte{})
	m = key(m, tea.KeyF4)
	m = chars(m, "00 ff 7E")
	if !bytes.Equal(m.data, []byte{0, 255, 126}) {
		t.Fatal(m.data)
	}
	before := append([]byte{}, m.data...)
	m = chars(m, "ab INVALID")
	if !bytes.Equal(before, m.data) {
		t.Fatal("invalid paste partially changed bytes")
	}
	m = key(m, tea.KeyHome)
	m = key(m, tea.KeyInsert)
	if len(m.data) != 4 || m.data[0] != 0 {
		t.Fatal(m.data)
	}
	m = key(m, tea.KeyDelete)
	m = key(m, tea.KeyTab)
	m = chars(m, "é")
	if !bytes.Equal(before, m.data) {
		t.Fatal("non-ASCII input changed bytes")
	}
}

func TestClipboardDoesNotChangeEditingPane(t *testing.T) {
	m, _ := fixture([]byte{0, 255})
	paste := clipboardResult{generation: m.generation, screen: "edit", value: "41"}
	m = key(m, tea.KeyTab)
	m = step(m, paste)
	if !bytes.Equal(m.data, []byte{0, 255}) {
		t.Fatal("hex clipboard was applied as ASCII", m.data)
	}
}

func TestTextBytecodeAndPathLoad(t *testing.T) {
	m, stored := fixture([]byte("text"))
	if m.hex {
		t.Fatal("plain text opened as binary")
	}
	m = chars(m, " added")
	m = key(m, tea.KeyCtrlO)
	if string(*stored) != "text added" {
		t.Fatal(string(*stored))
	}
	m = key(m, tea.KeyCtrlL)
	m.path.SetValue("missing")
	m = key(m, tea.KeyEnter)
	if m.screen != "path" || m.options.Path != "default.db" {
		t.Fatal("failed load changed database")
	}
	m.path.SetValue("other.db")
	m = key(m, tea.KeyEnter)
	if m.screen != "list" || m.options.Path != "other.db" || len(m.buckets) != 0 {
		t.Fatal(m)
	}
	m, _ = fixture([]byte(`{"bytecode":5,"function":{"code":[]}}`))
	if !m.hex || !strings.Contains(m.status, "JSON bytes") {
		t.Fatal("bytecode record was not identified")
	}
	m = key(m, tea.KeyF4)
	if m.hex {
		t.Fatal("JSON text view unavailable")
	}
}

func TestViewerLayoutAndClipboardTarget(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {45, 12}, {24, 8}, {10, 4}} {
		m, _ := fixture(bytes.Repeat([]byte{0, 255, 65}, 50))
		m = step(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = key(m, tea.KeyCtrlEnd)
		view := m.View()
		if len(strings.Split(view, "\n")) > size[1] {
			t.Fatal("height overflow")
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("width overflow", line)
			}
		}
	}
	m, _ := fixture([]byte("text"))
	paste := clipboardResult{generation: m.generation, screen: "edit", value: "stale"}
	m = key(m, tea.KeyEsc)
	m = key(m, tea.KeyEnter)
	m = step(m, paste)
	if string(m.value()) != "text" {
		t.Fatal("clipboard from closed item changed reopened buffer")
	}
}

func TestControlCKeepsViewerDraft(t *testing.T) {
	m, _ := fixture([]byte{0, 1})
	m = chars(m, "ff")
	before := append([]byte(nil), m.data...)
	next, cmd := m.update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd != nil {
		if _, quits := cmd().(tea.QuitMsg); quits {
			t.Fatal("Ctrl+C quit the viewer")
		}
	}
	got := next
	if !bytes.Equal(got.data, before) || got.screen != m.screen {
		t.Fatal("Ctrl+C discarded the draft")
	}
}
