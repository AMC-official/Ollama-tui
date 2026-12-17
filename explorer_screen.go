package main

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"strings"
)

func (m model) explorerScreen() string {
	gray := lipgloss.NewStyle().Foreground(colorGray)
	red := lipgloss.NewStyle().Foreground(colorRed)
	// innerW is the width left inside the shared pageStyle border.
	innerW := m.pageInnerWidth()
	// The full description gets its own screen: the whole text, scrollable.
	// It replaces the explorer title, so the name is not cut off when the
	// window is short (clampToWindow keeps only the first lines).
	if m.expDesc {
		rows := []string{aiLabelStyle.Render(shorten(m.expDescName, innerW)), ""}
		if m.expDescText != "" {
			vp := m.expDescVP
			vp.Width = innerW
			vp.Height = m.pageInnerHeight() - 6
			if vp.Height < 1 {
				vp.Height = 1
			}
			if vp.YOffset > 0 {
				first := vp.YOffset
				if first > vp.TotalLineCount() {
					first = vp.TotalLineCount()
				}
				rows = append(rows, gray.Render(fmt.Sprintf("(%d more lines above)", first)))
				vp.Height--
				if vp.Height < 1 {
					vp.Height = 1
				}
			}
			rows = append(rows, vp.View())
		} else {
			rows = append(rows, "No description to show.")
		}
		rows = append(rows, "", keyHelp([][2]string{
			{"j/k", "scroll"}, {"PgUp/PgDn", "page"}, {"g/G", "top/end"},
			{"Esc", "back"},
		}, innerW))
		return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
	}

	rows := []string{
		aiLabelStyle.Render("Ollama Library Explorer"),
		"",
	}
	escHelp := keyHelp([][2]string{{"Esc", "cancel"}}, innerW)

	switch m.expPhase {
	case expLoadingList:
		rows = append(rows, "Loading the library from ollama.com...", "", escHelp)
	case expLoadingDetail:
		rows = append(rows, "Loading the tags of "+m.expDetailName+"...", "", escHelp)
	case expCheckingSize:
		rows = append(rows, "Checking the size of "+m.expSelRef+" in the library...", "", escHelp)
	case expCheckingSpace:
		rows = append(rows, "Checking the free disk space...", "", escHelp)
	case expBrowse:
		if m.expTyping {
			rows = append(rows, "Search: "+m.expInput.View())
		} else if m.expQuery != "" {
			rows = append(rows, gray.Render("Search: "+m.expQuery))
		} else {
			rows = append(rows, gray.Render("Popular models"))
		}
		rows = append(rows, "")
		if m.expErr != "" {
			rows = append(rows, red.Render("✗ "+m.expErr), "")
		}
		if len(m.expModels) == 0 {
			rows = append(rows, "No models to show.", "", keyHelp([][2]string{
				{"/", "search"}, {"r", "try again"}, {"Esc", "back"},
			}, innerW))
			break
		}
		items := make([]string, len(m.expModels))
		lineW := innerW - 2 // 2 for the "> " cursor of the list
		for i, em := range m.expModels {
			meta := ""
			if em.Pulls != "" {
				meta += em.Pulls + " pulls · "
			}
			if len(em.Params) > 0 {
				meta += strings.Join(em.Params, ", ") + " · "
			}
			if em.Tags > 0 {
				meta += fmt.Sprintf("%d tags", em.Tags)
			}
			s := em.Name
			if meta != "" {
				s += " (" + meta + ")"
			}
			items[i] = shorten(s, lineW)
		}
		// The marked model's whole description shows under the list, with
		// no part of it cut off. The list gets what is left; if the window
		// is too small for both, the description gives way and only its
		// first line shows. Press d for the full description screen.
		// The whole description of the marked model goes under the list.
		// It takes the lines it needs; the list shows what is left (at
		// least one row). A tiny window cannot show both: then only
		// the first line shows, and d opens the full description.
		selected := m.expModels[m.expCursor]
		fullDesc := ""
		descRows := 0
		if selected.Desc != "" {
			fullDesc = lipgloss.NewStyle().Width(innerW).Render(selected.Desc)
			descRows = lipgloss.Height(fullDesc)
		}
		minList := 1
		budget := m.pageInnerHeight() - 10 // title, search, help and blanks
		if budget < minList+2 {
			budget = minList + 2
		}
		if descRows > 0 && descRows+2 > budget-minList {
			lines := strings.Split(fullDesc, "\n")
			if len(lines) > budget-minList-2 {
				lines = lines[:budget-minList-2]
			}
			fullDesc = strings.Join(lines, "\n")
			descRows = len(lines)
		}
		previewRows := 0
		if selected.Desc != "" {
			previewRows = 2 + descRows // blank line, name, description
		}
		rows = append(rows, m.renderScrollableList(items, m.expCursor, budget-previewRows))
		if selected.Desc != "" {
			if previewRows-descRows > 1 {
				rows = append(rows, "", aiLabelStyle.Render(shorten(selected.Name, innerW)), fullDesc)
			} else {
				rows = append(rows, fullDesc)
			}
		}
		rows = append(rows, "", keyHelp([][2]string{
			{"j/k", "move"}, {"PgUp/PgDn", "page"}, {"g/G", "first/last"},
			{"Enter", "open"}, {"d", "full description"}, {"/", "search"},
			{"r", "reload"}, {"Esc", "back"},
		}, innerW))
	case expTags:
		if m.expDetail == nil {
			rows = append(rows, "No model selected.")
			break
		}
		d := m.expDetail
		rows = append(rows, aiLabelStyle.Render(d.Name))
		if d.Desc != "" {
			rows = append(rows, lipgloss.NewStyle().Width(innerW).Render(d.Desc))
		}
		// Each tag gets its own lines (name, parameters, quantization
		// and size). A value that starts with / was read from the tag
		// name: the parameter or quantization is part of the name, or
		// the name has no such part and the value is "-". The note
		// under the list says so when the window is tall enough.
		rows = append(rows, gray.Render(fmt.Sprintf("%d tags", len(d.Tags))))
		note := gray.Render(shorten("Note: a value with / comes from the tag name and can be wrong.", innerW))
		// A very small window cannot fit the note and the whole
		// marked block; the note is hidden then, on purpose. The
		// full note is still there at normal sizes.
		if innerW < 40 || m.height < 32 {
			note = ""
		}
		if m.expErr != "" {
			rows = append(rows, red.Render("✗ "+m.expErr), "")
		}
		before := 0
		for _, r := range rows {
			before += lipgloss.Height(r)
		}
		helpText := keyHelp([][2]string{
			{"j/k", "move"}, {"PgUp/PgDn", "page"}, {"g/G", "first/last"},
			{"Enter", "download"}, {"d", "full description"}, {"r", "reload"},
			{"Esc", "back"},
		}, innerW)
		after := 1 + lipgloss.Height(note) + lipgloss.Height(helpText) // blank, note, help
		if m.statusLine() != "" {
			after += 2 // blank line and the status line at the end
		}
		if note == "" {
			after -= lipgloss.Height(note) + 1 // only the blank line stays
		}
		listBudget := m.pageInnerHeight() - before - after
		// The list is the only tag display: the marked tag is bold and
		// carries the full "model:tag" name, so no second block is
		// needed below it.
		rows = append(rows, m.renderExplorerTagList(d, m.expTagCursor, listBudget, innerW-2))
		if note != "" {
			rows = append(rows, "", note)
		}
		rows = append(rows, helpText)
	case expConfirm:
		_, need := enoughSpace(m.expSize, m.expFree)
		var b strings.Builder
		b.WriteString(fmt.Sprintf("Download %s?\n", m.expSelRef))
		b.WriteString(fmt.Sprintf("Size: %s\n", humanBytes(m.expSize)))
		if m.expFreeErr != "" {
			b.WriteString(fmt.Sprintf("Free space could not be checked (%s). The download may fail if the disk is full.\n", m.expFreeErr))
		} else {
			b.WriteString(fmt.Sprintf("Free space here: %s (needs %s, includes a 10%% buffer)\n", humanBytes(m.expFree), humanBytes(need)))
		}
		if m.isLocalHost() {
			if w := memoryWarning(m.expSize, m.expMemFree, 0); w != "" {
				b.WriteString(w + "\n")
			}
		} else {
			b.WriteString(fmt.Sprintf("Note: %s is not this machine, so this free-space check is for this machine only.\n", m.host))
		}
		b.WriteString("Download it?")
		rows = append(rows, lipgloss.NewStyle().Foreground(colorGreen).Bold(true).Render(b.String()), "", keyHelp([][2]string{
			{"y", "download"}, {"n/Esc", "back"},
		}, innerW))
	case expBlocked:
		_, need := enoughSpace(m.expSize, m.expFree)
		msg := fmt.Sprintf("Not enough disk space. Required: %s, Available: %s. Please free up space.",
			humanBytes(need), humanBytes(m.expFree))
		var b strings.Builder
		b.WriteString(red.Bold(true).Render(msg))
		b.WriteString(fmt.Sprintf("\nModel: %s (%s)", m.expSelRef, humanBytes(m.expSize)))
		if m.isLocalHost() {
			if w := memoryWarning(m.expSize, m.expMemFree, 0); w != "" {
				b.WriteString("\n" + w)
			}
		} else {
			b.WriteString(fmt.Sprintf("\nNote: %s is not this machine, so this free-space check is for this machine only.", m.host))
		}
		rows = append(rows, b.String(), "", keyHelp([][2]string{
			{"r", "check again"}, {"Esc", "back"},
		}, innerW))
	}

	if sl := m.statusLine(); sl != "" && m.expPhase != expBrowse {
		rows = append(rows, "", sl)
	}
	return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
}

