package main

import (
	"strings"
	"testing"
	"time"
)

// The first question gives the chat its name, after the date and time.
func TestChatNameComesFromTheFirstQuestion(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "System", Content: "Loaded history."},
		{Role: "You", Content: "How do I explain\nthis to a friend?"},
		{Role: "AI", Content: "Well..."},
		{Role: "You", Content: "second question"},
	}
	got := autoChatName(msgs)
	stamp := time.Now().Format("2006-01-02-1504")
	if !strings.HasPrefix(got, stamp+"-") {
		t.Errorf("name = %q, want the date %q first", got, stamp)
	}
	if !strings.HasSuffix(got, "how-do-i-explain-this-to-a-friend") {
		t.Errorf("name = %q", got)
	}
}

// A chat with no question yet still gets a name.
func TestChatNameWithoutAQuestion(t *testing.T) {
	got := autoChatName([]ChatMessage{{Role: "System", Content: "Started new chat"}})
	if !strings.HasPrefix(got, "chat-") {
		t.Errorf("name = %q, want a fallback", got)
	}
}

// Long questions are cut, and a word is not halved when a dash is near.
func TestChatNameIsShort(t *testing.T) {
	long := strings.Repeat("word ", 40)
	got := nameFromText(long)
	if len([]rune(got)) > 40 {
		t.Errorf("name = %q (%d runes)", got, len([]rune(got)))
	}
	if strings.HasSuffix(got, "-") {
		t.Errorf("name = %q, want no trailing dash", got)
	}
}

// Nothing a file name cannot hold gets through: no slashes, no dots, no
// control characters.
func TestChatNameIsSafeForAFile(t *testing.T) {
	for _, in := range []string{
		"../../etc/passwd",
		`C:\Windows\System32`,
		"\x00\x01hello\x02",
	} {
		got := nameFromText(in)
		if strings.ContainsAny(got, `/\:.`+"\x00\x01\x02") {
			t.Errorf("nameFromText(%q) = %q, want a safe name", in, got)
		}
		if got == "" {
			t.Errorf("nameFromText(%q) = empty", in)
		}
	}
	if got := nameFromText("Привет мир"); got != "привет-мир" {
		t.Errorf("nameFromText keeps letters, got %q", got)
	}
}
