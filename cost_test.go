package main

import (
	"strings"
	"testing"
)

// The cost comes from the token counts and the prices the user set: dollars
// per million tokens.
func TestSessionCost(t *testing.T) {
	m := model{}
	m.config.PriceInPerM = 3
	m.config.PriceOutPerM = 15
	m.addUsage(UsageInfo{Prompt: 1000, Completion: 2000})

	want := 1000.0/1e6*3 + 2000.0/1e6*15
	if got := m.sessionCost(); got != want {
		t.Errorf("cost = %v, want %v", got, want)
	}
	if got := m.costOf(UsageInfo{Prompt: 1e6, Completion: 1e6}); got != 18 {
		t.Errorf("costOf = %v, want 18", got)
	}
	if m.costText() == "" {
		t.Error("a price is set, so a cost should show")
	}
}

// With no prices set there is no cost to show, and no budget note.
func TestNoPricesNoCost(t *testing.T) {
	m := model{}
	m.config.BudgetUSD = 1
	m.addUsage(UsageInfo{Prompt: 5000, Completion: 5000})

	if m.costText() != "" {
		t.Errorf("cost = %q, want nothing", m.costText())
	}
	for _, msg := range m.messages {
		if strings.Contains(msg.Content, "budget") {
			t.Errorf("a note was added without prices: %q", msg.Content)
		}
	}
}

// Passing the budget adds one note, and only one.
func TestBudgetNoteOnce(t *testing.T) {
	m := model{}
	m.config.PriceInPerM = 10
	m.config.PriceOutPerM = 10
	m.config.BudgetUSD = 1 // reached after 100,000 tokens
	m.addUsage(UsageInfo{Prompt: 1000, Completion: 1000})

	if len(m.messages) != 0 {
		t.Fatalf("a note came too early: %+v", m.messages)
	}
	m.addUsage(UsageInfo{Prompt: 100000, Completion: 0})
	if len(m.messages) != 1 || !strings.Contains(m.messages[0].Content, "budget") {
		t.Fatalf("messages = %+v, want one budget note", m.messages)
	}
	m.addUsage(UsageInfo{Prompt: 100000, Completion: 0})
	if len(m.messages) != 1 {
		t.Errorf("the note should come once, got %+v", m.messages)
	}
}

// :price and :budget read numbers, keep them, and refuse nonsense.
func TestConsolePriceAndBudget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	m := model{}

	m.runConsole("price 3 15")
	if m.config.PriceInPerM != 3 || m.config.PriceOutPerM != 15 {
		t.Errorf("prices = %v / %v", m.config.PriceInPerM, m.config.PriceOutPerM)
	}
	m.runConsole("budget 2.5")
	if m.config.BudgetUSD != 2.5 {
		t.Errorf("budget = %v", m.config.BudgetUSD)
	}

	m.runConsole("price free")
	if m.config.PriceInPerM != 3 || m.config.PriceOutPerM != 15 {
		t.Errorf("a bad price changed the saved one: %v / %v", m.config.PriceInPerM, m.config.PriceOutPerM)
	}
	m.runConsole("budget -4")
	if m.config.BudgetUSD != 2.5 {
		t.Errorf("a bad budget changed the saved one: %v", m.config.BudgetUSD)
	}

	m.runConsole("price clear")
	if m.config.PriceInPerM != 0 || m.config.PriceOutPerM != 0 {
		t.Errorf("prices = %v / %v after clear", m.config.PriceInPerM, m.config.PriceOutPerM)
	}
}
