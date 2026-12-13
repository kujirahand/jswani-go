package jswani

// stageEImmediate encodes dst <- src op imm (or imm op src) rather
// than materialising the constant in a temporary. src and dst name
// fixed activation-relative registers; the ordinary numeric fusion pass
// can also resolve either to an eligible numeric local slot.
type stageEImmediate struct {
	imm      float64
	dst, src uint32
	store    int32
	skip     int
	op       byte
	immFirst bool
	srcSlot  bool
	push     bool
}

func (t *stageEImmediate) exec(vm *vm) {
	var s Value
	if t.srcSlot {
		s = vm.numSlot(t.src)
	} else {
		s = vm.fusedTmp[t.src]
	}
	skip := t.skip
	var r Value
	if a, ok := asFloat(s); ok {
		b := t.imm
		if t.immFirst {
			a, b = b, a
		}
		var f float64
		switch t.op {
		case '+':
			f = a + b
		case '-':
			f = a - b
		case '*':
			f = a * b
		case '/':
			f = a / b
		}
		r = valFloatRaw(f)
	} else {
		// A folded local load cannot throw, but a non-number may coerce
		// through JS (or throw) at the arithmetic operator's original PC.
		if t.srcSlot {
			vm.pc++
			skip--
		}
		imm := valFloatRaw(t.imm)
		if t.immFirst {
			r = vm.numericBinaryVals(imm, s, t.op)
		} else {
			r = vm.numericBinaryVals(s, imm, t.op)
		}
	}
	if t.store >= 0 {
		vm.setNumSlot(uint32(t.store), r)
		if t.push {
			vm.push(tmpValue(r))
		}
	} else {
		vm.setFusedTmp(t.dst, r)
	}
	vm.pc += skip
}
