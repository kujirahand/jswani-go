// Package asmspike is an isolated evaluation spike for Issue #132
// (assembly instruction handlers with a Go fallback).
//
// It is NOT wired into the jswani VM. The production dispatch path is
// completely unchanged. The package implements a tiny float64 register
// kernel twice: once as a Go switch-dispatch interpreter (the reference,
// mirroring the current VM's per-instruction dispatch style) and once as
// a generated Plan 9 assembly loop for amd64 (with the Go interpreter as
// the fallback on every other architecture). The two implementations are
// checked for exact semantic agreement, including NaN, infinities,
// negative zero and division by zero, and are benchmarked against each
// other to measure the per-instruction dispatch cost.
package asmspike

// Opcode values for the spike kernel. The set is deliberately limited to
// the instruction families that dominate the numeric hot loops in the
// opcount profile (see docs/asm-handler-spike-132.md): register
// load/store, float64 arithmetic, and compare-and-branch loop control.
const (
	OpRet       = 0  // return regs[Dst]
	OpLoadConst = 1  // regs[Dst] = consts[Imm]
	OpMov       = 2  // regs[Dst] = regs[A]
	OpAdd       = 3  // regs[Dst] = regs[A] + regs[B]
	OpSub       = 4  // regs[Dst] = regs[A] - regs[B]
	OpMul       = 5  // regs[Dst] = regs[A] * regs[B]
	OpDiv       = 6  // regs[Dst] = regs[A] / regs[B]
	OpNeg       = 7  // regs[Dst] = -regs[A]
	OpJump      = 8  // pc += Imm (relative to the next instruction)
	OpJumpLT    = 9  // if regs[A] < regs[B] { pc += Imm }
	OpJumpGE    = 10 // if regs[A] >= regs[B] { pc += Imm }
	OpJumpEq    = 11 // if regs[A] == regs[B] { pc += Imm }
)

// Encode packs one kernel instruction into a uint64 word:
//
//	bits  0- 7: opcode
//	bits  8-15: destination register
//	bits 16-23: source register A
//	bits 24-31: source register B
//	bits 32-63: signed immediate (constant index or jump offset)
func Encode(op, dst, a, b, imm int) uint64 {
	return uint64(uint8(op)) |
		uint64(uint8(dst))<<8 |
		uint64(uint8(a))<<16 |
		uint64(uint8(b))<<24 |
		uint64(uint64(int64(int32(imm))))<<32
}

func decode(word uint64) (op, dst, a, b, imm int) {
	op = int(word & 0xff)
	dst = int((word >> 8) & 0xff)
	a = int((word >> 16) & 0xff)
	b = int((word >> 24) & 0xff)
	imm = int(int32(word >> 32))
	return
}

// RunGo is the reference implementation: a Go switch-dispatch interpreter
// over the encoded instruction stream. It mirrors, in miniature, the
// dispatch style of the production VM (decode, switch, execute, loop).
func RunGo(code []uint64, consts []float64, regs []float64) float64 {
	v, _ := runGoCounted(code, consts, regs)
	return v
}

// RunGoCounted is RunGo and also reports how many instructions executed.
func RunGoCounted(code []uint64, consts []float64, regs []float64) (float64, int64) {
	return runGoCounted(code, consts, regs)
}

func runGoCounted(code []uint64, consts []float64, regs []float64) (float64, int64) {
	var count int64
	pc := 0
	for pc >= 0 && pc < len(code) {
		op, dst, a, b, imm := decode(code[pc])
		pc++
		count++
		switch op {
		case OpRet:
			return regs[dst], count
		case OpLoadConst:
			regs[dst] = consts[imm]
		case OpMov:
			regs[dst] = regs[a]
		case OpAdd:
			regs[dst] = regs[a] + regs[b]
		case OpSub:
			regs[dst] = regs[a] - regs[b]
		case OpMul:
			regs[dst] = regs[a] * regs[b]
		case OpDiv:
			regs[dst] = regs[a] / regs[b]
		case OpNeg:
			regs[dst] = -regs[a]
		case OpJump:
			pc += imm
		case OpJumpLT:
			if regs[a] < regs[b] {
				pc += imm
			}
		case OpJumpGE:
			if regs[a] >= regs[b] {
				pc += imm
			}
		case OpJumpEq:
			if regs[a] == regs[b] {
				pc += imm
			}
		default:
			return 0, count
		}
	}
	return 0, count
}

// RunAsm runs the same program on the assembly kernel (amd64) or on the
// Go reference (every other architecture). It must produce bit-identical
// results to RunGo for every program; the test suite enforces this.
func RunAsm(code []uint64, consts []float64, regs []float64) float64 {
	return runAsm(code, consts, regs)
}
