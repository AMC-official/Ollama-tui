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

// The staging screen lists each file on its own line, and d opens the
// change of the marked one.
func TestApproveScreenShowsTheChange(t *testing.T) {
	inTempDir(t)
	m := screenFitModel(90, 30)
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
			"path": "notes.txt", "content": "hello\nthere",
		}}},
		{Function: ToolCallFunction{Name: "read_file", Arguments: map[string]interface{}{"path": "notes.txt"}}},
	})
	view := m.View()
	for _, want := range []string{"notes.txt", "[WRITE]", "[ ]", "read-only", "accept all"} {
		if !strings.Contains(view, want) {
			t.Errorf("the list misses %q:\n%s", want, view)
		}
	}

	next, _ := m.Update(keyMsg("d"))
	m = next.(model)
	view = m.View()
	for _, want := range []string{"notes.txt", "+ hello", "+ there", "back to the list"} {
		if !strings.Contains(view, want) {
			t.Errorf("the diff misses %q:\n%s", want, view)
		}
	}

	next, _ = m.Update(keyMsg("enter"))
	m = next.(model)
	if m.approveDiff || !strings.Contains(m.View(), "[WRITE]") {
		t.Error("Enter in the diff should go back to the list")
	}
}

// A change that is taller than the window scrolls: the keys stay in view,
// the start is shown first, and the end is reachable with PgDn.
func TestApproveScreenScrollsLongChange(t *testing.T) {
	inTempDir(t)
	var b strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	m := screenFitModel(80, 20)
	m.stageApprove([]ToolCall{{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
		"path": "long.txt", "content": b.String(),
	}}}})

	next, _ := m.Update(keyMsg("d"))
	m = next.(model)
	view := m.View()
	if !strings.Contains(view, "+ line 1") {
		t.Fatalf("the start of the change is not shown:\n%s", view)
	}
	if strings.Contains(view, "+ line 60") {
		t.Error("the whole change should not fit on this window")
	}
	if !strings.Contains(view, "back to the list") {
		t.Errorf("the answer keys must stay in view:\n%s", view)
	}
	if !strings.Contains(view, "more below") {
		t.Errorf("the screen should say that more lines follow:\n%s", view)
	}

	for i := 0; i < 10; i++ {
		next, _ = m.Update(keyMsg("pgdown"))
		m = next.(model)
	}
	view = m.View()
	if !strings.Contains(view, "+ line 60") {
		t.Errorf("the end of the change is not reachable:\n%s", view)
	}
	if m.state != stateApproveWrite || !m.approveDiff {
		t.Errorf("scrolling must not leave the diff: state %v, diff %v", m.state, m.approveDiff)
	}
	next, _ = m.Update(keyMsg("esc"))
	m = next.(model)
	if m.approveDiff || m.state != stateApproveWrite {
		t.Error("Esc in the diff should go back to the list")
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

// Ctrl+C on the approval screen asks the exit question, and c comes back to
// the question with nothing written.
func TestCtrlCOnTheApprovalScreen(t *testing.T) {
	inTempDir(t)
	m := screenFitModel(90, 30)
	m.stageApprove([]ToolCall{{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
		"path": "notes.txt", "content": "hello",
	}}}})
	m.ollamaCmd = &exec.Cmd{Process: &os.Process{Pid: 4242}}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m2 := next.(model)
	if m2.state != stateExiting {
		t.Fatalf("state = %v, want the exit question", m2.state)
	}
	next, _ = m2.Update(keyMsg("c"))
	m3 := next.(model)
	if m3.state != stateApproveWrite || len(m3.approveCalls) != 1 {
		t.Errorf("after n: state %v, calls %d", m3.state, len(m3.approveCalls))
	}
	if _, err := os.Stat("notes.txt"); err == nil {
		t.Error("nothing should have been written")
	}
}

// readyToAnswer makes the model able to start a follow-up answer in a test.
func readyToAnswer(m model) model {
	m.liveBuilder = &strings.Builder{}
	m.liveThinkingBuilder = &strings.Builder{}
	m.models = []string{"test"}
	return m
}

