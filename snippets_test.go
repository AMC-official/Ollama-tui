package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

func snippetTestModel() model {
	ta := textarea.New()
	ti := textinput.New()
	return model{
		state:      stateSnippets,
		textarea:   ta,
		snippetIn:  ti,
		width:      90,
		height:     30,
		config:     Config{Snippets: []string{"explain like I am five", "write a haiku about rain"}},
		snappedMsg: -1,
	}
}

func TestInsertSnippetKeepsTypedText(t *testing.T) {
	m := snippetTestModel()
	m.textarea.SetValue("please ")
	if !m.insertSnippet() {
		t.Fatal("insert should work")
	}
	want := "please\nexplain like I am five"
	if got := m.textarea.Value(); got != want {
		t.Errorf("input box = %q, want %q", got, want)
	}
	if m.state != stateChat || m.focusMode != "textarea" {
		t.Error("insert should go back to the chat in typing mode")
	}
	if m.isThinking {
		t.Error("insert must never send the message")
	}
}

func TestAddSnippetSavesToConfig(t *testing.T) {
	isolate(t)
	m := snippetTestModel()
	m.snippetIn.SetValue("  review this code for bugs  ")
	m.addSnippet()
	found := false
	for _, s := range m.config.Snippets {
		if s == "review this code for bugs" {
			found = true
		}
	}
	if !found {
		t.Errorf("the trimmed snippet should be saved, got %v", m.config.Snippets)
	}
	if m.snippetIn.Value() != "" {
		t.Errorf("the snippet box should be empty after saving, got %q", m.snippetIn.Value())
	}
}

func TestAddSnippetRejectsDuplicates(t *testing.T) {
	m := snippetTestModel()
	m.snippetIn.SetValue("explain like I am five")
	m.addSnippet()
	if len(m.config.Snippets) != 2 {
		t.Errorf("a duplicate should not be saved, got %v", m.config.Snippets)
	}
	if !m.statusIsError {
		t.Error("a duplicate should show an error")
	}
}

func TestSnippetScreenShowsListAndKeys(t *testing.T) {
	m := snippetTestModel()
	view := stripANSI(m.snippetScreen())
	for _, want := range []string{"Saved snippets", "2 saved", "explain like I am five", "insert", "new", "delete"} {
		if !strings.Contains(view, want) {
			t.Errorf("snippet screen should contain %q:\n%s", want, view)
		}
	}
}

func TestSnippetScreenEmpty(t *testing.T) {
	m := snippetTestModel()
	m.config.Snippets = nil
	view := stripANSI(m.snippetScreen())
	if !strings.Contains(view, "No snippets saved yet") {
		t.Errorf("an empty list should say so:\n%s", view)
	}
}

func TestSnippetFlowThroughUpdate(t *testing.T) {
	isolate(t)
	ta := textarea.New()
	m := model{
		state:      stateChat,
		textarea:   ta,
		snippetIn:  textinput.New(),
		width:      90,
		height:     30,
		focusMode:  "textarea",
		snappedMsg: -1,
		config:     Config{Snippets: []string{"be brief"}},
	}
	m.textarea.Focus()
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	mm := next.(model)
	if mm.state != stateSnippets {
		t.Fatalf("Ctrl+U should open the snippets, state = %v", mm.state)
	}
	next, _ = mm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm = next.(model)
	if mm.state != stateChat || mm.textarea.Value() != "be brief" {
		t.Errorf("Enter should insert the snippet and go back, state=%v text=%q", mm.state, mm.textarea.Value())
	}
}
