//go:build freebsd

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// freeBSDSpace returns the free bytes from a statfs result on FreeBSD.
func freeBSDSpace(dir string, st unix.Statfs_t) (int64, error) {
	if st.Bsize == 0 {
		return 0, fmt.Errorf("could not read free disk space for %s: block size is 0", dir)
	}
	return st.Bavail * int64(st.Bsize), nil
}

// freeDiskSpace returns the free bytes on the disk that holds dir, using
// statfs (free blocks × block size). It uses Bavail, the blocks a normal
// user may use, not Bfree, which counts blocks held back for the superuser.
func freeDiskSpace(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("could not read free disk space for %s: %v", dir, err)
	}
	return freeBSDSpace(dir, st)
}