// toolResults is the text the tools gave back in the chat, by tool name.
func toolResults(m model, name string) []string {
	var out []string
	for _, msg := range m.messages {
		if msg.Role == "Tool" && msg.ToolName == name {
			out = append(out, msg.Content)
		}
	}
	return out
}

// A second request for the same path keeps one row, and the latest text is
// the one the user would see and write.
func TestStageKeepsTheLatestChangeForAPath(t *testing.T) {
	inTempDir(t)
	batch, rows := stageChanges([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "notes.txt", "content": "first"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "notes.txt", "content": "second"}}},
	})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if len(batch) != 1 {
		t.Fatalf("batch = %d calls, want 1", len(batch))
	}
	if diff := strings.Join(changeLines(batch[0]), "\n"); !strings.Contains(diff, "+ second") || strings.Contains(diff, "first") {
		t.Errorf("the latest text should win:\n%s", diff)
	}

	// "./notes.txt" is the same file, so it is still one row.
	batch, rows = stageChanges([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "notes.txt", "content": "first"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "./notes.txt", "content": "second"}}},
	})
	if len(rows) != 1 || len(batch) != 1 {
		t.Errorf("two names for one file made %d rows and %d calls", len(rows), len(batch))
	}
}

// Every file in a batch goes through the guards: the unsafe one is refused
// with its reason, and the safe one is written.
func TestBatchKeepsTheGuardForEveryFile(t *testing.T) {
	inTempDir(t)
	m := readyToAnswer(screenFitModel(90, 30))
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "../escape.txt", "content": "x"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "ok.txt", "content": "y"}}},
	})

	next, _ := m.Update(keyMsg("a"))
	m = next.(model)
	if data, err := os.ReadFile("ok.txt"); err != nil || string(data) != "y" {
		t.Errorf("the safe file = %q (%v)", data, err)
	}
	results := strings.Join(toolResults(m, "write_file"), "\n")
	if !strings.Contains(results, "outside the folder") {
		t.Errorf("the model should hear why the path was refused: %q", results)
	}
}

// A path outside the start folder, hidden, or with no text is marked on the
// list, so the user can see it before anything runs.
func TestStageMarksUnsafePaths(t *testing.T) {
	inTempDir(t)
	m := screenFitModel(100, 30)
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "../out.txt", "content": "x"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": ".secret", "content": "x"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "fine.txt", "content": "ok"}}},
	})
	if len(m.approveChanges) != 3 {
		t.Fatalf("rows = %d, want 3", len(m.approveChanges))
	}
	for i := 0; i < 2; i++ {
		if m.approveChanges[i].problem == "" {
			t.Errorf("row %d should show a problem", i)
		}
	}
	if m.approveChanges[2].problem != "" {
		t.Errorf("a safe path was marked: %q", m.approveChanges[2].problem)
	}
	if view := m.View(); !strings.Contains(view, "!") {
		t.Errorf("the list should show the problem:\n%s", view)
	}
}

// Enter marks a file and c writes only the marked ones. The model hears about
// the others.
func TestBatchWritesOnlyMarkedFiles(t *testing.T) {
	inTempDir(t)
	m := readyToAnswer(screenFitModel(90, 30))
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "one.txt", "content": "1"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "two.txt", "content": "2"}}},
	})

	next, _ := m.Update(keyMsg("enter"))
	m = next.(model)
	if !m.approveChanges[0].accepted {
		t.Fatal("Enter should mark the row")
	}
	if view := m.View(); !strings.Contains(view, "[x] [WRITE] one.txt") {
		t.Errorf("the mark is not shown:\n%s", view)
	}

	next, _ = m.Update(keyMsg("c"))
	m = next.(model)
	if m.state != stateChat || len(m.approveChanges) != 0 {
		t.Fatalf("state %v, rows %d", m.state, len(m.approveChanges))
	}
	if data, err := os.ReadFile("one.txt"); err != nil || string(data) != "1" {
		t.Errorf("the marked file = %q (%v)", data, err)
	}
	if _, err := os.Stat("two.txt"); err == nil {
		t.Error("the unmarked file should not be written")
	}
	results := strings.Join(toolResults(m, "write_file"), "\n")
	if !strings.Contains(results, "refused") || !strings.Contains(results, "created") {
		t.Errorf("the model should hear both answers: %q", results)
	}
}

