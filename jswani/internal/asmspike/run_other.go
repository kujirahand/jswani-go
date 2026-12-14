//go:build !amd64

package asmspike

// On architectures without a generated assembly kernel, runAsm falls
// back to the Go reference interpreter. This is the portability half of
// the hybrid design evaluated in Issue #132: semantics live in one Go
// implementation, and native kernels are an optional accelerator.
func runAsm(code []uint64, consts []float64, regs []float64) float64 {
	return RunGo(code, consts, regs)
}
