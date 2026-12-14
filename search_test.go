package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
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

// TestFindClearsMarksWhenTermDeleted types a term, then removes every letter:
// no mark may stay on screen, not even the first letter of the old word.
func TestFindClearsMarksWhenTermDeleted(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	lipgloss.SetColorProfile(termenv.TrueColor)

	m := model{
		state:       stateChat,
		messages:    []ChatMessage{{Role: "You", Content: "hello"}, {Role: "AI", Content: "Hello! How can I assist you today?"}},
		selectedMsg: 1,
		autoScroll:  true,
		viewport:    viewport.New(80, 20),
		snappedMsg:  -1,
		focusMode:   "list",
		searchInput: textinput.New(),
	}
	m.openSearch()
	typeKey := func(k tea.KeyMsg) {
		n, _ := m.updateKeyB(k, nil)
		m = n.(model)
	}
	for _, r := range "can" {
		typeKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	openOf := func(style lipgloss.Style) string {
		r := style.Render("A")
		return r[:strings.Index(r, "A")]
	}
	hitHit := openOf(findHitStyle)
	curHit := openOf(findCurrentStyle)
	if !strings.Contains(m.viewport.View(), hitHit) && !strings.Contains(m.viewport.View(), curHit) {
		t.Fatalf("the term should be marked while it is typed:\n%q", m.viewport.View())
	}
	// Remove the whole word, one key at a time, like a person does.
	for i := 0; i < 3; i++ {
		typeKey(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	if screen := m.viewport.View(); strings.Contains(screen, hitHit) || strings.Contains(screen, curHit) {
		t.Fatalf("after deleting the whole term a mark is still on screen:\n%q", screen)
	}
	if m.searchTerm != "" || len(m.searchHits) != 0 {
		t.Fatalf("term %q hits %v, want none", m.searchTerm, m.searchHits)
	}
	// The cache must not hold a stale marked line either.
	for i, line := range m.renderedCache {
		if strings.Contains(line, hitHit) || strings.Contains(line, curHit) {
			t.Fatalf("message %d keeps a mark in the cache:\n%q", i, line)
		}
	}
}

// TestFindHighlightMovesWithTheCount checks that every match is marked, that
// the current message (the one the count points at) is marked stronger, and
// that stepping with n/p moves the strong mark to the next message.
func TestFindHighlightMovesWithTheCount(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	lipgloss.SetColorProfile(termenv.TrueColor)
	m := model{
		messages: []ChatMessage{
			{Role: "You", Content: "alpha and ALPHA here"},
			{Role: "AI", Content: "nothing to see"},
			{Role: "AI", Content: "one alpha more"},
		},
		selectedMsg: 0,
		autoScroll:  true,
		viewport:    viewport.New(80, 20),
		snappedMsg:  -1,
		focusMode:   "list",
	}
	m.searchTerm = "alpha"
	m.findInChat()
	if len(m.searchHits) != 2 || m.searchPos != 0 {
		t.Fatalf("hits = %v pos = %d, want [0 2] and 0", m.searchHits, m.searchPos)
	}
	m.updateViewport()
	// The mark in the rendered text is the opening codes plus the word
	// plus a reset. Compare that, not a rendered letter: a rendered
	// letter also carries a reset after it, which the mark does not have
	// when the word is followed by more text.
	openOf := func(style lipgloss.Style) string {
		r := style.Render("A")
		return r[:strings.Index(r, "A")]
	}
	cur := openOf(findCurrentStyle) + "alpha" + "\x1b[0m"
	curUpper := openOf(findCurrentStyle) + "ALPHA" + "\x1b[0m"
	hit := openOf(findHitStyle) + "alpha" + "\x1b[0m"
	curHit := openOf(findCurrentStyle)
	hitHit := openOf(findHitStyle)
	if strings.Contains(m.renderedCache[0], cur) && !strings.Contains(stripANSI(m.renderedCache[0]), "alpha") {
		t.Fatal("current message lost its text")
	}
	if !strings.Contains(m.renderedCache[0], cur) && !strings.Contains(m.renderedCache[0], curUpper) {
		t.Errorf("first message should hold the current (strong) mark:\n%q", m.renderedCache[0])
	}
	if !strings.Contains(m.renderedCache[2], hit) || strings.Contains(m.renderedCache[2], curHit) {
		t.Errorf("third message should hold a normal mark only:\n%q", m.renderedCache[2])
	}
	if !strings.Contains(stripANSI(m.renderedCache[0]), "ALPHA") {
		t.Errorf("case must be kept:\n%q", m.renderedCache[0])
	}

	m.stepHit(1)
	m.updateViewport()
	if !strings.Contains(m.renderedCache[2], cur) {
		t.Errorf("after stepHit the third message should be current:\n%q", m.renderedCache[2])
	}
	if strings.Contains(m.renderedCache[0], curHit) || !strings.Contains(m.renderedCache[0], hitHit) {
		t.Errorf("after stepHit the first message should be a normal mark only:\n%q", m.renderedCache[0])
	}

	m.endSearch(false)
	m.updateViewport()
	if strings.Contains(m.renderedCache[0], curHit) || strings.Contains(m.renderedCache[0], hitHit) {
		t.Errorf("clearing the find should remove the marks:\n%q", m.renderedCache[0])
	}
}
