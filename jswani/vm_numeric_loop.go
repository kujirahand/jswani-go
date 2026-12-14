package jswani

// numericLoopChunk bounds the iterations one numericLoop execution runs
// before it writes its state back and returns to the run loop, keeping
// interrupt and profiler polling latency bounded like the dispatch loop.
const numericLoopChunk = 1024

// Loop input kinds for numericLoop.inputs.
const (
	loopInputConst byte = iota
	loopInputSlot
	loopInputCarried
)

// loopInput describes how one numericBlock input register is supplied at
// each iteration of a fused numeric loop: a constant, a loop-invariant
// numeric slot loaded once at entry, or a loop-carried numeric slot whose
// current value is the register the block last wrote to it.
type loopInput struct {
	slot       uint32
	constant   float64
	reg        uint8
	carriedReg uint8
	kind       byte
}

// numericLoop is a whole numeric for-loop fused into one instruction
// (Issue #139). It replaces the loop's regCmpJump head; every original
// instruction stays in place, so any guard failure delegates to the
// replaced test instruction and the original sequence runs unchanged.
//
// The loop state lives in float64 registers for the block's slots and in
// a local float64 for the induction variable. Nothing observable runs
// inside the loop body (pure float arithmetic on local slots), so
// keeping values in registers between iterations and writing them back
// at the end — or at a chunk boundary — is unobservable.
// Wide operation shapes for numericLoop.wops. A wide operation applies
// up to four primitive float operations in one dispatch, so single-use
// intermediate results flow through Go locals instead of round-tripping
// the register file.
const (
	wBin uint8 = iota // dst = a opA b          (opA 'n'/'p': dst = opA a)
	wT1L              // dst = (a opA b) opB c
	wT1R              // dst = a opB (b opA c)
	wT2               // dst = (a opA b) opC (c opB d)
	wL3               // dst = ((a opA b) opB c) opC d
	wR3               // dst = a opC (b opB (c opA d))
	wT2L              // dst = ((a opA b) opC (c opB d)) opD e
	wT2R              // dst = a opD ((b opA c) opC (d opB e))
)

// wideOp is one fused expression-tree operation over float64 registers.
type wideOp struct {
	a, b, c, d, e      uint8
	dst                uint8
	opA, opB, opC, opD byte
	shape              uint8
}

// applyNumOp applies one primitive float operation. Unary operations
// ('n' negate, 'p' identity) ignore the right operand.
func applyNumOp(op byte, left, right float64) float64 {
	switch op {
	case '+':
		return left + right
	case '-':
		return left - right
	case '*':
		return left * right
	case '/':
		return left / right
	case 'n':
		return -left
	default:
		return left
	}
}

type numericLoop struct {
	test    instruction // the replaced regCmpJump / regCmpJumpK (deopt path)
	block   *numericBlock
	inputs  []loopInput
	carried [][2]uint8 // {input register, register of the block's last write to its slot}
	wops    []wideOp
	indSrc  regSrc
	indDst  regDst
	bound   regSrc
	flagVal Value
	op      uint8 // rLt, rLte, rGt or rGte
	delta   int8
	flag    int32 // storeStackP offset of the escape flag slot, -1 for none
	exitOff int32 // exit pc relative to the loop head pc
}

// writeBack commits the block's slot writes and the induction variable.
// It is called only after at least one iteration ran, so a loop whose
// test fails immediately leaves every slot untouched, exactly like the
// original test's false path.
func (l *numericLoop) writeBack(vm *vm, registers *[numericBlockRegisters]float64, ind float64, indInt bool) {
	// setNumSlot advances vm.pc once per write (the numeric block
	// compensates with its skip count); a loop writes a varying number
	// of times, so save and restore the pc instead.
	pc := vm.pc
	for _, w := range l.block.writes {
		vm.setNumSlot(w.slot, valFloatRaw(registers[w.reg]))
	}
	vm.pc = pc
	if p, ok := l.indDst.slot(vm); ok {
		if indInt && ind >= -maxInt && ind <= maxInt {
			// Mirror regIncDec's int path: intToValue keeps the value
			// an int inside the exact-integer range.
			*p = intToValue(int64(ind))
		} else {
			// Mirror regIncDec's float path: store the raw float.
			*p = valFloatRaw(ind)
		}
	}
}

