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
				code[i] = &_nConstSkip{v: numericTmp(l.v), idx: tn.idx}
			}
		}
	}
}
