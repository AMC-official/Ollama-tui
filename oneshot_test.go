package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// captureOutput runs f and returns what it wrote to stdout and to stderr.
func captureOutput(t *testing.T, f func()) (string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout, os.Stderr = outW, errW
	outCh, errCh := make(chan string, 1), make(chan string, 1)
	go func() { b, _ := io.ReadAll(outR); outCh <- string(b) }()
	go func() { b, _ := io.ReadAll(errR); errCh <- string(b) }()

	f()

	outW.Close()
	errW.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	return <-outCh, <-errCh
}

// One-shot mode streams the answer, puts the thinking text and the token
// summary on stderr, and keeps stdout to the reply alone.
func TestRunOncePrintsOnlyTheAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var req OllamaChatReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("request: %v", err)
		}
		if !req.Stream {
			t.Error("stream = false")
		}
		if len(req.Messages) != 1 || req.Messages[0].Role != "user" {
			t.Errorf("messages = %+v", req.Messages)
		}
		if !strings.Contains(req.Messages[0].Content, "hi there") {
			t.Errorf("prompt = %q", req.Messages[0].Content)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		flush := w.(http.Flusher)
		for _, line := range []string{
			`{"message":{"content":"Hel","thinking":"think "},"done":false}`,
			`{"message":{"content":"lo"},"done":false}`,
			`{"done":true,"prompt_eval_count":4,"eval_count":2}`,
		} {
			io.WriteString(w, line+"\n")
			flush.Flush()
		}
	}))
	defer srv.Close()

	var code int
	out, errOut := captureOutput(t, func() {
		code = runOnce(Config{}, srv.URL, backendOllama, "test:1b", "hi there")
	})

	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, errOut)
	}
	if out != "Hello\n" {
		t.Errorf("stdout = %q, want %q", out, "Hello\n")
	}
	if !strings.Contains(errOut, "think ") {
		t.Errorf("stderr lost the thinking text: %q", errOut)
	}
	if !strings.Contains(errOut, "4 in, 2 out") {
		t.Errorf("stderr lost the token summary: %q", errOut)
	}
}

// A missing prompt or model is a bad call: exit code 2, and nothing printed
// as if it were an answer.
func TestRunOnceNeedsAPromptAndAModel(t *testing.T) {
	for _, tc := range []struct{ name, model, prompt string }{
		{"no prompt", "test:1b", "   "},
		{"no model", "", "hello"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			out, errOut := captureOutput(t, func() {
				code = runOnce(Config{}, "http://127.0.0.1:1", backendOllama, tc.model, tc.prompt)
			})
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			if !strings.Contains(errOut, "ollama-tui:") {
				t.Errorf("stderr = %q, want a message", errOut)
			}
		})
	}
}

// A cloud backend with no key stops before any request, with a message that
// names the environment variable.
func TestRunOnceNeedsACloudKey(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	var code int
	_, errOut := captureOutput(t, func() {
		code = runOnce(Config{}, "http://127.0.0.1:1", backendOpenRouter, "some/model", "hello")
	})
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut, "OPENROUTER_API_KEY") {
		t.Errorf("stderr = %q, want the key variable", errOut)
	}
}
