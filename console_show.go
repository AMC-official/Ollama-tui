package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) consoleModels(filter string) tea.Cmd {
	filter = strings.ToLower(strings.TrimSpace(filter))

	if m.isCloud() {
		var lines []string
		shown := 0
		for _, id := range m.models {
			if filter != "" && !strings.Contains(strings.ToLower(id), filter) {
				continue
			}
			shown++
			if len(lines) < 100 {
				info := m.cloudInfo[id]
				abilities := ""
				if info.Vision {
					abilities += " vision"
				}
				if info.Tools {
					abilities += " tools"
				}
				if info.Thinking {
					abilities += " reasoning"
				}
				lines = append(lines, fmt.Sprintf("  %-48s %8d ctx %s", id, info.Context, abilities))
			}
		}
		m.consolePrint(fmt.Sprintf("%d models (%s):", shown, backendLabel(m.backend)))
		m.consolePrint(lines...)
		if shown > len(lines) {
			m.consolePrint(fmt.Sprintf("  ... and %d more. Narrow it down with :models <text>", shown-len(lines)))
		}
		return nil
	}

	host := m.host
	return func() tea.Msg {
		var tags struct {
			Models []struct {
				Name    string `json:"name"`
				Size    int64  `json:"size"`
				Details struct {
					ParameterSize     string `json:"parameter_size"`
					QuantizationLevel string `json:"quantization_level"`
				} `json:"details"`
			} `json:"models"`
		}
		if err := httpJSON("GET", host+"/api/tags", nil, &tags); err != nil {
			return consoleOutMsg{[]string{"✗ " + err.Error()}}
		}
		lines := []string{}
		for _, t := range tags.Models {
			if filter != "" && !strings.Contains(strings.ToLower(t.Name), filter) {
				continue
			}
			lines = append(lines, fmt.Sprintf("  %-34s %9s  %7s  %s", t.Name, humanBytes(t.Size), t.Details.ParameterSize, t.Details.QuantizationLevel))
		}
		out := []string{fmt.Sprintf("%d models (Ollama):", len(lines))}
		return consoleOutMsg{append(out, lines...)}
	}
}

func (m *model) consoleShow(arg string) tea.Cmd {
	name := m.currentModelName()
	if arg != "" {
		idx, err := resolveModel(arg, m.models)
		if err != nil {
			m.consolePrint("✗ " + err.Error())
			return nil
		}
		name = m.models[idx]
	}
	if name == "(none)" {
		m.consolePrint("✗ No model selected yet.")
		return nil
	}

	if m.isCloud() {
		info := m.cloudInfo[name]
		m.consolePrint(
			name,
			fmt.Sprintf("  context:     %d tokens", info.Context),
			fmt.Sprintf("  vision:      %v", info.Vision),
			fmt.Sprintf("  tools:       %v", info.Tools),
			fmt.Sprintf("  reasoning:   %v", info.Thinking),
		)
		return nil
	}

	host := m.host
	return func() tea.Msg {
		var show struct {
			Details struct {
				Format            string `json:"format"`
				Family            string `json:"family"`
				ParameterSize     string `json:"parameter_size"`
				QuantizationLevel string `json:"quantization_level"`
			} `json:"details"`
			ModelInfo    map[string]interface{} `json:"model_info"`
			Capabilities []string               `json:"capabilities"`
		}
		body := map[string]string{"model": name, "name": name}
		if err := httpJSON("POST", host+"/api/show", body, &show); err != nil {
			return consoleOutMsg{[]string{"✗ " + err.Error()}}
		}
		lines := []string{
			name,
			"  family:        " + show.Details.Family,
			"  parameters:    " + show.Details.ParameterSize,
			"  quantization:  " + show.Details.QuantizationLevel,
			"  format:        " + show.Details.Format,
		}
		if ctx := contextLengthFromInfo(show.ModelInfo); ctx > 0 {
			lines = append(lines, fmt.Sprintf("  context:       %d tokens", ctx))
		}
		if len(show.Capabilities) > 0 {
			lines = append(lines, "  capabilities:  "+strings.Join(show.Capabilities, ", "))
		}
		return consoleOutMsg{lines}
	}
}
