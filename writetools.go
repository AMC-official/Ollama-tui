package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// --- Write tools (experimental) ---
//
// These tools change files, so they are off by default and turned on with
// ":writes on". Even then, every answer that asks for one stops at a y/n
// question before anything is written, and a refusal is passed back to the
// model. They stay inside the folder the app was started in, never touch
// hidden files or folders, and never write more than 1 MB at a time.
//
// The switch is package-level, like :limits, because the tool list and the
// tool runner both need it without a screen.

const maxWriteChars = 1 << 20 // 1 MB of text: enough for code, small for a mistake

// writesEnabled is the :writes toggle, saved with the settings.
var writesEnabled atomic.Bool

// writeToolsOn reports whether the model hears about the write tools.
func writeToolsOn() bool { return writesEnabled.Load() }

// writeSpecs are the tools that change files. They are only offered when the
// user turned them on.
var writeSpecs = []toolSpec{
	{
		name:        "write_file",
		description: "Create a file or replace its whole text, relative to the folder the user started this app in. Missing folders on the way are made. The user sees the text and must allow it before anything is written.",
		properties: map[string]interface{}{
			"path":    strProp("Path of the file, for example notes.txt or src/main.go."),
			"content": strProp("The whole new text of the file."),
		},
		required: []string{"path", "content"},
		run:      toolWriteFile,
	},
	{
		name:        "edit_file",
		description: "Change one place in an existing text file: old_text is replaced by new_text. old_text must appear exactly once. The user must allow it before anything is written.",
		properties: map[string]interface{}{
			"path":     strProp("Path of the file to change."),
			"old_text": strProp("The exact text to replace. Long enough to appear only once."),
			"new_text": strProp("The text that takes its place. Empty deletes the old text."),
		},
		required: []string{"path", "old_text", "new_text"},
		run:      toolEditFile,
	},
	{
		name:        "make_dir",
		description: "Create a folder, relative to the folder the user started this app in. Missing parent folders are made too. The user must allow it before anything is created.",
		properties: map[string]interface{}{
			"path": strProp("Path of the folder, for example notes or src/gen."),
		},
		required: []string{"path"},
		run:      toolMakeDir,
	},
}

// isWriteTool reports whether a tool changes files.
func isWriteTool(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimPrefix(name, "functions.")
	return name == "write_file" || name == "edit_file" || name == "make_dir"
}

// callsNeedApproval reports whether one of these tool calls changes a file
// while the user has to be asked first.
func callsNeedApproval(calls []ToolCall) bool {
	if !writeToolsOn() {
		return false
	}
	for _, c := range calls {
		if isWriteTool(c.Function.Name) {
			return true
		}
	}
	return false
}

// argExact reads one text argument by its exact name. The lenient fallback of
// argString is not used here: a missing path must not turn the file text into
// a file name.
func argExact(args map[string]interface{}, names ...string) string {
	s, _ := argExactOK(args, names...)
	return s
}

// argExactOK is argExact and says whether the argument was there at all. The
// write tool needs that: a missing content field must not become an empty file.
func argExactOK(args map[string]interface{}, names ...string) (string, bool) {
	for _, name := range names {
		if s, ok := argText(args[name]); ok {
			return s, true
		}
	}
	return "", false
}

// writePath resolves a path for a new or changed file. It must stay inside the
// start folder, and no part of it may be hidden. Folders that do not exist yet
// are allowed: write_file makes them first.
func writePath(p string) (string, error) {
	return insideStartFolder(p)
}

