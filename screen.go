package main

import (
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"os/exec"
	"strings"
	"time"
)

func clearStatusCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return clearStatusMsg{} })
}

func (m *model) setBusyStatus() tea.Cmd {
	m.statusMsg = "Wait for the AI to finish (or press Alt+S to stop it)."
	m.statusIsError = true
	return clearStatusCmd(4 * time.Second)
}

// statusLine renders the current status message (used by the non-chat screens).
func (m model) statusLine() string {
	if m.statusMsg == "" {
		return ""
	}
	color := colorGreen
	if m.statusIsError {
		color = colorRed
	}
	return lipgloss.NewStyle().Foreground(color).Render(m.statusMsg)
}

// ollamaStartedMsg is the result of startOllama.
type ollamaStartedMsg struct {
	cmd     *exec.Cmd // the server we started (nil if one was already running)
	missing bool      // ollama is not installed
}

// startOllama makes sure a local Ollama server is answering, starting one if
// it is not (only for the default local address).
func startOllama(host string) tea.Cmd {
	return func() tea.Msg {
		if host != defaultHost || ollamaReachable(host) {
			return ollamaStartedMsg{}
		}
		path, err := exec.LookPath("ollama")
		if err != nil {
			return ollamaStartedMsg{missing: true}
		}
		cmd := exec.Command(path, "serve")
		if err := cmd.Start(); err != nil {
			return ollamaStartedMsg{}
		}
		for i := 0; i < 20 && !ollamaReachable(host); i++ {
			time.Sleep(250 * time.Millisecond)
		}
		return ollamaStartedMsg{cmd: cmd}
	}
}

// pageStyle frames the full-screen views. It has a width, so long lines
// wrap at the window edge instead of running off-screen, and a simple
// border around the whole screen. On a short window the top and bottom
// margins go, so the frame can still fit on the screen.
func (m model) pageStyle() lipgloss.Style {
	marginTop := 1
	if m.height > 0 && m.height < 12 {
		marginTop = 0
	}
	s := lipgloss.NewStyle().Margin(marginTop, 2, marginTop, 2).
		Border(lipgloss.RoundedBorder()).BorderForeground(colorGray).
		Padding(0, 1)
	if m.width > 8 {
		s = s.Width(m.pageInnerWidth())
	}
	return s
}

// pageInnerWidth is the width left for text inside the pageStyle border:
// terminal width minus 4 for the side margins, 2 for the border itself
// and 2 for the padding inside it. It never goes below a usable minimum,
// but it also never makes the frame wider than the window.
func (m model) pageInnerWidth() int {
	inner := m.width - 8
	if inner < 12 {
		inner = 12
	}
	if m.width > 0 && inner > m.width-8 {
		inner = m.width - 8
		if inner < 1 {
			inner = 1
		}
	}
	return inner
}

// pageInnerHeight is the number of text lines that fit inside the pageStyle
// border on this window: the window height minus the frame's own lines
// (top and bottom border, plus the margins when they are on).
// gotoTopText puts a text box back at its first lines after a resize.
// The textarea inside a text box scrolls its own small viewport. When
// the width changes, the text re-wraps to fewer or more lines, but a
// scroll offset from the old width can stay set. The box then starts
// mid-text: the first lines are gone and a wrapped line can lose its
// prompt bar. Moving the cursor home makes the box scroll back to the
// cursor line. It runs only on the box that has the keyboard, so a
// box the user is not typing in keeps the text it had.
func gotoTopText(t *textarea.Model) {
	if t.Focused() {
		t.CursorStart()
	}
}

// renderBoxTextBox draws the focused text box of the settings, host and
// attach screens inside its border. The box style width must stay at
// least 6 columns wider than the textarea width: a narrower style
// makes Lipgloss re-wrap the textarea's own lines, and a wrapped line
// then loses its prompt bar. The width is derived from the textarea's
// own reported width, so the two can never drift apart again. The box
// follows the screen that is open.
func renderBoxTextBox(m model) string {
	var ta *textarea.Model
	switch m.state {
	case stateHostInput:
		ta = &m.hostInput
	case stateFileAttach:
		ta = &m.fileInput
	default:
		ta = &m.promptInput
	}
	// On a short window the settings screen would run past the bottom
	// and the clamp would cut the box in the middle. Show fewer box
	// lines there; the text still scrolls inside the box. Height 4 is
	// the usual box. The host and attach screens are short enough to
	// keep 4 at any height worth using. The height is set here, at
	// render time, because the same textarea is shared across window
	// sizes and SetHeight must follow the size the user actually has.
	h := 4
	if m.state == stateSettings && m.height > 0 && m.height < 32 {
		h = 1
	}
	if ta.Height() != h {
		ta.SetHeight(h)
	}
	return textareaStyle.Width(ta.Width() + 6).Render(ta.View())
}

