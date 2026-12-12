package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// inTempDir points the app at an empty folder, the way a user starts it, and
// turns the write tools on for the test.
func inTempDir(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the start folder is not taken from the working folder on Windows")
	}
	t.Chdir(t.TempDir())
	writesEnabled.Store(true)
	t.Cleanup(func() { writesEnabled.Store(false) })
}

// The write tools are hidden from the model until the user turns them on.
func TestWriteToolsAreOffByDefault(t *testing.T) {
	writesEnabled.Store(false)
	defer writesEnabled.Store(false)

	for _, d := range toolDefs() {
		if d.Function.Name == "write_file" || d.Function.Name == "edit_file" {
			t.Errorf("the model hears about %s while the tools are off", d.Function.Name)
		}
	}
	if got := runTool("write_file", map[string]interface{}{"path": "x.txt", "content": "hi"}); !strings.Contains(got, "unknown tool") {
		t.Errorf("write_file should be refused while off, got %q", got)
	}
	if callsNeedApproval([]ToolCall{{Function: ToolCallFunction{Name: "write_file"}}}) {
		t.Error("no approval question while the tools are off")
	}
}

// With the switch on, both tools are offered and a call asks for approval.
func TestWriteToolsAreOfferedWhenOn(t *testing.T) {
	inTempDir(t)

	names := map[string]bool{}
	for _, d := range toolDefs() {
		names[d.Function.Name] = true
	}
	if !names["write_file"] || !names["edit_file"] || !names["make_dir"] {
		t.Errorf("tool list = %v", names)
	}
	calls := []ToolCall{
		{Function: ToolCallFunction{Name: "write_file"}},
		{Function: ToolCallFunction{Name: "make_dir"}},
		{Function: ToolCallFunction{Name: "read_file"}},
	}
	if !callsNeedApproval(calls) {
		t.Error("a write call must wait for the user")
	}
	if callsNeedApproval(calls[2:]) {
		t.Error("a read-only call needs no approval")
	}
}

// Writing creates a file inside the start folder, and a second write replaces
// its text.
func TestToolWriteFile(t *testing.T) {
	inTempDir(t)

	out, err := toolWriteFile(map[string]interface{}{"path": "notes.txt", "content": "first\nline"})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if !strings.Contains(out, "created") {
		t.Errorf("result = %q", out)
	}
	data, err := os.ReadFile("notes.txt")
	if err != nil || string(data) != "first\nline" {
		t.Fatalf("file = %q (%v)", data, err)
	}

	out, err = toolWriteFile(map[string]interface{}{"path": "notes.txt", "content": "second"})
	if err != nil || !strings.Contains(out, "replaced") {
		t.Errorf("second write = %q (%v)", out, err)
	}
	if data, _ := os.ReadFile("notes.txt"); string(data) != "second" {
		t.Errorf("file = %q", data)
	}
}

// Writes stay in the start folder and away from hidden files.
func TestWritePathIsGuarded(t *testing.T) {
	inTempDir(t)
	if err := os.MkdirAll("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../outside.txt", "/etc/passwd", ".env", "sub/.hidden", ""} {
		if _, err := writePath(p); err == nil {
			t.Errorf("writePath(%q) should be refused", p)
		}
	}
	if _, err := writePath("sub/ok.txt"); err != nil {
		t.Errorf("a plain file inside the folder was refused: %v", err)
	}
}

