package main

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// PgUp stops the view from following the reply, new text does not pull it
// down, and PgDn back to the bottom follows again.
func TestScrolledChatKeepsPlace(t *testing.T) {
	m := screenFitModel(80, 24)
	m.state = stateChat
	m.focusMode = "textarea"
	m.autoScroll = true
	m.selectedMsg = -1
	for i := 0; i < 40; i++ {
		m.messages = append(m.messages, ChatMessage{Role: "You", Content: fmt.Sprintf("message %d", i)})
	}
	m.updateViewport()
	if !m.viewport.AtBottom() {
		t.Fatalf("the view should start at the bottom (offset %d)", m.viewport.YOffset)
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = next.(model)
	if m.autoScroll {
		t.Error("PgUp must stop the view from following the reply")
	}
	offset := m.viewport.YOffset
	if offset >= m.viewport.TotalLineCount()-m.viewport.VisibleLineCount() {
		t.Fatalf("PgUp did not move the view up (offset %d)", offset)
	}

	// A new reply arrives: the view stays where the user left it.
	m.messages = append(m.messages, ChatMessage{Role: "AI", Content: "a new answer"})
	m.missedNew = true
	m.updateViewport()
	if m.viewport.YOffset != offset {
		t.Errorf("the view jumped while the user read older messages: %d -> %d", offset, m.viewport.YOffset)
	}

	// PgDn to the bottom turns live-follow back on.
	for i := 0; i < 20 && !m.viewport.AtBottom(); i++ {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		m = next.(model)
	}
	if !m.autoScroll {
		t.Error("the bottom of the chat must follow the reply again")
	}
	if m.missedNew {
		t.Error("the new-message mark must clear at the bottom")
	}
}
