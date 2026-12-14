// SPDX-License-Identifier: Apache-2.0

//go:build !amd64 && !arm64

package tensor

// No native kernels on this architecture; Default() falls back to the
// scalar parallel body.
const (
	hasSIMD   = false
	hasAVX512 = false
)

// The native kernels are never called when hasSIMD is false;
// the stubs keep the callers compiling on every platform.
func dot4(dst, a, b0, b1, b2, b3 *float32, k int) {
	panic("tensor: dot4 called without a native kernel for this architecture")
}

func gemm4x16(dst *float32, n int, pa, pb *float32, k int) {
	panic("tensor: gemm4x16 called without a native kernel for this architecture")
}

func gemm4x32(dst *float32, n int, pa, pb *float32, k int) {
	panic("tensor: gemm4x32 is amd64-only")
}