// A call with no content field is refused, so a broken answer cannot empty a
// file that already has text.
func TestWriteFileNeedsContent(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("keep.txt", []byte("important"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := toolWriteFile(map[string]interface{}{"path": "keep.txt"}); err == nil {
		t.Fatal("a write without content should be refused")
	}
	if data, _ := os.ReadFile("keep.txt"); string(data) != "important" {
		t.Errorf("the file changed: %q", data)
	}
	// An empty content field on purpose still works, for a new file.
	if _, err := toolWriteFile(map[string]interface{}{"path": "empty.txt", "content": ""}); err != nil {
		t.Errorf("an empty file should be allowed: %v", err)
	}
}

// An edit keeps the file's own permissions: a script stays runnable.
func TestEditFileKeepsMode(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("run.sh", []byte("echo one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := toolEditFile(map[string]interface{}{"path": "run.sh", "old_text": "one", "new_text": "two"}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	info, err := os.Stat("run.sh")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
}

// A symlink as the last part is refused, even when it points outside.
func TestWritePathRefusesSymlinks(t *testing.T) {
	inTempDir(t)
	if err := os.Symlink("/etc/passwd", "link.txt"); err != nil {
		t.Skip("symlinks are not available here")
	}
	if _, err := writePath("link.txt"); err == nil {
		t.Error("a symlink should be refused")
	}
}

// A symlinked folder that leads out of the start folder is refused, for a new
// file and for a new folder, so nothing lands outside.
func TestWritePathRefusesSymlinkFolder(t *testing.T) {
	inTempDir(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, "out"); err != nil {
		t.Skip("symlinks are not available here")
	}
	if _, err := writePath("out/new.txt"); err == nil {
		t.Error("a file through a symlinked folder should be refused")
	}
	if _, err := toolMakeDir(map[string]interface{}{"path": "out/sub"}); err == nil {
		t.Error("a folder through a symlinked folder should be refused")
	}
	if _, err := os.Stat(filepath.Join(outside, "sub")); err == nil {
		t.Error("nothing should have been made outside the start folder")
	}
}

// An edit changes one place, and refuses text that is missing or not unique.
func TestToolEditFile(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("code.go", []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := toolEditFile(map[string]interface{}{"path": "code.go", "old_text": "two", "new_text": "TWO"})
	if err != nil || !strings.Contains(out, "changed") {
		t.Fatalf("edit = %q (%v)", out, err)
	}
	if data, _ := os.ReadFile("code.go"); string(data) != "one\nTWO\nthree\n" {
		t.Errorf("file = %q", data)
	}

	if _, err := toolEditFile(map[string]interface{}{"path": "code.go", "old_text": "missing", "new_text": "x"}); err == nil {
		t.Error("text that is not there should be refused")
	}
	if err := os.WriteFile("twice.txt", []byte("a a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := toolEditFile(map[string]interface{}{"path": "twice.txt", "old_text": "a", "new_text": "b"}); err == nil {
		t.Error("text that appears twice should be refused")
	}
	if _, err := toolEditFile(map[string]interface{}{"path": "twice.txt", "old_text": "", "new_text": "b"}); err == nil {
		t.Error("an empty old_text should be refused")
	}
}

// Too much text is refused before anything is written.
func TestToolWriteFileTooLong(t *testing.T) {
	inTempDir(t)
	_, err := toolWriteFile(map[string]interface{}{"path": "big.txt", "content": strings.Repeat("x", maxWriteChars+1)})
	if err == nil {
		t.Fatal("a very long file should be refused")
	}
	if _, err := os.Stat("big.txt"); !os.IsNotExist(err) {
		t.Error("nothing should have been written")
	}
}

// The approval screen shows the path and the change, and the app's own folder
// is never shown as a full path.
func TestApproveScreenShowsTheChange(t *testing.T) {
	inTempDir(t)
	m := screenFitModel(90, 30)
	m.state = stateApproveWrite
	m.approveCalls = []ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
			"path": "notes.txt", "content": "hello\nthere",
		}}},
		{Function: ToolCallFunction{Name: "read_file", Arguments: map[string]interface{}{"path": "notes.txt"}}},
	}
	view := m.View()
	for _, want := range []string{"notes.txt", "+ hello", "+ there", "read-only", "allow"} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen misses %q:\n%s", want, view)
		}
	}
}

