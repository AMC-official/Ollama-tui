package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// --- Last chat: saved after every reply, offered again at start-up ---
//
// A chat is kept by hand with Shift+J. This is different: the app writes the
// open chat to one file after each reply, so a crash, a closed terminal or a
// full disk does not lose the whole talk. The next run offers it back.

// savedSession is what the file holds.
type savedSession struct {
	SavedAt  time.Time     `json:"saved_at"`
	Backend  string        `json:"backend"`
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
}

// sessionPath is the file the open chat is kept in. It sits next to the saved
// chats, not inside historyDir, so the history browser does not list it.
func sessionPath() string { return filepath.Join(dataDir(), "session.json") }

// saveSession writes the open chat to disk. It never reports an error: a
// failed auto-save must not stop a reply. The file is written under a
// temporary name first and then renamed, so a crash cannot leave half a file.
func (m model) saveSession() {
	if len(m.messages) == 0 {
		return
	}
	s := savedSession{
		SavedAt:  time.Now(),
		Backend:  m.backend,
		Model:    m.currentModelName(),
		Messages: append([]ChatMessage(nil), m.messages...),
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	path := sessionPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
	}
}

// clearSession forgets the saved chat (the user started a new one).
func clearSession() { os.Remove(sessionPath()) }

// loadSession reads the file. A missing or broken file is an error, and the
// app then simply starts a fresh chat.
func loadSession() (*savedSession, error) {
	data, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil, err
	}
	var s savedSession
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// sessionMessages counts the messages that are not notes from the app itself.
func sessionMessages(msgs []ChatMessage) int {
	n := 0
	for _, msg := range msgs {
		switch msg.Role {
		case "user", "AI", "assistant", "tool":
			n++
		}
	}
	return n
}

// sessionFor returns the saved chat when it is worth offering: same backend
// and model, and a real talk of at least two messages. It returns nil in every
// other case.
func (m model) sessionFor() *savedSession {
	s, err := loadSession()
	if err != nil || s == nil {
		return nil
	}
	if s.Backend != m.backend || s.Model != m.currentModelName() {
		return nil
	}
	if sessionMessages(s.Messages) < 2 {
		return nil
	}
	return s
}

// when is the short "how old" text for the resume screen.
func (s savedSession) when() string {
	if s.SavedAt.IsZero() {
		return "an earlier run"
	}
	d := time.Since(s.SavedAt)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	}
	return s.SavedAt.Format("2006-01-02 15:04")
}
