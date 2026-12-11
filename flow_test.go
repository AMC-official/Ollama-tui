package main

import (
	// These tests draw every framed screen at narrow widths and short heights
	// and fail if any line is wider than the window, or the whole view is
	// taller than the window. That is the size range where borders used to
	// run off the right edge or push the bottom border off the screen.
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A minimal hand-written PDF: the new page-by-page read must return its text.
func TestReadPDFPageByPage(t *testing.T) {
	data := `%PDF-1.4
1 0 obj
<< /Type /Catalog /Pages 2 0 R >>
endobj
2 0 obj
<< /Type /Pages /Kids [3 0 R] /Count 1 >>
endobj
3 0 obj
<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>
endobj
4 0 obj
<< /Length 41 >>
stream
BT /F1 24 Tf 100 700 Td (Hello PDF) Tj ET
endstream
endobj
5 0 obj
<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>
endobj
xref
0 6
0000000000 65535 f 
0000000009 00000 n 
0000000058 00000 n 
0000000115 00000 n 
0000000241 00000 n 
0000000332 00000 n 
trailer
<< /Size 6 /Root 1 0 R >>
startxref
429
%%EOF
`
	tmp := t.TempDir() + "/hello.pdf"
	if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := readPDF(tmp, true)
	if err != nil {
		t.Fatalf("readPDF: %v", err)
	}
	if !strings.Contains(text, "Hello PDF") {
		t.Errorf("readPDF text = %q, want it to contain Hello PDF", text)
	}
	// A corrupt file must return an error, not a panic or empty text.
	bad := t.TempDir() + "/bad.pdf"
	if err := os.WriteFile(bad, []byte("not a pdf at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPDF(bad, true); err == nil {
		t.Error("a corrupt PDF should return an error")
	}
}

// Selecting a model in the explorer must show its whole description, not
// a part of it: the preview under the list carries every line, and the
// tag list shows the same full text under the model name.
func TestExplorerShowsWholeDescription(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		m := screenFitModel(size[0], size[1])
		m.state = stateExplorer
		m.expPhase = expBrowse
		long := strings.Repeat("word ", 49)
		wantWords := 49
		m.expModels = []explorerModel{
			{Name: "wordy", Desc: long, Pulls: "1M", Tags: 3},
			{Name: "shorty", Desc: "Short description."},
		}
		if v := m.View(); strings.Count(v, "word") < wantWords {
			t.Errorf("browse preview cut the description at %dx%d:\n%s", size[0], size[1], v)
		}
		m.expPhase = expTags
		m.expDetailName = "wordy"
		m.expDetail = &explorerDetail{Name: "wordy", Desc: long, Tags: []explorerTag{{Tag: "latest", SizeStr: "4.9GB"}}}
		if v := m.View(); strings.Count(v, "word") < wantWords {
			t.Errorf("tag page cut the description at %dx%d:\n%s", size[0], size[1], v)
		}
		if got := lipgloss.Height(m.View()); got > m.height {
			t.Errorf("tag page height %d > window %d at %dx%d", got, m.height, size[0], size[1])
		}
	}
}

// The d key opens the whole description of the marked model as its own
// screen; Esc goes back.
func TestExplorerFullDescriptionScreen(t *testing.T) {
	m := screenFitModel(80, 24)
	m.state = stateExplorer
	m.expPhase = expBrowse
	m.expModels = []explorerModel{{Name: "wordy", Desc: strings.Repeat("alpha beta gamma ", 60)}}
	next, _ := m.Update(keyMsg("d"))
	m2 := next.(model)
	if !m2.expDesc {
		t.Fatalf("d did not open the description screen")
	}
	v := m2.View()
	if !strings.Contains(v, "wordy") || !strings.Contains(v, "alpha beta gamma") {
		t.Errorf("description screen lost the name or text:\n%s", v)
	}
	if got := lipgloss.Height(v); got > m.height {
		t.Errorf("description screen height %d > window %d:\n%s", got, m.height, v)
	}
	// G goes to the end of the text; Esc returns to the list.
	next, _ = m2.Update(keyMsg("G"))
	m3 := next.(model)
	if m3.expDescVP.YOffset == 0 {
		t.Error("G did not jump to the end of the description")
	}
	next, _ = m3.Update(keyMsg("esc"))
	m4 := next.(model)
	if m4.expDesc || m4.expPhase != expBrowse {
		t.Errorf("esc: expDesc=%v phase=%v, want browse", m4.expDesc, m4.expPhase)
	}
}

// The explorer tag list puts name, parameters, quantization and size
// on their own lines. Values read from the tag name start with /, and
// the note explains the mark. The marked whole block must stay on
// screen at every size, bold, never cut in the middle of a field.
func TestExplorerTagListCategorizedLines(t *testing.T) {
	for _, wh := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {60, 24}} {
		m := screenFitModel(wh[0], wh[1])
		m.state = stateExplorer
		m.expPhase = expTags
		m.expDetailName = "llama3"
		m.expDetail = &explorerDetail{Name: "llama3", Tags: []explorerTag{
			{Tag: "8b", SizeStr: "4.7GB", Params: "8b", Context: "8K"},
			{Tag: "8b-instruct-q4_K_M", SizeStr: "4.9GB", Params: "8b", Quant: "Q4_K_M", Context: "8K"},
			{Tag: "70b-instruct-q4_K_M", SizeStr: "40GB", Params: "70b", Quant: "Q4_K_M", Context: "8K"},
			{Tag: "latest", SizeStr: "4.7GB"}}}
		if m.expDetail != nil {
			m.expDetail.Tags = append(m.expDetail.Tags, explorerTag{Tag: "x"})
		}
		m.expTagCursor = 1
		v := m.View()
		for _, want := range []string{"Name: llama3:8b-instruct-q4_K_M", "Parameters: /8b", "Quantization: /Q4_K_M", "Size: 4.9GB"} {
			if !strings.Contains(v, want) {
				t.Errorf("@%dx%d tag list missing %q:\n%s", wh[0], wh[1], want, v)
			}
		}
		// The note shows at normal sizes and is hidden only where
		// the whole marked block would not fit beside it.
		if wh[1] >= 40 && !strings.Contains(v, "Note: a value with /") {
			t.Errorf("@%dx%d missing the /-note:\n%s", wh[0], wh[1], v)
		}
		if got := lipgloss.Height(v); got > m.height {
			t.Errorf("tag list height %d > window %d at %dx%d", got, m.height, wh[0], wh[1])
		}
		checkScreenFits(t, "EXPLORER-tags-categorized", m)
	}
}

