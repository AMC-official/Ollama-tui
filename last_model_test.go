package main

import "testing"

func TestRememberModelPerBackend(t *testing.T) {
	isolate(t)
	m := model{backend: backendOllama, config: Config{}}
	m.rememberModel("llama3.2")
	m.backend = backendOpenAI
	m.rememberModel("gpt-4o")

	saved := loadConfig() // it must be on disk, not only in memory
	if saved.LastModel[backendOllama] != "llama3.2" {
		t.Errorf("Ollama model = %q, want llama3.2", saved.LastModel[backendOllama])
	}
	if saved.LastModel[backendOpenAI] != "gpt-4o" {
		t.Errorf("OpenAI model = %q, want gpt-4o", saved.LastModel[backendOpenAI])
	}
}

func TestRememberModelKeepsTheOthers(t *testing.T) {
	isolate(t)
	m := model{backend: backendOllama, config: Config{LastModel: map[string]string{backendOpenAI: "gpt-4o"}}}
	m.rememberModel("qwen3")
	if m.config.LastModel[backendOpenAI] != "gpt-4o" {
		t.Error("picking a model must not forget the other backend")
	}
}

func TestMarkSavedModel(t *testing.T) {
	m := model{
		backend: backendOllama,
		config:  Config{LastModel: map[string]string{backendOllama: "b"}},
		models:  []string{"a", "b", "c"},
	}
	m.markSavedModel()
	if m.cursor != 1 {
		t.Errorf("cursor = %d, want 1 (the model used last)", m.cursor)
	}

	// A model that is no longer installed leaves the selection alone.
	m = model{
		backend: backendOllama,
		config:  Config{LastModel: map[string]string{backendOllama: "gone"}},
		models:  []string{"a", "b"},
		cursor:  1,
	}
	m.markSavedModel()
	if m.cursor != 1 {
		t.Errorf("cursor = %d, want 1 (unchanged)", m.cursor)
	}
}

func TestModelListStartsOnSavedModel(t *testing.T) {
	isolate(t)
	m := model{
		backend: backendOllama,
		state:   stateLoading, // the first load, a backend switch or Ctrl+R
		config:  Config{LastModel: map[string]string{backendOllama: "b"}},
	}
	next, _ := m.Update(modelsFetchedMsg{models: []string{"a", "b", "c"}})
	got := next.(model)
	if got.state != stateSelectModel {
		t.Fatalf("state = %v, want the model screen", got.state)
	}
	if got.cursor != 1 {
		t.Errorf("cursor = %d, want 1 (the model used last)", got.cursor)
	}

	// A model that was just pulled wins over the saved one.
	m.selectAfterFetch = "c"
	next, _ = m.Update(modelsFetchedMsg{models: []string{"a", "b", "c"}})
	if got := next.(model); got.cursor != 2 {
		t.Errorf("cursor = %d, want 2 (the pulled model)", got.cursor)
	}
}

// A refresh of the list (after a delete) must not jump away from the row the
// user is on.
func TestModelRefreshKeepsTheSelection(t *testing.T) {
	m := model{
		backend: backendOllama,
		state:   stateSelectModel,
		cursor:  0,
		config:  Config{LastModel: map[string]string{backendOllama: "b"}},
	}
	next, _ := m.Update(modelsFetchedMsg{models: []string{"a", "c"}})
	if got := next.(model); got.cursor != 0 {
		t.Errorf("cursor = %d, want 0 (the refresh keeps the selection)", got.cursor)
	}
}

// A filter that hides the saved model must not leave the mark on a hidden row.
func TestSavedModelUnderAFilter(t *testing.T) {
	m := model{
		backend: backendOllama,
		state:   stateLoading,
		filter:  "qwen",
		config:  Config{LastModel: map[string]string{backendOllama: "llama3.2"}},
	}
	next, _ := m.Update(modelsFetchedMsg{models: []string{"llama3.2", "qwen3", "qwen2.5"}})
	if got := next.(model); got.cursor != 1 {
		t.Errorf("cursor = %d, want 1 (the first row the filter shows)", got.cursor)
	}
}
