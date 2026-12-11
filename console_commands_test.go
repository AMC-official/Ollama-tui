package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lastLine(m model) string { return m.consoleLines[len(m.consoleLines)-1] }

// isolate points the home and config folders at a temporary folder, so that
// tests that save things never touch the real ones.
func isolate(t *testing.T) {
	t.Helper()
	if os.PathSeparator == '\\' {
		t.Skip("the home and config folders are not taken from $HOME on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
}

func TestConsoleColorsToggle(t *testing.T) {
	m := model{}
	m.consoleColors("off")
	if !m.plainTokens {
		t.Error("off should switch the colours off")
	}
	m.consoleColors("on")
	if m.plainTokens {
		t.Error("on should switch them on")
	}
	m.consoleColors("")
	if !m.plainTokens {
		t.Error("no argument toggles")
	}
	m.consoleColors("weird")
	if !m.plainTokens || !strings.Contains(lastLine(m), "usage") {
		t.Errorf("a bad argument should only show the usage, got %q", lastLine(m))
	}
}

func TestConsoleLimitsToggle(t *testing.T) {
	limitsDisabled.Store(false)
	defer limitsDisabled.Store(false)
	m := model{}

	// No argument only shows the state; it must not change it.
	m.consoleLimits("")
	if limitsDisabled.Load() || !strings.Contains(lastLine(m), "Limits are on") {
		t.Errorf("on by default and :limits should only report it, got %q", lastLine(m))
	}
	m.consoleLimits("off")
	if !limitsDisabled.Load() || !strings.Contains(strings.Join(m.consoleLines, "\n"), "Limits are off") {
		t.Errorf("off should turn the limits off, got %q", lastLine(m))
	}
	m.consoleLimits("")
	if !limitsDisabled.Load() {
		t.Error("no argument must not toggle back on")
	}
	m.consoleLimits("on")
	if limitsDisabled.Load() || !strings.Contains(lastLine(m), "Limits are on") {
		t.Errorf("on should turn the limits back on, got %q", lastLine(m))
	}
	m.consoleLimits("weird")
	if limitsDisabled.Load() || !strings.Contains(lastLine(m), "usage") {
		t.Errorf("a bad argument should only show the usage, got %q", lastLine(m))
	}
	// Only on/off are accepted; other words change nothing.
	for _, word := range []string{"disable", "enabled", "yes", "0", "1"} {
		m.consoleLimits(word)
		if limitsDisabled.Load() || !strings.Contains(lastLine(m), "usage") {
			t.Errorf("%q should only show the usage, got %q", word, lastLine(m))
		}
	}

	// The toggle must reach the actual caps.
	limitsDisabled.Store(true)
	if _, err := evalExpr(strings.Repeat("1+", maxExprLen) + "1"); err != nil {
		t.Errorf("with the limits off a long expression should work, got %v", err)
	}
	if _, err := evalExpr(strings.Repeat("(", 100) + "1" + strings.Repeat(")", 100)); err != nil {
		t.Errorf("with the limits off deep nesting should work, got %v", err)
	}
	limitsDisabled.Store(false)
	if _, err := evalExpr(strings.Repeat("1", maxExprLen+1)); err == nil {
		t.Error("with the limits on a long expression should fail again")
	}
}

func TestConsoleChatWithoutPromptDumpsTheChat(t *testing.T) {
	m := model{plainTokens: true, messages: []ChatMessage{{Role: "You", Content: "hello"}}}
	if cmd := m.runConsole("chat"); cmd != nil {
		t.Error("the dump needs no background work")
	}
	out := strings.Join(m.consoleLines, "\n")
	if !strings.Contains(out, "[1] you") || !strings.Contains(out, "hello") {
		t.Errorf(":chat without a prompt should print the conversation:\n%s", out)
	}

	m.runConsole("ctx")
	if !strings.Contains(strings.Join(m.consoleLines, "\n"), "Total:") {
		t.Error(":ctx should print the total")
	}
	m.runConsole("dump full")
	m.runConsole("colors off")
	if !m.plainTokens {
		t.Error(":colors off should work through the console")
	}
}

func TestConsoleHelpListsTheNewCommands(t *testing.T) {
	help := strings.Join(consoleHelp(), "\n")
	for _, want := range []string{":dump", ":ctx", ":colors", ":images", ":view", ":copy", ":export", ":limits", ":set", ":system"} {
		if !strings.Contains(help, want) {
			t.Errorf("help does not mention %s", want)
		}
	}
}
