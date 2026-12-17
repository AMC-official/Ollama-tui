package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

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

// trashFolderName is the folder, at the root of the start folder, where
// trash_file puts files. Nothing is ever deleted: a trashed file is moved
// here with a timestamp in its name, so it can be put back by hand.
const trashFolderName = ".trash"

// trashStamp is the time part of a trashed file's name
// (main.go.20261213_1330.bak). Minutes are enough, and a second file with the
// same name in the same minute takes a number instead.
const trashStamp = "20060102_1504"

// writesEnabled is the :writes toggle, saved with the settings.
var writesEnabled atomic.Bool

// writeToolsOn reports whether the model hears about the write tools.
func writeToolsOn() bool { return writesEnabled.Load() }

// writeSpecs are the tools that change files. They are only offered when the
// user turned them on.
var writeSpecs = []toolSpec{
	{
		name:        "write_file",
		description: "Create a text file or replace the whole text of one. Missing folders on the way are made. Call this only when you want the whole text to be the content you send. The user sees the text and must allow it before anything is written.",
		properties: map[string]interface{}{
			"path":    strProp("The relative path of the file to write, for example \"notes.txt\" or \"src/main.go\". " + pathRule),
			"content": strProp("The whole new text of the file. Send every line, not only the changed part. An empty text makes an empty file."),
		},
		required: []string{"path", "content"},
		run:      toolWriteFile,
	},
	{
		name:        "edit_file",
		description: "Change one place in an existing text file: old_text is replaced by new_text. old_text MUST already exist in the file and MUST appear exactly once. The file MUST already exist. If you are not sure, use read_file first. The user must allow it before anything is written.",
		properties: map[string]interface{}{
			"path":     strProp("The relative path of the file to change, for example \"src/main.go\". " + pathRule),
			"old_text": strProp("The exact text to replace, copied from the file with its spaces and line breaks. Long enough to appear only once."),
			"new_text": strProp("The text that takes its place. An empty text deletes old_text and nothing else."),
		},
		required: []string{"path", "old_text", "new_text"},
		run:      toolEditFile,
	},
	{
		name:        "append_file",
		description: "Add text to the end of a text file that already exists, and keep the text that is already there. Use write_file to make a new file. The file MUST already exist. If you are not sure, use list_files first. The user sees the text and must allow it before anything is written.",
		properties: map[string]interface{}{
			"path":    strProp("The relative path of an existing file, for example \"notes.txt\" or \"logs/run.txt\". Never a new file: use write_file for that. " + pathRule),
			"content": strProp("The text to add at the end of the file. Start it with \\n when the file already ends with text, so the new text starts on its own line."),
		},
		required: []string{"path", "content"},
		run:      toolAppendFile,
	},
	{
		name:        "make_dir",
		description: "Create a folder, with any missing parent folders. Call this before write_file when the folder does not exist yet (write_file also makes the folders itself). The user must allow it before anything is created.",
		properties: map[string]interface{}{
			"path": strProp("The relative path of the new folder, for example \"notes\" or \"src/gen\". " + pathRule),
		},
		required: []string{"path"},
		run:      toolMakeDir,
	},
	{
		name:        "trash_file",
		description: "Move one file to the .trash folder in the project folder. The file is NOT deleted: it keeps a timestamp in its name and can be put back by hand. The file MUST already exist. It must be a plain file, not a folder and not a symlink. Use this instead of deleting. The user must allow it before the file is moved.",
		properties: map[string]interface{}{
			"path": strProp("The relative path of the existing file to move to the trash, for example \"old/notes.txt\". " + pathRule),
		},
		required: []string{"path"},
		run:      toolTrashFile,
	},
}

// toolName is the plain name of a call: no case, no spaces and no
// "functions." prefix that some models add.
func toolName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	return strings.TrimPrefix(name, "functions.")
}

