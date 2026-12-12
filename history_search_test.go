package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// searchTestModel gives the test its own home folder with two saved chats.
func searchTestModel(t *testing.T) model {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the home folder is not taken from $HOME on Windows")
	}
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(historyDir(), 0o755); err != nil {
		t.Fatalf("chats folder: %v", err)
	}
	save := func(name string, msgs []ChatMessage) {
		data, err := json.Marshal(msgs)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(historyDir(), name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	save("2026-12-01-1200-budget.json", []ChatMessage{
		{Role: "You", Content: "How do I cut the budget?"},
		{Role: "AI", Content: "Start with the small costs."},
	})
	save("2026-12-02-1200-trip.json", []ChatMessage{
		{Role: "You", Content: "Plan a trip to Rome"},
		{Role: "AI", Content: "The budget for the trip is the first thing."},
		{Role: "You", Content: "Add a museum day."},
	})
	return model{}
}

// The search looks inside the chats, counts the messages that hold the word,
// and shows the line where it appears.
func TestSearchInsideSavedChats(t *testing.T) {
	searchTestModel(t)

	hits := searchChats("budget")
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2", len(hits))
	}
	for _, h := range hits {
		if h.Count != 1 {
			t.Errorf("%s: count = %d, want 1", filepath.Base(h.Path), h.Count)
		}
		if !strings.Contains(strings.ToLower(h.Snippet), "budget") {
			t.Errorf("%s: snippet = %q", filepath.Base(h.Path), h.Snippet)
		}
	}

	if hits := searchChats("MUSEUM"); len(hits) != 1 || hits[0].Index != 2 {
		t.Errorf("hits = %+v, want one hit at message 2", hits)
	}
	if hits := searchChats("nothing here"); len(hits) != 0 {
		t.Errorf("hits = %+v, want none", hits)
	}
	if hits := searchChats("   "); len(hits) != 0 {
		t.Errorf("an empty search should find nothing, got %+v", hits)
	}
}

// Opening a search result loads the chat and marks the message with the text.
func TestSearchResultOpensAtTheMessage(t *testing.T) {
	m := searchTestModel(t)
	m.historyFind = true
	m.historyFindIn.SetValue("museum")
	m.findHistory()

	if len(m.historyFiles) != 1 {
		t.Fatalf("list = %v, want the one matching chat", m.historyFiles)
	}
	m.openHistoryEntry()

	if m.state != stateChat || m.focusMode != "list" {
		t.Errorf("state = %v, mode = %q", m.state, m.focusMode)
	}
	if len(m.messages) != 3 {
		t.Fatalf("messages = %d, want the whole chat", len(m.messages))
	}
	if m.selectedMsg != 2 {
		t.Errorf("selected = %d, want message 2", m.selectedMsg)
	}
	if m.historyFind {
		t.Error("the search box should close after opening a chat")
	}
	if len(m.historyFiles) != 2 {
		t.Errorf("list = %v, want every chat back", m.historyFiles)
	}
}

// Clearing the search puts the whole list back.
func TestClearHistoryFind(t *testing.T) {
	m := searchTestModel(t)
	m.historyFind = true
	m.historyFindIn.SetValue("budget")
	m.findHistory()
	m.clearHistoryFind()

	if len(m.historyHits) != 0 || m.historyFindIn.Value() != "" {
		t.Errorf("hits = %v, box = %q", m.historyHits, m.historyFindIn.Value())
	}
	if len(m.historyFiles) != 2 {
		t.Errorf("list = %v, want both chats", m.historyFiles)
	}
}
