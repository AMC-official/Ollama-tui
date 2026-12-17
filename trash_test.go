package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// trashTestModel gives the test its own home folder, so the chats folder and
// the trash folder are empty and safe to touch.
func trashTestModel(t *testing.T) model {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the home folder is not taken from $HOME on Windows")
	}
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(historyDir(), 0o755); err != nil {
		t.Fatalf("chats folder: %v", err)
	}
	return model{}
}

func writeTrashChat(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(historyDir(), name)
	if err := os.WriteFile(path, []byte(`[{"role":"You","content":"hi"}]`), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// Deleting a saved chat puts it in the trash, and u in the history browser
// brings it back with its name.
func TestDeletedChatCanComeBack(t *testing.T) {
	m := trashTestModel(t)
	path := writeTrashChat(t, "alpha.json")
	m.historyFiles = loadHistoryFileList()
	m.historyCursor = 0

	m.deleteHistoryFile()

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the chat should have left the chats folder")
	}
	if got := trashItems(); len(got) != 1 {
		t.Fatalf("trash holds %v, want one file", got)
	}

	m.restoreNewestHistory()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the chat did not come back: %v", err)
	}
	if len(m.historyFiles) != 1 {
		t.Errorf("history list = %v, want the chat back", m.historyFiles)
	}
	if got := trashItems(); len(got) != 0 {
		t.Errorf("trash still holds %v", got)
	}
	if m.statusIsError {
		t.Errorf("status = %q", m.statusMsg)
	}
}

// A restored chat never overwrites a chat that took its name in the meantime.
func TestRestoreKeepsTheNewerChat(t *testing.T) {
	m := trashTestModel(t)
	writeTrashChat(t, "alpha.json")
	m.historyFiles = loadHistoryFileList()
	m.deleteHistoryFile()

	writeTrashChat(t, "alpha.json") // a new chat with the same name
	m.restoreNewestHistory()

	files := loadHistoryFileList()
	if len(files) != 2 {
		t.Fatalf("chats = %v, want the new chat and the restored copy", files)
	}
	restored := files[0]
	if filepath.Base(files[0]) == "alpha.json" {
		restored = files[1]
	}
	if !strings.Contains(filepath.Base(restored), "restored") {
		t.Errorf("restored name = %s, want a clear name", filepath.Base(restored))
	}
}

// u in the history browser says so when nothing was deleted.
func TestUndoWithAnEmptyTrash(t *testing.T) {
	m := trashTestModel(t)
	m.restoreNewestHistory()
	if !m.statusIsError || !strings.Contains(m.statusMsg, "trash is empty") {
		t.Errorf("status = %q (error %v)", m.statusMsg, m.statusIsError)
	}
}

// Deleting a snippet keeps its text, and u puts it back.
func TestDeletedSnippetComesBack(t *testing.T) {
	m := trashTestModel(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m.config.Snippets = []string{"explain this code", "write a test"}
	m.snippetCursor = 0

	m.deleteSnippet()
	if len(m.config.Snippets) != 1 || m.config.Snippets[0] != "write a test" {
		t.Fatalf("snippets = %v", m.config.Snippets)
	}

	m.restoreSnippet()
	if len(m.config.Snippets) != 2 || m.config.Snippets[1] != "explain this code" {
		t.Errorf("snippets = %v, want the deleted one back", m.config.Snippets)
	}
	if m.lastSnippet != "" {
		t.Error("the undo should be used up")
	}
}

// :trash lists what is there, and :trash empty clears the folder.
func TestConsoleTrashCommands(t *testing.T) {
	m := trashTestModel(t)
	writeTrashChat(t, "alpha.json")
	m.historyFiles = loadHistoryFileList()
	m.deleteHistoryFile()

	m.runConsole("trash")
	shown := strings.Join(m.consoleLines, "\n")
	if !strings.Contains(shown, "alpha.json") {
		t.Errorf(":trash shows %q, want the deleted chat", shown)
	}

	m.runConsole("trash empty")
	shown = strings.Join(m.consoleLines, "\n")
	if !strings.Contains(shown, "gone for good") {
		t.Errorf(":trash empty says %q", shown)
	}
	if len(trashItems()) != 0 {
		t.Errorf("trash still holds %v", trashItems())
	}
}
