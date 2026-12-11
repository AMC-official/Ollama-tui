package main

import (
	"strings"
	"testing"
)

// Some OpenAI-compatible servers send the whole tool call again in a later
// chunk instead of the next piece. Appending it would break the JSON and the
// tool would run with no arguments.
func TestStreamOpenAIToolCallSentTwice(t *testing.T) {
	call := `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"read_file","arguments":"{\"path\":\"a.txt\"}"}}]}}]}`
	stream := strings.Join([]string{call, call, "data: [DONE]"}, "\n")

	var got []ToolCall
	err := streamOpenAI(strings.NewReader(stream), func(r OllamaGenerateRes) bool {
		got = append(got, r.ToolCalls...)
		return true
	})
	if err != nil {
		t.Fatalf("streamOpenAI: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d tool calls, want 1", len(got))
	}
	if got[0].Function.Name != "read_file" {
		t.Errorf("name = %q", got[0].Function.Name)
	}
	if got[0].Function.Arguments["path"] != "a.txt" {
		t.Errorf("args = %v, want path a.txt", got[0].Function.Arguments)
	}
}

// A server that splits the arguments over several chunks must still work.
func TestStreamOpenAIToolCallInPieces(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"calculate","arguments":"{\"expr"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ession\":\"2+2\"}"}}]}}]}`,
		"data: [DONE]",
	}, "\n")

	var got []ToolCall
	if err := streamOpenAI(strings.NewReader(stream), func(r OllamaGenerateRes) bool {
		got = append(got, r.ToolCalls...)
		return true
	}); err != nil {
		t.Fatalf("streamOpenAI: %v", err)
	}
	if len(got) != 1 || got[0].Function.Arguments["expression"] != "2+2" {
		t.Fatalf("got %+v, want one call with expression 2+2", got)
	}
}
