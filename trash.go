package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// --- Trash: a deleted chat can come back ---
//
// Deleting a saved chat moves the file to the trash folder instead of
// destroying it. `u` in the history browser brings the newest one back,
// `:trash` shows the list, and `:trash restore` and `:trash empty` manage it.
// The trash is a plain folder, so a file can also be put back with a file
// manager.

// trashDir is where deleted chats wait.
func trashDir() string { return filepath.Join(dataDir(), "trash") }

// freeName returns dir/name, or dir/name-2, dir/name-3... when that file is
// already there. It never returns a name that exists.
func freeName(dir, name string) string {
	dest := filepath.Join(dir, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(dest); os.IsNotExist(err) {
			return dest
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}

// moveFile moves a file, and copies it when the two folders are on different
// disks (a rename then fails).
func moveFile(src, dest string) error {
	if err := os.Rename(src, dest); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dest)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dest)
		return err
	}
	return os.Remove(src)
}

// moveToTrash moves one file into the trash folder and returns its new path.
// An older file with the same name is never overwritten.
func moveToTrash(path string) (string, error) {
	if err := os.MkdirAll(trashDir(), 0755); err != nil {
		return "", err
	}
	dest := freeName(trashDir(), filepath.Base(path))
	if err := moveFile(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// trashItems lists the trashed chats, newest first.
func trashItems() []string {
	files, _ := filepath.Glob(filepath.Join(trashDir(), "*.json"))
	sort.Slice(files, func(i, j int) bool {
		return modTime(files[i]).After(modTime(files[j]))
	})
	return files
}

func modTime(path string) time.Time {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// restoreTrash moves one trashed chat back into the chats folder and returns
// its path. A chat with the same name that is already there is left alone:
// the restored copy gets a number. The name makes the copy easy to find.
func restoreTrash(path string) (string, error) {
	if err := os.MkdirAll(historyDir(), 0755); err != nil {
		return "", err
	}
	base := filepath.Base(path)
	dest := filepath.Join(historyDir(), base)
	if _, err := os.Stat(dest); err == nil {
		dest = freeName(historyDir(), strings.TrimSuffix(base, ".json")+" (restored).json")
	}
	if err := moveFile(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// emptyTrash removes every trashed chat and reports how many went.
func emptyTrash() (int, error) {
	items := trashItems()
	n := 0
	var firstErr error
	for _, p := range items {
		if err := os.Remove(p); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		n++
	}
	return n, firstErr
}

// consoleTrash shows the trashed chats, or puts one back, or empties the
// folder. It is the :trash command.
func (m *model) consoleTrash(arg string) {
	fields := strings.Fields(strings.TrimSpace(arg))
	sub := ""
	if len(fields) > 0 {
		sub = strings.ToLower(fields[0])
	}
	switch sub {
	case "", "list":
		items := trashItems()
		if len(items) == 0 {
			m.consolePrint("The trash is empty.")
			return
		}
		m.consolePrint(fmt.Sprintf("Trash: %d chat(s) in %s", len(items), trashDir()))
		for _, p := range items {
			m.consolePrint("  " + filepath.Base(p) + "  " + modTime(p).Format("2006-01-02 15:04"))
		}
		m.consolePrint("Put one back with :trash restore <name> (a part of the name is enough).")
		m.consolePrint("Empty the folder with :trash empty.")
	case "restore", "undo":
		items := trashItems()
		if len(items) == 0 {
			m.consolePrint("The trash is empty.")
			return
		}
		want := strings.ToLower(strings.Join(fields[1:], " "))
		pick := items[0] // no name given: the newest one, the one deleted last
		if want != "" {
			pick = ""
			for _, p := range items {
				if strings.Contains(strings.ToLower(filepath.Base(p)), want) {
					pick = p
					break
				}
			}
			if pick == "" {
				m.consolePrint("No trashed chat matches " + want + ". Try :trash.")
				return
			}
		}
		path, err := restoreTrash(pick)
		if err != nil {
			m.consolePrint("✗ Restore failed: " + err.Error())
			return
		}
		m.historyFiles = loadHistoryFileList()
		m.consolePrint("✓ Restored " + filepath.Base(path))
	case "empty", "clear", "clean":
		n, err := emptyTrash()
		if err != nil {
			m.consolePrint(fmt.Sprintf("Removed %d file(s), then failed: %v", n, err))
			return
		}
		if n == 0 {
			m.consolePrint("The trash was already empty.")
			return
		}
		m.consolePrint(fmt.Sprintf("Emptied the trash: %d chat(s) gone for good.", n))
	default:
		m.consolePrint("Use :trash, :trash restore [name] or :trash empty.")
	}
}
