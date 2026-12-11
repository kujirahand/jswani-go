package jswani

import "math"

// opWord is the lowered form of one instruction (Issue #34). It sits at the
// same index as the instruction it was lowered from, so Program.ops and
// Program.code are parallel arrays and vm.pc indexes both.
type opWord struct {
	op uint16
	b  uint16
	a  int32
}

const (
	// opGeneric runs the instruction through code[pc].exec(vm). The zero
	// value is deliberately opGeneric, so a zeroed opWord is always valid.
	opGeneric uint16 = iota

	// Jumps: a is the relative int32 offset (vm.pc += a).
	opJump
	opJne
	opJneP
	opJeq
	opJeqP
	opJdef
	opJdefP
	opJcoalesc
	opJcoalescP

	// Stack loads/stores: a is the int slot index.
	opLoadStack
	opLoadStack1
	opLoadStackLex
	opLoadStack1Lex
	opStoreStack
	opStoreStack1
	opStoreStackLex
	opStoreStack1Lex
	opStoreStackP
	opStoreStack1P
	opStoreStackLexP
	opStoreStack1LexP

	// opLoadVal carries no operand in the opWord (design D6); the Value is
	// read from code[pc] by type assertion.
	opLoadVal

	// Generic stack arithmetic and comparisons: no operand.
	opAdd
	opSub
	opMul
	opDiv
	opMod
	opInc
	opDec
	opOpLt
	opOpLte
	opOpGt
	opOpGte

	// Numeric instructions (Issue #21): a is the fusedTmp index unless
	// noted otherwise.
	opToNum
	opNConst // idx in a; the float64 is read from code[pc] (design D6)
	opNAdd
	opNSub
	opNMul
	opNDiv
	opNNeg
	opNPlus
	opNCmp // b is the nCmpOp
	opNBox

	// Numeric slot/stack access: a is abs (slot) or the stack idx, b is
	// the fusedTmp index. opStoreNumSlot leaves the value on the stack,
	// opStoreNumSlotP pops it.
	opLoadNumSlot
	opStoreNumSlot
	opStoreNumSlotP
	opLoadNumStack

	// Fused (a*b) +/- X instructions: a is the fusedTmp index.
	opMulToTmp
	opTmpAdd
	opTmpSub
	opTmpAddMul
	opTmpSubMul
)

// useLoweredOps is set to false by tests to force vm.run() onto the plain
// code[pc].exec loop so both execution modes can be compared. It must not
// be changed while any Runtime is running.
var useLoweredOps = true

// forceOpsLoop is set by tests to make vm.run() use the ops loop even for
// Programs without native ops. Like useLoweredOps, it must not be changed
// while any Runtime is running.
var forceOpsLoop = false

// opsLoopEntries counts entries into the ops loop while forceOpsLoop is set.
// Tests use it to check that the ops loop was really exercised.
var opsLoopEntries int64

// lower builds p.ops from p.code. It must be called once the code of p is
// final; ops is immutable afterwards, so a Program can still be shared
// between Runtimes without synchronisation.
func (p *Program) lower() {
	p.ops = make([]opWord, len(p.code))
	p.hasNativeOps = false
	for i, ins := range p.code {
		p.ops[i] = lowerInstruction(ins)
	}
	for _, w := range p.ops {
		if w.op != opGeneric {
			p.hasNativeOps = true
			break
		}
	}
}

