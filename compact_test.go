package main

import (
	"strings"
	"testing"
)

// The transcript of the older part holds the talk, and leaves the app's own
// notes out.
func TestCompactTranscript(t *testing.T) {
	got := compactTranscript([]ChatMessage{
		{Role: "System", Content: "Loaded history."},
		{Role: "You", Content: "How do I cut the budget?"},
		{Role: "AI", Content: "Start with the small costs."},
		{Role: "Tool", ToolName: "calculate", Content: "1+1 = 2"},
	})
	for _, want := range []string{"User: How do I cut the budget?", "Assistant: Start with the small costs.", "calculate"} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Loaded history") {
		t.Errorf("transcript holds an app note:\n%s", got)
	}
}

// A very long transcript is cut, so the summary request cannot fill the
// context window by itself.
func TestCompactTranscriptIsCapped(t *testing.T) {
	var msgs []ChatMessage
	for i := 0; i < 40; i++ {
		msgs = append(msgs, ChatMessage{Role: "You", Content: strings.Repeat("word ", 200)})
	}
	got := compactTranscript(msgs)
	if n := len([]rune(got)); n > compactMaxChars+40 {
		t.Errorf("transcript = %d characters, want at most %d", n, compactMaxChars)
	}
	if !strings.Contains(got, "[...cut...]") {
		t.Error("a cut transcript should say so")
	}
}

// Compacting puts one summary in front of the kept messages, and the model
// receives that summary as a system message.
func TestApplyCompactSendsTheSummary(t *testing.T) {
	m := model{systemPrompt: "be brief"}
	for i := 0; i < 10; i++ {
		role := "You"
		if i%2 == 1 {
			role = "AI"
		}
		m.messages = append(m.messages, ChatMessage{Role: role, Content: "message " + string(rune('a'+i))})
	}

	m.applyCompact("They talked about a budget.", 4)

	if len(m.messages) != 5 {
		t.Fatalf("messages = %d, want 1 summary + 4 kept", len(m.messages))
	}
	if m.messages[0].Role != "Summary" {
		t.Errorf("first message = %q, want the summary", m.messages[0].Role)
	}
	if !strings.Contains(m.messages[0].Content, "budget") {
		t.Errorf("summary lost its text: %q", m.messages[0].Content)
	}
	// The last four messages are the ones from the end of the chat.
	if m.messages[4].Content != "message j" {
		t.Errorf("last kept message = %q", m.messages[4].Content)
	}

	sent := buildChatMessages(m.messages, m.systemPrompt, nil)
	if len(sent) != 6 {
		t.Fatalf("sent %d messages, want the system prompt, the summary and 4 kept", len(sent))
	}
	if sent[0].Role != "system" || sent[0].Content != "be brief" {
		t.Errorf("first sent = %+v", sent[0])
	}
	if sent[1].Role != "system" || !strings.Contains(sent[1].Content, "budget") {
		t.Errorf("the summary is not sent as a system message: %+v", sent[1])
	}
}

// A chat that is too short is refused, with a message and no request.
func TestCompactNeedsALongChat(t *testing.T) {
	m := model{}
	m.messages = []ChatMessage{{Role: "You", Content: "hi"}, {Role: "AI", Content: "hello"}}
	msg, ok := m.compactCmd(6)().(compactDoneMsg)
	if !ok || msg.err == "" {
		t.Fatalf("got %+v, want a friendly error", msg)
	}
}

// The number of messages to keep comes from the console argument, with a
// sane fallback and a cap.
func TestCompactKeepFromArg(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		want int
	}{
		{"", compactKeepDefault},
		{"4", 4},
		{"abc", compactKeepDefault},
		{"0", compactKeepDefault},
		{"-3", compactKeepDefault},
		{"500", 50},
		{"  3  ", 3},
	} {
		if got := compactKeepFromArg(tc.arg); got != tc.want {
			t.Errorf("compactKeepFromArg(%q) = %d, want %d", tc.arg, got, tc.want)
		}
	}
}
