package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"strings"
)

// updateExplorerKey handles the keys of the explorer screen. The caller has
// checked that the state is stateExplorer.
func (m model) updateExplorerKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	key := msg.(tea.KeyMsg).String()

	// The full description has its own screen. Esc goes back to the list,
	// PgUp/PgDn move the text, g/G jump to the top and the end.
	if m.expDesc {
		switch key {
		case "esc":
			m.expDesc = false
			return m, nil
		case "up", "k":
			m.expDescVP.LineUp(1)
		case "down", "j":
			m.expDescVP.LineDown(1)
		case "pgup":
			m.expDescVP.LineUp(m.expDescVP.Height / 2)
		case "pgdown":
			m.expDescVP.LineDown(m.expDescVP.Height / 2)
		case "g":
			m.expDescVP.GotoTop()
		case "G":
			m.expDescVP.GotoBottom()
		}
		return m, nil
	}

	switch m.expPhase {
	case expLoadingList:
		if key == "esc" {
			m.state = stateSelectModel
			return m, nil
		}
	case expLoadingDetail, expCheckingSize, expCheckingSpace:
		if key == "esc" {
			// Late answers are ignored: the handlers check the phase.
			if m.expPhase == expLoadingDetail {
				m.expPhase = expBrowse
			} else {
				m.expPhase = expTags
			}
			return m, nil
		}
	case expBrowse:
		if m.expTyping {
			switch key {
			case "esc":
				m.expTyping = false
				m.expInput.Blur()
				return m, nil
			case "enter":
				m.expTyping = false
				m.expInput.Blur()
				m.expQuery = strings.TrimSpace(m.expInput.Value())
				m.expCursor = 0
				m.expErr = ""
				m.expPhase = expLoadingList
				return m, fetchExplorerList(m.expQuery)
			case "up":
				m.moveExplorerCursor(-1)
				return m, nil
			case "down":
				m.moveExplorerCursor(1)
				return m, nil
			case "pgup":
				m.moveExplorerCursor(-m.explorerPageSize())
				return m, nil
			case "pgdown":
				m.moveExplorerCursor(m.explorerPageSize())
				return m, nil
			}
			var cmd tea.Cmd
			m.expInput, cmd = m.expInput.Update(msg)
			return m, cmd
		}
		switch key {
		case "esc":
			m.state = stateSelectModel
			return m, nil
		case "/":
			m.expTyping = true
			m.expInput.SetValue(m.expQuery)
			m.expInput.Focus()
			return m, nil
		case "up", "k":
			m.moveExplorerCursor(-1)
		case "down", "j":
			m.moveExplorerCursor(1)
		case "pgup":
			m.moveExplorerCursor(-m.explorerPageSize())
		case "pgdown":
			m.moveExplorerCursor(m.explorerPageSize())
		case "g":
			m.expCursor = 0
		case "G":
			if len(m.expModels) > 0 {
				m.expCursor = len(m.expModels) - 1
			}
		case "d":
			if len(m.expModels) == 0 {
				return m, nil
			}
			mexp := m.expModels[m.expCursor]
			if mexp.Desc == "" {
				return m, nil
			}
			m.expDesc = true
			m.setExpDescContent(mexp)
			return m, nil
		case "r":
			m.expErr = ""
			m.expPhase = expLoadingList
			return m, fetchExplorerList(m.expQuery)
		case "enter":
			if len(m.expModels) == 0 {
				return m, nil
			}
			name := m.expModels[m.expCursor].Name
			m.expDetailName = name
			m.expDetail = nil
			m.expTagCursor = 0
			m.expErr = ""
			m.expPhase = expLoadingDetail
			return m, fetchExplorerDetail(name)
		}
		return m, nil
	case expTags:
		switch key {
		case "esc":
			m.expPhase = expBrowse
			m.expErr = ""
			return m, nil
		case "up", "k":
			m.moveExplorerTagCursor(-1)
		case "down", "j":
			m.moveExplorerTagCursor(1)
		case "pgup":
			m.moveExplorerTagCursor(-m.explorerPageSize())
		case "pgdown":
			m.moveExplorerTagCursor(m.explorerPageSize())
		case "g":
			m.expTagCursor = 0
		case "G":
			if m.expDetail != nil && len(m.expDetail.Tags) > 0 {
				m.expTagCursor = len(m.expDetail.Tags) - 1
			}
		case "d":
			if m.expDetail == nil || m.expDetail.Desc == "" {
				return m, nil
			}
			m.expDesc = true
			m.setExpDescContent(explorerModel{Name: m.expDetail.Name, Desc: m.expDetail.Desc})
			return m, nil
		case "r":
			m.expErr = ""
			m.expPhase = expLoadingDetail
			return m, fetchExplorerDetail(m.expDetailName)
		case "enter":
			if m.expDetail == nil || len(m.expDetail.Tags) == 0 {
				return m, nil
			}
			t := m.expDetail.Tags[m.expTagCursor]
			m.expSelRef = m.expDetailName + ":" + t.Tag
			m.expErr = ""
			m.expPhase = expCheckingSize
			// checkRegistry is the existing manifest check: it returns the
			// exact download size as a pullCheckedMsg.
			return m, checkRegistry(m.expSelRef)
		}
		return m, nil
	case expConfirm:
		switch key {
		case "y", "Y":
			// Only reachable with enough space (or when the space could
			// not be checked at all); expBlocked never gets here.
			return m, m.startExplorerPull()
		case "n", "N", "esc":
			m.expPhase = expTags
			return m, nil
		}
		return m, nil
	case expBlocked:
		switch key {
		case "r", "R":
			m.expPhase = expCheckingSpace
			return m, checkDiskSpaceCmd()
		case "esc":
			m.expPhase = expTags
			return m, nil
		}
		return m, nil
	}
	return m, nil
}

