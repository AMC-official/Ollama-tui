package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestShortcutsCheatsheet(t *testing.T) {
	for _, wh := range [][2]int{{80, 24}, {40, 12}, {30, 10}, {120, 40}, {24, 16}} {
		m := screenFitModel(wh[0], wh[1])
		m.state = stateChat
		m.models = []string{"llama3:8b"}
		m.cursor = 0
		m.focusMode = "textarea"
		// Ctrl+H opens it.
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlH})
		m2 := next.(model)
		if !m2.showShortcuts {
			t.Fatalf("@%dx%d ctrl+h did not open cheatsheet", wh[0], wh[1])
		}
		v := m2.View()
		if !strings.Contains(v, "Keyboard") {
			t.Errorf("@%dx%d missing title:\n%s", wh[0], wh[1], v)
		}
		if lipgloss.Height(v) > m2.height {
			t.Errorf("@%dx%d height %d > %d:\n%s", wh[0], wh[1], lipgloss.Height(v), m2.height, v)
		}
		for _, line := range strings.Split(v, "\n") {
			if lipgloss.Width(line) > m2.width {
				t.Errorf("@%dx%d wide line %d:\n%s", wh[0], wh[1], lipgloss.Width(line), v)
				break
			}
		}
		// Scroll then close with Esc.
		next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		m3 := next.(model)
		next, _ = m3.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m4 := next.(model)
		if m4.showShortcuts {
			t.Errorf("@%dx%d esc did not close", wh[0], wh[1])
		}
	}
}

func TestChatHelpTrimmed(t *testing.T) {
	m := screenFitModel(80, 24)
	m.state = stateChat
	m.models = []string{"llama3:8b"}
	m.focusMode = "textarea"
	m.supportsThinking = true
	m.supportsTools = true
	if s := m.chatHelpText(); !strings.Contains(s, "Ctrl+H") || strings.Contains(s, "copy last") {
		t.Errorf("chat bar wrong:\n%s", s)
	}
	m.focusMode = "list"
	if s := m.chatHelpText(); !strings.Contains(s, "Ctrl+H") || strings.Contains(s, "settings") {
		t.Errorf("list bar wrong:\n%s", s)
	}
	// Model screen Ctrl+H still opens host input.
	m.state = stateSelectModel
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlH})
	if next.(model).state != stateHostInput {
		t.Errorf("model screen ctrl+h: state %v, want host", next.(model).state)
	}
}
