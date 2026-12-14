// SPDX-License-Identifier: Apache-2.0

//go:build unix

package rembed

import (
	"os"

	"golang.org/x/sys/unix"
)

// mapFile maps a file into memory, to read. The system reads pages in as they
// are used, and drops them when it needs the memory.
func mapFile(path string) (data []byte, unmap func() error, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	data, err = unix.Mmap(int(f.Fd()), 0, int(info.Size()), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return nil, nil, err
	}
	return data, func() error { return unix.Munmap(data) }, nil
}

// readRandomly tells the system that reading ahead brings nothing.
func readRandomly(data []byte) { _ = unix.Madvise(data, unix.MADV_RANDOM) }
