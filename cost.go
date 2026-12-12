package main

import (
	"fmt"
	"strconv"
	"strings"
)

// --- What a run costs ---
//
// Cloud models charge by the token, and a wrong model or a long chat costs
// real money. The servers report the token counts; the prices are yours to
// set, because they change and differ per model. With a price set, :cost shows
// what this run cost so far, and with a budget set the app says so once when
// the run passes it. Nothing is ever stopped: only a note is added.

// sessionCost is what this run cost so far, from the prices the user set.
func (m model) sessionCost() float64 {
	return float64(m.usagePrompt)/1e6*m.config.PriceInPerM +
		float64(m.usageCompletion)/1e6*m.config.PriceOutPerM
}

// costOf is what one reply cost, from the same prices.
func (m model) costOf(u UsageInfo) float64 {
	return float64(u.Prompt)/1e6*m.config.PriceInPerM +
		float64(u.Completion)/1e6*m.config.PriceOutPerM
}

// pricesSet reports whether the user gave a price at all.
func (m model) pricesSet() bool {
	return m.config.PriceInPerM > 0 || m.config.PriceOutPerM > 0
}

// money writes an amount of dollars with enough decimals to be useful.
func money(v float64) string {
	if v >= 1 {
		return fmt.Sprintf("$%.2f", v)
	}
	return fmt.Sprintf("$%.4f", v)
}

// costText is the one-line cost of this run, or "" when no prices are set.
func (m model) costText() string {
	if !m.pricesSet() {
		return ""
	}
	return money(m.sessionCost())
}

// checkBudget adds one note when the run passes the budget. It is called
// after every counted reply, and it never stops anything.
func (m *model) checkBudget() {
	if m.config.BudgetUSD <= 0 || m.budgetWarned || !m.pricesSet() {
		return
	}
	spent := m.sessionCost()
	if spent < m.config.BudgetUSD {
		return
	}
	m.budgetWarned = true
	m.messages = append(m.messages, ChatMessage{Role: "System", Content: fmt.Sprintf(
		"This run passed your budget: about %s of %s (from your prices). The chat goes on; :price and :budget change the numbers.",
		money(spent), money(m.config.BudgetUSD))})
	m.updateViewport()
}

// consoleCost shows the token totals and what they cost, and the budget.
func (m *model) consoleCost() {
	m.consolePrint(fmt.Sprintf("Tokens in this run: %d in, %d out (%d calls)",
		m.usagePrompt, m.usageCompletion, m.usageReplies))
	if !m.pricesSet() {
		m.consolePrint("No prices set, so no cost is shown. Set them with :price <in> <out>, in dollars per million tokens.")
		m.consolePrint("Example: :price 3 15 (a model that charges $3 per million input tokens and $15 per million output tokens).")
		return
	}
	m.consolePrint(fmt.Sprintf("Prices: %s per million in, %s per million out (yours, set with :price)",
		money(m.config.PriceInPerM), money(m.config.PriceOutPerM)))
	m.consolePrint("Cost of this run (an estimate from your prices): " + money(m.sessionCost()))
	if m.config.BudgetUSD > 0 {
		m.consolePrint("Budget for this run: " + money(m.config.BudgetUSD) + " (set with :budget)")
	} else {
		m.consolePrint("No budget set. :budget 2 sets one for this run.")
	}
}

// consolePrice shows or sets the prices: :price <in> <out>, or :price clear.
func (m *model) consolePrice(arg string) {
	fields := strings.Fields(arg)
	if len(fields) == 0 {
		if !m.pricesSet() {
			m.consolePrint("No prices set. Use :price <in> <out>, in dollars per million tokens.")
			return
		}
		m.consolePrint(fmt.Sprintf("In: %s per million, out: %s per million.",
			money(m.config.PriceInPerM), money(m.config.PriceOutPerM)))
		return
	}
	if strings.EqualFold(fields[0], "clear") || strings.EqualFold(fields[0], "off") {
		m.config.PriceInPerM, m.config.PriceOutPerM = 0, 0
		m.config.BudgetUSD = 0
		m.budgetWarned = false
		saveConfig(m.config)
		m.consolePrint("✓ Prices and budget cleared.")
		return
	}
	if len(fields) != 2 {
		m.consolePrint("Use :price <in> <out>, for example :price 3 15. Both are dollars per million tokens.")
		return
	}
	in, errIn := strconv.ParseFloat(fields[0], 64)
	out, errOut := strconv.ParseFloat(fields[1], 64)
	if errIn != nil || errOut != nil || in < 0 || out < 0 {
		m.consolePrint("Those prices are not numbers. Use for example :price 3 15.")
		return
	}
	m.config.PriceInPerM, m.config.PriceOutPerM = in, out
	saveConfig(m.config)
	m.consolePrint(fmt.Sprintf("✓ Prices saved: %s per million in, %s per million out.", money(in), money(out)))
	if t := m.costText(); t != "" {
		m.consolePrint("This run so far: " + t)
	}
}

// consoleBudget shows or sets the warning point for this run.
func (m *model) consoleBudget(arg string) {
	fields := strings.Fields(arg)
	if len(fields) == 0 {
		if m.config.BudgetUSD <= 0 {
			m.consolePrint("No budget set. Use :budget 2 for a warning at $2 of estimated cost.")
			return
		}
		m.consolePrint("Budget for this run: " + money(m.config.BudgetUSD) + ". A note is added once when the estimate passes it.")
		return
	}
	if strings.EqualFold(fields[0], "clear") || strings.EqualFold(fields[0], "off") {
		m.config.BudgetUSD = 0
		m.budgetWarned = false
		saveConfig(m.config)
		m.consolePrint("✓ Budget cleared.")
		return
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v <= 0 {
		m.consolePrint("That is not an amount. Use for example :budget 2.")
		return
	}
	m.config.BudgetUSD = v
	m.budgetWarned = false
	saveConfig(m.config)
	m.consolePrint("✓ Budget set to " + money(v) + ".")
	if !m.pricesSet() {
		m.consolePrint("Set the prices too (:price <in> <out>), otherwise no cost can be worked out.")
	}
}
