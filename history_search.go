package main

import (
	"encoding/json"
	"os"
	"strings"
)

// --- Find text inside the saved chats ---
//
// `/` in the history browser filters the chats by name. `s` looks inside the
// chats themselves, so a word from a talk saved weeks ago can be found again.
// A result shows the chat, how many messages hold the word and the line where
// it appears; Enter opens the chat at that message.

// historyHit is one saved chat that holds the search text.
type historyHit struct {
	Path    string // the chat file
	Count   int    // how many messages hold the text
	Snippet string // the first matching line, shortened
	Index   int    // the message to open the chat at
}

// searchChats looks for term in every saved chat, newest chat first.
func searchChats(term string) []historyHit {
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return nil
	}
	var hits []historyHit
	for _, path := range loadHistoryFileList() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var msgs []ChatMessage
		if json.Unmarshal(data, &msgs) != nil {
			continue
		}
		hit := historyHit{Path: path, Index: -1}
		for i, msg := range msgs {
			text := msg.Content
			if msg.Thinking != "" {
				text += "\n" + msg.Thinking
			}
			n := strings.Count(strings.ToLower(text), term)
			if n == 0 {
				continue
			}
			hit.Count++
			if hit.Snippet == "" {
				hit.Snippet = hitSnippet(text, term)
				hit.Index = i
			}
		}
		if hit.Count > 0 {
			hits = append(hits, hit)
		}
	}
	return hits
}

// hitSnippet is the first line that holds the term, on one short line.
func hitSnippet(text, term string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(strings.ToLower(line), term) {
			return shorten(line, 70)
		}
	}
	return shorten(text, 70)
}

// findHistory runs the search for what is in the search box, and points the
// list at the results. An empty box goes back to the whole list.
func (m *model) findHistory() {
	term := strings.TrimSpace(m.historyFindIn.Value())
	if term == "" {
		m.historyHits = nil
		m.historyFiles = loadHistoryFileList()
		m.historyCursor = 0
		return
	}
	m.historyHits = searchChats(term)
	files := make([]string, len(m.historyHits))
	for i, h := range m.historyHits {
		files[i] = h.Path
	}
	m.historyFiles = files
	m.historyCursor = 0
}

// hitFor returns the search result of a chat, or -1 when the list is not a
// search result list.
func (m model) hitFor(path string) int {
	for i, h := range m.historyHits {
		if h.Path == path {
			return i
		}
	}
	return -1
}

// clearHistoryFind leaves the search mode and puts the whole list back.
func (m *model) clearHistoryFind() {
	m.historyFind = false
	m.historyFindIn.Blur()
	m.historyFindIn.SetValue("")
	m.historyHits = nil
	m.historyFiles = loadHistoryFileList()
	m.historyCursor = 0
}
