package main

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// sessionTestModel makes a model that writes its session file into a temporary
// home folder, so the test never touches the real one.
func sessionTestModel(t *testing.T) model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	return model{backend: backendOllama, models: []string{"llama3:8b"}}
}

func TestSessionSaveAndLoad(t *testing.T) {
	m := sessionTestModel(t)
	m.messages = []ChatMessage{
		{Role: "System", Content: "Loaded model: llama3:8b"},
		{Role: "user", Content: "hi"},
		{Role: "AI", Content: "hello"},
	}
	m.saveSession()
	s, err := loadSession()
	if err != nil {
		t.Fatalf("loadSession: %v", err)
	}
	if s.Model != "llama3:8b" || s.Backend != backendOllama {
		t.Errorf("saved session = %+v", s)
	}
	if len(s.Messages) != 3 || s.Messages[2].Content != "hello" {
		t.Errorf("saved messages = %+v", s.Messages)
	}
	if s.SavedAt.IsZero() || time.Since(s.SavedAt) > time.Minute {
		t.Errorf("saved_at = %v", s.SavedAt)
	}
	if got := s.when(); got != "just now" {
		t.Errorf("when() = %q, want just now", got)
	}
}

func TestSessionForNeedsSameModelAndRealTalk(t *testing.T) {
	m := sessionTestModel(t)
	m.messages = []ChatMessage{{Role: "user", Content: "hi"}, {Role: "AI", Content: "hello"}}
	m.saveSession()
	if m.sessionFor() == nil {
		t.Fatal("sessionFor() = nil for a matching session with two messages")
	}

	other := m
	other.models = []string{"gemma3:4b"}
	if other.sessionFor() != nil {
		t.Error("sessionFor() offered a chat of another model")
	}

	short := m
	short.messages = []ChatMessage{{Role: "user", Content: "hi"}}
	short.saveSession()
	if m.sessionFor() != nil {
		t.Error("sessionFor() offered a chat with one message")
	}

	clearSession()
	if m.sessionFor() != nil {
		t.Error("sessionFor() offered a chat after clearSession()")
	}
}

func TestResumeQuestionLoadsTheSavedChat(t *testing.T) {
	m := sessionTestModel(t)
	m.messages = []ChatMessage{{Role: "user", Content: "hi"}, {Role: "AI", Content: "hello"}}
	m.saveSession()

	// A fresh start: one model in the list, no chat in memory.
	m = screenFitModel(80, 24)
	m.backend = backendOllama
	m.models = []string{"llama3:8b"}
	m.messages = nil
	m.state = stateSelectModel

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got, ok := next.(model)
	if !ok {
		t.Fatal("Update did not return a model")
	}
	if got.state != stateResume {
		t.Fatalf("state after Enter = %v, want stateResume", got.state)
	}

	next, _ = got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	got, ok = next.(model)
	if !ok {
		t.Fatal("Update did not return a model")
	}
	if got.state != stateChat {
		t.Errorf("state after y = %v, want stateChat", got.state)
	}
	if len(got.messages) != 2 || got.messages[1].Content != "hello" {
		t.Errorf("messages after y = %+v", got.messages)
	}

	// n starts a new chat and does not offer the same file again.
	m.sessionAsked = false
	m.state = stateSelectModel
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got = next.(model)
	if got.state != stateResume {
		t.Fatalf("second question: state = %v, want stateResume", got.state)
	}
	next, _ = got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	got = next.(model)
	if got.state != stateChat || got.resume != nil {
		t.Errorf("after n: state %v, resume %v", got.state, got.resume)
	}
}
