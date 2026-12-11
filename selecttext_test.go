package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// T opens the highlighted message alone in plain text; Esc goes back.
func TestSelectTextShowsOneMessage(t *testing.T) {
	m := screenFitModel(80, 24)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(model)
	m.state = stateChat
	m.focusMode = "list"
	m.messages = []ChatMessage{
		{Role: "You", Content: "hello"},
		{Role: "AI", Content: "**bold** answer with `code`\nsecond line"},
	}
	m.selectedMsg = 1

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	m = next.(model)
	if m.state != stateSelectText {
		t.Fatalf("state = %v, want stateSelectText", m.state)
	}
	if !strings.Contains(m.selectText, "**bold** answer with `code`") {
		t.Errorf("the text must be plain, not rendered: %q", m.selectText)
	}
	v := m.View()
	if !strings.Contains(v, "AI answer") {
		t.Errorf("the view should name the message:\n%s", v)
	}
	// A mouse selection must copy text only: no frame, no trailing blanks.
	for _, r := range []string{"│", "╭", "╮", "╰", "╯", "─"} {
		if strings.Contains(v, r) {
			t.Errorf("the view draws a frame (%q), a selection would copy it:\n%s", r, v)
		}
	}
	for _, line := range strings.Split(v, "\n") {
		if strings.TrimRight(line, " ") != line {
			t.Errorf("line ends with blanks, a selection would copy them: %q", line)
		}
	}

	// On a narrow window the title and the help text wrap to more lines.
	// The view must shrink to fit, stay inside the window height and still
	// end every line at its last character.
	m.width, m.height = 36, 10
	m.sizeSelectView()
	v = m.View()
	if n := strings.Count(v, "\n") + 1; n > m.height {
		t.Errorf("narrow view takes %d lines, window has %d:\n%s", n, m.height, v)
	}
	for _, line := range strings.Split(v, "\n") {
		if strings.TrimRight(line, " ") != line {
			t.Errorf("narrow line ends with blanks: %q", line)
		}
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(model)
	if m.state != stateChat {
		t.Errorf("Esc should go back to the chat, state = %v", m.state)
	}
}

// A long message scrolls with PgUp/PgDn and Home/End.
func TestSelectTextScrolls(t *testing.T) {
	m := screenFitModel(80, 24)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(model)
	m.state = stateChat
	m.focusMode = "list"
	var b strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	m.messages = []ChatMessage{{Role: "AI", Content: b.String()}}
	m.selectedMsg = 0
	m.openSelectText(0)
	if m.selectVP.YOffset != 0 {
		t.Fatalf("the view should start at the top, offset %d", m.selectVP.YOffset)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	m = next.(model)
	if m.selectVP.YOffset == 0 {
		t.Error("PgDn did not scroll down")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = next.(model)
	if !m.selectVP.AtBottom() {
		t.Error("End did not go to the last line")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m = next.(model)
	if !m.selectVP.AtTop() {
		t.Error("Home did not go to the first line")
	}
}
