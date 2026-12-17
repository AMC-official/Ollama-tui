package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// --- Small helpers for the chat box and the render tick ---

// parseUsage decodes one message's stored token counts ("p c tps").
func parseUsage(s string) (prompt, completion int, tps float64, ok bool) {
	if s == "" {
		return 0, 0, 0, false
	}
	if _, err := fmt.Sscanf(s, "%d %d %g", &prompt, &completion, &tps); err != nil || (prompt <= 0 && completion <= 0) {
		return 0, 0, 0, false
	}
	return prompt, completion, tps, true
}

// usageText is the token counts from a reply's stored usage, written as
// "120 in • 45 out • 32.5 tok/s" (the speed only when the server sent one).
func usageText(msg ChatMessage) string {
	p, c, tps, ok := parseUsage(msg.Usage)
	if !ok {
		return ""
	}
	s := fmt.Sprintf("%d in • %d out", p, c)
	if tps > 0 {
		s += fmt.Sprintf(" • %.1f tok/s", tps)
	}
	return s
}

// isNewlineKey says which keys add a line break in the message box. Plain Enter
// sends; most terminals cannot tell Shift+Enter from Enter, so Alt+Enter and
// Ctrl+J work everywhere.
func isNewlineKey(s string) bool {
	return s == "alt+enter" || s == "ctrl+j" || s == "shift+enter"
}

type renderTickMsg struct{ ch chan OllamaGenerateRes }

// renderTickCmd fires ten times a second while a reply is streaming.
func renderTickCmd(ch chan OllamaGenerateRes) tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg {
		return renderTickMsg{ch: ch}
	})
}

// addUsage keeps the token counts the server reported for a reply.
func (m *model) addUsage(u UsageInfo) {
	m.usagePrompt += u.Prompt
	m.usageCompletion += u.Completion
	m.usageReplies++
	m.lastUsage = u
	// Remember the numbers on the current reply too, so the line under it
	// can show them after a restart or a reload. Tool follow-ups are part
	// of the same answer, so their counts add up on the same message.
	if last := len(m.messages) - 1; last >= 0 && m.messages[last].Role == "AI" {
		p, c, tps, ok := parseUsage(m.messages[last].Usage)
		if !ok {
			p, c, tps = 0, 0, 0
		}
		p += u.Prompt
		c += u.Completion
		if u.TokensPerSec > 0 {
			tps = u.TokensPerSec
		}
		m.messages[last].Usage = formatUsageLine(p, c, tps)
	}
	// Counted, so the budget can now be checked against the new total.
	m.checkBudget()
}

// formatUsageLine is the stored form of a reply's token counts: "p c tps".
// The line under a reply shows "N tokens in • M out" and the speed.
func formatUsageLine(prompt, completion int, tps float64) string {
	if prompt <= 0 && completion <= 0 {
		return ""
	}
	return fmt.Sprintf("%d %d %.1f", prompt, completion, tps)
}

// replyMetaLine joins the time and token counts shown under an AI reply.
func replyMetaLine(msg ChatMessage) string {
	parts := []string{}
	if msg.Elapsed != "" {
		parts = append(parts, "⏱️ "+msg.Elapsed)
	}
	if s := usageText(msg); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, "  ")
}

// stopGeneration cancels the reply that is streaming. It reports whether there was one.
func (m *model) stopGeneration() bool {
	if !m.isThinking {
		return false
	}
	if m.cancelStream != nil {
		m.cancelStream()
	}
	m.streamChan = nil // anything still in flight is ignored
	m.pendingCalls = nil
	m.isThinking = false
	if last := len(m.messages) - 1; last >= 0 && m.messages[last].Role == "AI" {
		m.messages[last].Content += " [Stopped by user]"
		m.messages[last].Elapsed = formatDuration(time.Since(m.genStart))
	}
	m.updateViewport()
	return true
}

func (m model) currentModelName() string {
	if m.cursor >= 0 && m.cursor < len(m.models) {
		return m.models[m.cursor]
	}
	return "(none)"
}