func (m model) pageInnerHeight() int {
	used := 2 // top and bottom border
	if m.height == 0 || m.height >= 12 {
		used += 2 // top and bottom margin
	}
	inner := m.height - used
	if inner < 0 {
		inner = 0
	}
	return inner
}

// clampToWindow cuts the rendered view to the window height, so a screen
// that does not fit (a very short window) stays inside it instead of
// pushing its bottom border off the screen. The cut drops lines from the
// middle of the content (the list is the part that can scroll) and keeps
// the title, the last lines (help text, status) and the border.
func (m model) clampToWindow(view string) string {
	if m.height <= 0 {
		return view
	}
	lines := strings.Split(view, "\n")
	if len(lines) <= m.height {
		return view
	}
	// Keep the first lines (margin, top border, title) and the last lines.
	keepHead := 4
	if keepHead > len(lines)-1 {
		keepHead = len(lines) - 1
	}
	keepTail := m.height - keepHead
	if keepTail < 1 {
		keepTail = 1
	}
	out := make([]string, 0, m.height)
	out = append(out, lines[:keepHead]...)
	out = append(out, lines[len(lines)-keepTail:]...)
	return strings.Join(out, "\n")
}

// grayText renders one or more lines of plain note text in grey.
func grayText(s string) string {
	return lipgloss.NewStyle().Foreground(colorGray).Render(s)
}

// renderSig holds the parts of a message that change what is drawn. Two of
// these compare much faster than the markdown renderer runs, so a message is
// drawn again only when its own signature changed.
type renderSig struct {
	role, tool, content, thinking, usage, elapsed string
	calls                                         int
}

func sigOf(msg ChatMessage) renderSig {
	return renderSig{msg.Role, msg.ToolName, msg.Content, msg.Thinking, msg.Usage, msg.Elapsed, len(msg.ToolCalls)}
}

// Optimized updateViewport with caching
func (m *model) updateViewport() {
	n := len(m.messages)
	sameWidth := m.cacheWidth == m.viewport.Width && m.cacheShowThinking == m.showThinking
	switch {
	case !sameWidth || n < len(m.renderedCache):
		// Everything has to be drawn again.
		m.renderedCache = make([]string, n)
	case n > len(m.renderedCache):
		// Messages were added: the drawn ones stay, only the new ones
		// are drawn.
		m.renderedCache = append(m.renderedCache, make([]string, n-len(m.renderedCache))...)
	}
	// The signatures must line up with the drawn lines, also after a
	// longer chat was replaced by a shorter one.
	if len(m.cacheSigs) != n {
		sigs := make([]renderSig, n)
		copy(sigs, m.cacheSigs)
		m.cacheSigs = sigs
	}
	if m.cacheSelected != m.selectedMsg || m.cacheFocusMode != m.focusMode {
		// Only the old and the new selection look different.
		for _, k := range []int{m.cacheSelected, m.selectedMsg} {
			if k >= 0 && k < len(m.renderedCache) {
				m.renderedCache[k] = ""
			}
		}
	}
	m.cacheWidth = m.viewport.Width
	m.cacheSelected = m.selectedMsg
	m.cacheFocusMode = m.focusMode
	m.cacheShowThinking = m.showThinking

	textWidth := m.viewport.Width - 3

	// Draw only what changed: markdown is slow, so it must not run for a
	// frame that changed nothing (a key press, a tick). Every message is
	// checked, so a message that changes in the middle of the chat (the
	// tool calls of an answer, for example) cannot leave an old line on
	// screen.
	changed := false
	for i, msg := range m.messages {
		sig := sigOf(msg)
		if len(m.renderedCache[i]) == 0 || sig != m.cacheSigs[i] {
			m.renderedCache[i] = m.renderMessage(msg, i, textWidth)
			m.cacheSigs[i] = sig
			changed = true
		}
	}
	if !changed && m.selectedMsg == m.snappedMsg && m.viewport.Height == m.cacheVPHeight {
		return // nothing to draw and nothing to scroll
	}
	m.cacheVPHeight = m.viewport.Height

	var sb strings.Builder
	selectedMsgStartLine := 0
	selectedMsgEndLine := 0
	currentLine := 0

	for i, msg := range m.messages {
		lines := strings.Count(m.renderedCache[i], "\n") + 1
		if i == m.selectedMsg {
			selectedMsgStartLine = currentLine
			selectedMsgEndLine = currentLine + lines - 1
		}
		currentLine += lines

		sb.WriteString(m.renderedCache[i])
		sb.WriteString("\n")

		// A blank line after every chat message (small notes stay packed together).
		if !isNoteMsg(msg) && i < n-1 {
			sb.WriteString("\n")
			currentLine++
		}
	}

	m.viewport.SetContent(sb.String())

	switch {
	case m.focusMode == "list" && m.selectedMsg >= 0 && m.selectedMsg != m.snappedMsg:
		// The selection moved: bring that message into view. (Doing this on every
		// update undid the user's scrolling while a reply was streaming in.)
		m.snappedMsg = m.selectedMsg
		if m.autoScroll && m.selectedMsg == len(m.messages)-1 {
			m.viewport.GotoBottom() // following the newest message: go all the way down
		} else if selectedMsgStartLine < m.viewport.YOffset {
			m.viewport.SetYOffset(selectedMsgStartLine)
		} else if selectedMsgEndLine >= m.viewport.YOffset+m.viewport.Height {
			m.viewport.SetYOffset(selectedMsgEndLine - m.viewport.Height + 1)
		}
	case m.autoScroll:
		m.viewport.GotoBottom()
	}
	if m.selectedMsg < 0 || m.focusMode != "list" {
		m.snappedMsg = -1
	}
}

