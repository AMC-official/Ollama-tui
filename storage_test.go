package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestToggleStats(t *testing.T) {
	var m model
	if cmd := m.toggleStats(); !m.showStats || m.statsGen != 1 || cmd == nil {
		t.Errorf("switching on should start a reading: %+v", m.statsGen)
	}
	m.haveStats = true
	if cmd := m.toggleStats(); m.showStats || m.statsGen != 2 || m.haveStats || cmd != nil {
		t.Error("switching off should stop everything and forget the numbers")
	}
}

func TestSanitizeFileName(t *testing.T) {
	tests := map[string]string{
		"My Test!":         "My_Test_",
		"../../etc/passwd": "_.._etc_passwd",
		"run-1_final.json": "run-1_final.json",
		"":                 "",
		"   ":              "",
	}
	for in, want := range tests {
		if got := sanitizeFileName(in); got != want {
			t.Errorf("sanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := sanitizeFileName(strings.Repeat("a", 100)); len(got) != 60 {
		t.Errorf("long names are cut to 60 characters, got %d", len(got))
	}
}

func TestRecentFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.json", "b.json", "c.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := recentFiles(dir, 2); !reflect.DeepEqual(got, []string{"c.json", "b.json"}) {
		t.Errorf("got %v", got)
	}
	if got := recentFiles(filepath.Join(dir, "missing"), 5); len(got) != 0 {
		t.Errorf("a missing folder has no files, got %v", got)
	}
}

func TestDataFoldersAndMigration(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("the home folder is not taken from $HOME on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)

	if filepath.Base(historyDir()) != "chats" || filepath.Base(consoleLogDir()) != "console" || filepath.Dir(historyDir()) != dataDir() {
		t.Errorf("unexpected folders: %s, %s, %s", dataDir(), historyDir(), consoleLogDir())
	}

	// A chat saved by an older version lies straight in the data folder.
	if err := os.MkdirAll(dataDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dataDir(), "chat_20260101_000000.json")
	if err := os.WriteFile(old, []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	migrateLegacyChats()
	if _, err := os.Stat(old); err == nil {
		t.Error("the old file should have been moved")
	}
	if _, err := os.Stat(filepath.Join(historyDir(), "chat_20260101_000000.json")); err != nil {
		t.Errorf("the chat should be in the chats folder: %v", err)
	}
}
