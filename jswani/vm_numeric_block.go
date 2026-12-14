package jswani

// execNumericOps runs a numeric block's SSA operations over raw float64
// registers. It is shared by numericBlock and numericLoop (Issue #139) so
// both execute fused arithmetic with identical IEEE 754 semantics.
func execNumericOps(registers *[numericBlockRegisters]float64, ops []numericBlockOp) {
	for _, op := range ops {
		left, right := registers[op.left], registers[op.right]
		var f float64
		switch op.op {
		case '+':
			f = left + right
		case '-':
			f = left - right
		case '*':
			f = left * right
		case '/':
			f = left / right
		case 'n':
			f = -left
		case 'p':
			f = left
		}
		registers[op.dst] = f
	}
}

// evalNumericCompare evaluates a numeric block's terminal comparison.
// NaN makes every comparison false, exactly as in JS.
func evalNumericCompare(op nCmpOp, left, right float64) bool {
	switch op {
	case nCmpLT:
		return left < right
	case nCmpLE:
		return left <= right
	case nCmpGT:
		return left > right
	case nCmpGE:
		return left >= right
	}
	return false
}

func (b *numericBlock) exec(vm *vm) {
	registers := &vm.numericRegs
	// Speculative reads only change private scratch registers. Stack and local
	// state remain unchanged until all guards pass, so deoptimisation replays the original
	// expression in its original evaluation order, including coercions and TDZ.
	for _, in := range b.inputs {
		if in.kind == blockConstant {
			registers[in.reg] = in.constant
			continue
		}
		var v Value
		switch in.kind {
		case blockSlot:
			v = vm.numSlot(uint32(in.index))
		case blockStack:
			v = vm.stack[vm.sb+vm.args+in.index]
		case blockStack1:
			v = vm.stack[vm.sb+in.index]
		case blockArgument:
			if in.index > vm.args {
				b.first.exec(vm)
				return
			}
			v = vm.stack[vm.sb+in.index]
		}
		f, ok := numericFloat(v)
		if !ok {
			b.first.exec(vm)
			return
		}
		registers[in.reg] = f
	}
	// At most 32 SSA registers are used, bounding the work between interrupt
	// polls. Arithmetic stays in IEEE 754 registers until the expression exits.
	execNumericOps(registers, b.ops)
	// Commit only after every input has passed its guard. Each slot
	// write advances pc, already included in the combined skip count.
	for _, w := range b.writes {
		vm.setNumSlot(w.slot, valFloatRaw(registers[w.reg]))
	}
	vm.pc -= len(b.writes)
	f := registers[b.result]
	if b.finish == blockCompare {
		vm.push(valBoolRaw(evalNumericCompare(b.compare, f, registers[b.right])))
	} else if b.finish == blockStoreSlot {
		vm.setNumSlot(uint32(b.index), valFloatRaw(f))
		if b.push {
			vm.push(floatToValue(f))
		}
		vm.pc += b.skip // setNumSlot already advances pc.
		return
	} else {
		v := floatToValue(f)
		switch b.finish {
		case blockStoreStack:
			vm.stack[vm.sb+vm.args+b.index] = v
		case blockStoreStack1:
			vm.stack[vm.sb+b.index] = v
		}
		if b.push {
			vm.push(v)
		}
	}
	vm.pc += b.skip + 1
}
