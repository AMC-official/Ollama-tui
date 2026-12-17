package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConsoleSave(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("the home folder is not taken from $HOME on Windows")
	}
	t.Setenv("HOME", t.TempDir())

	m := model{backend: backendOpenRouter}
	m.addUsage(UsageInfo{Prompt: 10, Completion: 5})
	m.consolePrint("hello console")
	m.consoleSave("My Test")

	data, err := os.ReadFile(filepath.Join(consoleLogDir(), "My_Test.json"))
	if err != nil {
		t.Fatalf("the log should be saved: %v", err)
	}
	var log consoleLogFile
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatal(err)
	}
	if log.SavedAt == "" || log.Backend != "OpenRouter" || log.Usage.PromptTokens != 10 || log.Usage.GeneratedTokens != 5 {
		t.Errorf("unexpected log header: %+v", log)
	}
	if len(log.Lines) == 0 || log.Lines[0] != "hello console" {
		t.Errorf("the lines should be saved: %v", log.Lines)
	}
	if last := m.consoleLines[len(m.consoleLines)-1]; !strings.Contains(last, "Saved") {
		t.Errorf("the console should say where it saved: %q", last)
	}

	m.consoleSave("") // without a name it picks one
	if got := recentFiles(consoleLogDir(), 5); len(got) != 2 {
		t.Errorf("expected two logs, got %v", got)
	}
}

func TestConsoleChatRefusals(t *testing.T) {
	last := func(m model) string { return m.consoleLines[len(m.consoleLines)-1] }

	m := model{}
	if cmd := m.consoleChat("   "); cmd != nil || !strings.Contains(last(m), "usage") {
		t.Errorf("an empty prompt should show the usage, got %q", last(m))
	}
	m = model{}
	if cmd := m.consoleChat("hi"); cmd != nil || !strings.Contains(last(m), "No model selected") {
		t.Errorf("without models: %q", last(m))
	}
	m = model{models: []string{"a"}, isThinking: true}
	if cmd := m.consoleChat("hi"); cmd != nil || !strings.Contains(last(m), ":stop") {
		t.Errorf("while chatting: %q", last(m))
	}
	t.Setenv("OPENAI_API_KEY", "") // so the test does not depend on your environment
	m = model{models: []string{"a"}, backend: backendOpenAI}
	if cmd := m.consoleChat("hi"); cmd != nil || !strings.Contains(last(m), "API key") {
		t.Errorf("a cloud model needs a key: %q", last(m))
	}
}

func TestFinishConsoleChat(t *testing.T) {
	m := model{
		backend:  backendOllama,
		models:   []string{"gemma3:4b"},
		ccChan:   make(chan OllamaGenerateRes),
		ccText:   "hello\nworld",
		ccPrompt: "hi",
		ccStart:  time.Now().Add(-2 * time.Second),
		ccFirst:  time.Now().Add(-time.Second),
		ccUsage:  &UsageInfo{Prompt: 12, Completion: 5, TokensPerSec: 25},
	}
	m.finishConsoleChat()
	out := strings.Join(m.consoleLines, "\n")
	for _, want := range []string{"hello", "world", "prompt tokens:     12", "generated tokens:  5", "25.0 tokens/s", "gemma3:4b", "first token after", "total time"} {
		if !strings.Contains(out, want) {
			t.Errorf("the result should contain %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "~") {
		t.Errorf("real counts must not be marked as estimates:\n%s", out)
	}
	if m.ccChan != nil || m.usagePrompt != 12 || m.usageCompletion != 5 {
		t.Errorf("the :chat state should be cleared and the usage counted: %+v", m.lastUsage)
	}

	// Without counts from the server the numbers are estimates.
	e := model{ccChan: make(chan OllamaGenerateRes), ccText: "abcdefgh", ccPrompt: "abcd", ccStart: time.Now()}
	e.finishConsoleChat()
	est := strings.Join(e.consoleLines, "\n")
	if !strings.Contains(est, "generated tokens:  ~2") || !strings.Contains(est, "prompt tokens:     ~1") {
		t.Errorf("estimates should be marked with ~:\n%s", est)
	}
}

func TestCancelConsoleChat(t *testing.T) {
	called := false
	m := model{ccChan: make(chan OllamaGenerateRes), ccCancel: func() { called = true }}
	if !m.cancelConsoleChat() || !called || m.ccChan != nil {
		t.Error("the running :chat should be cancelled")
	}
	if m.cancelConsoleChat() {
		t.Error("a second cancel has nothing to do")
	}
}

func TestConsoleHelpMentionsNewCommands(t *testing.T) {
	help := strings.Join(consoleHelp(), "\n")
	for _, want := range []string{":start", ":chat", ":top", ":save", ":logs"} {
		if !strings.Contains(help, want) {
			t.Errorf("help does not mention %s", want)
		}
	}
	if strings.Contains(help, ":llama") {
		t.Error("the help should keep its secrets")
	}
}
