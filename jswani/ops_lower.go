package jswani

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
	}
	return opWord{}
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
