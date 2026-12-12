package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// --- Replies and tool calls ---

// beginReply starts streaming an answer to the conversation so far. It serves
// both a normal message (fresh) and the follow-up after tool results came back.
func (m *model) beginReply(images []string, fresh, withTools bool) tea.Cmd {
	// Built here, on the UI goroutine, so the streaming goroutine never touches m.messages.
	chatMsgs := buildChatMessages(m.messages, m.systemPrompt, images)
	m.messages = append(m.messages, ChatMessage{Role: "AI"})

	var thinkPtr *bool
	if m.supportsThinking {
		think := m.useThinking
		thinkPtr = &think
	}
	var defs []ToolDef
	if withTools && m.supportsTools {
		defs = toolDefs()
	}

	m.selectedMsg = -1
	m.isThinking = true
	m.gotOutput = false
	m.autoScroll = true
	if fresh {
		m.genStart = time.Now()
		m.toolRounds = 0
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancelStream = cancel
	ch := make(chan OllamaGenerateRes)
	m.streamChan = ch
	m.pendingCalls = nil

	m.liveBuilder.Reset()
	m.liveThinkingBuilder.Reset()
	m.updateViewport()
	m.viewport.GotoBottom()

	var gen tea.Cmd
	if m.isCloud() {
		gen = startGenerateCloud(ctx, m.backend, m.apiKey(), m.cloudBaseURL(), m.models[m.cursor], chatMsgs, buildOptions(m.config, 0), defs, ch)
	} else {
		gen = startGenerate(ctx, m.host, m.models[m.cursor], chatMsgs, thinkPtr, buildOptions(m.config, m.numCtxSetting()), defs, ch)
	}
	return tea.Batch(gen, waitForStream(ch), tickCmd(ch), renderTickCmd(ch))
}

// runPendingTools runs the tools the model asked for, adds their results to
// the chat, and starts the model's follow-up answer. A call that changes a
// file stops at the approval screen instead.
func (m *model) runPendingTools() tea.Cmd {
	calls := m.pendingCalls
	m.pendingCalls = nil
	if !m.writeApproved && callsNeedApproval(calls) {
		m.approveCalls = calls
		m.approveScroll = 0
		m.state = stateApproveWrite
		return nil
	}
	return m.executeToolCalls(calls)
}

// executeToolCalls runs the calls and starts the follow-up answer.
func (m *model) executeToolCalls(calls []ToolCall) tea.Cmd {
	if last := len(m.messages) - 1; last >= 0 && m.messages[last].Role == "AI" {
		m.messages[last].ToolCalls = calls
	}
	for _, c := range calls {
		m.messages = append(m.messages, ChatMessage{
			Role:       "Tool",
			ToolName:   c.Function.Name,
			ToolCallID: c.ID,
			Content:    runTool(c.Function.Name, c.Function.Arguments),
		})
	}
	m.writeApproved = false
	return m.afterToolCalls()
}

// refuseToolCalls tells the model that the user said no, and lets it answer.
func (m *model) refuseToolCalls(calls []ToolCall) tea.Cmd {
	if last := len(m.messages) - 1; last >= 0 && m.messages[last].Role == "AI" {
		m.messages[last].ToolCalls = calls
	}
	for _, c := range calls {
		m.messages = append(m.messages, ChatMessage{
			Role:       "Tool",
			ToolName:   c.Function.Name,
			ToolCallID: c.ID,
			Content:    "The user refused this change. Do not try it again; ask what to do instead.",
		})
	}
	m.writeApproved = false
	return m.afterToolCalls()
}

// afterToolCalls starts the model's answer to the tool results. After a few
// rounds the model gets no tools any more, so it has to answer.
func (m *model) afterToolCalls() tea.Cmd {
	withTools := m.toolRounds < maxToolRounds
	m.toolRounds++
	return m.beginReply(nil, false, withTools)
}

// shorten squeezes text onto one line and cuts it to at most max characters.
func shorten(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func describeCalls(calls []ToolCall) string {
	parts := make([]string, 0, len(calls))
	for _, c := range calls {
		args := ""
		if len(c.Function.Arguments) > 0 {
			b, _ := json.Marshal(c.Function.Arguments)
			args = shorten(string(b), 80)
		}
		parts = append(parts, c.Function.Name+"("+args+")")
	}
	return strings.Join(parts, ", ")
}

// --- The tools themselves (all local and read-only) ---