// a writes every file in the batch, marked or not.
func TestBatchAcceptAllWritesEveryFile(t *testing.T) {
	inTempDir(t)
	m := readyToAnswer(screenFitModel(90, 30))
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "one.txt", "content": "1"}}},
		{Function: ToolCallFunction{Name: "make_dir", Arguments: map[string]interface{}{"path": "new/folder"}}},
	})

	next, _ := m.Update(keyMsg("a"))
	m = next.(model)
	if m.state != stateChat {
		t.Fatalf("state = %v, want the chat", m.state)
	}
	if _, err := os.Stat("one.txt"); err != nil {
		t.Error("the file was not written")
	}
	if info, err := os.Stat("new/folder"); err != nil || !info.IsDir() {
		t.Errorf("the folder was not made: %v", err)
	}
}

// r cancels the whole batch: nothing is written, and the model is told.
func TestBatchRefuseAllWritesNothing(t *testing.T) {
	inTempDir(t)
	m := readyToAnswer(screenFitModel(90, 30))
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "one.txt", "content": "1"}}},
		{Function: ToolCallFunction{Name: "edit_file", Arguments: map[string]interface{}{"path": "one.txt", "old_text": "1", "new_text": "2"}}},
	})

	next, _ := m.Update(keyMsg("r"))
	m = next.(model)
	if m.state != stateChat || len(m.approveChanges) != 0 || len(m.approveCalls) != 0 {
		t.Fatalf("state %v, rows %d, calls %d", m.state, len(m.approveChanges), len(m.approveCalls))
	}
	if _, err := os.Stat("one.txt"); err == nil {
		t.Error("nothing should have been written")
	}
	// The same path twice is one row, and the latest request is the one the
	// model hears about.
	results := strings.Join(toolResults(m, "edit_file"), "\n")
	if !strings.Contains(results, "refused") {
		t.Errorf("the model should hear the refusal: %q", results)
	}
}

// On a short window the list scrolls, and the marked row stays in view.
func TestApproveListScrollsOnAShortWindow(t *testing.T) {
	inTempDir(t)
	var calls []ToolCall
	for i := 1; i <= 12; i++ {
		calls = append(calls, ToolCall{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
			"path": fmt.Sprintf("file%02d.txt", i), "content": "x",
		}}})
	}
	m := screenFitModel(70, 14)
	m.stageApprove(calls)

	view := m.View()
	if !strings.Contains(view, "file01.txt") {
		t.Fatalf("the first row is not shown:\n%s", view)
	}
	if strings.Contains(view, "file12.txt") {
		t.Error("all rows should not fit on this window")
	}
	for i := 0; i < 20; i++ {
		next, _ := m.Update(keyMsg("down"))
		m = next.(model)
	}
	view = m.View()
	if !strings.Contains(view, "file12.txt") {
		t.Errorf("the last row is not reachable:\n%s", view)
	}
	if !strings.Contains(view, "more above") {
		t.Errorf("the list should say that rows are above:\n%s", view)
	}
	if m.approveCursor != 11 {
		t.Errorf("cursor = %d, want the last row", m.approveCursor)
	}
}