// The manual pull (Ctrl+P) must check the disk space like the
// explorer does: after the library size check it asks the disk, then
// either confirms or blocks. Blocked never starts the download, and
// Esc from the blocked screen goes back to typing.
func TestManualPullDiskSpaceCheck(t *testing.T) {
	oldFree := freeSpaceFn
	t.Cleanup(func() { freeSpaceFn = oldFree })

	m := screenFitModel(100, 30)
	m.state = stateModelPull
	m.pullStep = pullInput
	m.pullInputs[0].SetValue("llama3")
	m.pullInputs[1].SetValue("8b")
	m.pullFocus = 1
	m.focusPull()

	next, cmd := m.Update(keyMsg("enter"))
	m = next.(model)
	if m.pullStep != pullChecking || cmd == nil {
		t.Fatalf("enter: step=%v cmd nil=%v, want checking", m.pullStep, cmd == nil)
	}
	// Library says the model is 4.7 GB: now the disk is asked, and the
	// screen must not ask to download yet.
	next, cmd = m.Update(pullCheckedMsg{ref: "llama3:8b", size: 4_700_000_100})
	m = next.(model)
	if m.pullStep != pullCheckingSpace || cmd == nil {
		t.Fatalf("after size check: step=%v cmd nil=%v, want checking space", m.pullStep, cmd == nil)
	}
	freeSpaceFn = func(dir string) (int64, error) { return 4_000_000_000, nil }
	next, _ = m.Update(checkDiskSpaceCmd()())
	m = next.(model)
	if m.pullStep != pullBlocked {
		t.Fatalf("after space check: step=%v, want blocked", m.pullStep)
	}
	v := m.View()
	if !strings.Contains(v, "Not enough disk space. Required:") || !strings.Contains(v, "Please free up space.") {
		t.Errorf("blocked pull screen missing the warning:\n%s", v)
	}
	// y must not start the download while blocked.
	next, cmd = m.Update(keyMsg("y"))
	m = next.(model)
	if cmd != nil || m.pullStep != pullBlocked || m.pullChan != nil {
		t.Fatalf("blocked + y started a download (step=%v chan=%v)", m.pullStep, m.pullChan != nil)
	}
	// r re-checks; with space freed the confirmation shows.
	freeSpaceFn = func(dir string) (int64, error) { return 30_000_000_000, nil }
	next, cmd = m.Update(keyMsg("r"))
	m = next.(model)
	if m.pullStep != pullCheckingSpace || cmd == nil {
		t.Fatalf("after r: step=%v cmd nil=%v, want checking space", m.pullStep, cmd == nil)
	}
	next, _ = m.Update(checkDiskSpaceCmd()())
	m = next.(model)
	if m.pullStep != pullConfirm {
		t.Fatalf("after re-check: step=%v, want confirm", m.pullStep)
	}
	v = m.View()
	if !strings.Contains(v, "llama3:8b found") || !strings.Contains(v, "y download") {
		t.Errorf("confirm screen wrong:\n%s", v)
	}
	// Esc before the answer leaves the check; the late answer is ignored.
	m.pullStep = pullInput
	m.focusPull()
	next, _ = m.Update(checkDiskSpaceCmd()())
	m2 := next.(model)
	if m2.pullStep != pullInput {
		t.Errorf("late space answer moved the screen: step=%v, want input", m2.pullStep)
	}
}

