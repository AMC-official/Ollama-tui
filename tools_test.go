package main

import (
	"archive/zip"
	"encoding/json"
	"github.com/charmbracelet/lipgloss"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProcessFileWithLimitsOff(t *testing.T) {
	limitsDisabled.Store(true)
	defer limitsDisabled.Store(false)

	// Text: with the limits off the whole file is kept, no truncation.
	txt := filepath.Join(t.TempDir(), "big.txt")
	body := strings.Repeat("a", maxAttachBytes+5000)
	if err := os.WriteFile(txt, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	msg, ok := processFile(txt).(fileAttachedMsg)
	if !ok {
		t.Fatal("expected a fileAttachedMsg")
	}
	if got := len(msg.attachment.Text); got != len(body) {
		t.Errorf("with the limits off the text should not be cut: got %d, want %d", got, len(body))
	}

	// Images: with the limits off an oversized image is attached, not refused.
	img := filepath.Join(t.TempDir(), "big.png")
	data := make([]byte, maxImageBytes+1)
	if err := os.WriteFile(img, data, 0o644); err != nil {
		t.Fatal(err)
	}
	msg, ok = processFile(img).(fileAttachedMsg)
	if !ok {
		t.Fatal("with the limits off an oversized image should attach, not error")
	}
	if !msg.attachment.IsImage {
		t.Errorf("unexpected attachment: %+v", msg.attachment)
	}
}

func TestExtractXMLFromZipLimited(t *testing.T) {
	// A zip entry bigger than the cap is cut at the cap, not read in full.
	path := filepath.Join(t.TempDir(), "big.docx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(strings.Repeat("a", maxXMLBytes+1000))); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := extractXMLFromZip(path, "word/document.xml", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != maxXMLBytes {
		t.Errorf("xml length = %d, want the cap %d", len(got), maxXMLBytes)
	}
}

func TestProcessFileErrors(t *testing.T) {
	if msg, ok := processFile("program.exe").(fileErrorMsg); !ok || !strings.Contains(msg.err, ".exe") {
		t.Errorf("unsupported types should give a fileErrorMsg naming the extension, got %v", msg)
	}
	if _, ok := processFile(filepath.Join(t.TempDir(), "missing.txt")).(fileErrorMsg); !ok {
		t.Error("a missing file should give a fileErrorMsg")
	}
}

// --- header ---

func TestTokenMeter(t *testing.T) {
	tests := []struct {
		name  string
		chars int
		color lipgloss.Color
	}{
		{"low usage is green", 400, colorGreen},
		{"above 75% is yellow", 4096 * 4 * 8 / 10, colorYellow},
		{"above 90% is red", 4096 * 4, colorRed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := model{messages: []ChatMessage{{Role: "You", Content: strings.Repeat("a", tt.chars)}}}
			used, _, color := m.tokenMeter()
			if used != tt.chars/4 {
				t.Errorf("used = %d, want %d", used, tt.chars/4)
			}
			if color != tt.color {
				t.Errorf("color = %v, want %v", color, tt.color)
			}
		})
	}
}

func TestHeaderLines(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		want          int
	}{
		{"big window has the two-line header", 100, 40, 3},
		{"narrow window is compact", 50, 40, 2},
		{"short window is compact", 100, 20, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := model{width: tt.width, height: tt.height}
			if got := m.headerLines(); got != tt.want {
				t.Errorf("headerLines() = %d, want %d", got, tt.want)
			}
		})
	}
}

// --- tools ---