// insideStartFolder resolves a path and keeps every part of it in the folder
// the app was started in: no way out with "..", no hidden name, and no
// symlink on the way that leads outside. Parts that do not exist yet are
// allowed, so the model can make new folders and new files.
func insideStartFolder(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("no path given")
	}
	root, err := os.Getwd()
	if err != nil {
		return "", err
	}
	full := p
	if !filepath.IsAbs(full) {
		full = filepath.Join(root, full)
	}
	full = filepath.Clean(full)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the folder the app was started in", p)
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("hidden files and folders are not accessible")
		}
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	// The deepest part that already exists must be inside the real folder: a
	// symlink on the way must not lead out of it.
	existing := full
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	realExisting, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", fmt.Errorf("cannot access %q", p)
	}
	relExisting, err := filepath.Rel(realRoot, realExisting)
	if err != nil || relExisting == ".." || strings.HasPrefix(relExisting, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the folder the app was started in", p)
	}
	return full, nil
}

// shownPath makes a path short enough for the screen: relative to the start
// folder when it is inside it.
func shownPath(path string) string {
	if root, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}

func toolWriteFile(args map[string]interface{}) (string, error) {
	path, err := writePath(argExact(args, "path", "file", "filename", "filepath"))
	if err != nil {
		return "", err
	}
	content, hasContent := argExactOK(args, "content", "text", "body")
	if !hasContent {
		// A missing field is a broken call, not an empty file: replacing a
		// file with nothing would throw the old text away.
		return "", fmt.Errorf("no content given: send the whole new text in the content field")
	}
	if len(content) > maxWriteChars {
		return "", fmt.Errorf("the text is too long (max %d characters)", maxWriteChars)
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return "", fmt.Errorf("that is a folder, not a file")
	}
	existed := false
	if _, err := os.Stat(path); err == nil {
		existed = true
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return "", err
	}
	if existed {
		return fmt.Sprintf("replaced the whole text of %s (%d characters)", shownPath(path), len(content)), nil
	}
	return fmt.Sprintf("created %s (%d characters)", shownPath(path), len(content)), nil
}

func toolEditFile(args map[string]interface{}) (string, error) {
	path, err := writePath(argExact(args, "path", "file", "filename", "filepath"))
	if err != nil {
		return "", err
	}
	old := argExact(args, "old_text", "old", "old_string", "find", "search")
	neu := argExact(args, "new_text", "new", "new_string", "replace", "replacement")
	if old == "" {
		return "", fmt.Errorf("old_text is empty: say which text to replace")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(data) > maxWriteChars {
		return "", fmt.Errorf("that file is too big to edit here (max %d characters)", maxWriteChars)
	}
	// Keep the file's own mode: an edit must not make a script stop running.
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		if perm := info.Mode().Perm(); perm != 0 {
			mode = perm
		}
	}
	switch n := strings.Count(string(data), old); n {
	case 0:
		return "", fmt.Errorf("that text is not in %s", shownPath(path))
	case 1:
	default:
		return "", fmt.Errorf("that text appears %d times in %s: give a longer, unique part", n, shownPath(path))
	}
	updated := strings.Replace(string(data), old, neu, 1)
	if err := os.WriteFile(path, []byte(updated), mode); err != nil {
		return "", err
	}
	return fmt.Sprintf("changed one place in %s", shownPath(path)), nil
}

// The added lines of a change are green and the removed lines are red, so the
// direction of each line is clear at a glance, not only from its sign.
var (
	diffAddStyle = lipgloss.NewStyle().Foreground(colorGreen)
	diffDelStyle = lipgloss.NewStyle().Foreground(colorRed)
)

// diffAddLine is one added line of a change, marked with + and coloured green.
func diffAddLine(text string) string { return diffAddStyle.Render("   + " + text) }

// diffDelLine is one removed line of a change, marked with - and coloured red.
func diffDelLine(text string) string { return diffDelStyle.Render("   - " + text) }

// maxDiffLines is the most lines one text shows on the approval screen. A
// longer text is cut and the rest is counted, so a huge change stays light.
const maxDiffLines = 200

// diffBlock marks every line of a text as added (green) or removed (red).
func diffBlock(text string, add bool) []string {
	lines := strings.Split(text, "\n")
	mark := diffDelLine
	if add {
		mark = diffAddLine
	}
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		if i == maxDiffLines {
			out = append(out, mark(fmt.Sprintf("… (%d more lines)", len(lines)-maxDiffLines)))
			break
		}
		out = append(out, mark(l))
	}
	return out
}

