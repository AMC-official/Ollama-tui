//go:build !unix

package main

import "fmt"

// freeDiskSpace has no statfs on this system, so the explorer cannot check
// the disk. The caller falls back to the confirmation prompt and warns.
func freeDiskSpace(dir string) (int64, error) {
	return 0, fmt.Errorf("free disk space check is not supported on this system (%s)", dir)
}
