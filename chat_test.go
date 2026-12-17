package main

import (
	"fmt"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestKonamiStep(t *testing.T) {
	seq := []string{"up", "up", "down", "down", "left", "right", "left", "right", "b", "a"}
	progress := 0
	for i, key := range seq {
		var swallow, open bool
		progress, swallow, open = konamiStep(progress, key)
		if open {
			t.Fatalf("opened too early at key %d", i)
		}
		// Only the two letters are kept out of the text fields.
		if swallow != (key == "b" || key == "a") {
			t.Errorf("key %q: swallow = %v", key, swallow)
		}
	}
	if progress != len(seq) {
		t.Fatalf("progress = %d, want %d", progress, len(seq))
	}
	if _, swallow, open := konamiStep(progress, "enter"); !open || !swallow {
		t.Error("Enter after the full sequence should open it")
	}

	// A wrong key starts over, and normal typing never triggers anything.
	if p, _, _ := konamiStep(5, "x"); p != 0 {
		t.Errorf("a wrong key should reset, got %d", p)
	}
	if p, _, _ := konamiStep(5, "up"); p != 1 {
		t.Errorf("up can start the sequence again, got %d", p)
	}
	if _, _, open := konamiStep(0, "enter"); open {
		t.Error("Enter alone must not open anything")
	}
	if p, swallow, _ := konamiStep(0, "b"); p != 0 || swallow {
		t.Error("typing b normally must stay untouched")
	}
}

// A reply can be typed while it is still being generated. Enter keeps the
// text and starts no second reply.
func TestTypeWhileTheReplyGenerates(t *testing.T) {
	ch := make(chan OllamaGenerateRes)
	m := model{
		state:               stateChat,
		focusMode:           "textarea",
		textarea:            textarea.New(),
		isThinking:          true,
		streamChan:          ch,
		cancelStream:        func() {},
		messages:            []ChatMessage{{Role: "AI", Content: "partial"}},
		liveBuilder:         &strings.Builder{},
		liveThinkingBuilder: &strings.Builder{},
		autoScroll:          true,
	}
	m.textarea.Focus()
	for _, r := range "hello" {
		next, _ := m.Update(keyMsg(string(r)))
		m = next.(model)
	}
	if got := m.textarea.Value(); got != "hello" {
		t.Errorf("the text typed during a reply is %q, want \"hello\"", got)
	}
	if len(m.messages) != 1 {
		t.Fatalf("typing must not add a message, got %d", len(m.messages))
	}

	next, _ := m.Update(keyMsg("enter"))
	m = next.(model)
	if got := m.textarea.Value(); got != "hello" {
		t.Errorf("Enter during a reply must keep the text, got %q", got)
	}
	if len(m.messages) != 1 || m.streamChan != ch || !m.isThinking {
		t.Error("Enter during a reply must not send or stop anything")
	}
	if !strings.Contains(m.statusMsg, "Press Enter again") {
		t.Errorf("the status should say the text is kept, got %q", m.statusMsg)
	}
}

func TestStreamOpenAIUsage(t *testing.T) {
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n" +
		"data: [DONE]\n\n"
	got, err := collect(sse)
	if err != nil {
		t.Fatal(err)
	}
	want := []OllamaGenerateRes{{Response: "Hi"}, {Usage: &UsageInfo{Prompt: 10, Completion: 5}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAddUsage(t *testing.T) {
	var m model
	m.addUsage(UsageInfo{Prompt: 10, Completion: 5, TokensPerSec: 20})
	m.addUsage(UsageInfo{Prompt: 30, Completion: 7})
	if m.usagePrompt != 40 || m.usageCompletion != 12 || m.usageReplies != 2 || m.lastUsage.Prompt != 30 {
		t.Errorf("unexpected totals: %+v", m)
	}
	lines := strings.Join(m.tokenLines(), "\n")
	if !strings.Contains(lines, "40") || !strings.Contains(lines, "12") {
		t.Errorf("the token overview should show the totals, got %q", lines)
	}
	if got := strings.Join((model{}).tokenLines(), "\n"); !strings.Contains(got, "No token counts yet") {
		t.Errorf("got %q", got)
	}
}

func TestStopGeneration(t *testing.T) {
	cancelled := false
	m := model{
		isThinking:   true,
		cancelStream: func() { cancelled = true },
		streamChan:   make(chan OllamaGenerateRes),
		messages:     []ChatMessage{{Role: "You", Content: "hi"}, {Role: "AI", Content: "partial"}},
		genStart:     time.Now(),
	}
	if !m.stopGeneration() {
		t.Fatal("there was a reply to stop")
	}
	last := m.messages[len(m.messages)-1]
	if !cancelled || m.isThinking || m.streamChan != nil || !strings.HasSuffix(last.Content, "[Stopped by user]") || last.Elapsed == "" {
		t.Errorf("unexpected state after stopping: cancelled=%v %+v", cancelled, m)
	}
	if m.stopGeneration() {
		t.Error("a second stop has nothing to do")
	}
}

// The drawn lines are kept between frames, so a message that changes in the
// middle of the chat must be drawn again. This is what an answer that asks
// for a tool does: its tool calls are filled in after it was first drawn.
func TestToolCallNoteReachesTheScreen(t *testing.T) {
	m := model{viewport: viewport.New(60, 12), focusMode: "textarea", selectedMsg: -1, snappedMsg: -1}
	m.messages = []ChatMessage{{Role: "You", Content: "what is 2+2?"}, {Role: "AI"}}
	m.updateViewport()

	// The model asks for a tool; the app adds the results and starts the
	// follow-up answer, so the answer is no longer the last message.
	m.messages[1].ToolCalls = []ToolCall{{Function: ToolCallFunction{Name: "calculate"}}}
	m.messages = append(m.messages,
		ChatMessage{Role: "Tool", ToolName: "calculate", Content: "4"},
		ChatMessage{Role: "AI", Content: "It is 4."},
	)
	m.updateViewport()

	if got := m.viewport.View(); !strings.Contains(got, "calling calculate") {
		t.Errorf("the tool call note is missing:\n%s", got)
	}
}

// A new chat can be shorter than the old one. The kept lines must not carry
// over, and the cache must not keep a stale length.
func TestShorterChatDoesNotReuseTheOldCache(t *testing.T) {
	m := model{viewport: viewport.New(60, 10), focusMode: "list", selectedMsg: -1, snappedMsg: -1}
	for i := 0; i < 6; i++ {
		m.messages = append(m.messages, ChatMessage{Role: "System", Content: fmt.Sprintf("old %d", i)})
	}
	m.updateViewport()

	// Loading a history throws the drawn lines away and brings a shorter chat.
	m.renderedCache = nil
	m.messages = []ChatMessage{{Role: "You", Content: "new question"}, {Role: "AI", Content: "new answer"}}
	m.updateViewport()

	got := m.viewport.View()
	if strings.Contains(got, "old ") || !strings.Contains(got, "new answer") {
		t.Errorf("the view did not follow the new chat:\n%s", got)
	}
}

func TestScrollingIsNotForcedDownWhileStreaming(t *testing.T) {
	m := model{viewport: viewport.New(40, 5), focusMode: "list", autoScroll: true, selectedMsg: -1, snappedMsg: -1}
	for i := 0; i < 20; i++ {
		m.messages = append(m.messages, ChatMessage{Role: "System", Content: fmt.Sprintf("line %d", i)})
	}

	// The last message (the one being generated) is selected and followed.
	m.selectedMsg = len(m.messages) - 1
	m.updateViewport()
	if !m.viewport.AtBottom() {
		t.Fatal("should follow the end while autoscroll is on")
	}

	// The user scrolls up; more text arrives. The view must stay where it is.
	m.viewport.LineUp(4)
	m.autoScroll = false
	before := m.viewport.YOffset
	m.messages[len(m.messages)-1].Content += " more text"
	m.updateViewport()
	if m.viewport.YOffset != before {
		t.Errorf("the view was moved from %d to %d", before, m.viewport.YOffset)
	}

	// Moving the selection still brings the chosen message into view.
	m.selectedMsg = 2
	m.updateViewport()
	if m.viewport.YOffset != 2 {
		t.Errorf("YOffset = %d, want 2", m.viewport.YOffset)
	}
}
