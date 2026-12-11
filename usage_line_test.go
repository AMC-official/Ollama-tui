package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/viewport"
)

func TestReplyUsageStoredOnMessage(t *testing.T) {
	m := model{messages: []ChatMessage{{Role: "You", Content: "hi"}, {Role: "AI", Content: "hello"}}}
	m.addUsage(UsageInfo{Prompt: 120, Completion: 45, TokensPerSec: 32.5})
	last := m.messages[len(m.messages)-1]
	if last.Usage == "" {
		t.Fatal("the reply should carry its token counts")
	}
	line := replyMetaLine(last)
	if !strings.Contains(line, "120 in") || !strings.Contains(line, "45 out") || !strings.Contains(line, "32.5 tok/s") {
		t.Errorf("meta line = %q, want prompt, completion and speed", line)
	}

	// A second usage report on the same reply (a tool follow-up) adds up.
	m.addUsage(UsageInfo{Prompt: 10, Completion: 5, TokensPerSec: 0})
	line = replyMetaLine(m.messages[len(m.messages)-1])
	if !strings.Contains(line, "130 in") || !strings.Contains(line, "50 out") || !strings.Contains(line, "32.5 tok/s") {
		t.Errorf("counts should add up and keep the speed, got %q", line)
	}
}

func TestReplyMetaLineWithoutUsage(t *testing.T) {
	if got := replyMetaLine(ChatMessage{Role: "AI", Elapsed: "1.2s"}); got != "⏱️ 1.2s" {
		t.Errorf("got %q, want only the time", got)
	}
	if got := replyMetaLine(ChatMessage{Role: "AI"}); got != "" {
		t.Errorf("got %q, want empty", got)
	}
	if got := formatUsageLine(0, 0, 9.9); got != "" {
		t.Errorf("zero counts should store nothing, got %q", got)
	}
	if got := usageText(ChatMessage{Usage: ""}); got != "" {
		t.Errorf("no counts should show nothing, got %q", got)
	}
	if got := usageText(ChatMessage{Usage: "37 2 18.0"}); got != "37 in • 2 out • 18.0 tok/s" {
		t.Errorf("got %q", got)
	}
}

func TestExportMetaLine(t *testing.T) {
	// A reply can have token counts before the time is set (an export during
	// streaming). The export must not print "Reply took " with nothing after it.
	md := chatMarkdown([]ChatMessage{{Role: "AI", Content: "hi", Usage: "37 2 18.0"}}, "m", "Ollama")
	if !strings.Contains(md, "*37 in • 2 out • 18.0 tok/s*") {
		t.Errorf("export should show the counts alone:\n%s", md)
	}
	if strings.Contains(md, "Reply took *") {
		t.Errorf("export should not print an empty time:\n%s", md)
	}
	md = chatMarkdown([]ChatMessage{{Role: "AI", Content: "hi", Elapsed: "1.2s", Usage: "37 2 18.0"}}, "m", "Ollama")
	if !strings.Contains(md, "*Reply took 1.2s • 37 in • 2 out • 18.0 tok/s*") {
		t.Errorf("export should show time and counts:\n%s", md)
	}
}

func TestReplyShowsUsageLine(t *testing.T) {
	m := model{
		viewport:   viewport.New(60, 10),
		width:      80,
		height:     20,
		focusMode:  "textarea",
		snappedMsg: -1,
		messages: []ChatMessage{
			{Role: "You", Content: "what is 2+2?"},
			{Role: "AI", Content: "4", Elapsed: "0.4s", Usage: "37 2 18.0"},
		},
	}
	m.updateViewport()
	view := stripANSI(m.viewport.View())
	if !strings.Contains(view, "0.4s") || !strings.Contains(view, "37 in") || !strings.Contains(view, "2 out") || !strings.Contains(view, "18.0 tok/s") {
		t.Errorf("the view should show the time and the tokens under the reply:\n%s", view)
	}
}
