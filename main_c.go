package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// editInNano edits a *copy* of the file (FIXED: the original used to be
// modified in place, and nano on a PDF/DOCX just showed binary garbage).
func editInNano(path string, index int) tea.Cmd {
	capped := limitsOn() // decided when the edit starts, used when it ends
	// Copy the file in parts, so even a large file uses little memory.
	src, err := os.Open(path)
	if err != nil {
		return func() tea.Msg { return fileErrorMsg{err: err.Error()} }
	}
	defer src.Close()
	tmp, err := os.CreateTemp("", "ollama-tui-*"+filepath.Ext(path))
	if err != nil {
		return func() tea.Msg { return fileErrorMsg{err: err.Error()} }
	}
	tmpPath := tmp.Name()
	_, werr := io.Copy(tmp, src)
	tmp.Close()
	if werr != nil {
		os.Remove(tmpPath)
		return func() tea.Msg { return fileErrorMsg{err: werr.Error()} }
	}

	c := exec.Command("nano", tmpPath)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		defer os.Remove(tmpPath)
		if err != nil {
			return fileErrorMsg{err: err.Error()}
		}
		content, err := readTextFile(tmpPath, capped)
		if err != nil {
			return fileErrorMsg{err: err.Error()}
		}
		return fileEditedMsg{index: index, text: normalizeText(content, capped)}
	})
}
