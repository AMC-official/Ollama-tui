package main

import (
	"testing"

	"github.com/charmbracelet/bubbles/viewport"
)

// TestFindInChat checks the chat find: which messages match, that the first
// hit is picked, and that n/p wrap around the hits.
func TestFindInChat(t *testing.T) {
	m := model{
		messages: []ChatMessage{
			{Role: "You", Content: "alpha one"},
			{Role: "AI", Content: "beta two"},
			{Role: "You", Content: "alpha three"},
		},
		selectedMsg: 0,
		autoScroll:  true,
		viewport:    viewport.New(80, 10),
		snappedMsg:  -1,
	}
	m.searchTerm = "ALPHA" // the find ignores case
	m.findInChat()
	if len(m.searchHits) != 2 || m.searchHits[0] != 0 || m.searchHits[1] != 2 {
		t.Fatalf("hits = %v, want [0 2]", m.searchHits)
	}
	if m.searchPos != 0 || m.selectedMsg != 0 {
		t.Fatalf("pos = %d, selected = %d, want 0 and 0", m.searchPos, m.selectedMsg)
	}
	m.stepHit(1)
	if m.selectedMsg != 2 {
		t.Fatalf("selected = %d, want 2", m.selectedMsg)
	}
	m.stepHit(1) // past the last hit: back to the first
	if m.selectedMsg != 0 {
		t.Fatalf("selected = %d, want 0 after wrapping", m.selectedMsg)
	}
	m.stepHit(-1) // before the first hit: the last
	if m.selectedMsg != 2 {
		t.Fatalf("selected = %d, want 2 after wrapping back", m.selectedMsg)
	}

	m.searchTerm = "zzz"
	m.findInChat()
	if len(m.searchHits) != 0 || m.searchPos != -1 {
		t.Fatalf("hits = %v pos = %d, want none", m.searchHits, m.searchPos)
	}
}
