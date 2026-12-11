package main

import "testing"

// A model that can think or call tools must not turn them on by itself: tools
// are experimental and some models answer badly with them. They start off, and
// Ctrl+T / Ctrl+Y turn them on for the chat.
func TestThinkingAndToolsStartOff(t *testing.T) {
	m := screenFitModel(80, 24)
	m.applyCaps(modelCapabilitiesMsg{vision: true, thinking: true, tools: true})
	if m.useThinking || m.useTools {
		t.Errorf("a new model turned them on: thinking=%v tools=%v", m.useThinking, m.useTools)
	}
	if !m.supportsThinking || !m.supportsTools {
		t.Error("the capabilities are not recorded")
	}

	// What the user turned on stays on for the next model that can do it.
	m.useThinking = true
	m.useTools = true
	m.applyCaps(modelCapabilitiesMsg{thinking: true, tools: true})
	if !m.useThinking || !m.useTools {
		t.Error("a model switch turned off a switch the user turned on")
	}

	// A model without the capability clears it, so nothing is sent to it.
	m.applyCaps(modelCapabilitiesMsg{})
	if m.useThinking || m.useTools {
		t.Error("the switches stayed on for a model without the capability")
	}
}
