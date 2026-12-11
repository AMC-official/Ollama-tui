package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
)

func histTestModel(files []string) model {
	m := model{
		state:           stateHistory,
		historyFiles:    files,
		historyFilterIn: textinput.New(),
		historyRenameIn: textinput.New(),
		width:           90,
		height:          30,
	}
	m.historyFilterIn.Width = 40
	m.historyRenameIn.Width = 40
	return m
}

// writeHistChats makes real saved-chat files in a temp folder and points
// historyDir at them for the test.
func writeHistChats(t *testing.T, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("HOME", dir)
	hd := historyDir()
	if err := os.MkdirAll(hd, 0o755); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, n := range names {
		p := filepath.Join(hd, n)
		if err := os.WriteFile(p, []byte(`[{"role":"You","content":"hi"}]`), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

func TestHistoryFilter(t *testing.T) {
	files := []string{
		"/x/chat_20260101_120000.json",
		"/x/my trip.json",
		"/x/notes for the report.json",
	}
	m := histTestModel(files)
	m.historyFilter = "report"
	vis := m.visibleHistory()
	if len(vis) != 1 || filepath.Base(vis[0]) != "notes for the report.json" {
		t.Errorf("filter should show only the match, got %v", vis)
	}
	m.historyFilter = "CHAT_"
	if vis := m.visibleHistory(); len(vis) != 1 {
		t.Errorf("filter is case-insensitive, got %v", vis)
	}
	m.historyFilter = "nothing matches this"
	if vis := m.visibleHistory(); len(vis) != 0 {
		t.Errorf("no match should show nothing, got %v", vis)
	}
}

func TestHistoryRenameRejectsExistingName(t *testing.T) {
	paths := writeHistChats(t, "alpha.json", "bravo.json")
	m := histTestModel(paths)
	m.historyCursor = 1
	m.historyRenameIn.SetValue("alpha")
	m.renameHistoryFile()
	if _, err := os.Stat(paths[1]); err != nil {
		t.Errorf("the old file should still be there: %v", err)
	}
	if !m.statusIsError {
		t.Error("renaming onto an existing chat should be an error")
	}
}

func TestHistoryRename(t *testing.T) {
	paths := writeHistChats(t, "alpha.json", "bravo.json")
	m := histTestModel(paths)
	m.historyCursor = 0
	m.historyRenameIn.SetValue("my holiday chat")
	m.renameHistoryFile()
	if _, err := os.Stat(filepath.Join(filepath.Dir(paths[0]), "my holiday chat.json")); err != nil {
		t.Errorf("the renamed file should exist: %v", err)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Error("the old file name should be gone")
	}
	if m.historyRename {
		t.Error("the rename box should be closed after saving")
	}
}

func TestHistoryDelete(t *testing.T) {
	paths := writeHistChats(t, "alpha.json", "bravo.json")
	m := histTestModel(paths)
	m.historyCursor = 0
	m.deleteHistoryFile()
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Error("the deleted chat should be gone")
	}
	if len(m.historyFiles) != 1 {
		t.Errorf("the list should have one chat left, got %v", m.historyFiles)
	}
	if m.historyCursor != 0 {
		t.Errorf("cursor = %d, want 0 after deleting the first", m.historyCursor)
	}
}

func TestHistoryScreenShowsFilterAndKeys(t *testing.T) {
	files := []string{"/x/chat_20260101_120000.json", "/x/my trip.json"}
	m := histTestModel(files)
	m.historyFilter = "trip"
	view := stripANSI(m.View())
	for _, want := range []string{"Filter: trip", "my trip.json", "filter", "rename", "delete"} {
		if !strings.Contains(view, want) {
			t.Errorf("history screen should contain %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "chat_20260101") {
		t.Errorf("the filtered-out chat should not show:\n%s", view)
	}
}