// toolMakeDir creates a folder, and any parent folders it needs.
func toolMakeDir(args map[string]interface{}) (string, error) {
	dir, err := insideStartFolder(argExact(args, "path", "dir", "folder", "directory"))
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("%q is a file, not a folder", shownPath(dir))
		}
		return fmt.Sprintf("the folder %s already exists", shownPath(dir)), nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return fmt.Sprintf("created the folder %s", shownPath(dir)), nil
}

// changeLines shows one tool call for the approval screen. A write or an edit
// shows what would change; the other tools are listed, since they only read.
func changeLines(call ToolCall) []string {
	name := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(call.Function.Name)), "functions.")
	args := call.Function.Arguments
	switch name {
	case "write_file", "edit_file", "make_dir":
		path := argExact(args, "path", "file", "filename", "filepath")
		if path == "" {
			return []string{"✎ " + name + " (no path given)"}
		}
		lines := []string{"✎ " + name + "  " + path}
		switch name {
		case "make_dir":
			lines = append(lines, diffAddLine("(a new folder is made here, with any missing parent folders)"))
			return lines
		case "write_file":
			if _, err := os.Stat(path); err == nil {
				lines = append(lines, "   (the whole text of this file is replaced)")
			} else if _, err := os.Stat(filepath.Dir(path)); err != nil {
				lines = append(lines, "   (the folders for this path are made first)")
			}
			content := argExact(args, "content", "text", "body")
			lines = append(lines, diffBlock(content, true)...)
			if content == "" {
				lines = append(lines, diffAddLine("(an empty file: no text at all)"))
			}
			return lines
		}
		lines = append(lines, diffBlock(argExact(args, "old_text", "old", "old_string", "find", "search"), false)...)
		neu := argExact(args, "new_text", "new", "new_string", "replace", "replacement")
		lines = append(lines, diffBlock(neu, true)...)
		if neu == "" {
			lines = append(lines, diffAddLine("(nothing: the old text is removed)"))
		}
		return lines
	}
	return []string{"• " + name + "(" + shorten(describeArgs(args), 70) + ")  (read-only)"}
}

// describeArgs is the arguments of a call on one short line. The keys are
// sorted, so the screen does not jump about between frames.
func describeArgs(args map[string]interface{}) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		if s, ok := argText(args[k]); ok {
			parts = append(parts, k+"="+shorten(s, 30))
		}
	}
	return strings.Join(parts, ", ")
}

// approveHead is the fixed top of the approval screen.
func approveHead() []string {
	return []string{
		aiLabelStyle.Render("The model wants to change files"),
		grayText("Read the changes first. Nothing is written until you press y."),
		"",
	}
}

// approveHelp is the key line at the bottom of the approval screen.
func (m model) approveHelp() string {
	return keyHelp([][2]string{
		{"y", "allow these changes"},
		{"n/Esc", "refuse (the model is told)"},
		{"↑/↓ PgUp/PgDn", "scroll"},
	}, m.pageInnerWidth())
}

// approveLines is every line of the change list, wrapped at the window width,
// so one counted line is also one line on the screen.
func (m model) approveLines() []string {
	var raw []string
	for _, call := range m.approveCalls {
		raw = append(raw, changeLines(call)...)
		raw = append(raw, "")
	}
	width := m.pageInnerWidth()
	lines := make([]string, 0, len(raw))
	for _, l := range raw {
		lines = append(lines, strings.Split(lipgloss.NewStyle().Width(width).Render(l), "\n")...)
	}
	return lines
}

// approveRoom is how many change lines fit at once: the window minus the
// frame, the title and the note, the blank line and the help line.
func (m model) approveRoom() int {
	room := m.pageInnerHeight() - len(approveHead()) - 1 - strings.Count(m.approveHelp(), "\n")
	if room < 1 {
		room = 1
	}
	return room
}

