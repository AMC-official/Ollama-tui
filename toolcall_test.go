package main

import (
	"encoding/json"
	"testing"
)

// Models send tool calls in more than one shape. Every shape must end up as a
// name and a map of arguments, or the tool runs with nothing and fails.
func TestToolCallShapes(t *testing.T) {
	cases := []struct {
		label string
		call  string
		name  string
		args  map[string]interface{}
	}{
		{"object arguments", `{"name":"calculate","arguments":{"expression":"1+1"}}`, "calculate", map[string]interface{}{"expression": "1+1"}},
		{"string arguments", `{"name":"read_file","arguments":"{\"path\":\"notes.txt\"}"}`, "read_file", map[string]interface{}{"path": "notes.txt"}},
		{"old parameters name", `{"name":"list_files","parameters":{"path":"docs"}}`, "list_files", map[string]interface{}{"path": "docs"}},
		{"no arguments", `{"name":"get_current_time"}`, "get_current_time", nil},
	}
	for _, c := range cases {
		var got ToolCall
		if err := json.Unmarshal([]byte(`{"function":`+c.call+`}`), &got); err != nil {
			t.Errorf("%s: %v", c.label, err)
			continue
		}
		if got.Function.Name != c.name {
			t.Errorf("%s: name = %q, want %q", c.label, got.Function.Name, c.name)
		}
		if len(got.Function.Arguments) != len(c.args) {
			t.Errorf("%s: args = %v, want %v", c.label, got.Function.Arguments, c.args)
			continue
		}
		for k, want := range c.args {
			if got.Function.Arguments[k] != want {
				t.Errorf("%s: args[%q] = %v, want %v", c.label, k, got.Function.Arguments[k], want)
			}
		}
	}
}

func TestArgStringAcceptsAnotherName(t *testing.T) {
	cases := []struct {
		args map[string]interface{}
		want string
	}{
		{map[string]interface{}{"expression": "1+1"}, "1+1"},
		{map[string]interface{}{"expr": "1+1"}, "1+1"},
		{map[string]interface{}{"a": "x", "b": "y"}, ""},
		{map[string]interface{}{"n": float64(3)}, "3"},
		{map[string]interface{}{}, ""},
		{nil, ""},
	}
	for _, c := range cases {
		if got := argString(c.args, "expression"); got != c.want {
			t.Errorf("argString(%v) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestRunToolNameIsTolerant(t *testing.T) {
	for _, name := range []string{"calculate", "Calculate", " calculate ", "functions.calculate"} {
		if out := runTool(name, map[string]interface{}{"expression": "2*3"}); out != "6" {
			t.Errorf("runTool(%q) = %q, want 6", name, out)
		}
	}
	if out := runTool("make_coffee", nil); out != "error: unknown tool make_coffee" {
		t.Errorf("unknown tool = %q", out)
	}
}