// setExpDescContent remembers which model the description screen is for
// and puts its whole description into the viewport. Callers have checked
// there is a description to show.
func (m *model) setExpDescContent(em explorerModel) {
	m.expDescName = em.Name
	m.expDescText = em.Desc
	w := m.pageInnerWidth()
	if w < 1 {
		w = 1
	}
	if m.width == 0 {
		w = 72 // before the first window-size message: a sensible default
	}
	m.expDescVP.Width = w
	h := m.pageInnerHeight() - 11
	if h < 1 {
		h = 1
	}
	m.expDescVP.Height = h
	m.expDescVP.SetContent(lipgloss.NewStyle().Width(w).Render(em.Desc))
	m.expDescVP.GotoTop()
}

func (m *model) moveExplorerCursor(delta int) {
	if len(m.expModels) == 0 {
		return
	}
	m.expCursor += delta
	if m.expCursor < 0 {
		m.expCursor = 0
	}
	if m.expCursor >= len(m.expModels) {
		m.expCursor = len(m.expModels) - 1
	}
}

func (m *model) moveExplorerTagCursor(delta int) {
	if m.expDetail == nil || len(m.expDetail.Tags) == 0 {
		return
	}
	m.expTagCursor += delta
	if m.expTagCursor < 0 {
		m.expTagCursor = 0
	}
	if m.expTagCursor >= len(m.expDetail.Tags) {
		m.expTagCursor = len(m.expDetail.Tags) - 1
	}
}

// explorerPageSize is how many rows one page key moves in the explorer lists:
// the rows that fit next to the header, the search line and the help text.
func (m model) explorerPageSize() int {
	n := m.pageInnerHeight() - 8
	if n < 1 {
		n = 1
	}
	return n
}

// --- View ---

// keyHelp lays shortcuts out in aligned columns instead of one long
// line. Each pair is {key, what it does}; the key is cyan, the text grey.
// It uses as many columns as fit in width (3, then 2, then 1 per row).
// It lives here but every screen uses it, not only the explorer.
func keyHelp(pairs [][2]string, width int) string {
	if len(pairs) == 0 {
		return ""
	}
	keyStyle := lipgloss.NewStyle().Foreground(colorCyan).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(colorGray)
	cells := make([]string, len(pairs))
	cellW := 0
	for i, p := range pairs {
		cells[i] = keyStyle.Render(p[0]) + " " + descStyle.Render(p[1])
		if cw := lipgloss.Width(cells[i]); cw > cellW {
			cellW = cw
		}
	}
	if width < 1 {
		width = cellW
	}
	cols := 1
	for _, c := range []int{3, 2, 1} {
		if c*cellW+(c-1)*3 <= width {
			cols = c
			break
		}
	}
	if cols == 1 {
		// One column: a long entry gets its own lines, not one line
		// that runs off the right edge.
		lines := make([]string, 0, len(cells))
		for _, cell := range cells {
			lines = append(lines, lipgloss.NewStyle().Width(width).Render(cell))
		}
		return strings.Join(lines, "\n")
	}
	var lines []string
	for i := 0; i < len(cells); i += cols {
		end := i + cols
		if end > len(cells) {
			end = len(cells)
		}
		parts := make([]string, 0, end-i)
		for k := i; k < end; k++ {
			cell := cells[k]
			if k < end-1 { // pad every cell but the last so the columns line up
				cell += strings.Repeat(" ", cellW-lipgloss.Width(cell))
			}
			parts = append(parts, cell)
		}
		lines = append(lines, strings.Join(parts, "   "))
	}
	return strings.Join(lines, "\n")
}
