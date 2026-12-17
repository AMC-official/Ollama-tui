//go:build netbsd

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// freeDiskSpace returns the free bytes on the disk that holds dir. NetBSD
// has no statfs fields to read, so it uses statvfs instead.
func freeDiskSpace(dir string) (int64, error) {
	var st unix.Statvfs_t
	if err := unix.Statvfs(dir, &st); err != nil {
		return 0, fmt.Errorf("could not read free disk space for %s: %v", dir, err)
	}
	if st.Bsize == 0 {
		return 0, fmt.Errorf("could not read free disk space for %s: block size is 0", dir)
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
