//go:build windows

package main

import (
	"os"
	"syscall"
	"time"
)

// fileCreated returns when the file was created. Windows keeps that date for
// every file, so get_file_metadata can show it.
func fileCreated(info os.FileInfo) (time.Time, bool) {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds()), true
	}
	return time.Time{}, false
}
