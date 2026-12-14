// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package rembed

import "os"

// mapFile reads the whole file where it cannot be mapped.
func mapFile(path string) (data []byte, unmap func() error, err error) {
	data, err = os.ReadFile(path)
	return data, func() error { return nil }, err
}

func readRandomly([]byte) {}
