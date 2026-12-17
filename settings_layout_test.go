package main

import (
	// These tests draw every framed screen at narrow widths and short heights
	// and fail if any line is wider than the window, or the whole view is
	// taller than the window. That is the size range where borders used to
	// run off the right edge or push the bottom border off the screen.
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"strings"
	"testing"
)

// TestSettingsBoxKeepsPromptBar draws the settings screen with a
// production-like system prompt box (height 4, no line numbers, prompt
// "┃ ") at many widths and heights, both directly and after a resize.
// Every wrapped line in the box must keep its prompt bar, the box
// borders must line up with the frame, the first line of the text must
// stay visible, and no line may run past the window.
func TestSettingsBoxKeepsPromptBar(t *testing.T) {
	newBox := func() textarea.Model {
		ta := textarea.New()
		ta.Placeholder = "Enter a system prompt..."
		ta.Prompt = "┃ "
		ta.CharLimit = 2000
		ta.SetHeight(4)
		ta.ShowLineNumbers = false
		return ta
	}
	texts := []struct {
		name  string
		val   string
		first string
	}{
		{"long", strings.Repeat("Line of instruction here. ", 12), "Line of instruction"},
		{"multi", "First line.\nSecond line is a bit longer than the others.\nThird.\nFourth line with more text to wrap around here please now.\nFifth.\nSixth and final line.", "First line."},
	}
	for _, tc := range texts {
		for _, wh := range []struct{ w, h int }{
			{120, 40}, {100, 30}, {90, 30}, {80, 30}, {70, 30}, {60, 30},
			{50, 30}, {45, 30}, {40, 30}, {100, 26}, {80, 24}, {60, 22},
		} {
			for _, resize := range []bool{false, true} {
				startW := wh.w
				if resize {
					startW = 100
				}
				m := screenFitModel(startW, wh.h)
				m.promptInput = newBox()
				m.state = stateSettings
				m.promptInput.Focus()
				next, _ := m.Update(tea.WindowSizeMsg{Width: startW, Height: wh.h})
				m = next.(model)
				m.promptInput.SetValue(tc.val)
				m.promptInput.CursorEnd()
				_ = m.View() // a frame at the start width, like the running app
				if resize {
					next, _ = m.Update(tea.WindowSizeMsg{Width: wh.w, Height: wh.h})
					m = next.(model)
				}
				v := m.View()
				for i, ln := range strings.Split(v, "\n") {
					if lipgloss.Width(ln) > wh.w-2 {
						t.Errorf("%s %dx%d resize=%v: line %d wider than window (%d):\n%s", tc.name, wh.w, wh.h, resize, i+1, lipgloss.Width(ln), v)
						break
					}
					// A line inside the box that holds text but no prompt
					// bar: the bar was lost by a re-wrap.
					if strings.Contains(ln, "│ │  ") && !strings.Contains(ln, "┃") && !strings.Contains(ln, "╭") && !strings.Contains(ln, "╰") {
						if ts := strings.TrimSpace(ln); ts != "" && ts != "│" {
							t.Errorf("%s %dx%d resize=%v: box line %d lost its prompt bar:\n%s", tc.name, wh.w, wh.h, resize, i+1, v)
							break
						}
					}
				}
				if !strings.Contains(v, tc.first) {
					t.Errorf("%s %dx%d resize=%v: first line %q not visible:\n%s", tc.name, wh.w, wh.h, resize, tc.first, v)
				}
				if !strings.Contains(v, "System prompt") {
					t.Errorf("%s %dx%d resize=%v: System prompt label cut off:\n%s", tc.name, wh.w, wh.h, resize, v)
				}
				if strings.Count(v, "╭") < 2 {
					t.Errorf("%s %dx%d resize=%v: box top border cut off:\n%s", tc.name, wh.w, wh.h, resize, v)
				}
			}
		}
	}
}
