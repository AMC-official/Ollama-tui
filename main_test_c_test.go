package main

import (
	"fmt"
	"github.com/charmbracelet/bubbles/viewport"
	"math"
	"os"
	"path/filepath"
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

// --- console v2: system stats, :chat, saved logs, folders ---

func TestParseMeminfo(t *testing.T) {
	text := "MemTotal:        8000000 kB\nMemFree:          500000 kB\nMemAvailable:    3000000 kB\nSwapTotal:       2000000 kB\nSwapFree:        1500000 kB\n"
	total, used, swapTotal, swapUsed := parseMeminfo(text)
	if total != 8000000*1024 || used != 5000000*1024 || swapTotal != 2000000*1024 || swapUsed != 500000*1024 {
		t.Errorf("got %d %d %d %d", total, used, swapTotal, swapUsed)
	}

	// Old kernels have no MemAvailable: free + buffers + cache count as available.
	old := "MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 50 kB\nCached: 150 kB\n"
	total, used, _, _ = parseMeminfo(old)
	if total != 1000*1024 || used != 700*1024 {
		t.Errorf("fallback: got %d %d", total, used)
	}
}

func TestParseProcStat(t *testing.T) {
	got, ok := parseProcStat("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 2 3 4 5 6 7 8 9 10\n")
	if !ok || got.total != 1000 || got.idle != 850 {
		t.Errorf("got %+v, %v", got, ok)
	}
	if _, ok := parseProcStat("cpu a b c d e f\n"); ok {
		t.Error("garbage should not parse")
	}
	if _, ok := parseProcStat("nothing here"); ok {
		t.Error("no cpu line should not parse")
	}
}

func TestParseCPTime(t *testing.T) {
	got, ok := parseCPTime("100 0 50 10 840\n")
	if !ok || got.total != 1000 || got.idle != 840 {
		t.Errorf("got %+v, %v", got, ok)
	}
	if ok || got.total == 0 {
		t.Error("no")
	}
}
