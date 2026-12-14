// SPDX-License-Identifier: Apache-2.0

//go:build amd64

package tensor

import "golang.org/x/sys/cpu"

// hasSIMD gates the native kernels (AVX2+FMA covers every x86-64-v3 machine,
// Haswell 2013 onward). Checked once at init.
var (
	hasSIMD = cpu.X86.HasAVX2 && cpu.X86.HasFMA
	// hasAVX512 gates the zmm gemm (AVX512F covers 512-bit fp32 FMA; x/sys
	// folds OS state support into the flag). Server parts and Zen 4+ have it;
	// consumer Alder/Raptor Lake do not.
	hasAVX512 = hasSIMD && cpu.X86.HasAVX512F
)

// dot4 computes dst[0..3] = dot(a, b0..b3) over k floats with 8-lane FMA
// accumulators (implemented in dot_amd64.s). The horizontal reduction at the
// end means its accumulation order differs from the scalar kernels: results
// are within fp32 rounding, not bit-identical.
//
//go:noescape
func dot4(dst, a, b0, b1, b2, b3 *float32, k int)

// gemm4x16 writes C[4×16] = packed-A-panel × packed-B-panel to dst with row
// stride n floats (implemented in gemm_amd64.s). k must be >= 1.
//
//go:noescape
func gemm4x16(dst *float32, n int, pa, pb *float32, k int)

// gemm4x32 is gemm4x16 doubled to zmm width over a 32-column B panel
// (implemented in gemm512_amd64.s; requires AVX-512F).
//
//go:noescape
func gemm4x32(dst *float32, n int, pa, pb *float32, k int)
