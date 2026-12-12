package main

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"path/filepath"
	"strings"
)

// renderScrollableList draws at most maxHeight rows of a list and keeps the
// picked row in view: the window of rows moves with the cursor while the
// user moves with j/k or the arrow keys. The "more" lines above and below
// are part of the budget, so the result never has more lines than maxHeight
// (one row is the minimum). This is what makes the lists scroll.
func (m model) renderScrollableList(items []string, cursor int, maxHeight int) string {
	if maxHeight < 1 {
		maxHeight = 1
	}
	if len(items) == 0 {
		return ""
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(items) {
		cursor = len(items) - 1
	}
	// Rows to show, with room for the "more" lines above and below.
	// The window follows the cursor: it puts the picked row at the bottom
	// edge when the cursor moves down past it, and at the top when it
	// moves up past it.
	show := maxHeight
	start := 0
	if cursor >= show {
		start = cursor - show + 1
	}
	// Trim until the rows plus the needed indicator lines fit the budget.
	for start+show > len(items) && show > 1 {
		show--
	}
	for {
		need := show
		if start > 0 {
			need++
		}
		if start+show < len(items) {
			need++
		}
		if need <= maxHeight || show <= 1 {
			break
		}
		show--
		if cursor >= start+show {
			start = cursor - show + 1
		}
	}
	if start < 0 {
		start = 0
	}
	end := start + show
	if end > len(items) {
		end = len(items)
	}
	// The "more" lines are dropped when the budget is too small for them (below 3).
	showAbove := start > 0 && maxHeight >= 3
	showBelow := end < len(items) && maxHeight >= 3
	var s strings.Builder
	if showAbove {
		s.WriteString(fmt.Sprintf("  \u2191 (%d more)\n", start))
	}
	for i := start; i < end; i++ {
		if i == cursor {
			s.WriteString(listCursorStyle.Render("> " + items[i]))
			s.WriteString("\n")
			continue
		}
		s.WriteString(" ")
		s.WriteString(items[i])
		s.WriteString("\n")
	}
	if showBelow {
		s.WriteString(fmt.Sprintf("  \u2193 (%d more)\n", len(items)-end))
	}
	return s.String()
}

// chatHelpText is the shortcut help line under the chat input, in
// [LIST] and [CHAT] mode. keyHelp lays it out; at narrow widths it takes
// more lines, which is why the window handler sizes the message area
// with chatHelpLines below.
func (m model) chatHelpText() string {
	if m.focusMode == "list" {
		pairs := [][2]string{
			{"w/z/s", "scroll"}, {"↑/↓", "select"}, {"C", "copy"}, {"T", "select text"},
			{"R", "again"}, {"E", "edit question"},
			{"/", "find"}, {"n/p", "next/prev match"},
			{"N", "new"}, {"S", "switch"}, {"P", "settings"},
			{"J", "save"}, {"B", "branch"}, {"Ctrl+O", "history"},
		}
		if m.supportsThinking {
			pairs = append(pairs, [2]string{"Ctrl+T", "think"})
		}
		if m.supportsTools {
			pairs = append(pairs, [2]string{"Ctrl+Y", "tools"})
		}
		return aiLabelStyle.Render("[LIST]") + " " + keyHelp(pairs, m.pageInnerWidth())
	}
	prefix := ""
	if len(m.attachments) > 0 {
		prefix = lipgloss.NewStyle().Foreground(colorYellow).Bold(true).Render(fmt.Sprintf("[%d Attached]", len(m.attachments))) + " "
	}
	pairs := [][2]string{
		{"Ctrl+F", "attach file"}, {"Alt+Enter", "new line"}, {"Alt+C", "copy last"},
		{"Ctrl+U", "snippets"}, {"PgUp/PgDn", "scroll"}, {"Tab", "for list"},
	}
	if len(m.attachments) > 0 {
		pairs = append(pairs, [2]string{"Ctrl+L", "manage"})
	}
	if m.supportsThinking {
		pairs = append(pairs, [2]string{"Ctrl+T", "think"}, [2]string{"Alt+T", "view thoughts"})
	}
	if m.supportsTools {
		pairs = append(pairs, [2]string{"Ctrl+Y", "for tooling mode"})
	}
	return prefix + aiLabelStyle.Render("[CHAT]") + " " + keyHelp(pairs, m.pageInnerWidth())
}

// chatHelpLines is how many lines chatHelpText takes now. The window
// handler subtracts it so the message area does not push the input or
// the help off the bottom of the screen. A status or thinking line
// takes one line.
func (m model) chatHelpLines() int {
	if m.statusMsg != "" || m.isThinking {
		return 1
	}
	return strings.Count(m.chatHelpText(), "\n") + 1
}

// trimTrailing removes the blanks at the end of every line, so a mouse
// selection does not copy empty space. The viewport pads its lines to its
// width, and the text was padded when it was wrapped.
func trimTrailing(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

// plainWrap wraps text to width with no colours and no markdown. The
// result still holds trailing blanks, but the text view trims them when
// it draws (see the stateSelectText branch of View).
func plainWrap(text string, width int) string {
	if width < 10 {
		width = 10
	}
	return lipgloss.NewStyle().Width(width).Render(text)
}

// selectTitle is the first line of the text view: who wrote the message
// and that a mouse selection copies plain text. It wraps at the window
// width, like the rest of the view.
func (m model) selectTitle() string {
	who := "Message"
	if i := m.selectMsgIndex; i >= 0 && i < len(m.messages) {
		switch m.messages[i].Role {
		case "You":
			who = "Your message"
		case "AI":
			who = "AI answer"
		case "Tool":
			who = "Tool result"
		}
	}
	title := aiLabelStyle.Render(who) + " " + grayText("(plain text - select it with your mouse)")
	if m.width > 0 {
		title = lipgloss.NewStyle().Width(m.width).Render(title)
	}
	return title
}

// selectHelpText is the help line of the text view. It lives in one place
// because sizeSelectView needs its line count (it wraps on narrow windows).
func (m model) selectHelpText() string {
	return keyHelp([][2]string{
		{"↑/↓", "line"}, {"PgUp/PgDn", "page"}, {"Home/End", "start/end"}, {"Esc/Enter", "back"},
	}, m.width)
}

// sizeSelectView sizes the plain-text view to the whole window and wraps the
// text again at the new width. It runs when the view opens and on a resize.
// The height leaves room for the title, one blank line and the help text,
// however many lines those take now.
func (m *model) sizeSelectView() {
	w := m.width
	if w < 1 {
		w = m.selectVP.Width
	}
	if w < 1 {
		w = 80 // before the first window-size message: a sensible default
	}
	m.selectVP.Width = w
	chrome := 1 // the blank line under the title
	chrome += strings.Count(m.selectTitle(), "\n") + 1
	chrome += strings.Count(m.selectHelpText(), "\n") + 1
	m.selectVP.Height = m.height - chrome
	if m.selectVP.Height < 1 {
		m.selectVP.Height = 1
	}
	m.selectVP.SetContent(plainWrap(m.selectText, m.selectVP.Width))
}

// openSelectText shows one message alone in plain text, so the terminal's own
// selection can copy just a part of it.
func (m *model) openSelectText(i int) {
	if i < 0 || i >= len(m.messages) {
		return
	}
	msg := m.messages[i]
	text := msg.Content
	if msg.Role == "Tool" {
		text = msg.ToolName + " → " + msg.Content
	}
	if msg.Thinking != "" && m.showThinking {
		text = "[Thinking]\n" + msg.Thinking + "\n\n" + text
	}
	m.selectMsgIndex = i
	m.selectText = text
	m.sizeSelectView()
	m.selectVP.GotoTop()
	m.state = stateSelectText
}

func (m model) View() string {
	if m.console {
		return m.consoleView()
	}
	if m.err != nil {
		return fmt.Sprintf("Error: %v\n", m.err)
	}

	if m.state == stateError {
		errBox := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorRed).Padding(1, 2).
			Render(lipgloss.NewStyle().Foreground(colorRed).Bold(true).Render("ERROR: ") + m.errText)
		return lipgloss.NewStyle().Margin(2, 4).Render(errBox)
	}

	if m.state == stateLoading {
		return "\n  Connecting to Ollama and fetching models...\n"
	}
	if m.state == stateExiting {
		return "\n  Do you want to stop the Ollama server? (y/n)\n"
	}

	if m.state == stateResume {
		rows := []string{aiLabelStyle.Render("Continue the last chat?"), ""}
		if s := m.resume; s != nil {
			rows = append(rows,
				fmt.Sprintf("Model: %s", s.Model),
				fmt.Sprintf("Saved: %s", s.when()),
				fmt.Sprintf("%d messages", len(s.Messages)),
				"",
				grayText("The app saves your chat after every reply."),
			)
		}
		rows = append(rows, "", keyHelp([][2]string{
			{"y", "continue it"}, {"n/Esc", "start a new chat"},
		}, m.pageInnerWidth()))
		return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
	}

	if m.state == stateHostInput {
		box := renderBoxTextBox(m)
		content := lipgloss.JoinVertical(lipgloss.Left, aiLabelStyle.Render("Host URL (e.g. http://192.168.1.100:11434)"), "", box, "", keyHelp([][2]string{
			{"Enter", "save & connect"}, {"Esc", "cancel"},
		}, m.pageInnerWidth()))
		return m.clampToWindow(m.pageStyle().Render(content))
	}

	if m.state == stateFileAttach {
		title := "Attach File (Ctrl+F)"
		if m.swapIndex != -1 {
			title = "Replace Attachment (Shift+S)"
		}
		box := renderBoxTextBox(m)
		content := lipgloss.JoinVertical(lipgloss.Left, aiLabelStyle.Render(title), "", grayText("Drag & drop a file or type a path."), box, "", keyHelp([][2]string{
			{"Enter", "attach"}, {"Esc", "cancel"},
		}, m.pageInnerWidth()))
		return m.clampToWindow(m.pageStyle().Render(content))
	}

	if m.state == stateAttachmentList {
		var items []string
		for _, a := range m.attachments {
			icon := "📎"
			if a.IsImage {
				icon = "🖼️"
			}
			items = append(items, fmt.Sprintf("%s %s (%d chars)", icon, a.Name, len(a.Text)))
		}
		title := "Manage Attachments (Ctrl+L)\n\n"
		if len(m.attachments) == 0 {
			title += "No files attached.\n"
			title += "\n" + keyHelp([][2]string{{"Esc", "back"}}, m.pageInnerWidth())
		} else {
			title += m.renderScrollableList(items, m.attachCursor, m.pageInnerHeight()-8)
			title += "\n" + keyHelp([][2]string{
				{"↑/↓", "select"}, {"Shift+X", "delete"}, {"Shift+S", "replace"},
				{"Shift+N", "edit in nano"}, {"Shift+V", "view image"}, {"Esc/Ctrl+S", "save & back"},
			}, m.pageInnerWidth())
		}
		if sl := m.statusLine(); sl != "" {
			title += "\n\n" + sl
		}
		return m.clampToWindow(m.pageStyle().Render(title))
	}

	if m.state == stateSettings {
		label := func(i int, name string) string {
			if m.settingFocus == i {
				return aiLabelStyle.Render(name)
			}
			return lipgloss.NewStyle().Foreground(colorGray).Render(name)
		}

		rows := []string{
			aiLabelStyle.Render("Settings"),
			"",
			label(0, "System prompt"),
			renderBoxTextBox(m),
			"",
		}
		// On a short window, drop the blank lines after the box and
		// before the note, so the whole screen still fits and the
		// clamp does not cut the box or a field in the middle.
		compact := m.height > 0 && m.height < 32
		if compact {
			rows = rows[:4]
		}
		names := [4]string{"Temperature (0-2)", "Top P (0-1)", "Top K (1+)", "Context tokens (512+)"}
		for i, name := range names {
			if m.pageInnerWidth() < 36 {
				// Too narrow for label beside field: stack them.
				rows = append(rows, label(i+1, name), m.settingInputs[i].View())
			} else {
				rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, label(i+1, fmt.Sprintf("%-24s", name)), m.settingInputs[i].View()))
			}
		}

		note := "Leave a field blank to use the model's default."
		if m.modelMaxCtx > 0 {
			note += fmt.Sprintf(" This model supports up to %d context tokens.", m.modelMaxCtx)
		}
		if compact {
			rows = append(rows, grayText(note), keyHelp([][2]string{
				{"Tab/Shift+Tab", "switch field"}, {"Enter", "next (saves on last)"}, {"Ctrl+S", "save"},
				{"Ctrl+G", "console"}, {"Esc", "cancel"},
			}, m.pageInnerWidth()))
		} else {
			rows = append(rows, "", grayText(note), "", keyHelp([][2]string{
				{"Tab/Shift+Tab", "switch field"}, {"Enter", "next (saves on last)"}, {"Ctrl+S", "save"},
				{"Ctrl+G", "console"}, {"Esc", "cancel"},
			}, m.pageInnerWidth()))
		}
		if sl := m.statusLine(); sl != "" {
			rows = append(rows, "", sl)
		}
		return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
	}

	if m.state == stateHistory {
		var items []string
		if m.historyFind || len(m.historyHits) > 0 {
			for _, h := range m.historyHits {
				items = append(items, fmt.Sprintf("%s  (%d)  %s", filepath.Base(h.Path), h.Count, h.Snippet))
			}
		} else {
			for _, f := range m.visibleHistory() {
				items = append(items, filepath.Base(f))
			}
		}
		var b strings.Builder
		b.WriteString(aiLabelStyle.Render("Chat history") + "\n\n")
		if m.historyFind {
			b.WriteString("Find in chats: " + m.historyFindIn.View() + "\n\n")
		}
		if m.historyTyping {
			b.WriteString("Filter: " + m.historyFilterIn.View() + "\n\n")
		} else if m.historyFilter != "" {
			b.WriteString(grayText("Filter: "+m.historyFilter) + "\n\n")
		}
		if m.historyConfirm && len(items) > 0 {
			c := m.historyCursor
			if c < 0 || c >= len(items) {
				c = 0
			}
			b.WriteString(lipgloss.NewStyle().Foreground(colorRed).Render(fmt.Sprintf("Delete %s?", items[c])) + " " + keyHelp([][2]string{{"y", "delete"}, {"n/Esc", "cancel"}}, m.pageInnerWidth()) + "\n\n")
		}
		if m.historyRename {
			b.WriteString("Rename to: " + m.historyRenameIn.View() + ".json  " + keyHelp([][2]string{{"Enter", "save"}, {"Esc", "cancel"}}, m.pageInnerWidth()) + "\n\n")
		}
		if len(items) == 0 {
			switch {
			case m.historyFind && m.historyFindIn.Value() != "":
				b.WriteString("(no saved chat holds that text)\n")
			case len(m.historyFiles) == 0:
				b.WriteString("No saved histories found.\n")
			default:
				b.WriteString("(no chat matches the filter)\n")
			}
		} else {
			b.WriteString(m.renderScrollableList(items, m.historyCursor, m.pageInnerHeight()-9))
		}
		b.WriteString("\n" + keyHelp([][2]string{
			{"↑/↓", "select"}, {"/", "filter names"}, {"s", "search text"}, {"r", "rename"}, {"Del", "delete"},
			{"u", "undo delete"},
			{"Enter", "load"}, {"Esc", "cancel"},
		}, m.pageInnerWidth()))
		if sl := m.statusLine(); sl != "" {
			b.WriteString("\n" + sl)
		}
		return m.clampToWindow(m.pageStyle().Render(b.String()))
	}

	if m.state == stateAPIKeys {
		return m.keysScreen()
	}
	if m.state == stateModelPull {
		return m.pullScreen()
	}
	if m.state == stateExplorer {
		return m.explorerScreen()
	}
	if m.state == stateSnippets {
		return m.snippetScreen()
	}
	if m.state == stateApproveWrite {
		return m.approveScreen()
	}
	if m.state == stateSelectModel {
		title := aiLabelStyle.Render("Select a model") + " " + grayText("• "+backendLabel(m.backend))
		if m.isCloud() {
			title += grayText(fmt.Sprintf(" • %d models", len(m.models)))
		}
		title += "\n\n"
		if m.deleteTarget != "" {
			title += lipgloss.NewStyle().Foreground(colorRed).Render(fmt.Sprintf("Delete %s from disk?", m.deleteTarget)) + " " + keyHelp([][2]string{{"y", "delete"}, {"n/Esc", "cancel"}}, m.pageInnerWidth()) + "\n\n"
		}
		if m.filterMode {
			title += "Filter: " + m.filterInput.View() + "\n\n"
		} else if m.filter != "" {
			title += grayText("Filter: "+m.filter) + "\n\n"
		}
		vis := m.visibleModels()
		switch {
		case len(vis) > 0:
			names := make([]string, len(vis))
			pos := 0
			for k, idx := range vis {
				names[k] = m.models[idx]
				if idx == m.cursor {
					pos = k
				}
			}
			title += m.renderScrollableList(names, pos, m.pageInnerHeight()-10)
		case len(m.models) > 0:
			title += "(no model matches the filter)\n"
		case m.listError != "":
			title += lipgloss.NewStyle().Foreground(colorRed).Render("✗ "+m.listError) + "\n"
			if m.isCloud() {
				title += "Check your connection or key (Ctrl+K), then press Ctrl+R to try again.\n"
			} else {
				title += "Press Ctrl+R to try again (it starts Ollama if needed), or Ctrl+H to use another host.\n"
				title += grayText("If Ollama is not running, start it in another terminal: ollama serve") + "\n"
			}
		case m.isCloud():
			title += "(no models found)\n"
		default:
			title += "(no models installed)\n"
		}
		if sl := m.statusLine(); sl != "" {
			title += "\n" + sl
		}
		helpPairs := [][2]string{
			{"Ctrl+B", "backend"}, {"Ctrl+R", "reload"}, {"/", "filter"},
			{":", "console"}, {"Enter", "chat"},
		}
		if m.isCloud() {
			helpPairs = append(helpPairs, [2]string{"Ctrl+K", "API keys"})
		} else {
			helpPairs = append(helpPairs,
				[2]string{"Ctrl+H", "host"}, [2]string{"Ctrl+P", "pull"},
				[2]string{"Ctrl+E", "library"}, [2]string{"Del", "delete"})
		}
		title += "\n" + keyHelp(helpPairs, m.pageInnerWidth())
		return m.clampToWindow(m.pageStyle().Render(title))
	}

	if m.state == stateSelectText {
		// The message alone, in plain text: no markdown, no colours and no
		// frame. A mouse selection then copies only the text, not a border.
		// The whole screen goes through trimTrailing once, so no drawn line
		// (title, text or help) carries trailing blanks into a selection.
		rows := []string{
			m.selectTitle(),
			"",
			m.selectVP.View(),
			m.selectHelpText(),
		}
		return trimTrailing(strings.Join(rows, "\n"))
	}

	// --- CHAT STATE UI ---
	modelName := m.models[m.cursor]
	header := m.headerView(modelName)

	vpView := m.viewport.View()
	taView := textareaStyle.Render(m.textarea.View())

	var statusText string
	if m.searchMode {
		statusText = lipgloss.NewStyle().Foreground(colorYellow).Bold(true).Render("[FIND]") + " " + m.searchInput.View() + grayText("  Enter keep • Esc clear")
	} else if m.missedNew && !m.autoScroll {
		statusText = lipgloss.NewStyle().Foreground(colorYellow).Bold(true).Render("↓ New messages") + grayText("  PgDn to follow")
	} else if m.statusMsg != "" {
		if m.statusIsError {
			statusText = lipgloss.NewStyle().Foreground(colorRed).Render(m.statusMsg)
		} else {
			statusText = lipgloss.NewStyle().Foreground(colorGreen).Render(m.statusMsg)
		}
	} else if m.isThinking {
		statusText = lipgloss.NewStyle().Foreground(colorRed).Render(m.generatingStatus())
	} else {
		statusText = m.chatHelpText()
	}
	status := statusStyle.Width(m.width - 2).Render(statusText)

	return lipgloss.JoinVertical(lipgloss.Left, header, vpView, taView, status)
}
