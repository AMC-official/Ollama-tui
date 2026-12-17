package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// --- Saved prompt snippets (Ctrl+U in chat) ---
//
// A snippet is a prompt the user writes once and reuses. The list lives in
// config.json (Config.Snippets). Enter copies the marked snippet into the
// input box; it is never sent automatically. n adds one, Del/d deletes one
// after a y/n question, Esc goes back.

// openSnippets shows the snippet list, with the first one marked.
func (m *model) openSnippets() {
	m.state = stateSnippets
	m.snippetCursor = 0
	m.snippetTyping = false
	m.snippetConfirm = false
	m.snippetIn.Blur()
	m.clampSnippetCursor()
}

// clampSnippetCursor keeps the mark on a snippet.
func (m *model) clampSnippetCursor() {
	if len(m.config.Snippets) == 0 {
		m.snippetCursor = 0
		return
	}
	if m.snippetCursor < 0 {
		m.snippetCursor = 0
	}
	if m.snippetCursor >= len(m.config.Snippets) {
		m.snippetCursor = len(m.config.Snippets) - 1
	}
}

// insertSnippet puts the marked snippet into the chat input box and goes back
// to the chat. Nothing is sent. It reports false when there is no snippet.
func (m *model) insertSnippet() bool {
	if m.snippetCursor < 0 || m.snippetCursor >= len(m.config.Snippets) {
		return false
	}
	text := m.config.Snippets[m.snippetCursor]
	m.state = stateChat
	m.focusMode = "textarea"
	// Keep what the user already typed and put the snippet after it.
	if cur := strings.TrimRight(m.textarea.Value(), " \t"); cur != "" {
		text = cur + "\n" + text
	}
	m.textarea.SetValue(text)
	m.textarea.CursorEnd()
	m.textarea.Focus()
	return true
}

// addSnippet saves the text in the snippet box as a new snippet.
func (m *model) addSnippet() tea.Cmd {
	text := strings.TrimSpace(m.snippetIn.Value())
	m.snippetTyping = false
	m.snippetIn.Blur()
	if text == "" {
		m.statusMsg = "That snippet is empty."
		m.statusIsError = true
		return clearStatusCmd(5 * time.Second)
	}
	for _, s := range m.config.Snippets {
		if s == text {
			m.statusMsg = "That snippet is already saved."
			m.statusIsError = true
			return clearStatusCmd(5 * time.Second)
		}
	}
	m.config.Snippets = append(m.config.Snippets, text)
	saveConfig(m.config)
	m.snippetIn.SetValue("")
	m.snippetCursor = len(m.config.Snippets) - 1
	m.statusMsg = "Snippet saved."
	m.statusIsError = false
	return clearStatusCmd(5 * time.Second)
}

// deleteSnippet deletes the marked snippet after the y/n question. The text
// is kept, so u can put it back.
func (m *model) deleteSnippet() tea.Cmd {
	m.snippetConfirm = false
	if m.snippetCursor < 0 || m.snippetCursor >= len(m.config.Snippets) {
		return nil
	}
	m.lastSnippet = m.config.Snippets[m.snippetCursor]
	m.config.Snippets = append(m.config.Snippets[:m.snippetCursor], m.config.Snippets[m.snippetCursor+1:]...)
	saveConfig(m.config)
	m.clampSnippetCursor()
	m.statusMsg = "Snippet deleted (press u to undo)."
	m.statusIsError = false
	return clearStatusCmd(5 * time.Second)
}

// restoreSnippet puts back the snippet deleted last in this run.
func (m *model) restoreSnippet() tea.Cmd {
	if m.lastSnippet == "" {
		m.statusMsg = "Nothing to undo."
		m.statusIsError = true
		return clearStatusCmd(5 * time.Second)
	}
	for _, s := range m.config.Snippets {
		if s == m.lastSnippet {
			m.lastSnippet = ""
			m.statusMsg = "That snippet is in the list again."
			m.statusIsError = true
			return clearStatusCmd(5 * time.Second)
		}
	}
	m.config.Snippets = append(m.config.Snippets, m.lastSnippet)
	saveConfig(m.config)
	m.snippetCursor = len(m.config.Snippets) - 1
	m.lastSnippet = ""
	m.statusMsg = "Snippet restored."
	m.statusIsError = false
	return clearStatusCmd(5 * time.Second)
}

// snippetScreen draws the snippet list inside the page frame.
func (m model) snippetScreen() string {
	var b strings.Builder
	b.WriteString(aiLabelStyle.Render("Saved snippets") + grayText(fmt.Sprintf("  • %d saved", len(m.config.Snippets))) + "\n\n")
	if m.snippetConfirm && len(m.config.Snippets) > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(colorRed).Render("Delete this snippet?") + " " + keyHelp([][2]string{{"y", "delete"}, {"n/Esc", "cancel"}}, m.pageInnerWidth()) + "\n\n")
	}
	if m.snippetTyping {
		b.WriteString("New snippet: " + m.snippetIn.View() + "\n\n")
		b.WriteString(keyHelp([][2]string{{"Enter", "save"}, {"Esc", "cancel"}}, m.pageInnerWidth()) + "\n\n")
	}
	if len(m.config.Snippets) == 0 {
		b.WriteString("No snippets saved yet. Press n to save one.\n")
	} else {
		items := make([]string, len(m.config.Snippets))
		for i, s := range m.config.Snippets {
			items[i] = shorten(s, 90)
		}
		b.WriteString(m.renderScrollableList(items, m.snippetCursor, m.pageInnerHeight()-9))
	}
	b.WriteString("\n" + keyHelp([][2]string{
		{"↑/↓", "select"}, {"Enter", "insert"}, {"n", "new"},
		{"Del", "delete"}, {"u", "undo"}, {"Esc", "back"},
	}, m.pageInnerWidth()))
	if sl := m.statusLine(); sl != "" {
		b.WriteString("\n" + sl)
	}
	return m.clampToWindow(m.pageStyle().Render(b.String()))
}

// updateSnippetsKey handles the keys of the snippet screen.
func (m model) updateSnippetsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.snippetTyping {
		switch msg.String() {
		case "esc":
			m.snippetTyping = false
			m.snippetIn.Blur()
		case "enter":
			return m, m.addSnippet()
		default:
			var cmd tea.Cmd
			m.snippetIn, cmd = m.snippetIn.Update(msg)
			return m, cmd
		}
		return m, nil
	}
	if m.snippetConfirm {
		switch msg.String() {
		case "y", "Y":
			return m, m.deleteSnippet()
		case "n", "N", "esc":
			m.snippetConfirm = false
		}
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.state = stateChat
		m.focusMode = "textarea"
		m.textarea.Focus()
	case "up", "k":
		if m.snippetCursor > 0 {
			m.snippetCursor--
		}
	case "down", "j":
		if m.snippetCursor < len(m.config.Snippets)-1 {
			m.snippetCursor++
		}
	case "n":
		m.snippetTyping = true
		m.snippetIn.SetValue("")
		m.snippetIn.Focus()
	case "delete", "d":
		if len(m.config.Snippets) > 0 {
			m.snippetConfirm = true
		}
	case "u":
		return m, m.restoreSnippet()
	case "enter":
		if m.insertSnippet() {
			m.updateViewport()
		}
	}
	return m, nil
}