// tagValue packs one labelled value of a tag for explorerTagBlock.
// fromName marks a value that was read from the tag name (parameters
// and quantization): its lines start with / in the block.
type tagValue struct {
	label    string
	value    string
	fromName bool
}

// tagValues lists the tag's fields in order: name, parameters,
// quantization, size, then context when the site gives it. A missing
// value still gets its line, shown as "-". Size and context come from
// the site; parameters and quantization are read from the tag name.
func tagValues(t explorerTag, fullName string) []tagValue {
	vals := []tagValue{{label: "Name", value: fullName}}
	params := t.Params
	if params == "" {
		params = "-"
	}
	vals = append(vals, tagValue{label: "Parameters", value: params, fromName: true})
	quant := t.Quant
	if quant == "" {
		quant = "-"
	}
	vals = append(vals, tagValue{label: "Quantization", value: quant, fromName: true})
	size := t.SizeStr
	if size == "" {
		size = "-"
	}
	vals = append(vals, tagValue{label: "Size", value: size})
	if t.Context != "" {
		vals = append(vals, tagValue{label: "Context", value: t.Context})
	}
	return vals
}

// explorerTagBlock renders one tag as one line per field, each line
// truncated by its own field length so a long value never pushes the
// others off screen. Lines with fromName start with /, the mark the
// caller explains in the note above the list. fullName is the name for
// the selected tag (model:tag); the list passes the bare tag.
func explorerTagBlock(t explorerTag, fullName string, width int) string {
	if width < 8 {
		width = 8
	}
	gray := lipgloss.NewStyle().Foreground(colorGray)
	vals := tagValues(t, fullName)
	lines := make([]string, len(vals))
	for i, v := range vals {
		// A / before the value marks a value read from the tag name.
		if v.fromName {
			v.value = "/" + v.value
		}
		// The value itself is cut to the space that is left on its
		// line, so a long value never runs past the border.
		valW := width - len(v.label) - 2
		if valW < 1 {
			valW = 1
		}
		lines[i] = gray.Render(v.label+": ") + shorten(v.value, valW)
	}
	return strings.Join(lines, "\n")
}