// trash_file moves a file into .trash with a timestamp in its name, and the
// text is still there afterwards.
func TestToolTrashFile(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("old.txt", []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := toolTrashFile(map[string]interface{}{"path": "old.txt"})
	if err != nil {
		t.Fatalf("trash: %v", err)
	}
	if !strings.Contains(out, ".trash") {
		t.Errorf("the result should name the trash folder: %q", out)
	}
	if _, err := os.Stat("old.txt"); err == nil {
		t.Error("the file should have left its place")
	}
	items, err := filepath.Glob(filepath.Join(trashFolderName, "old.txt.*.bak"))
	if err != nil || len(items) != 1 {
		t.Fatalf("trash holds %v (%v), want one timestamped backup", items, err)
	}
	if data, err := os.ReadFile(items[0]); err != nil || string(data) != "keep me" {
		t.Errorf("the trashed text = %q (%v)", data, err)
	}
	if !strings.Contains(filepath.Base(items[0]), ".bak") {
		t.Errorf("the backup name = %q", items[0])
	}
}

// Two files with the same name in the same minute both stay in the trash.
func TestTrashNamesDoNotCollide(t *testing.T) {
	inTempDir(t)
	for _, dir := range []string{"a", "b"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "same.txt"), []byte(dir), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := executeTrashFile(filepath.Join(dir, "same.txt")); err != nil {
			t.Fatalf("trash %s: %v", dir, err)
		}
	}
	items, _ := filepath.Glob(filepath.Join(trashFolderName, "same.txt.*.bak"))
	if len(items) != 2 {
		t.Fatalf("trash holds %v, want two files", items)
	}
}

