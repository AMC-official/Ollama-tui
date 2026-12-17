package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textarea"
)

func TestRegenerateLastDropsOldAnswer(t *testing.T) {
	m := model{messages: []ChatMessage{
		{Role: "System", Content: "Loaded model: x"},
		{Role: "You", Content: "first question"},
		{Role: "AI", Content: "first answer"},
		{Role: "You", Content: "second question"},
		{Role: "AI", Content: "second answer", ToolCalls: []ToolCall{{Function: ToolCallFunction{Name: "calculate"}}}},
		{Role: "Tool", ToolName: "calculate", Content: "4"},
		{Role: "AI", Content: "tool answer"},
	}}
	if !m.regenerateLast() {
		t.Fatal("regenerate should work")
	}
	var got []string
	for _, msg := range m.messages {
		got = append(got, msg.Role)
	}
	if strings.Join(got, ",") != "System,You,AI,You" {
		t.Errorf("after regenerate roles = %v, want System,You,AI,You", got)
	}
	if m.messages[len(m.messages)-1].Content != "second question" {
		t.Errorf("last message = %q, want the second question", m.messages[len(m.messages)-1].Content)
	}
	if m.selectedMsg != -1 {
		t.Errorf("selectedMsg = %d, want -1 (following the new reply)", m.selectedMsg)
	}
}

func TestRegenerateKeepsSystemNotes(t *testing.T) {
	m := model{messages: []ChatMessage{
		{Role: "You", Content: "look at this picture"},
		{Role: "System", Content: imageNotePrefix + "cat.png"},
		{Role: "AI", Content: "a cat"},
	}}
	if !m.regenerateLast() {
		t.Fatal("regenerate should work")
	}
	if len(m.messages) != 2 || m.messages[1].Role != "System" {
		t.Errorf("the picture note should stay, got %+v", m.messages)
	}
}

func TestRegenerateDropsErrorNotes(t *testing.T) {
	m := model{messages: []ChatMessage{
		{Role: "You", Content: "hello?"},
		{Role: "System", Content: "⚠️ Error: connection lost"},
	}}
	m.missedNew = true
	if !m.regenerateLast() {
		t.Fatal("regenerate should work")
	}
	if len(m.messages) != 1 || m.messages[0].Content != "hello?" {
		t.Errorf("the error note should go with the answer, got %+v", m.messages)
	}
	if m.missedNew {
		t.Error("the new-messages strip should be off after regenerate")
	}
}

func TestRegenerateWithoutQuestion(t *testing.T) {
	m := model{messages: []ChatMessage{{Role: "System", Content: "Loaded model: x"}}}
	if m.regenerateLast() {
		t.Error("no question yet: regenerate must report false")
	}
	if m.editLastQuestion() {
		t.Error("no question yet: edit must report false")
	}
}

func TestEditLastQuestionPutsTextBack(t *testing.T) {
	ta := textarea.New()
	ta.SetValue("draft already typed")
	m := model{
		textarea: ta,
		messages: []ChatMessage{
			{Role: "You", Content: "first question"},
			{Role: "AI", Content: "first answer"},
			{Role: "You", Content: "second question?"},
			{Role: "AI", Content: "second answer"},
		},
	}
	if !m.editLastQuestion() {
		t.Fatal("edit should work")
	}
	if m.textarea.Value() != "second question?" {
		t.Errorf("input box = %q, want the second question", m.textarea.Value())
	}
	if len(m.messages) != 2 {
		t.Errorf("the old exchange should be removed, %d messages left", len(m.messages))
	}
	if m.focusMode != "textarea" || !m.textarea.Focused() {
		t.Error("edit should go back to typing mode")
	}
}

func TestListRegenerateEditKeys(t *testing.T) {
	newM := func() model {
		vpModel := model{focusMode: "list", state: stateChat, messages: []ChatMessage{
			{Role: "You", Content: "q?"},
			{Role: "AI", Content: "a"},
		}}
		vpModel.selectedMsg = 1
		return vpModel
	}
	// Lowercase keys must do nothing now.
	for _, k := range []string{"r", "e"} {
		m := newM()
		next, _ := m.Update(keyMsg(k))
		if got := next.(model); len(got.messages) != 2 {
			t.Errorf("key %q must not touch the chat, got %v messages", k, len(got.messages))
		}
	}
	// Shift+E puts the last question back in the input box.
	m := newM()
	m.textarea = textarea.New()
	next, _ := m.Update(keyMsg("E"))
	if got := next.(model); got.textarea.Value() != "q?" {
		t.Errorf("E should put the question in the input box, got %q", got.textarea.Value())
	}
}

func TestConsoleNiceTry(t *testing.T) {
	m := &model{}
	m.runConsole("sudo ls")
	found := false
	for _, l := range m.consoleLines {
		if strings.Contains(l, "Nice try.") {
			found = true
		}
	}
	if !found {
		t.Errorf("sudo should answer Nice try., lines: %v", m.consoleLines)
	}
	m.runConsole(":doas make coffee")
	found = false
	for _, l := range m.consoleLines {
		if strings.Contains(l, "Nice try (Secure Edition ™)") {
			found = true
		}
	}
	if !found {
		t.Errorf("doas should answer Nice try (Secure Edition™), lines: %v", m.consoleLines)
	}
}