func TestEvalExpr(t *testing.T) {
	tests := []struct {
		in   string
		want float64
	}{
		{"1+2*3", 7},
		{"(1+2)*3", 9},
		{"2^3^2", 512}, // right-associative: 2^(3^2)
		{"-2^2", -4},   // the power binds tighter than the minus
		{"2^-1", 0.5},
		{"10/4", 2.5},
		{"7%3", 1},
		{"  4 * ( 2 + 3 ) ", 20},
		{"sqrt(16)+abs(-2)", 6},
		{"round(2.5)+floor(1.9)+ceil(0.1)", 5},
		{"2*pi", 2 * math.Pi},
		{"e", math.E},
	}
	for _, tt := range tests {
		got, err := evalExpr(tt.in)
		if err != nil {
			t.Errorf("evalExpr(%q) failed: %v", tt.in, err)
			continue
		}
		if math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("evalExpr(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestEvalExprErrors(t *testing.T) {
	for _, in := range []string{"", "2+", "(1", "1/0", "7%0", "abc", "sqrt(-1)", "2 3", "1..2", "foo(1)"} {
		if _, err := evalExpr(in); err == nil {
			t.Errorf("evalExpr(%q) should fail", in)
		}
	}
}

func TestEvalExprLimits(t *testing.T) {
	// Too long: rejected before parsing.
	if _, err := evalExpr(strings.Repeat("1", maxExprLen+1)); err == nil {
		t.Error("an expression longer than the limit should fail")
	}
	// Exactly at the length limit, it still works.
	if _, err := evalExpr(strings.Repeat("1+", maxExprLen/2-1) + "1"); err != nil {
		t.Errorf("an expression at the length limit should work, got %v", err)
	}
	// Nesting past the depth limit: rejected, no stack overflow.
	// (Kept under the length limit; 100 levels at 2 chars each are 200 bytes.)
	if _, err := evalExpr(strings.Repeat("(", 100) + "1" + strings.Repeat(")", 100)); err == nil {
		t.Error("parentheses nested past the depth limit should fail")
	}
	if _, err := evalExpr(strings.Repeat("-", 100) + "1"); err == nil {
		t.Error("signs nested past the depth limit should fail")
	}
	if _, err := evalExpr(strings.Repeat("sqrt(", 70) + "16" + strings.Repeat(")", 70)); err == nil {
		t.Error("functions nested past the depth limit should fail")
	}
	// Nesting at the depth limit still works.
	want := 1.0
	for range 64 {
		want = -want
	}
	got, err := evalExpr(strings.Repeat("-", maxExprDepth) + "1")
	if err != nil {
		t.Errorf("nesting at the depth limit should work, got %v", err)
	} else if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
	got, err = evalExpr(strings.Repeat("(", maxExprDepth) + "1" + strings.Repeat(")", maxExprDepth))
	if err != nil {
		t.Errorf("parentheses at the depth limit should work, got %v", err)
	} else if got != 1 {
		t.Errorf("got %v, want 1", got)
	}
}

func TestRunTool(t *testing.T) {
	if got := runTool("calculate", map[string]interface{}{"expression": "6*7"}); got != "42" {
		t.Errorf("got %q, want 42", got)
	}
	if got := runTool("calculate", map[string]interface{}{"expression": "0.1+0.2"}); got != "0.3" {
		t.Errorf("floating point noise should be rounded away, got %q", got)
	}
	if got := runTool("calculate", map[string]interface{}{"expression": "1/0"}); !strings.HasPrefix(got, "error:") {
		t.Errorf("errors should come back as text starting with error:, got %q", got)
	}
	if got := runTool("no_such_tool", nil); !strings.HasPrefix(got, "error:") {
		t.Errorf("unknown tools should give an error, got %q", got)
	}
}

func TestToolCurrentTime(t *testing.T) {
	got, err := toolCurrentTime(map[string]interface{}{"timezone": "UTC"})
	if err != nil || !strings.Contains(got, "UTC") {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := toolCurrentTime(map[string]interface{}{"timezone": "Not/AZone"}); err == nil {
		t.Error("an unknown time zone should be an error")
	}
	if got, err := toolCurrentTime(nil); err != nil || got == "" {
		t.Errorf("no arguments should give the local time, got %q, %v", got, err)
	}
}

func TestToolDefs(t *testing.T) {
	defs := toolDefs()
	if len(defs) != len(toolSpecs) {
		t.Fatalf("got %d definitions for %d tools", len(defs), len(toolSpecs))
	}
	if _, err := json.Marshal(defs); err != nil {
		t.Fatalf("definitions must be valid JSON: %v", err)
	}
	names := map[string]bool{}
	for _, d := range defs {
		if d.Type != "function" || d.Function.Description == "" {
			t.Errorf("incomplete definition: %+v", d)
		}
		names[d.Function.Name] = true
	}
	for _, want := range []string{"get_current_time", "calculate", "list_files", "read_file",
		"get_file_metadata", "grep_search", "browse_dirs"} {
		if !names[want] {
			t.Errorf("tool %q is missing", want)
		}
	}
}

// Every parameter has an explicit type and a description, and every required
// name is a real parameter. A small model reads these schemas word for word.
func TestToolSchemasAreStrict(t *testing.T) {
	for _, d := range toolDefs() {
		if strings.TrimSpace(d.Function.Description) == "" {
			t.Errorf("%s has no description", d.Function.Name)
		}
		props, ok := d.Function.Parameters["properties"].(map[string]interface{})
		if !ok {
			t.Fatalf("%s has no properties map", d.Function.Name)
		}
		have := map[string]bool{}
		for name, raw := range props {
			p, ok := raw.(map[string]interface{})
			if !ok {
				t.Errorf("%s.%s is not an object", d.Function.Name, name)
				continue
			}
			if typ, ok := p["type"].(string); !ok || typ == "" {
				t.Errorf("%s.%s has no type", d.Function.Name, name)
			}
			if desc, ok := p["description"].(string); !ok || strings.TrimSpace(desc) == "" {
				t.Errorf("%s.%s has no description", d.Function.Name, name)
			}
			have[name] = true
		}
		req, ok := d.Function.Parameters["required"].([]string)
		if !ok {
			t.Errorf("%s has no required list", d.Function.Name)
			continue
		}
		for _, name := range req {
			if !have[name] {
				t.Errorf("%s requires %q, which is not a parameter", d.Function.Name, name)
			}
		}
	}
}

// get_file_metadata gives the size and the dates of one file, and says when a
// file does not exist.
func TestToolGetFileMetadata(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("note.txt", []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := toolGetFileMetadata(map[string]interface{}{"path": "note.txt"})
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	for _, want := range []string{"size: 5 bytes", "modified:", "created:"} {
		if !strings.Contains(out, want) {
			t.Errorf("metadata has no %q:\n%s", want, out)
		}
	}
	if _, err := toolGetFileMetadata(map[string]interface{}{"path": "missing.txt"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a missing file should say so, got %v", err)
	}
}

// grep_search gives file names with line numbers, searches the folder it is
// given, skips binary files and stops at 20 matches.
func TestToolGrepSearch(t *testing.T) {
	inTempDir(t)
	if err := os.Mkdir("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"a.txt":     "first\nTODO one\nlast\n",
		"sub/b.txt": "TODO two\n",
		"bin.dat":   "TODO\x00binary",
		"sub/c.txt": "nothing here\n",
	}
	for name, text := range files {
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := toolGrepSearch(map[string]interface{}{"text": "TODO"})
	if err != nil {
		t.Fatalf("grep: %v", err)
	}
	for _, want := range []string{"a.txt:2: TODO one", "sub/b.txt:1: TODO two"} {
		if !strings.Contains(out, want) {
			t.Errorf("grep result has no %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "bin.dat") {
		t.Errorf("a binary file must not be searched:\n%s", out)
	}
	// A folder argument keeps the search inside it.
	out, err = toolGrepSearch(map[string]interface{}{"text": "TODO", "path": "sub"})
	if err != nil || strings.Contains(out, "a.txt") {
		t.Errorf("grep in sub = %q, %v", out, err)
	}
	if out, err := toolGrepSearch(map[string]interface{}{"text": "zzz-not-there"}); err != nil || !strings.Contains(out, "no text file") {
		t.Errorf("no match = %q, %v", out, err)
	}
	// The limit holds: 50 matches in one file show 20 lines.
	if err := os.WriteFile("many.txt", []byte(strings.Repeat("hit\n", 50)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = toolGrepSearch(map[string]interface{}{"text": "hit"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "many.txt:"); got != 20 {
		t.Errorf("grep showed %d matches, want 20:\n%s", got, out)
	}
	if !strings.Contains(out, "only the first 20") {
		t.Errorf("the cut should say so:\n%s", out)
	}
}

// Every offered tool runs once with a normal call and answers without an
// error. This is the guard against a tool that looks fine in its schema but
// fails on a real path.
func TestEveryToolRuns(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("a.txt", []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writesEnabled.Store(true)
	defer writesEnabled.Store(false)
	calls := []struct {
		name string
		args map[string]interface{}
	}{
		{"get_current_time", nil},
		{"calculate", map[string]interface{}{"expression": "2+2"}},
		{"list_files", nil},
		{"read_file", map[string]interface{}{"path": "a.txt"}},
		{"get_file_metadata", map[string]interface{}{"path": "a.txt"}},
		{"grep_search", map[string]interface{}{"text": "hello"}},
		{"browse_dirs", nil},
		{"write_file", map[string]interface{}{"path": "new.txt", "content": "x"}},
		{"edit_file", map[string]interface{}{"path": "a.txt", "old_text": "hello", "new_text": "bye"}},
		{"append_file", map[string]interface{}{"path": "a.txt", "content": "\nmore"}},
		{"make_dir", map[string]interface{}{"path": "made"}},
		{"trash_file", map[string]interface{}{"path": "new.txt"}},
	}
	for _, c := range calls {
		out := runTool(c.name, c.args)
		if strings.HasPrefix(out, "error:") {
			t.Errorf("%s failed: %s", c.name, out)
		}
	}
	if data, err := os.ReadFile("a.txt"); err != nil || string(data) != "bye\n\nmore" {
		t.Errorf("the edit and the append should both be in a.txt: %q (%v)", data, err)
	}
}

// The summary counts the files that hold the text, not every file read.
func TestGrepCountsFilesWithMatches(t *testing.T) {
	inTempDir(t)
	for name, text := range map[string]string{
		"a.txt": "hit\nhit\n",
		"b.txt": "nothing\n",
		"c.txt": "hit\n",
	} {
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := toolGrepSearch(map[string]interface{}{"text": "hit"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "3 match(es) in 2 file(s)") {
		t.Errorf("summary is wrong, want 3 matches in 2 files:\n%s", out)
	}
}

// browse_dirs lists folders only, stays inside the start folder and does not
// follow a symlink.
func TestToolBrowseDirs(t *testing.T) {
	inTempDir(t)
	for _, d := range []string{"src/util", ".git/objects"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("src/main.go", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, "escape"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	out, err := toolBrowseDirs(nil)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	if !strings.Contains(out, "src/") {
		t.Errorf("browse should show src/:\n%s", out)
	}
	for _, bad := range []string{".git/", "src/main.go", "escape/"} {
		if strings.Contains(out, bad) {
			t.Errorf("browse must not show %q:\n%s", bad, out)
		}
	}
	out, err = toolBrowseDirs(map[string]interface{}{"path": "src", "depth": "2"})
	if err != nil || !strings.Contains(out, "util/") {
		t.Errorf("browse src depth 2 = %q, %v", out, err)
	}
	if _, err := toolBrowseDirs(map[string]interface{}{"path": ".."}); err == nil {
		t.Error("browse above the start folder should be refused")
	}
	if _, err := toolBrowseDirs(map[string]interface{}{"path": "src/main.go"}); err == nil {
		t.Error("browse on a file should be refused")
	}
}

func TestBuildChatMessagesWithTools(t *testing.T) {
	call := ToolCall{Function: ToolCallFunction{Name: "get_current_time", Arguments: map[string]interface{}{"timezone": "UTC"}}}
	history := []ChatMessage{
		{Role: "You", Content: "what time is it?"},
		{Role: "AI", ToolCalls: []ToolCall{call}}, // no text, only a tool request: must still be sent
		{Role: "Tool", ToolName: "get_current_time", Content: "Monday, 12:00"},
	}
	want := []OllamaChatMsg{
		{Role: "user", Content: "what time is it?"},
		{Role: "assistant", ToolCalls: []ToolCall{call}},
		{Role: "tool", ToolName: "get_current_time", Content: "Monday, 12:00"},
	}
	if got := buildChatMessages(history, "", nil); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestIsNoteMsg(t *testing.T) {
	notes := []ChatMessage{
		{Role: "System", Content: "Loaded model"},
		{Role: "Tool", ToolName: "calculate", Content: "4"},
		{Role: "AI", ToolCalls: []ToolCall{{}}},
	}
	for _, m := range notes {
		if !isNoteMsg(m) {
			t.Errorf("%+v should be a note", m)
		}
	}
	chat := []ChatMessage{
		{Role: "You", Content: ""},
		{Role: "AI", Content: "hello", ToolCalls: []ToolCall{{}}},
		{Role: "AI"},
	}
	for _, m := range chat {
		if isNoteMsg(m) {
			t.Errorf("%+v should be a normal message", m)
		}
	}
}

func TestShortenAndDescribeCalls(t *testing.T) {
	if got := shorten("  hello \n  world  ", 100); got != "hello world" {
		t.Errorf("got %q", got)
	}
	if got := shorten("abcdef", 3); got != "abc…" {
		t.Errorf("got %q", got)
	}

	noArgs := []ToolCall{{Function: ToolCallFunction{Name: "get_current_time"}}}
	if got := describeCalls(noArgs); got != "get_current_time()" {
		t.Errorf("got %q", got)
	}
	withArgs := []ToolCall{{Function: ToolCallFunction{Name: "get_current_time", Arguments: map[string]interface{}{"timezone": "UTC"}}}}
	if got := describeCalls(withArgs); got != `get_current_time({"timezone":"UTC"})` {
		t.Errorf("got %q", got)
	}
}

func TestSafePathAndFileTools(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)

	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "a.txt"), "hi")
	write(filepath.Join(root, ".secret"), "x")
	write(filepath.Join(root, "bin.dat"), "\x00\x01\x02")
	write(filepath.Join(outside, "o.txt"), "outside")
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	good := []string{"a.txt", "./a.txt", "sub", "."}
	bad := []string{filepath.Join(outside, "o.txt"), "../nothing", ".secret", "missing.txt"}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err == nil {
		bad = append(bad, "link/o.txt") // a symlink must not be a way out
	}
	for _, p := range good {
		if _, err := safePath(p); err != nil {
			t.Errorf("safePath(%q) should work: %v", p, err)
		}
	}
	for _, p := range bad {
		if _, err := safePath(p); err == nil {
			t.Errorf("safePath(%q) should be refused", p)
		}
	}

	if got, err := toolReadFile(map[string]interface{}{"path": "a.txt"}); err != nil || got != "hi" {
		t.Errorf("read_file a.txt = %q, %v", got, err)
	}
	if _, err := toolReadFile(map[string]interface{}{"path": "sub"}); err == nil {
		t.Error("read_file on a folder should fail")
	}
	if _, err := toolReadFile(map[string]interface{}{"path": "bin.dat"}); err == nil {
		t.Error("read_file on a binary file should fail")
	}

	out, err := toolListFiles(map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "a.txt") || !strings.Contains(out, "sub/") || strings.Contains(out, ".secret") {
		t.Errorf("list_files should show files and folders but not hidden ones, got %q", out)
	}
}

// --- cloud backends (OpenRouter / OpenAI) ---

func collect(sse string) ([]OllamaGenerateRes, error) {
	var got []OllamaGenerateRes
	err := streamOpenAI(strings.NewReader(sse), func(r OllamaGenerateRes) bool {
		got = append(got, r)
		return true
	})
	return got, err
}
