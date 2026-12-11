//go:build openbsd

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// freeDiskSpace returns the free bytes on the disk that holds dir. OpenBSD
// names the statfs fields F_bsize and F_bavail.
func freeDiskSpace(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("could not read free disk space for %s: %v", dir, err)
	}
	if st.F_bsize == 0 {
		return 0, fmt.Errorf("could not read free disk space for %s: block size is 0", dir)
	}
	return st.F_bavail * int64(st.F_bsize), nil
}
