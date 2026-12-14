// SPDX-License-Identifier: Apache-2.0

//go:build arm64

package tensor

// NEON is baseline on arm64, so the native kernels are unconditional.
const (
	hasAVX512 = false
	hasSIMD   = true
)

// dot4 computes dst[0..3] = dot(a, b0..b3) over k floats
// (implemented in dot_arm64.s). Vector-lane accumulation then a scalar
// reduction: results are within fp32 rounding of the scalar kernels, not
// bit-identical — same contract as the amd64 kernel.
//
//go:noescape
func dot4(dst, a, b0, b1, b2, b3 *float32, k int)

// gemm4x16 writes C[4×16] = packed-A-panel × packed-B-panel to dst with
// row stride n floats (implemented in gemm_arm64.s). k must be >= 1.
//
//go:noescape
func gemm4x16(dst *float32, n int, pa, pb *float32, k int)

func gemm4x32(dst *float32, n int, pa, pb *float32, k int) {
	panic("tensor: gemm4x32 is amd64-only")
}