// trash_file keeps the rules of the other write tools: the file must exist,
// be plain, be small, and not be the trash folder itself.
func TestTrashRefusesUnsafeFiles(t *testing.T) {
	inTempDir(t)
	if err := os.MkdirAll("folder", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("big.txt", []byte(strings.Repeat("x", maxWriteChars+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"missing.txt", "folder", "big.txt", "../outside.txt", ".env", trashFolderName, ""} {
		if err := executeTrashFile(p); err == nil {
			t.Errorf("trash_file(%q) should be refused", p)
		}
	}
	if data, err := os.ReadFile("big.txt"); err != nil || len(data) != maxWriteChars+1 {
		t.Errorf("a refused file must stay untouched: %d bytes (%v)", len(data), err)
	}
	if info, err := os.Stat("folder"); err != nil || !info.IsDir() {
		t.Errorf("a folder must stay: %v", err)
	}
	if err := os.Symlink("big.txt", "link.txt"); err == nil {
		if err := executeTrashFile("link.txt"); err == nil {
			t.Error("a symlink should be refused")
		}
	}
}

// A trash_file call is one row marked [TRASH], its change view is the warning
// instead of a diff, and y moves the file.
func TestTrashInTheStagingList(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("old.txt", []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := readyToAnswer(screenFitModel(100, 30))
	m.stageApprove([]ToolCall{{Function: ToolCallFunction{Name: "trash_file", Arguments: map[string]interface{}{
		"path": "old.txt",
	}}}})
	if view := m.View(); !strings.Contains(view, "[TRASH] old.txt") {
		t.Fatalf("the row should be marked [TRASH]:\n%s", view)
	}

	next, _ := m.Update(keyMsg("d"))
	m = next.(model)
	if view := m.View(); !strings.Contains(view, trashWarning) {
		t.Fatalf("the change view should show the warning:\n%s", view)
	}
	if view := m.View(); strings.Contains(view, "   + ") {
		t.Errorf("a trash must show no code diff:\n%s", view)
	}
	next, _ = m.Update(keyMsg("esc"))
	m = next.(model)

	next, _ = m.Update(keyMsg("y"))
	m = next.(model)
	if m.state != stateChat {
		t.Fatalf("state = %v, want the chat", m.state)
	}
	if _, err := os.Stat("old.txt"); err == nil {
		t.Error("y should have moved the file")
	}
	if items, _ := filepath.Glob(filepath.Join(trashFolderName, "old.txt.*.bak")); len(items) != 1 {
		t.Errorf("trash holds %v, want one file", items)
	}
	if results := strings.Join(toolResults(m, "trash_file"), "\n"); !strings.Contains(results, ".trash") {
		t.Errorf("the model should hear where the file went: %q", results)
	}
}

// s marks every file of a long list, and s again clears the marks. Nothing
// runs until c.
func TestSelectAllMarksEveryFile(t *testing.T) {
	inTempDir(t)
	m := readyToAnswer(screenFitModel(90, 30))
	var calls []ToolCall
	for i := 1; i <= 5; i++ {
		calls = append(calls, ToolCall{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{
			"path": fmt.Sprintf("file%d.txt", i), "content": "x",
		}}})
	}
	m.stageApprove(calls)

	next, _ := m.Update(keyMsg("s"))
	m = next.(model)
	for i, c := range m.approveChanges {
		if !c.accepted {
			t.Errorf("row %d is not marked", i)
		}
	}
	if _, err := os.Stat("file1.txt"); err == nil {
		t.Error("s must not write anything")
	}
	if m.state != stateApproveWrite || !strings.Contains(m.View(), "[x] [WRITE] file5.txt") {
		t.Errorf("the marks should be shown:\n%s", m.View())
	}

	next, _ = m.Update(keyMsg("s"))
	m = next.(model)
	for i, c := range m.approveChanges {
		if c.accepted {
			t.Errorf("row %d is still marked", i)
		}
	}

	next, _ = m.Update(keyMsg("s"))
	m = next.(model)
	next, _ = m.Update(keyMsg("c"))
	m = next.(model)
	for i := 1; i <= 5; i++ {
		if _, err := os.Stat(fmt.Sprintf("file%d.txt", i)); err != nil {
			t.Errorf("file%d.txt was not written: %v", i, err)
		}
	}
}

// Every call of a batch goes through the guards again when it runs: a safe
// trash moves its file, a missing one and an outside write are refused.
func TestBatchGuardsEveryTrash(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("good.txt", []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := readyToAnswer(screenFitModel(100, 30))
	m.stageApprove([]ToolCall{
		{Function: ToolCallFunction{Name: "trash_file", Arguments: map[string]interface{}{"path": "good.txt"}}},
		{Function: ToolCallFunction{Name: "trash_file", Arguments: map[string]interface{}{"path": "missing.txt"}}},
		{Function: ToolCallFunction{Name: "write_file", Arguments: map[string]interface{}{"path": "../out.txt", "content": "x"}}},
	})

	next, _ := m.Update(keyMsg("a"))
	m = next.(model)
	if _, err := os.Stat("good.txt"); err == nil {
		t.Error("the safe file should have moved to the trash")
	}
	if items, _ := filepath.Glob(filepath.Join(trashFolderName, "good.txt.*.bak")); len(items) != 1 {
		t.Errorf("trash holds %v, want one file", items)
	}
	results := strings.Join(toolResults(m, "trash_file"), "\n")
	if !strings.Contains(results, "does not exist") {
		t.Errorf("the model should hear why the missing file was refused: %q", results)
	}
	if out := strings.Join(toolResults(m, "write_file"), "\n"); !strings.Contains(out, "outside the folder") {
		t.Errorf("the model should hear why the write was refused: %q", out)
	}
}

// The trash folder itself must be a plain folder: a symlink named .trash would
// move files outside the start folder.
func TestTrashFolderMustBeAPlainFolder(t *testing.T) {
	inTempDir(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, trashFolderName); err != nil {
		t.Skip("symlinks are not available here")
	}
	if err := os.WriteFile("old.txt", []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := executeTrashFile("old.txt"); err == nil {
		t.Error("a symlinked trash folder should be refused")
	}
	if _, err := os.Stat("old.txt"); err != nil {
		t.Error("the file should stay where it is")
	}
	if entries, err := os.ReadDir(outside); err == nil && len(entries) != 0 {
		t.Errorf("nothing may land outside the start folder: %v", entries)
	}

	// A plain file named .trash is refused too.
	if err := os.Remove(trashFolderName); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trashFolderName, []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := executeTrashFile("old.txt"); err == nil {
		t.Error("a file named .trash should be refused")
	}
}

// n refuses a trash in a batch, so the file stays where it is.
func TestBatchRefusesATrash(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("old.txt", []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := readyToAnswer(screenFitModel(90, 30))
	m.stageApprove([]ToolCall{{Function: ToolCallFunction{Name: "trash_file", Arguments: map[string]interface{}{
		"path": "old.txt",
	}}}})
	next, _ := m.Update(keyMsg("n"))
	m = next.(model)
	if _, err := os.Stat("old.txt"); err != nil {
		t.Errorf("the file should still be there: %v", err)
	}
	if _, err := os.Stat(trashFolderName); err == nil {
		t.Error("no trash folder should have been made")
	}
	if results := strings.Join(toolResults(m, "trash_file"), "\n"); !strings.Contains(results, "refused") {
		t.Errorf("the model should hear the refusal: %q", results)
	}
}

// append_file adds text at the end and keeps the old text. The file must
// already exist and must not be a folder.
func TestToolAppendFile(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("log.txt", []byte("line one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := toolAppendFile(map[string]interface{}{"path": "log.txt", "content": "line two\n"})
	if err != nil || !strings.Contains(out, "added") {
		t.Fatalf("append = %q, %v", out, err)
	}
	if data, err := os.ReadFile("log.txt"); err != nil || string(data) != "line one\nline two\n" {
		t.Errorf("file = %q (%v), want the old text and the new text", data, err)
	}
	if _, err := toolAppendFile(map[string]interface{}{"path": "new.txt", "content": "x"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a missing file must be refused, got %v", err)
	}
	if err := os.Mkdir("dir", 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := toolAppendFile(map[string]interface{}{"path": "dir", "content": "x"}); err == nil {
		t.Error("a folder must be refused")
	}
	if _, err := toolAppendFile(map[string]interface{}{"path": "log.txt"}); err == nil {
		t.Error("a call without content must be refused")
	}
	// A small model sometimes sends a number: it counts as text, like it does
	// for write_file.
	if out, err := toolAppendFile(map[string]interface{}{"path": "log.txt", "content": 42}); err != nil || !strings.Contains(out, "added") {
		t.Errorf("append of a number = %q, %v", out, err)
	}
}

// Two appends to one file are two rows: each one adds text, so one does not
// replace the other. An append is a write tool, so it waits for the user.
func TestAppendFileKeepsItsOwnRow(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("log.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, rows := stageChanges([]ToolCall{
		{Function: ToolCallFunction{Name: "append_file", Arguments: map[string]interface{}{"path": "log.txt", "content": "a"}}},
		{Function: ToolCallFunction{Name: "append_file", Arguments: map[string]interface{}{"path": "log.txt", "content": "b"}}},
	})
	if len(rows) != 2 {
		t.Fatalf("%d rows, want 2 (one per append)", len(rows))
	}
	if rows[0].kind != "append_file" || rows[0].problem != "" {
		t.Errorf("row = %+v", rows[0])
	}
	if got := changeKindLabel("append_file"); got != "APPEND" {
		t.Errorf("label = %q, want APPEND", got)
	}
	if !callsNeedApproval([]ToolCall{{Function: ToolCallFunction{Name: "append_file"}}}) {
		t.Error("an append must wait for the user")
	}
}

// A staging row already says when an edit or a new folder cannot work, so
// the user does not mark a change that must fail.
func TestStageChangeProblems(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("taken", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, rows := stageChanges([]ToolCall{
		{Function: ToolCallFunction{Name: "edit_file", Arguments: map[string]interface{}{"path": "missing.txt", "old_text": "a", "new_text": "b"}}},
		{Function: ToolCallFunction{Name: "make_dir", Arguments: map[string]interface{}{"path": "taken"}}},
	})
	if len(rows) != 2 {
		t.Fatalf("%d rows, want 2", len(rows))
	}
	for i, want := range []string{"does not exist", "file with that name"} {
		if !strings.Contains(rows[i].problem, want) {
			t.Errorf("row %d problem = %q, want %q", i, rows[i].problem, want)
		}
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
