package main

import (
	"strings"
	"testing"
)

func TestConsoleSet(t *testing.T) {
	isolate(t)
	m := model{}

	m.consoleSet("temp 0.7")
	if m.config.Temperature == nil || *m.config.Temperature != 0.7 {
		t.Errorf("temperature not set: %+v", m.config.Temperature)
	}
	m.consoleSet("temp 5")
	if !strings.Contains(lastLine(m), "0 to 2") || *m.config.Temperature != 0.7 {
		t.Errorf("a bad value must be refused and change nothing, got %q", lastLine(m))
	}
	m.consoleSet("top_p 0.9")
	m.consoleSet("top_k 40")
	m.consoleSet("ctx 2048")
	if m.config.TopP == nil || *m.config.TopP != 0.9 || m.config.TopK == nil || *m.config.TopK != 40 || m.config.NumCtx != 2048 {
		t.Errorf("settings not stored: %+v", m.config)
	}
	m.consoleSet("ctx 100")
	if m.config.NumCtx != 2048 || !strings.Contains(lastLine(m), "512") {
		t.Errorf("a context below 512 must be refused, got %q", lastLine(m))
	}
	m.modelMaxCtx = 4096
	m.consoleSet("ctx 8192")
	if m.config.NumCtx != 2048 || !strings.Contains(lastLine(m), "at most 4096") {
		t.Errorf("the model limit must be respected, got %q", lastLine(m))
	}
	m.consoleSet("temp default")
	if m.config.Temperature != nil {
		t.Error("default should clear the value")
	}
	m.consoleSet("bogus 1")
	if !strings.Contains(lastLine(m), "Unknown setting") {
		t.Errorf("got %q", lastLine(m))
	}
	m.consoleSet("temp")
	if !strings.Contains(lastLine(m), "usage") {
		t.Errorf("got %q", lastLine(m))
	}

	// The change is saved, and loadConfig sees it.
	if cfg := loadConfig(); cfg.NumCtx != 2048 || cfg.TopK == nil || *cfg.TopK != 40 {
		t.Errorf("the settings should be saved: %+v", cfg)
	}
}