// isNoteMsg tells the small grey one-line entries (loaded model, attachments,
// errors, tool calls and results) from real chat messages.
func isNoteMsg(msg ChatMessage) bool {
	return msg.Role == "System" || msg.Role == "Tool" || msg.Role == "Summary" ||
		(msg.Role == "AI" && strings.TrimSpace(msg.Content) == "" && len(msg.ToolCalls) > 0)
}

func (m *model) renderMessage(msg ChatMessage, i int, textWidth int) string {
	isSelected := (i == m.selectedMsg && m.focusMode == "list")

	pointer := "   "
	if isSelected {
		pointer = listCursorStyle.Render(" > ")
	}

	// Notes: a label and one wrapped line of text.
	noteLabel, noteText := "", ""
	switch {
	case msg.Role == "System":
		noteLabel, noteText = "•", msg.Content
	case msg.Role == "Tool":
		noteLabel, noteText = "🔧", shorten(msg.ToolName+" → "+msg.Content, 300)
	case msg.Role == "Summary":
		noteLabel, noteText = "Σ", msg.Content
	case isNoteMsg(msg):
		noteLabel, noteText = "🔧", "calling "+describeCalls(msg.ToolCalls)
	}
	isNote := noteLabel != ""

	// One colour per role: cyan for you, purple for the AI, grey for notes.
	// The styles are made once (types.go), not for every drawn message.
	label := "You"
	labelStyle, selectedLabelStyle, barStyle := userLabelStyle, selectedUserLabelStyle, barUserStyle
	switch {
	case isNote:
		label = noteLabel
		labelStyle, selectedLabelStyle, barStyle = grayItalicStyle, selectedNoteLabelStyle, barNoteStyle
	case msg.Role == "AI":
		label = "AI"
		labelStyle, selectedLabelStyle, barStyle = aiLabelStyle, selectedAILabelStyle, barAIStyle
	}

	styledLabel := labelStyle.Render(label)
	if isSelected {
		styledLabel = selectedLabelStyle.Render(" " + label + " ")
	}

	if isNote {
		labelWidth := lipgloss.Width(styledLabel)
		w := textWidth - labelWidth - 1
		if w < 10 {
			w = 10
		}
		lines := strings.Split(lipgloss.NewStyle().Width(w).Render(noteText), "\n")
		out := []string{styledLabel + " " + lines[0]}
		indent := strings.Repeat(" ", labelWidth+1)
		for _, l := range lines[1:] {
			out = append(out, indent+l)
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, pointer, strings.Join(out, "\n"))
	}

	// You / AI: the coloured label gets its own line, the text sits next to a coloured bar.
	wrapWidth := textWidth - 2
	if wrapWidth < 10 {
		wrapWidth = 10
	}

	var body strings.Builder

	if msg.Role == "AI" && msg.Thinking != "" && m.showThinking {
		wrappedThoughts := lipgloss.NewStyle().Width(wrapWidth).Render(msg.Thinking)
		body.WriteString(grayItalicStyle.Render("🤔 [Thinking...]"))
		body.WriteString("\n")
		body.WriteString(grayItalicStyle.Render(wrappedThoughts))
		body.WriteString("\n\n")
	}

	var renderedText string
	if (msg.Role == "AI" || msg.Role == "You") && m.renderer != nil {
		out, err := m.renderer.Render(msg.Content)
		if err == nil {
			renderedText = strings.Trim(out, "\n")
		} else {
			renderedText = lipgloss.NewStyle().Width(wrapWidth).Render(msg.Content)
		}
	} else {
		renderedText = lipgloss.NewStyle().Width(wrapWidth).Render(msg.Content)
	}
	body.WriteString(renderedText)
	if msg.Role == "AI" {
		if meta := replyMetaLine(msg); meta != "" {
			body.WriteString("\n")
			body.WriteString(grayItalicStyle.Render(meta))
		}
	}

	bar := barStyle.Render("▎")
	lines := append([]string{styledLabel}, strings.Split(body.String(), "\n")...)
	for k := range lines {
		lines[k] = bar + " " + lines[k]
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, pointer, strings.Join(lines, "\n"))
}
