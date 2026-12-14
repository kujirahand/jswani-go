package jswani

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
	for _, op := range b.ops {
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
	// Commit only after every input has passed its guard. Each slot
	// write advances pc, already included in the combined skip count.
	for _, w := range b.writes {
		vm.setNumSlot(w.slot, valFloatRaw(registers[w.reg]))
	}
	vm.pc -= len(b.writes)
	f := registers[b.result]
	if b.finish == blockCompare {
		right := registers[b.right]
		var result bool
		switch b.compare {
		case nCmpLT:
			result = f < right
		case nCmpLE:
			result = f <= right
		case nCmpGT:
			result = f > right
		case nCmpGE:
			result = f >= right
		}
		vm.push(valBoolRaw(result))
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
