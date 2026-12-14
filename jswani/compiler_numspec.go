package jswani

//go:generate go run gen_numspec.go

// Numeric instruction specialisation (Issue #90 round 23).
//
// _nOp3 and _nCmp3 decide at run time which operator to apply and where
// each operand lives, a branch per decision on every execution. The
// generated types in vm_numeric_spec.go fix those choices in the type, so
// the instruction dispatch selects them. specialiseNumeric replaces each
// _nOp3/_nCmp3 by its specialised form, and each `loadVal n; _toNum t`
// pair with a numeric constant by one _nConstSkip.
//
// Every replacement does the same as what it replaces: the specialised
// forms run the original instruction for anything but two raw floats, and
// _nConstSkip writes exactly the slot value _toNum would. Only the first
// instruction of the constant pair is replaced, so pc positions, jump
// targets and the srcMap are unchanged.

var enableNumSpecialize = true

// _nConstSkip is `loadVal n; _toNum idx` for a number n: it writes n's
// numeric slot form to fusedTmp[idx] without the stack round trip.
type _nConstSkip struct {
	v   Value // numericTmp(n)
	idx uint32
}

func (t *_nConstSkip) exec(vm *vm) {
	vm.setFusedTmp(t.idx, t.v) // advances pc past loadVal
	vm.pc++                    // and past _toNum
}

func specialiseNumeric(code []instruction) {
	for i, ins := range code {
		if c, ok := ins.(captureNum); ok {
			code[i] = directCapture(c)
			if local, ok := code[i].(captureLocal); ok {
				if op := followingBinary(code, i, c.tmp); op != 0 {
					code[i] = captureBinary{local, op}
				}
			}
			continue
		}
		if o, ok := ins.(_nOp3); ok {
			if s := specialiseNOp3(o); s != nil {
				code[i] = s
			}
			continue
		}
		if c, ok := ins.(_nCmp3); ok {
			if s := specialiseNCmp3(c); s != nil {
				code[i] = s
			}
			continue
		}
		if l, ok := ins.(loadVal); ok && i+1 < len(code) && isIntOrFloat(l.v) {
			if tn, ok := code[i+1].(_toNum); ok {
				k := _nConstSkip{v: numericTmp(l.v), idx: tn.idx}
				if op := followingBinary(code, i, tn.idx); op != 0 {
					code[i] = &constBinary{k, op}
				} else {
					code[i] = &k
				}
			}
		}
	}
}

// Resolve the final binding after numeric blocks have consumed their inputs.
// Keep the original _toNum at pc+1 for independent branch targets.
type captureLocal struct {
	ref localSlotRef
	tmp uint32
}

func (c captureLocal) exec(vm *vm) {
	if v, ok := loadLocalSlot(vm, c.ref); ok {
		vm.pc++
		vm.setFusedTmp(c.tmp, numericTmp(v))
	}
}

func directCapture(c captureNum) instruction {
	var ref localSlotRef
	if l, ok := c.inner.(loadStack); ok {
		ref = localSlotRef{int32(l), localStack}
	} else if l, ok := c.inner.(loadStackLex); ok {
		ref = localSlotRef{int32(l), localStackLex}
	} else if l, ok := c.inner.(loadStack1); ok {
		ref = localSlotRef{int32(l), localStack1}
	} else if l, ok := c.inner.(loadStack1Lex); ok {
		ref = localSlotRef{int32(l), localStack1Lex}
	} else if l, ok := c.inner.(loadStash); ok {
		ref = localSlotRef{int32(l), localStash}
	} else if l, ok := c.inner.(loadStashLex); ok {
		ref = localSlotRef{int32(l), localStashLex}
	} else {
		return c
	}
	return captureLocal{ref, c.tmp}
}

// A right operand followed immediately by the arithmetic consuming it.
// Write the temporary even on the fast path to preserve the full VM state.
func followingBinary(code []instruction, i int, tmp uint32) byte {
	if i+2 < len(code) && tmp > 0 {
		if op, idx, ok := binOpOf(code[i+2]); ok && idx == tmp-1 {
			return op
		}
	}
	return 0
}

type constBinary struct {
	k  _nConstSkip
	op byte
}

func (c *constBinary) exec(vm *vm) {
	c.k.exec(vm)
	vm.numericBinary(c.k.idx-1, c.op)
}

type captureBinary struct {
	src captureLocal
	op  byte
}

func (c captureBinary) exec(vm *vm) {
	if v, ok := loadLocalSlot(vm, c.src.ref); ok {
		vm.pc++
		vm.setFusedTmp(c.src.tmp, numericTmp(v))
		vm.numericBinary(c.src.tmp-1, c.op)
	}
}
