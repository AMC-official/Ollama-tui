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