// lowerInstruction maps one instruction to its opWord. Instructions without a
// native opcode stay opGeneric and run through exec.
func lowerInstruction(ins instruction) opWord {
	switch v := ins.(type) {
	case jump:
		return opWord{op: opJump, a: int32(v)}
	case jne:
		return opWord{op: opJne, a: int32(v)}
	case jneP:
		return opWord{op: opJneP, a: int32(v)}
	case jeq:
		return opWord{op: opJeq, a: int32(v)}
	case jeqP:
		return opWord{op: opJeqP, a: int32(v)}
	case jdef:
		return opWord{op: opJdef, a: int32(v)}
	case jdefP:
		return opWord{op: opJdefP, a: int32(v)}
	case jcoalesc:
		return opWord{op: opJcoalesc, a: int32(v)}
	case jcoalescP:
		return opWord{op: opJcoalescP, a: int32(v)}
	case loadStack:
		return stackOp(opLoadStack, int(v))
	case loadStack1:
		return stackOp(opLoadStack1, int(v))
	case loadStackLex:
		return stackOp(opLoadStackLex, int(v))
	case loadStack1Lex:
		return stackOp(opLoadStack1Lex, int(v))
	case storeStack:
		return stackOp(opStoreStack, int(v))
	case storeStack1:
		return stackOp(opStoreStack1, int(v))
	case storeStackLex:
		return stackOp(opStoreStackLex, int(v))
	case storeStack1Lex:
		return stackOp(opStoreStack1Lex, int(v))
	case storeStackP:
		return stackOp(opStoreStackP, int(v))
	case storeStack1P:
		return stackOp(opStoreStack1P, int(v))
	case storeStackLexP:
		return stackOp(opStoreStackLexP, int(v))
	case storeStack1LexP:
		return stackOp(opStoreStack1LexP, int(v))
	case loadVal:
		return opWord{op: opLoadVal}
	case _add:
		return opWord{op: opAdd}
	case _sub:
		return opWord{op: opSub}
	case _mul:
		return opWord{op: opMul}
	case _div:
		return opWord{op: opDiv}
	case _mod:
		return opWord{op: opMod}
	case _inc:
		return opWord{op: opInc}
	case _dec:
		return opWord{op: opDec}
	case _op_lt:
		return opWord{op: opOpLt}
	case _op_lte:
		return opWord{op: opOpLte}
	case _op_gt:
		return opWord{op: opOpGt}
	case _op_gte:
		return opWord{op: opOpGte}
	case _toNum:
		return tmpOp(opToNum, v.idx)
	case _nConst:
		return tmpOp(opNConst, v.idx)
	case _nAdd:
		return tmpOp(opNAdd, v.idx)
	case _nSub:
		return tmpOp(opNSub, v.idx)
	case _nMul:
		return tmpOp(opNMul, v.idx)
	case _nDiv:
		return tmpOp(opNDiv, v.idx)
	case _nNeg:
		return tmpOp(opNNeg, v.idx)
	case _nPlus:
		return tmpOp(opNPlus, v.idx)
	case _nCmp:
		w := tmpOp(opNCmp, v.idx)
		w.b = uint16(v.op)
		return w
	case _nBox:
		return tmpOp(opNBox, v.idx)
	case loadNumSlot:
		return tmpPairOp(opLoadNumSlot, int64(v.abs), v.tmp)
	case storeNumSlot:
		if v.pop {
			return tmpPairOp(opStoreNumSlotP, int64(v.abs), v.tmp)
		}
		return tmpPairOp(opStoreNumSlot, int64(v.abs), v.tmp)
	case loadNumStack:
		return tmpPairOp(opLoadNumStack, int64(v.idx), v.tmp)
	case _mulToTmp:
		return tmpOp(opMulToTmp, v.idx)
	case _tmpAdd:
		return tmpOp(opTmpAdd, v.idx)
	case _tmpSub:
		return tmpOp(opTmpSub, v.idx)
	case _tmpAddMul:
		return tmpOp(opTmpAddMul, v.idx)
	case _tmpSubMul:
		return tmpOp(opTmpSubMul, v.idx)
	}
	return opWord{}
}

// tmpOp builds an opWord whose operand is a fusedTmp index. If the index does
// not fit in int32 the instruction stays generic.
func tmpOp(op uint16, idx uint32) opWord {
	if idx > math.MaxInt32 {
		return opWord{}
	}
	return opWord{op: op, a: int32(idx)}
}

// tmpPairOp builds an opWord for an instruction with a fusedTmp index and a
// second index: the second goes to a, the tmp index to b. If either does not
// fit the instruction stays generic.
func tmpPairOp(op uint16, a int64, tmp uint32) opWord {
	if a < math.MinInt32 || a > math.MaxInt32 || tmp > math.MaxUint16 {
		return opWord{}
	}
	return opWord{op: op, a: int32(a), b: uint16(tmp)}
}

// stackOp builds an opWord for a stack-slot instruction. If the index does
// not fit in int32 the instruction stays generic.
func stackOp(op uint16, idx int) opWord {
	if int(int32(idx)) != idx {
		return opWord{}
	}
	return opWord{op: op, a: int32(idx)}
}

// newProgram registers p with the compiler so that lowerAll can lower it
// once compilation has finished. Every Program that can end up in the
// compilation result must be created through this function.
func (c *compiler) newProgram(p *Program) *Program {
	c.progs = append(c.progs, p)
	return p
}

// lowerAll lowers every Program registered with newProgram. It is called
// after compilation, when no code is going to be patched any more.
func (c *compiler) lowerAll() {
	for _, p := range c.progs {
		p.lower()
	}
	c.progs = nil
}