// Ctrl+C must ask about stopping the server the app started, on every
// screen, and answering no must return to that screen. With no server of
// our own there is nothing to ask.
func TestCtrlCAsksToStopServerOnEveryScreen(t *testing.T) {
	states := []state{stateSelectModel, stateChat, stateHistory, stateSettings,
		stateFileAttach, stateAttachmentList, stateHostInput, stateModelPull,
		stateExplorer, stateAPIKeys, stateLoading}
	for _, st := range states {
		m := screenFitModel(80, 24)
		m.state = st
		m.ollamaCmd = &exec.Cmd{Process: &os.Process{Pid: 4242}}
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		m2 := next.(model)
		if m2.state != stateExiting {
			t.Errorf("ctrl+c on state %v: want exiting question, got %v", st, m2.state)
		}
		next, _ = m2.Update(keyMsg("n"))
		m3 := next.(model)
		if m3.state != st {
			t.Errorf("ctrl+c then n on state %v: want back to %v, got %v", st, st, m3.state)
		}
	}
	// No server started by us: quit at once, no question.
	m := screenFitModel(80, 24)
	m.state = stateSelectModel
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if next.(model).state == stateExiting {
		t.Error("ctrl+c with no server of our own asked the exit question")
	}
	if cmd == nil {
		t.Error("ctrl+c with no server of our own did not quit")
	}
	// The console counts too, and closes first.
	m = screenFitModel(80, 24)
	m.state = stateChat
	m.console = true
	m.ollamaCmd = &exec.Cmd{Process: &os.Process{Pid: 4242}}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m2 := next.(model)
	if m2.state != stateExiting || m2.console {
		t.Errorf("ctrl+c in console: state %v console %v, want exiting, console closed", m2.state, m2.console)
	}
}