// isWriteTool reports whether a tool changes files.
func isWriteTool(name string) bool {
	name = toolName(name)
	return name == "write_file" || name == "edit_file" || name == "append_file" || name == "make_dir" || name == "trash_file"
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

// argRawText reads one text argument exactly as it was sent. An append must
// keep a leading newline, and argText would trim it away. A plain number or
// true/false counts as text too, so append_file reads the same call shapes as
// write_file.
func argRawText(args map[string]interface{}, names ...string) (string, bool) {
	for _, name := range names {
		switch v := args[name].(type) {
		case string:
			return v, true
		case float64, bool, int, int64:
			return fmt.Sprint(v), true
		}
	}
	return "", false
}

// The write tools take a few names for the same argument, because models send
// "file" for "path" or "find" for "old_text". The names live here, so a
// guard and a tool can never read a different argument.
func callPath(args map[string]interface{}) string {
	return argExact(args, "path", "file", "filename", "filepath")
}

func callOldText(args map[string]interface{}) string {
	return argExact(args, "old_text", "old", "old_string", "find", "search")
}

func callNewText(args map[string]interface{}) string {
	return argExact(args, "new_text", "new", "new_string", "replace", "replacement")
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
	path, err := writePath(callPath(args))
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

// toolAppendFile adds text to the end of a file that already exists. The old
// text is never touched, so a wrong append can be seen and cut off by hand.
func toolAppendFile(args map[string]interface{}) (string, error) {
	path, err := writePath(callPath(args))
	if err != nil {
		return "", err
	}
	content, hasContent := argRawText(args, "content", "text", "body")
	if !hasContent || content == "" {
		return "", fmt.Errorf("no content given: send the text to add in the content field")
	}
	if len(content) > maxWriteChars {
		return "", fmt.Errorf("the text is too long (max %d characters)", maxWriteChars)
	}
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%q does not exist: use write_file to make it first", callPath(args))
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("symlinks are not accessible")
	}
	if info.IsDir() {
		return "", fmt.Errorf("that is a folder, not a file")
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("that is not a regular file")
	}
	if info.Size()+int64(len(content)) > maxWriteChars {
		return "", fmt.Errorf("the file would become too big (max %d bytes)", maxWriteChars)
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, mode)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return fmt.Sprintf("added %d characters to the end of %s (it is now %d bytes)", len(content), shownPath(path), info.Size()+int64(len(content))), nil
}

func toolEditFile(args map[string]interface{}) (string, error) {
	path, err := writePath(callPath(args))
	if err != nil {
		return "", err
	}
	old := callOldText(args)
	neu := callNewText(args)
	if old == "" {
		return "", fmt.Errorf("old_text is empty: say which text to replace")
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%q does not exist: use write_file to make it first", callPath(args))
		}
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("that is a folder, not a file")
	}
	if info.Size() > maxWriteChars {
		return "", fmt.Errorf("that file is too big to edit here (max %d characters)", maxWriteChars)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	// Keep the file's own mode: an edit must not make a script stop running.
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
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
	diffAddStyle   = lipgloss.NewStyle().Foreground(colorGreen)
	diffDelStyle   = lipgloss.NewStyle().Foreground(colorRed)
	trashWarnStyle = lipgloss.NewStyle().Foreground(colorYellow)
	// trashWarning takes the place of the code diff of a trash_file call:
	// there is no new text to read, only a file that leaves its place.
	trashWarning = "Warning: This file will be moved to .trash/. It can be restored manually."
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

// trashRoot is the .trash folder at the root of the start folder. It is made
// only when a file is moved there.
func trashRoot() string {
	root, err := os.Getwd()
	if err != nil {
		return trashFolderName
	}
	return filepath.Join(root, trashFolderName)
}

// trashProblem runs the guards of trash_file on a resolved path and says why
// the file cannot go to the trash ("" when it can). The staging list and the
// tool both use it, so the row the user sees and the move follow one rule.
func trashProblem(full string) string {
	root := trashRoot()
	if full == root || strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "the trash folder itself cannot be trashed"
	}
	info, err := os.Lstat(full)
	if err != nil {
		return "that file does not exist"
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "symlinks are not accessible"
	}
	if info.IsDir() {
		return "that is a folder, not a file"
	}
	if !info.Mode().IsRegular() {
		return "that is not a regular file"
	}
	if info.Size() > maxWriteChars {
		return fmt.Sprintf("that file is too big to trash (max %d bytes)", maxWriteChars)
	}
	return ""
}

// trashBackupName is the name a file gets in the trash:
// main.go.20261213_1330.bak.
func trashBackupName(base string, at time.Time) string {
	return base + "." + at.Format(trashStamp) + ".bak"
}

// freeTrashName picks a name in dir that is not taken yet. A second file with
// the same name in the same minute takes a number, so nothing is overwritten.
func freeTrashName(dir, base string, at time.Time) string {
	stem := strings.TrimSuffix(trashBackupName(base, at), ".bak")
	name := stem + ".bak"
	for i := 2; i < 1000; i++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return filepath.Join(dir, name)
		}
		name = fmt.Sprintf("%s_%d.bak", stem, i)
	}
	return filepath.Join(dir, stem+"_"+at.Format("150405.000000000")+".bak")
}