// scrollLines shows one window of lines, with a note when some are above or
// below it, so a long change can be read in a small window.
func scrollLines(lines []string, offset, room int) []string {
	if room < 1 {
		room = 1
	}
	if offset > len(lines)-1 {
		offset = len(lines) - 1
	}
	if offset < 0 {
		offset = 0
	}
	show := room
	for {
		need := show
		if offset > 0 {
			need++
		}
		if offset+show < len(lines) {
			need++
		}
		if need <= room || show <= 1 {
			break
		}
		show--
	}
	// Near the end the window slides back up, so it stays full and the last
	// line is always on the screen.
	if offset > len(lines)-show {
		offset = len(lines) - show
		if offset < 0 {
			offset = 0
		}
	}
	end := offset + show
	if end > len(lines) {
		end = len(lines)
	}
	out := make([]string, 0, show+2)
	if offset > 0 {
		out = append(out, grayText(fmt.Sprintf("   ↑ %d more above", offset)))
	}
	out = append(out, lines[offset:end]...)
	if end < len(lines) {
		out = append(out, grayText(fmt.Sprintf("   ↓ %d more below", len(lines)-end)))
	}
	return out
}

// approveScreen asks before a file is changed, and shows every change. A long
// change scrolls, so nothing is dropped on a small window.
func (m model) approveScreen() string {
	body := scrollLines(m.approveLines(), m.approveScroll, m.approveRoom())
	rows := append(approveHead(), body...)
	rows = append(rows, "", m.approveHelp())
	return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
}

// updateApproveKey answers the approval question. The arrow keys, j/k,
// PgUp/PgDn, Home/End and g/G move the window over a long change; they never
// answer the question.
func (m model) updateApproveKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	calls := m.approveCalls
	switch msg.String() {
	case "y", "Y":
		m.approveCalls = nil
		m.approveScroll = 0
		m.state = stateChat
		m.writeApproved = true
		return m, m.executeToolCalls(calls)
	case "n", "N", "esc":
		m.approveCalls = nil
		m.approveScroll = 0
		m.state = stateChat
		return m, m.refuseToolCalls(calls)
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "g", "end", "G":
	default:
		return m, nil // every other key does nothing here
	}
	room := m.approveRoom()
	step := room - 2 // two lines go to the "more above/below" notes
	if step < 1 {
		step = 1
	}
	last := len(m.approveLines()) - room + 2
	if last < 0 {
		last = 0
	}
	switch msg.String() {
	case "up", "k":
		m.approveScroll--
	case "down", "j":
		m.approveScroll++
	case "pgup":
		m.approveScroll -= step
	case "pgdown":
		m.approveScroll += step
	case "home", "g":
		m.approveScroll = 0
	case "end", "G":
		m.approveScroll = last
	}
	if m.approveScroll < 0 {
		m.approveScroll = 0
	}
	if m.approveScroll > last {
		m.approveScroll = last
	}
	return m, nil
}

// consoleWrites shows or changes the write tools switch.
func (m *model) consoleWrites(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "on", "yes":
		writesEnabled.Store(true)
		m.config.AllowWrites = true
		saveConfig(m.config)
		m.consolePrint("✓ File changes are on (experimental). The model now hears about write_file, edit_file and make_dir.")
		m.consolePrint("  Every change stops at a y/n question first. The tools stay in the folder you started the app in, and never touch hidden files.")
	case "off", "no":
		writesEnabled.Store(false)
		m.config.AllowWrites = false
		saveConfig(m.config)
		m.consolePrint("✓ File changes are off. The model cannot write or edit files.")
	case "":
		if writeToolsOn() {
			m.consolePrint("File changes are ON (experimental): write_file, edit_file and make_dir, each behind a y/n question. :writes off turns them off.")
		} else {
			m.consolePrint("File changes are OFF. :writes on lets the model create and edit files in the folder you started the app in, with a y/n question before every change.")
		}
	default:
		m.consolePrint("Use :writes on or :writes off.")
	}
}
