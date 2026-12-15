package jswani

import "os"

// Array element store loop fusion (Issue #162) extends the numeric
// loop fusion of Issue #139 to loops whose body is a single constant
// element store:
//
//	for (i = ...; i < bound; i++)     { a[i] = <constant>; }
//	for (k = ...; k < bound; k += s)  { a[k] = <constant>; }
//
// fuseArrayStoreLoops recognises the bytecode shape the compiler and
// the earlier fusion passes produce for these loops and replaces only
// the loop-head test with an arrayStoreLoop instruction. The pattern
// is purely structural — it names no variables and no specific
// program — and every original instruction stays in place, so the
// fused instruction can deoptimise by running the test it replaced.
//
// Eligibility, deliberately narrow:
//   - the head test is a regCmpJump (or regCmpJumpK) in jneP form over
//     a plain stack local (the induction variable) and an invariant
//     bound, under the same rules as matchNumericLoop;
//   - the body is exactly the setElemLocalK / setElemLocal pair the
//     stack fusion produces for `a[i] = <constant>`: a popping store
//     whose receiver is a plain stack local other than the induction
//     and bound slots, and whose index is the induction slot itself;
//   - the update is a regIncDec on the induction variable (+1 for
//     rLt/rLte, -1 for rGt/rGte), or a numStackBin '+' whose
//     destination is the induction slot and whose other operand is a
//     distinct plain stack slot (the stride) that the loop body
//     cannot write;
//   - the threaded regLoopJump after the update jumps back to the
//     head test with identical operands, and the head's exit is the
//     instruction right after it.
//
// Runtime guards in arrayStoreLoop.exec then prove the semantic side:
// the receiver is a plain extensible dense array with no property
// cells and no indexed properties anywhere on its prototype chain,
// so every store is the uninterceptible final write of _setOwnIdx.
var enableArrayStoreLoopFusion = os.Getenv("JSWANI_ARRAY_STORE_LOOPS") != "0"

func (p *Program) fuseArrayStoreLoops() {
	if !enableArrayStoreLoopFusion || !enableRegOps {
		return
	}
	code := p.code
	for i := 0; i < len(code); i++ {
		if l, exit := matchArrayStoreLoop(code, i); l != nil {
			code[i] = l
			i = exit - 1 // resume scanning at the loop exit
		}
	}
}

// matchArrayStoreLoop returns the fused instruction for a loop whose
// head test is at code[h], plus the loop's exit pc. It returns nil
// when the shape does not match exactly.
func matchArrayStoreLoop(code []instruction, h int) (*arrayStoreLoop, int) {
	// Written as assertions rather than a type switch, like
	// matchNumericLoop.
	var cmp regCmpJump
	if t, ok := code[h].(*regCmpJump); ok {
		cmp = *t
	} else if t, ok := code[h].(*regCmpJumpK); ok {
		cmp = t.gen
	} else {
		return nil, 0
	}
	if cmp.onTrue {
		return nil, 0
	}
	switch cmp.op {
	case rLt, rLte, rGt, rGte:
	default:
		return nil, 0
	}
	// The induction variable must be a plain stack local; the store's
	// index operand addresses the same family by construction.
	if cmp.a.kind != rkLocal || cmp.a.idx < 1 {
		return nil, 0
	}
	// The bound must be loop-invariant and must not alias the
	// induction slot (same rule as matchNumericLoop).
	switch cmp.b.kind {
	case rkConst:
	case rkLocal:
		if cmp.b.idx == cmp.a.idx {
			return nil, 0
		}
	case rkLex:
		if cmp.b.idx >= 0 {
			return nil, 0
		}
	default:
		return nil, 0
	}
	exit := h + 3 + int(cmp.off)
	body := h + 4
	if exit <= body || exit > len(code) || body+1 >= len(code) {
		return nil, 0
	}
	// The body: a fused constant element store and its original.
	k, ok := code[body].(*setElemLocalK)
	if !ok {
		return nil, 0
	}
	if isEmptyValue(k.v) {
		// A stored constant is never the empty (hole) marker in
		// code the current passes emit; decline defensively, so a
		// future producer cannot make the fused loop write holes.
		return nil, 0
	}
	orig := k.orig
	if o2, ok := code[body+1].(*setElemLocal); !ok || o2 != orig {
		return nil, 0
	}
	if !orig.pop {
		return nil, 0
	}
	// The receiver is a plain stack local holding the array; the
	// index is the induction variable's own slot.
	if orig.recv.kind != localStack || orig.recv.idx < 1 ||
		orig.recv.idx == cmp.a.idx ||
		(cmp.b.kind == rkLocal && orig.recv.idx == cmp.b.idx) {
		return nil, 0
	}
	if orig.idx.kind != localStack || orig.idx.idx != cmp.a.idx {
		return nil, 0
	}
	upd := body + 2
	if upd >= len(code) {
		return nil, 0
	}
	l := &arrayStoreLoop{
		test:    code[h],
		indSrc:  cmp.a,
		indDst:  regDst{kind: cmp.a.kind, idx: cmp.a.idx},
		bound:   cmp.b,
		recv:    orig.recv,
		value:   k.v,
		op:      cmp.op,
		exitOff: int32(exit - h),
	}
	var lj *regLoopJump
	var ljPc int
	if inc, ok := code[upd].(*regIncDec); ok {
		// Form A: i++ / i-- threaded onto the loop jump.
		if inc.dst.kind != cmp.a.kind || inc.dst.idx != cmp.a.idx {
			return nil, 0
		}
		switch cmp.op {
		case rLt, rLte:
			if inc.delta != 1 {
				return nil, 0
			}
		default:
			if inc.delta != -1 {
				return nil, 0
			}
		}
		if upd+3 >= len(code) {
			return nil, 0
		}
		t, ok := code[upd+3].(*regLoopJump)
		if !ok || inc.loop != t {
			return nil, 0
		}
		lj, ljPc = t, upd+3
		l.delta = inc.delta
	} else if nb, ok := code[upd].(*numStackBin); ok {
		// Form B: k += stride, both operands plain stack slots.
		if nb.op != '+' || nb.dst.one || nb.dst.idx != int(cmp.a.idx) {
			return nil, 0
		}
		var stride numStackRef
		if !nb.a.one && nb.a.idx == int(cmp.a.idx) && !nb.b.one && nb.b.idx != int(cmp.a.idx) {
			stride = nb.b
		} else if !nb.b.one && nb.b.idx == int(cmp.a.idx) && !nb.a.one && nb.a.idx != int(cmp.a.idx) {
			stride = nb.a
		} else {
			return nil, 0
		}
		// The stride slot must be written by nothing in the loop:
		// not the update's destination (checked above), not the
		// store's receiver, and not the bound. Like every other
		// slot this matcher accepts, it must be a plain local
		// (index >= 1).
		if stride.idx < 1 || stride.idx == int(orig.recv.idx) ||
			(cmp.b.kind == rkLocal && stride.idx == int(cmp.b.idx)) {
			return nil, 0
		}
		if upd+4 >= len(code) {
			return nil, 0
		}
		t, ok := code[upd+4].(*regLoopJump)
		if !ok {
			return nil, 0
		}
		lj, ljPc = t, upd+4
		l.formB = true
		l.strideIdx = int32(stride.idx)
	} else {
		return nil, 0
	}
	if ljPc+int(lj.back) != h || exit != ljPc+1 {
		return nil, 0
	}
	if !sameRegSrc(lj.a, cmp.a) || !sameRegSrc(lj.b, cmp.b) || lj.op != cmp.op {
		return nil, 0
	}
	return l, exit
}