// moveToStartTrash moves one file into the .trash folder and returns where it
// went. The file is moved, never deleted, so a mistake can be undone by hand.
func moveToStartTrash(p string) (string, error) {
	full, err := writePath(p)
	if err != nil {
		return "", err
	}
	if problem := trashProblem(full); problem != "" {
		return "", fmt.Errorf("%s", problem)
	}
	dir := trashRoot()
	// The trash must be a plain folder inside the start folder. A symlink
	// named .trash would move the file out of the folder.
	if info, err := os.Lstat(dir); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
		return "", fmt.Errorf("%s is not a plain folder: move it away first", trashFolderName)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := freeTrashName(dir, filepath.Base(full), time.Now())
	if err := os.Rename(full, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// executeTrashFile moves a file to the .trash folder of the start folder. It
// never removes a file: os.Rename only changes its place and its name.
func executeTrashFile(path string) error {
	_, err := moveToStartTrash(path)
	return err
}

// toolTrashFile is the trash_file tool: the move, with the new place in the
// result so the model knows where the file went.
func toolTrashFile(args map[string]interface{}) (string, error) {
	path := callPath(args)
	dest, err := moveToStartTrash(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("moved %s to %s: it is still on disk and can be put back by hand", shownPath(path), shownPath(dest)), nil
}

// changeLines shows one tool call for the approval screen. A write or an edit
// shows what would change; the other tools are listed, since they only read.
func changeLines(call ToolCall) []string {
	name := toolName(call.Function.Name)
	args := call.Function.Arguments
	switch name {
	case "write_file", "edit_file", "append_file", "make_dir", "trash_file":
		path := callPath(args)
		if path == "" {
			return []string{"✎ " + name + " (no path given)"}
		}
		lines := []string{"✎ " + name + "  " + path}
		switch name {
		case "append_file":
			if _, err := os.Stat(path); err != nil {
				lines = append(lines, diffAddLine("(this file does not exist yet: the call fails, use write_file instead)"))
			} else {
				lines = append(lines, "   (added at the END of this file: the text already there stays)")
			}
			content, _ := argRawText(args, "content", "text", "body")
			lines = append(lines, diffBlock(content, true)...)
			if content == "" {
				lines = append(lines, diffAddLine("(nothing: no text to add)"))
			}
			return lines
		case "trash_file":
			lines = append(lines, trashWarnStyle.Render("   "+trashWarning))
			return lines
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
		lines = append(lines, diffBlock(callOldText(args), false)...)
		neu := callNewText(args)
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

// --- The staging list -------------------------------------------------------
//
// A reply can ask for many changes at once. Each file becomes one row of a
// list. The user marks the rows to keep and writes them together, or refuses
// the lot. Nothing is written while the rows wait.

// pendingChange is one file the model wants to write or edit.
type pendingChange struct {
	call     int    // position of the call in the batch
	kind     string // write_file, edit_file, append_file, make_dir or trash_file
	path     string // the path as the model gave it
	problem  string // why it cannot work ("" if it can)
	accepted bool   // the user marked it with [x]
}

// stageChanges makes the rows of the staging list and the batch that will
// run. A later change to the same file replaces the earlier one, so the last
// request wins and the file is written once.
func stageChanges(calls []ToolCall) ([]ToolCall, []pendingChange) {
	batch := make([]ToolCall, 0, len(calls))
	changes := make([]pendingChange, 0, len(calls))
	seen := make(map[string]int, len(calls))
	for _, c := range calls {
		if !isWriteTool(c.Function.Name) {
			batch = append(batch, c) // read-only calls always run
			continue
		}
		key, problem := checkChange(c)
		if toolName(c.Function.Name) == "append_file" {
			// Two appends to one file both count: the second one adds text,
			// it does not replace the first. Each append keeps its own row.
			key = ""
		}
		row := pendingChange{kind: toolName(c.Function.Name), path: callPath(c.Function.Arguments), problem: problem}
		if i, ok := seen[key]; ok && key != "" {
			// The same file again: keep the row where it is, with the newest
			// request in place of the old one.
			row.call = changes[i].call
			row.accepted = changes[i].accepted
			batch[row.call] = c
			changes[i] = row
			continue
		}
		batch = append(batch, c)
		row.call = len(batch) - 1
		changes = append(changes, row)
		if key != "" {
			seen[key] = len(changes) - 1
		}
	}
	return batch, changes
}

// checkChange runs the guards on one change and returns the resolved path,
// which tells two requests for the same file apart, and why the change cannot
// work in one short line. The tools check the same rules again when they run,
// so a row the user marks can still fail with a clear message.
func checkChange(call ToolCall) (string, string) {
	args := call.Function.Arguments
	path := callPath(args)
	if path == "" {
		return "", "no path given"
	}
	full, err := writePath(path)
	if err != nil {
		return "", err.Error()
	}
	switch toolName(call.Function.Name) {
	case "write_file":
		content, ok := argExactOK(args, "content", "text", "body")
		if !ok {
			return full, "no content given"
		}
		if len(content) > maxWriteChars {
			return full, fmt.Sprintf("the text is too long (max %d characters)", maxWriteChars)
		}
	case "append_file":
		content, ok := argRawText(args, "content", "text", "body")
		if !ok || content == "" {
			return full, "no content given"
		}
		if len(content) > maxWriteChars {
			return full, fmt.Sprintf("the text is too long (max %d characters)", maxWriteChars)
		}
		if info, err := os.Stat(full); err != nil {
			return full, "that file does not exist: use write_file to make it first"
		} else if info.IsDir() {
			return full, "that is a folder, not a file"
		} else if info.Size()+int64(len(content)) > maxWriteChars {
			return full, fmt.Sprintf("the file would become too big (max %d bytes)", maxWriteChars)
		}
	case "edit_file":
		if callOldText(args) == "" {
			return full, "no old_text given"
		}
		info, err := os.Stat(full)
		if err != nil {
			return full, "that file does not exist: use write_file to make it first"
		}
		if info.IsDir() {
			return full, "that is a folder, not a file"
		}
		if info.Size() > maxWriteChars {
			return full, fmt.Sprintf("that file is too big to edit here (max %d characters)", maxWriteChars)
		}
	case "make_dir":
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return full, "a file with that name is in the way, not a folder"
		}
	case "trash_file":
		if problem := trashProblem(full); problem != "" {
			return full, problem
		}
	}
	return full, ""
}

// stageApprove puts a batch of calls on the staging screen.
func (m *model) stageApprove(calls []ToolCall) {
	m.clearApprove()
	m.approveCalls, m.approveChanges = stageChanges(calls)
	m.state = stateApproveWrite
}

// clearApprove empties the staging area.
func (m *model) clearApprove() {
	m.approveCalls = nil
	m.approveChanges = nil
	m.approveCursor = 0
	m.approveDiff = false
	m.approveScroll = 0
}

// changeKindLabel is the short word in front of a path.
func changeKindLabel(kind string) string {
	switch kind {
	case "write_file":
		return "WRITE"
	case "edit_file":
		return "EDIT"
	case "append_file":
		return "APPEND"
	case "make_dir":
		return "MKDIR"
	case "trash_file":
		return "TRASH"
	}
	return strings.ToUpper(kind)
}

// atLeastOne keeps a line count usable on a very short window.
func atLeastOne(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

// approveHead is the fixed top of the staging screen.
func (m model) approveHead() []string {
	what := "files"
	if len(m.approveChanges) == 1 {
		what = "file"
	}
	rows := []string{
		aiLabelStyle.Render(fmt.Sprintf("The model wants to change %d %s", len(m.approveChanges), what)),
		grayText("Enter marks, s marks all, d shows the change. Nothing changes until you press a, y or c."),
	}
	if n := m.readOnlyCalls(); n > 0 {
		rows = append(rows, grayText(fmt.Sprintf("%d read-only calls run too.", n)))
	}
	return append(rows, "")
}

// readOnlyCalls counts the calls of the batch that only read.
func (m model) readOnlyCalls() int {
	n := 0
	for _, c := range m.approveCalls {
		if !isWriteTool(c.Function.Name) {
			n++
		}
	}
	return n
}

// approveHelp is the key line under the staging list.
func (m model) approveHelp() string {
	return keyHelp([][2]string{
		{"↑/↓", "move"}, {"Enter/Space", "mark"}, {"s", "mark all"},
		{"d", "see change"}, {"a/y", "accept all"},
		{"c", "accept marked"}, {"r/n/Esc", "refuse all"},
	}, m.pageInnerWidth())
}

// approveDiffHelp is the key line under one file's change.
func (m model) approveDiffHelp() string {
	return keyHelp([][2]string{
		{"↑/↓ PgUp/PgDn", "scroll"},
		{"Enter/Esc", "back to the list"},
	}, m.pageInnerWidth())
}

// changeRows is one line per file: a mark, the kind of change and the path.
func (m model) changeRows() []string {
	room := m.pageInnerWidth() - 2 // the "> " in front of the marked row
	if room < 10 {
		room = 10
	}
	rows := make([]string, 0, len(m.approveChanges))
	for i, c := range m.approveChanges {
		box := "[ ]"
		if c.accepted {
			box = "[x]"
		}
		path := c.path
		if path == "" {
			path = "(no path given)"
		}
		line := box + " [" + changeKindLabel(c.kind) + "] " + path
		if c.problem != "" {
			line += "  ! " + c.problem
		}
		line = shorten(line, room)
		if c.accepted {
			line = diffAddStyle.Render(line)
		}
		if i == m.approveCursor {
			line = listCursorStyle.Render("> ") + line
		} else {
			line = "  " + line
		}
		rows = append(rows, line)
	}
	return rows
}

// approveListRoom is how many list rows fit at once: the window minus the
// frame, the title, the blank line and the help line.
func (m model) approveListRoom() int {
	return atLeastOne(m.pageInnerHeight() - len(m.approveHead()) - 1 - strings.Count(m.approveHelp(), "\n"))
}

// approveDiffRoom is how many change lines fit under one file's title.
func (m model) approveDiffRoom() int {
	return atLeastOne(m.pageInnerHeight() - len(m.diffHead()) - 1 - strings.Count(m.approveDiffHelp(), "\n"))
}

// windowRows shows one window of rows with the marked row in it, and a note
// when some rows are above or below. The result fits in room lines, so a
// short window scrolls the list instead of cutting it.
func windowRows(rows []string, cursor, room int) []string {
	if len(rows) == 0 {
		return nil
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(rows) {
		cursor = len(rows) - 1
	}
	start := 0
	if cursor >= room {
		start = cursor - room + 1
	}
	show := room
	if start+show > len(rows) {
		show = len(rows) - start
	}
	for show > 1 {
		// The notes above and below take a line of the window each.
		need := show
		if start > 0 {
			need++
		}
		if start+show < len(rows) {
			need++
		}
		if need <= room {
			break
		}
		show--
		if cursor >= start+show {
			start = cursor - show + 1
		}
	}
	end := start + show
	out := make([]string, 0, show+2)
	if start > 0 {
		out = append(out, grayText(fmt.Sprintf("   ↑ %d more above", start)))
	}
	out = append(out, rows[start:end]...)
	if end < len(rows) {
		out = append(out, grayText(fmt.Sprintf("   ↓ %d more below", len(rows)-end)))
	}
	return out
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

// approveScreen shows the staging list, or one file's change when it is open.
func (m model) approveScreen() string {
	if m.approveDiff {
		return m.approveDiffScreen()
	}
	rows := append(m.approveHead(), windowRows(m.changeRows(), m.approveCursor, m.approveListRoom())...)
	rows = append(rows, "", m.approveHelp())
	return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
}

// markedChange is the row the cursor is on.
func (m model) markedChange() (pendingChange, bool) {
	if m.approveCursor < 0 || m.approveCursor >= len(m.approveChanges) {
		return pendingChange{}, false
	}
	return m.approveChanges[m.approveCursor], true
}

// diffHead is the top of one file's change.
func (m model) diffHead() []string {
	c, ok := m.markedChange()
	if !ok {
		return []string{aiLabelStyle.Render("Change"), ""}
	}
	rows := []string{aiLabelStyle.Render("Change to " + c.path)}
	if c.problem != "" {
		rows = append(rows, lipgloss.NewStyle().Foreground(colorRed).Render("! "+c.problem))
	}
	return append(rows, "")
}

// approveDiffScreen shows the whole change of the marked file. A long change
// scrolls, so nothing is dropped on a small window.
func (m model) approveDiffScreen() string {
	rows := append(m.diffHead(), scrollLines(m.diffLines(), m.approveScroll, m.approveDiffRoom())...)
	rows = append(rows, "", m.approveDiffHelp())
	return m.clampToWindow(m.pageStyle().Render(lipgloss.JoinVertical(lipgloss.Left, rows...)))
}

// diffLines is the marked file's change, wrapped at the window width, so one
// counted line is also one line on the screen.
func (m model) diffLines() []string {
	c, ok := m.markedChange()
	if !ok || c.call < 0 || c.call >= len(m.approveCalls) {
		return nil
	}
	width := m.pageInnerWidth()
	var lines []string
	for _, l := range changeLines(m.approveCalls[c.call]) {
		lines = append(lines, strings.Split(lipgloss.NewStyle().Width(width).Render(l), "\n")...)
	}
	return lines
}

// scrollMove applies one scroll key to an offset and keeps it inside the
// lines there are.
func scrollMove(key string, offset, total, room int) int {
	step := atLeastOne(room - 2) // two lines go to the "more above/below" notes
	last := total - room + 2
	if last < 0 {
		last = 0
	}
	switch key {
	case "up", "k":
		offset--
	case "down", "j":
		offset++
	case "pgup":
		offset -= step
	case "pgdown":
		offset += step
	case "home", "g":
		offset = 0
	case "end", "G":
		offset = last
	}
	if offset < 0 {
		offset = 0
	}
	if offset > last {
		offset = last
	}
	return offset
}

// updateApproveKey answers the staging screen: the file list, or one change.
func (m model) updateApproveKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.approveDiff {
		return m.updateApproveDiffKey(msg)
	}
	return m.updateApproveListKey(msg)
}

// updateApproveListKey moves in the file list, marks rows, opens one change
// and takes the answer that writes or refuses the batch.
func (m model) updateApproveListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	last := len(m.approveChanges) - 1
	switch msg.String() {
	case "up", "k":
		m.approveCursor--
	case "down", "j":
		m.approveCursor++
	case "pgup":
		m.approveCursor -= atLeastOne(m.approveListRoom() - 2)
	case "pgdown":
		m.approveCursor += atLeastOne(m.approveListRoom() - 2)
	case "home", "g":
		m.approveCursor = 0
	case "end", "G":
		m.approveCursor = last
	case " ", "enter":
		// Enter or Space marks the file for writing, or unmarks it.
		if c, ok := m.markedChange(); ok {
			m.approveChanges[m.approveCursor].accepted = !c.accepted
		}
	case "d", "tab":
		if len(m.approveChanges) > 0 {
			m.approveDiff = true
			m.approveScroll = 0
		}
	case "s", "S":
		// One key for a long list: mark every file, or clear every mark
		// when they are all marked already. c then does the marked ones.
		m.toggleAll()
	case "a", "A", "y", "Y":
		return m, m.answerBatch(func(pendingChange) bool { return true })
	case "c", "C":
		return m, m.answerBatch(func(c pendingChange) bool { return c.accepted })
	case "r", "R", "n", "N", "esc":
		return m, m.answerBatch(func(pendingChange) bool { return false })
	}
	if m.approveCursor < 0 {
		m.approveCursor = 0
	}
	if m.approveCursor > last && last >= 0 {
		m.approveCursor = last
	}
	return m, nil
}

// updateApproveDiffKey scrolls one file's change, and goes back to the list
// on Enter or Esc. The answer keys belong to the list.
func (m model) updateApproveDiffKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc":
		m.approveDiff = false
		m.approveScroll = 0
		return m, nil
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "g", "end", "G":
	default:
		return m, nil // every other key does nothing here
	}
	m.approveScroll = scrollMove(msg.String(), m.approveScroll, len(m.diffLines()), m.approveDiffRoom())
	return m, nil
}

// toggleAll marks every row, or clears every mark when all are marked.
func (m *model) toggleAll() {
	all := len(m.approveChanges) > 0
	for _, c := range m.approveChanges {
		if !c.accepted {
			all = false
			break
		}
	}
	for i := range m.approveChanges {
		m.approveChanges[i].accepted = !all
	}
}

// answerBatch leaves the staging area and writes the files keep allows. The
// other files are reported to the model as refused. Calls that only read
// always run: they cannot change anything.
func (m *model) answerBatch(keep func(c pendingChange) bool) tea.Cmd {
	calls := m.approveCalls
	marked := make([]bool, len(calls))
	for _, c := range m.approveChanges {
		if keep(c) && c.call < len(marked) {
			marked[c.call] = true
		}
	}
	m.clearApprove()
	m.state = stateChat
	return m.finishToolCalls(calls, func(i int) bool {
		return marked[i] || !isWriteTool(calls[i].Function.Name)
	})
}

// consoleWrites shows or changes the write tools switch.
func (m *model) consoleWrites(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "on", "yes":
		writesEnabled.Store(true)
		m.config.AllowWrites = true
		saveConfig(m.config)
		m.consolePrint("✓ File changes are on (experimental). The model now hears about write_file, edit_file, append_file, make_dir and trash_file.")
		m.consolePrint("  Every change waits in a list first: mark the files and press a to do them. The tools stay in the folder you started the app in, and never touch hidden files. trash_file moves a file to .trash/, it never deletes it.")
	case "off", "no":
		writesEnabled.Store(false)
		m.config.AllowWrites = false
		saveConfig(m.config)
		m.consolePrint("✓ File changes are off. The model cannot write or edit files.")
	case "":
		if writeToolsOn() {
			m.consolePrint("File changes are ON (experimental): write_file, edit_file, append_file, make_dir and trash_file, each change shown in a list you answer. :writes off turns them off.")
		} else {
			m.consolePrint("File changes are OFF. :writes on lets the model create and edit files in the folder you started the app in, with a list of changes to answer before anything is written.")
		}
	default:
		m.consolePrint("Use :writes on or :writes off.")
	}
}
