//go:build !windows

package main

import (
	"os"
	"time"
)

// fileCreated reports that this system has no creation date for a file: os.Stat
// gives the modification time and the change time, and the change time is not
// the creation time. get_file_metadata says so instead of showing a wrong date.
func fileCreated(info os.FileInfo) (time.Time, bool) {
	return time.Time{}, false
}
