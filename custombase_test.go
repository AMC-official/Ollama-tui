package main

import "testing"

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"localhost:1234", "http://localhost:1234/v1"},
		{"http://localhost:1234/", "http://localhost:1234/v1"},
		{"http://192.168.1.9:8080/v1", "http://192.168.1.9:8080/v1"},
		{"https://api.openai.com/v1/", "https://api.openai.com/v1"},
		{"  http://box:11434/v1  ", "http://box:11434/v1"},
	}
	for _, c := range cases {
		if got := normalizeBaseURL(c.in); got != c.want {
			t.Errorf("normalizeBaseURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestValidBaseURL(t *testing.T) {
	if validBaseURL("localhost:1234") != true {
		t.Error("validBaseURL(localhost:1234) = false")
	}
	if validBaseURL("") != false {
		t.Error("validBaseURL(\"\") = true")
	}
}

func TestCloudBaseURLUsesCustomServer(t *testing.T) {
	m := model{backend: backendOpenAI}
	if got := m.cloudBaseURL(); got != "https://api.openai.com/v1" {
		t.Errorf("default base = %q", got)
	}
	m.config.OpenAIBaseURL = "localhost:1234"
	if got := m.cloudBaseURL(); got != "http://localhost:1234/v1" {
		t.Errorf("custom base = %q", got)
	}
	if !m.customOpenAI() {
		t.Error("customOpenAI() = false with a base URL set")
	}
	if got := m.endpointLabel(); got != "localhost:1234" {
		t.Errorf("endpointLabel() = %q, want localhost:1234", got)
	}
	// Other backends ignore the field.
	m.backend = backendOpenRouter
	if got := m.cloudBaseURL(); got != "https://openrouter.ai/api/v1" {
		t.Errorf("openrouter base = %q", got)
	}
	if m.customOpenAI() {
		t.Error("customOpenAI() = true for OpenRouter")
	}
}

func TestParseCloudModelsKeepsOtherNames(t *testing.T) {
	body := []byte(`{"data":[{"id":"llama3"},{"id":"qwen2.5-7b-instruct"}]}`)
	strict, err := parseCloudModels(backendOpenAI, body)
	if err != nil {
		t.Fatalf("parseCloudModels: %v", err)
	}
	if len(strict) != 0 {
		t.Errorf("strict OpenAI list kept %d non-OpenAI models", len(strict))
	}
	custom, err := parseCloudModelsWith(backendOpenAI, body, true)
	if err != nil {
		t.Fatalf("parseCloudModelsWith: %v", err)
	}
	if len(custom) != 2 {
		t.Errorf("custom list has %d models, want 2", len(custom))
	}
}

func TestMemoryWarning(t *testing.T) {
	if w := memoryWarning(0, 8<<30, 0); w != "" {
		t.Errorf("unknown size warned: %q", w)
	}
	if w := memoryWarning(4<<30, 8<<30, 0); w != "" {
		t.Errorf("a model that fits warned: %q", w)
	}
	if w := memoryWarning(40<<30, 8<<30, 12<<30); w == "" {
		t.Error("a 40 GB model with 12 GB free did not warn")
	}
	if w := memoryWarning(40<<30, 0, 0); w != "" {
		t.Errorf("unknown memory warned: %q", w)
	}
}