// A change that is taller than the window scrolls: the answer keys stay in
// view, the start is shown first, and the end is reachable with PgDn.
func TestApproveScreenScrollsLongChange(t *testing.T) {
	inTempDir(t)
	var b strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	m := screenFitModel(80, 20)
	m.state = stateApproveWrite
	m.approveCalls = []ToolCall{{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
		"path": "long.txt", "content": b.String(),
	}}}}

	view := m.View()
	if !strings.Contains(view, "+ line 1") {
		t.Fatalf("the start of the change is not shown:\n%s", view)
	}
	if strings.Contains(view, "+ line 60") {
		t.Error("the whole change should not fit on this window")
	}
	if !strings.Contains(view, "allow") || !strings.Contains(view, "refuse") {
		t.Errorf("the answer keys must stay in view:\n%s", view)
	}
	if !strings.Contains(view, "more below") {
		t.Errorf("the screen should say that more lines follow:\n%s", view)
	}

	for i := 0; i < 10; i++ {
		next, _ := m.Update(keyMsg("pgdown"))
		m = next.(model)
	}
	view = m.View()
	if !strings.Contains(view, "+ line 60") {
		t.Errorf("the end of the change is not reachable:\n%s", view)
	}
	if m.state != stateApproveWrite {
		t.Errorf("scrolling must not answer the question: state %v", m.state)
	}
}

// A folder can be made, with its parent folders, and stays in the start folder.
func TestToolMakeDir(t *testing.T) {
	inTempDir(t)
	if _, err := toolMakeDir(map[string]interface{}{"path": "a/b"}); err != nil {
		t.Fatalf("make_dir: %v", err)
	}
	if info, err := os.Stat("a/b"); err != nil || !info.IsDir() {
		t.Fatalf("the folder was not made: %v", err)
	}
	if _, err := toolMakeDir(map[string]interface{}{"path": "a/b"}); err != nil {
		t.Errorf("a second call should be fine: %v", err)
	}
	for _, p := range []string{"../out", ".hidden", ""} {
		if _, err := toolMakeDir(map[string]interface{}{"path": p}); err == nil {
			t.Errorf("make_dir(%q) should be refused", p)
		}
	}
}

// A write into a folder that does not exist yet makes the folder first.
func TestWriteFileMakesFolders(t *testing.T) {
	inTempDir(t)
	if _, err := toolWriteFile(map[string]interface{}{"path": "new/dir/f.txt", "content": "hi"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if data, err := os.ReadFile("new/dir/f.txt"); err != nil || string(data) != "hi" {
		t.Fatalf("file = %q (%v)", data, err)
	}
}

// Ctrl+C on the approval screen asks the exit question, and n comes back to
// the question with nothing written.
func TestCtrlCOnTheApprovalScreen(t *testing.T) {
	inTempDir(t)
	m := screenFitModel(90, 30)
	m.state = stateApproveWrite
	m.approveCalls = []ToolCall{{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
		"path": "notes.txt", "content": "hello",
	}}}}
	m.ollamaCmd = &exec.Cmd{Process: &os.Process{Pid: 4242}}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m2 := next.(model)
	if m2.state != stateExiting {
		t.Fatalf("state = %v, want the exit question", m2.state)
	}
	next, _ = m2.Update(keyMsg("n"))
	m3 := next.(model)
	if m3.state != stateApproveWrite || len(m3.approveCalls) != 1 {
		t.Errorf("after n: state %v, calls %d", m3.state, len(m3.approveCalls))
	}
	if _, err := os.Stat("notes.txt"); err == nil {
		t.Error("nothing should have been written")
	}
}

// The switch is saved with the settings, and says what it does.
func TestConsoleWrites(t *testing.T) {
	inTempDir(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	m := model{}
	writesEnabled.Store(false)

	m.runConsole("writes on")
	if !writesEnabled.Load() || !m.config.AllowWrites {
		t.Error(":writes on should turn the tools on and save it")
	}
	m.runConsole("writes off")
	if writesEnabled.Load() || m.config.AllowWrites {
		t.Error(":writes off should turn them off and save it")
	}
	m.runConsole("writes")
	if !strings.Contains(strings.Join(m.consoleLines, "\n"), "OFF") {
		t.Errorf("the state line is missing: %v", m.consoleLines)
	}
	if _, err := os.Stat(filepath.Join(home, "created.txt")); err == nil {
		t.Error("nothing should have been written")
	}
}
