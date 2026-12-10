package main

import (
	"os"
	"strings"
	"testing"
)

func TestConsoleImagesAndView(t *testing.T) {
	m := model{}
	m.consoleImages()
	if !strings.Contains(lastLine(m), "No images") {
		t.Errorf("got %q", lastLine(m))
	}
	if cmd := m.consoleViewImage(""); cmd != nil || !strings.Contains(lastLine(m), "No images") {
		t.Errorf("without pictures :view has nothing to show: %q", lastLine(m))
	}
	if cmd := m.consoleViewImage("7"); cmd != nil || !strings.Contains(lastLine(m), "Pick a number") {
		t.Errorf("a wrong number should be refused: %q", lastLine(m))
	}
	if cmd := m.consoleViewImage("/does/not/exist.png"); cmd == nil {
		t.Error("a path to a picture should start the viewer (it reports the missing file itself)")
	}

	m.attachments = []Attachment{{Name: "a.png", Path: "/a.png", IsImage: true}}
	m.consoleImages()
	if out := strings.Join(m.consoleLines, "\n"); !strings.Contains(out, "1. a.png") {
		t.Errorf("the picture should be listed:\n%s", out)
	}
	if cmd := m.consoleViewImage("1"); cmd == nil {
		t.Error("a valid number should start the viewer")
	}
}

func TestOnImageMsg(t *testing.T) {
	m := model{}
	cmd := m.onImageMsg(imageDoneMsg{ref: imageRef{Name: "a.png"}, how: "viewer"})
	if cmd == nil || !strings.Contains(m.statusMsg, "default image viewer") || m.statusIsError {
		t.Errorf("unexpected status: %q (error=%v)", m.statusMsg, m.statusIsError)
	}
	m.onImageMsg(imageDoneMsg{ref: imageRef{Name: "a.png"}, how: "inline", err: os.ErrNotExist})
	if !m.statusIsError || !strings.Contains(m.statusMsg, "Could not show a.png") {
		t.Errorf("an error should be shown as one: %q", m.statusMsg)
	}

	m = model{console: true}
	if cmd := m.onImageMsg(imageDoneMsg{ref: imageRef{Name: "a.png"}, how: "inline"}); cmd != nil {
		t.Error("in the console the answer is printed, no status to clear")
	}
	if !strings.HasPrefix(lastLine(m), "✓ Showed a.png") {
		t.Errorf("got %q", lastLine(m))
	}
	if cmd := m.onImageMsg(imageReadyMsg{ref: imageRef{Name: "a.png"}, seq: "x", caption: "c"}); cmd == nil {
		t.Error("a ready picture should start the full-screen viewer")
	}
	if cmd := m.onImageMsg(imageFallbackMsg{ref: imageRef{Name: "a.png"}}); cmd == nil {
		t.Error("a fallback should open the default viewer")
	}
}

func TestIsImagePathAndClean(t *testing.T) {
	for _, p := range []string{"a.png", "A.JPG", "x/y.jpeg", "z.webp", "g.gif"} {
		if !isImagePath(p) {
			t.Errorf("%s should count as a picture", p)
		}
	}
	for _, p := range []string{"a.txt", "2", "noext"} {
		if isImagePath(p) {
			t.Errorf("%s should not count as a picture", p)
		}
	}
	if got := cleanImagePath(`  "/tmp/my\ pic.png" `); got != "/tmp/my pic.png" {
		t.Errorf("got %q", got)
	}
}
