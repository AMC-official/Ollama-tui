package main

import (
	"strings"
	"time"
	"unicode"
)

// --- Names for saved chats ---
//
// A saved chat used to be called chat_20260101_120000.json, which says nothing
// about what is in it. Now the first question gives the name, so the history
// browser is readable. The date and time still come first, so the browser
// keeps the newest chat first.

// autoChatName builds the file name (without .json) for a chat: the date and
// time, then the first question, shortened. A chat with no question yet gets
// only the date and time.
func autoChatName(msgs []ChatMessage) string {
	stamp := time.Now().Format("2006-01-02-1504")
	if title := chatTitle(msgs); title != "" {
		return stamp + "-" + title
	}
	return "chat-" + stamp
}

// chatTitle is the first question of the chat as one short, safe line.
func chatTitle(msgs []ChatMessage) string {
	for _, msg := range msgs {
		if msg.Role == "You" {
			if t := nameFromText(msg.Content); t != "" {
				return t
			}
		}
	}
	return ""
}

// nameFromText turns text into a part of a file name: letters and digits
// stay (lower case), every run of other characters becomes one dash. The
// result is cut to 40 characters, at a dash where possible, so a word is not
// halved. Nothing that a file name cannot hold gets through.
func nameFromText(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	name := strings.Trim(b.String(), "-")
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
		if i := strings.LastIndexByte(name, '-'); i > 10 {
			name = name[:i]
		}
		name = strings.Trim(name, "-")
	}
	return name
}