func (l *numericLoop) exec(vm *vm) {
	indVal, ok := l.indSrc.get(vm)
	if !ok {
		l.test.exec(vm)
		return
	}
	ind, ok := regNum(indVal)
	if !ok {
		l.test.exec(vm)
		return
	}
	_, indInt := asInt(indVal)
	boundVal, ok := l.bound.get(vm)
	if !ok {
		l.test.exec(vm)
		return
	}
	bound, ok := regNum(boundVal)
	if !ok {
		l.test.exec(vm)
		return
	}
	// Work on a local copy of the register file: the block's slots are
	// only committed by writeBack, and a stack-resident array keeps the
	// hot loop off the vm struct.
	registers := vm.numericRegs
	for _, in := range l.inputs {
		if in.kind == loopInputConst {
			registers[in.reg] = in.constant
			continue
		}
		f, ok := numericFloat(vm.numSlot(in.slot))
		if !ok {
			l.test.exec(vm)
			return
		}
		registers[in.reg] = f
	}

	wops := l.wops
	carried := l.carried
	resReg, rightReg := l.block.result, l.block.right
	cmpOp := l.block.compare
	delta := float64(l.delta)
	escaped := false
	ran := false
	iter := 0
loop:
	for {
		switch l.op {
		case rLt:
			if !(ind < bound) {
				break loop
			}
		case rLte:
			if !(ind <= bound) {
				break loop
			}
		case rGt:
			if !(ind > bound) {
				break loop
			}
		default:
			if !(ind >= bound) {
				break loop
			}
		}
		if ran {
			// Parallel move: snapshot every source before writing any
			// destination, so the copies stay correct even if a carried
			// source register ever aliases another pair's destination.
			var snap [numericBlockRegisters]float64
			for i, c := range carried {
				snap[i] = registers[c[1]]
			}
			for i, c := range carried {
				registers[c[0]] = snap[i]
			}
		}
		ran = true
		for _, w := range wops {
			switch w.shape {
			case wBin:
				registers[w.dst] = applyNumOp(w.opA, registers[w.a], registers[w.b])
			case wT1L:
				registers[w.dst] = applyNumOp(w.opB, applyNumOp(w.opA, registers[w.a], registers[w.b]), registers[w.c])
			case wT1R:
				registers[w.dst] = applyNumOp(w.opB, registers[w.a], applyNumOp(w.opA, registers[w.b], registers[w.c]))
			case wT2:
				registers[w.dst] = applyNumOp(w.opC, applyNumOp(w.opA, registers[w.a], registers[w.b]), applyNumOp(w.opB, registers[w.c], registers[w.d]))
			case wL3:
				registers[w.dst] = applyNumOp(w.opC, applyNumOp(w.opB, applyNumOp(w.opA, registers[w.a], registers[w.b]), registers[w.c]), registers[w.d])
			case wR3:
				registers[w.dst] = applyNumOp(w.opC, registers[w.a], applyNumOp(w.opB, registers[w.b], applyNumOp(w.opA, registers[w.c], registers[w.d])))
			case wT2L:
				registers[w.dst] = applyNumOp(w.opD, applyNumOp(w.opC, applyNumOp(w.opA, registers[w.a], registers[w.b]), applyNumOp(w.opB, registers[w.c], registers[w.d])), registers[w.e])
			default: // wT2R
				registers[w.dst] = applyNumOp(w.opD, registers[w.a], applyNumOp(w.opC, applyNumOp(w.opA, registers[w.b], registers[w.c]), applyNumOp(w.opB, registers[w.d], registers[w.e])))
			}
		}
		var cmp bool
		switch cmpOp {
		case nCmpLT:
			cmp = registers[resReg] < registers[rightReg]
		case nCmpLE:
			cmp = registers[resReg] <= registers[rightReg]
		case nCmpGT:
			cmp = registers[resReg] > registers[rightReg]
		default:
			cmp = registers[resReg] >= registers[rightReg]
		}
		if cmp {
			escaped = true
			break
		}
		ind += delta
		iter++
		if iter >= numericLoopChunk {
			// The loop is not finished: commit and re-enter through
			// the run loop so interrupts and profiling stay live.
			l.writeBack(vm, &registers, ind, indInt)
			return
		}
	}
	if ran {
		l.writeBack(vm, &registers, ind, indInt)
		if escaped && l.flag >= 0 {
			vm.stack[vm.sb+vm.args+int(l.flag)] = l.flagVal
		}
	}
	vm.pc += int(l.exitOff)
}
