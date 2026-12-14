package asmspike

// This file builds the small kernel programs used by the tests and
// benchmarks. Register allocation is fixed per program and documented
// next to each builder.

// LoopSumProgram computes sum_{i=0}^{n-1} i*1.5 in a backward-branch loop.
//
// Registers: r0 = accumulator, r1 = i, r2 = n, r3 = 1.0, r4 = scratch,
// r5 = 1.5. Constants: [n, 0, 1, 1.5].
//
// Dynamic instruction count: 5 setup + n*5 loop + 1 return (7 when n == 0).
func LoopSumProgram(n float64) (code []uint64, consts []float64) {
	consts = []float64{n, 0, 1, 1.5}
	code = []uint64{
		Encode(OpLoadConst, 2, 0, 0, 0), // r2 = n
		Encode(OpLoadConst, 1, 0, 0, 1), // r1 = 0 (i)
		Encode(OpLoadConst, 0, 0, 0, 1), // r0 = 0 (acc)
		Encode(OpLoadConst, 3, 0, 0, 2), // r3 = 1
		Encode(OpLoadConst, 5, 0, 0, 3), // r5 = 1.5
		// loop:
		Encode(OpJumpGE, 0, 1, 2, 4),  // if i >= n goto done (Ret)
		Encode(OpMul, 4, 1, 5, 0),     // r4 = i * 1.5
		Encode(OpAdd, 0, 0, 4, 0),     // acc += r4
		Encode(OpAdd, 1, 1, 3, 0),     // i += 1
		Encode(OpJumpLT, 0, 1, 2, -5), // if i < n goto loop
		Encode(OpRet, 0, 0, 0, 0),
	}
	return
}

// MandelbrotProgram runs the escape-time iteration for one point
// (cr, ci) up to maxIter iterations and returns the iteration count at
// escape (or maxIter). It mirrors the inner loop of benchmarks/mandelbrot.js:
// z = z^2 + c while |z|^2 < 4.
//
// Registers: r0 = zr, r1 = zi, r2 = cr, r3 = ci, r4 = zr*zr, r5 = zi*zi,
// r6 = magnitude squared, r7 = 4.0, r8 = iteration, r9 = 1.0,
// r10 = maxIter, r11 = scratch (2*zr*zi), r12 = scratch (new zr).
// Constants: [cr, ci, 0, 1, 4, maxIter].
func MandelbrotProgram(cr, ci, maxIter float64) (code []uint64, consts []float64) {
	consts = []float64{cr, ci, 0, 1, 4, maxIter}
	code = []uint64{
		Encode(OpLoadConst, 2, 0, 0, 0),  // cr
		Encode(OpLoadConst, 3, 0, 0, 1),  // ci
		Encode(OpLoadConst, 0, 0, 0, 2),  // zr = 0
		Encode(OpLoadConst, 1, 0, 0, 2),  // zi = 0
		Encode(OpLoadConst, 8, 0, 0, 2),  // iter = 0
		Encode(OpLoadConst, 9, 0, 0, 3),  // 1.0
		Encode(OpLoadConst, 7, 0, 0, 4),  // 4.0
		Encode(OpLoadConst, 10, 0, 0, 5), // maxIter
		// loop: idx 8
		Encode(OpMul, 4, 0, 0, 0),       // zr*zr
		Encode(OpMul, 5, 1, 1, 0),       // zi*zi
		Encode(OpAdd, 6, 4, 5, 0),       // mag2
		Encode(OpJumpGE, 0, 6, 7, 8),    // if mag2 >= 4 goto done (idx 20)
		Encode(OpSub, 12, 4, 5, 0),      // newzr part = zr*zr - zi*zi
		Encode(OpAdd, 12, 12, 2, 0),     // newzr = ... + cr
		Encode(OpMul, 11, 0, 1, 0),      // zr*zi
		Encode(OpAdd, 11, 11, 11, 0),    // 2*zr*zi
		Encode(OpAdd, 1, 11, 3, 0),      // zi = 2*zr*zi + ci
		Encode(OpMov, 0, 12, 0, 0),      // zr = newzr
		Encode(OpAdd, 8, 8, 9, 0),       // iter++
		Encode(OpJumpLT, 0, 8, 10, -12), // if iter < maxIter goto loop (idx 8)
		// done: idx 20 (fallthrough target of both exits is the Ret)
		Encode(OpRet, 8, 0, 0, 0),
	}
	return
}
