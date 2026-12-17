package main

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"strings"
)

// renderExplorerTagList shows the tag blocks around the marked tag,
// keeping the first block that fits whole on screen: the block above
// the mark is cut at the bottom only when the mark sits in the middle
// of its block, so a tag name can be cut but its fields are not
// scrambled. The "more" lines above and below count against the
// budget, like renderScrollableList.
func (m model) renderExplorerTagList(d *explorerDetail, cursor int, budget int, width int) string {
	tags := d.Tags
	if len(tags) == 0 {
		return ""
	}
	if budget < 1 {
		budget = 1
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(tags) {
		cursor = len(tags) - 1
	}
	blocks := make([]string, len(tags))
	heights := make([]int, len(tags))
	for i, t := range tags {
		name := t.Tag
		if i == cursor {
			name = d.Name + ":" + t.Tag
		}
		blocks[i] = explorerTagBlock(t, name, width)
		h := lipgloss.Height(blocks[i])
		if h < 1 {
			h = 1
		}
		heights[i] = h + 1 // the block plus the blank line below it
	}
	// The window follows the mark: from the first tag, whole blocks
	// that fit, plus any earlier whole block that fits with the room
	// that is left. When later tags would not fit, earlier tags take
	// their place, so the marked tag is always shown complete (budget
	// permitting). When the whole list fits, show all of it.
	start := cursor
	if cursor == 0 {
		sum := 0
		for _, h := range heights {
			sum += h
		}
		sum -= 1           // the last block needs no blank line below it
		if sum <= budget { // fits whole: show all tags
			var b strings.Builder
			for i := range tags {
				mark := " "
				if i == cursor {
					mark = ">"
				}
				writeTagBlock(&b, blocks[i], i == cursor, mark)
			}
			return strings.TrimRight(b.String(), "\n")
		}
	}
	// First pass from the mark: whole blocks below the mark that fit.
	// heights already include the blank line below each block, so a
	// block is taken whole only when needed plus its blank line (and
	// the "more" line, when more tags follow) fits.
	endBelow := cursor
	usedBelow := 0
	for i := cursor; i < len(tags); i++ {
		need := usedBelow + heights[i]
		if i+1 < len(tags) {
			need++ // one line for "more" below
		}
		if i == cursor && need > budget {
			// The marked block alone is taller than the budget:
			// the cut below shows its first lines, never scrambled.
			endBelow = cursor
			usedBelow = budget
			break
		}
		if need > budget {
			break
		}
		usedBelow = need
		endBelow = i
	}
	// Second pass above the mark: whole blocks that fit with the room
	// that is left below it. When the marked block alone does not fit
	// (usedBelow == budget), no earlier block fits either.
	showAbove := budget >= 3
	start = cursor
	if showAbove && cursor > 0 {
		rem := budget - usedBelow
		if endBelow+1 < len(tags) {
			rem-- // one line for "more" below
		}
		for i := cursor - 1; i >= 0; i-- {
			need := heights[i] // block plus its blank line below
			if i < start && start > 0 {
				need++ // "more" line above a new first block
			}
			if need > rem {
				break
			}
			start = i
			rem -= need
		}
	}
	// Total height of the shown window, for cutting an over-tall
	// marked block (a very short window) to its first lines.
	used := usedBelow
	for i := start; i < cursor; i++ {
		used += heights[i]
	}
	if start > 0 && showAbove {
		used++
	}
	last := blocks[endBelow]
	if need := budget - used + 1; endBelow == cursor && usedBelow >= budget && need < lipgloss.Height(last) {
		// The marked block alone was taller than the budget: keep
		// its first complete lines (heights add a blank line).
		if need < 1 {
			need = 1
		}
		parts := strings.Split(last, "\n")
		if need < len(parts) {
			parts = parts[:need]
		}
		last = strings.Join(parts, "\n")
	}
	var b strings.Builder
	if start > 0 && showAbove {
		b.WriteString(fmt.Sprintf("  \u2191 (%d more)\n", start))
	}
	for i := start; i <= endBelow; i++ {
		mark := " "
		bold := false
		if i == cursor {
			mark = ">"
			bold = true
		}
		blk := blocks[i]
		if i == endBelow && i == cursor {
			blk = last
		}
		writeTagBlock(&b, blk, bold, mark)
	}
	if endBelow+1 < len(tags) {
		b.WriteString(fmt.Sprintf("  \u2193 (%d more)\n", len(tags)-endBelow-1))
	}
	return strings.TrimRight(b.String(), "\n")
}

// writeTagBlock writes one tag block with the " >" or "  " mark on its
// first line and bold applied to every line of the marked tag.
func writeTagBlock(b *strings.Builder, blk string, bold bool, mark string) {
	for j, ln := range strings.Split(blk, "\n") {
		prefix := "  "
		if j == 0 {
			prefix = mark + " "
		}
		if bold {
			ln = lipgloss.NewStyle().Bold(true).Render(ln)
		}
		b.WriteString(prefix + ln + "\n")
	}
}
