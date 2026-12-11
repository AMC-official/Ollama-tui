package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// visibleHistory is the saved chats the filter shows, in list order.
func (m model) visibleHistory() []string {
	if m.historyFilter == "" {
		return m.historyFiles
	}
	term := strings.ToLower(strings.TrimSpace(m.historyFilter))
	var out []string
	for _, f := range m.historyFiles {
		if strings.Contains(strings.ToLower(filepath.Base(f)), term) {
			out = append(out, f)
		}
	}
	return out
}

func (m *model) moveHistoryCursor(d int) {
	n := len(m.visibleHistory())
	if n == 0 {
		m.historyCursor = 0
		return
	}
	m.historyCursor += d
	if m.historyCursor < 0 {
		m.historyCursor = 0
	}
	if m.historyCursor >= n {
		m.historyCursor = n - 1
	}
}

// deleteHistoryFile deletes the marked saved chat and reloads the list.
func (m *model) deleteHistoryFile() tea.Cmd {
	m.historyConfirm = false
	vis := m.visibleHistory()
	if len(vis) == 0 || m.historyCursor < 0 || m.historyCursor >= len(vis) {
		return nil
	}
	path := vis[m.historyCursor]
	name := filepath.Base(path)
	if err := os.Remove(path); err != nil {
		m.statusMsg = "Delete failed: " + err.Error()
		m.statusIsError = true
		return clearStatusCmd(5 * time.Second)
	}
	m.historyFiles = loadHistoryFileList()
	m.clampHistoryCursor()
	m.statusMsg = "Deleted " + name
	m.statusIsError = false
	return clearStatusCmd(5 * time.Second)
}

// historyNameOK reports whether a chat name is safe to use in the chats
// folder: not empty, not "." or "..", and no path separators.
func historyNameOK(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}

// renameHistoryFile gives the marked saved chat the name in the rename box.
// The name is kept inside the chats folder and needs .json at the end.
func (m *model) renameHistoryFile() tea.Cmd {
	m.historyRename = false
	m.historyRenameIn.Blur()
	vis := m.visibleHistory()
	if len(vis) == 0 || m.historyCursor < 0 || m.historyCursor >= len(vis) {
		return nil
	}
	name := strings.TrimSpace(m.historyRenameIn.Value())
	name = strings.TrimSuffix(name, ".json")
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "\x00", "_")
	if !historyNameOK(name) {
		m.statusMsg = "That name is empty."
		m.statusIsError = true
		return clearStatusCmd(5 * time.Second)
	}
	oldPath := vis[m.historyCursor]
	newPath := filepath.Join(historyDir(), name+".json")
	if newPath != oldPath {
		if _, err := os.Stat(newPath); err == nil {
			m.statusMsg = "A chat with that name already exists."
			m.statusIsError = true
			return clearStatusCmd(5 * time.Second)
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			m.statusMsg = "Rename failed: " + err.Error()
			m.statusIsError = true
			return clearStatusCmd(5 * time.Second)
		}
	}
	m.historyFiles = loadHistoryFileList()
	m.markHistoryFile(newPath)
	m.statusMsg = "Renamed to " + name + ".json"
	m.statusIsError = false
	return clearStatusCmd(5 * time.Second)
}

func (m *model) clampHistoryCursor() {
	if n := len(m.visibleHistory()); n == 0 {
		m.historyCursor = 0
	} else if m.historyCursor >= n {
		m.historyCursor = n - 1
	}
}

func (m *model) markHistoryFile(path string) {
	for i, f := range m.visibleHistory() {
		if f == path {
			m.historyCursor = i
			return
		}
	}
	m.historyCursor = 0
}

// loadHistoryFileList reads the saved chats, newest name first. This is the
// one place that builds the list; loadHistoryFiles only wraps it as a Cmd.
func loadHistoryFileList() []string {
	files, _ := filepath.Glob(filepath.Join(historyDir(), "*.json"))
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	return files
}
