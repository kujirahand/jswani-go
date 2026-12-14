package jswani

import "os"

// Numeric loop fusion (Issue #139) extends the numeric block fusion from
// expressions to whole loops. fuseNumericLoops recognises the bytecode
// shape the compiler and the earlier fusion passes produce for
//
//	for (i = ...; i < bound; i++) {
//	    <numeric slot assignments>
//	    if (<numeric comparison>) { flag = true; break }
//	}
//
// and replaces only the loop-head test with a numericLoop instruction.
// The pattern is purely structural — it names no variables and no
// specific program — and every original instruction stays in place, so
// the fused instruction can deoptimise by running the test it replaced.
//
// v1 eligibility, deliberately narrow:
//   - the head test is a regCmpJump (or regCmpJumpK) in jneP form over a
//     plain stack local (the induction variable) and an invariant bound:
//     a constant, another stack local, or an argument slot (rkLex with a
//     negative index addresses the argument region, which never aliases
//     the local frame region the induction variable lives in);
//   - the body is a single numericBlock whose terminal operation is a
//     comparison it pushes, whose inputs are numeric slots and constants
//     only, and which writes at least one numeric slot;
//   - the pushed comparison feeds a jneP to the update, followed by
//     either a bare jump to the loop exit or the escape sequence
//     loadVal(bool) / storeStackP / jump to the same exit;
//   - the update is a regIncDec on the induction variable (+1 for
//     rLt/rLte, -1 for rGt/rGte) whose threaded regLoopJump jumps back
//     to the head test with identical operands.
var enableNumericLoopFusion = os.Getenv("JSWANI_NUMERIC_LOOPS") != "0"

func (p *Program) fuseNumericLoops() {
	if !enableNumericLoopFusion || !enableRegOps {
		return
	}
	code := p.code
	for i := 0; i < len(code); i++ {
		if l, exit := matchNumericLoop(code, i); l != nil {
			code[i] = l
			i = exit - 1 // resume scanning at the loop exit
		}
	}
}

// buildWideOps combines the block's SSA operations into wide
// expression-tree operations (see wideOp). An operation can be absorbed
// into its consumer only when its register has no other use: exactly
// one consumer in the operation list and no external use (a block
// write, a compare operand, or a loop-carried source read at the next
// iteration's start). Absorption is decided in one forward pass: each
// operation tentatively forms the widest tree ending at itself from
// its still-unconsumed producers, and absorbed producers are marked
// consumed so they are not emitted separately. The operation tree of
// every value is preserved exactly, so IEEE 754 results — including
// NaN and signed zero — are unchanged; only intermediate register
// round-trips disappear. Unary operations are never absorbed and
// never absorb.
func buildWideOps(block *numericBlock, carried [][2]uint8) []wideOp {
	ops := block.ops
	uses := make(map[uint8]int, len(ops))
	for _, o := range ops {
		uses[o.left]++
		if o.op != 'n' && o.op != 'p' {
			uses[o.right]++
		}
	}
	external := make(map[uint8]bool, len(block.writes)+2)
	for _, w := range block.writes {
		external[w.reg] = true
	}
	external[block.result] = true
	external[block.right] = true
	for _, c := range carried {
		external[c[1]] = true
	}
	producer := make(map[uint8]int, len(ops)) // register -> op index
	for i, o := range ops {
		producer[o.dst] = i
	}
	binary := func(o numericBlockOp) bool { return o.op != 'n' && o.op != 'p' }
	consumed := make([]bool, len(ops))
	forms := make([]wideOp, len(ops))
	producerOf := func(reg uint8) (int, bool) {
		i, ok := producer[reg]
		if !ok || consumed[i] || uses[reg] != 1 || external[reg] || !binary(ops[i]) {
			return 0, false
		}
		return i, true
	}
	for j, o := range ops {
		w := wideOp{shape: wBin, dst: o.dst, a: o.left, b: o.right, opA: o.op}
		if binary(o) {
			li, lok := producerOf(o.left)
			ri, rok := producerOf(o.right)
			switch {
			case lok && rok && li != ri && forms[li].shape == wBin && forms[ri].shape == wBin:
				l, r := forms[li], forms[ri]
				w = wideOp{shape: wT2, dst: o.dst, a: l.a, b: l.b, c: r.a, d: r.b, opA: l.opA, opB: r.opA, opC: o.op}
				consumed[li], consumed[ri] = true, true
			case lok:
				l := forms[li]
				switch l.shape {
				case wBin:
					w = wideOp{shape: wT1L, dst: o.dst, a: l.a, b: l.b, c: o.right, opA: l.opA, opB: o.op}
					consumed[li] = true
				case wT1L:
					w = wideOp{shape: wL3, dst: o.dst, a: l.a, b: l.b, c: l.c, d: o.right, opA: l.opA, opB: l.opB, opC: o.op}
					consumed[li] = true
				case wT2:
					w = wideOp{shape: wT2L, dst: o.dst, a: l.a, b: l.b, c: l.c, d: l.d, e: o.right, opA: l.opA, opB: l.opB, opC: l.opC, opD: o.op}
					consumed[li] = true
				}
			case rok:
				r := forms[ri]
				switch r.shape {
				case wBin:
					w = wideOp{shape: wT1R, dst: o.dst, a: o.left, b: r.a, c: r.b, opA: r.opA, opB: o.op}
					consumed[ri] = true
				case wT1R:
					w = wideOp{shape: wR3, dst: o.dst, a: o.left, b: r.a, c: r.b, d: r.c, opA: r.opA, opB: r.opB, opC: o.op}
					consumed[ri] = true
				case wT2:
					w = wideOp{shape: wT2R, dst: o.dst, a: o.left, b: r.a, c: r.b, d: r.c, e: r.d, opA: r.opA, opB: r.opB, opC: r.opC, opD: o.op}
					consumed[ri] = true
				}
			}
		}
		forms[j] = w
	}
	wops := make([]wideOp, 0, len(ops))
	for j := range ops {
		if !consumed[j] {
			wops = append(wops, forms[j])
		}
	}
	return wops
}

// sameRegSrc reports whether two register operands address the same
// source. Constant operands compare by value; Value itself is not a
// comparable struct.
func sameRegSrc(a, b regSrc) bool {
	if a.kind != b.kind || a.idx != b.idx {
		return false
	}
	return a.kind != rkConst || a.k.StrictEquals(b.k)
}

// matchNumericLoop returns the fused instruction for a loop whose head
// test is at code[h], plus the loop's exit pc. It returns nil when the
// shape does not match exactly.
func matchNumericLoop(code []instruction, h int) (*numericLoop, int) {
	// Written as assertions rather than a type switch: a guard test
	// caps type-switch spellings outside its pinned sites.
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
	// The induction variable must be a plain stack local; its update
	// (a regIncDec) addresses the same family by construction.
	if cmp.a.kind != rkLocal {
		return nil, 0
	}
	// The bound must be loop-invariant and must not alias the induction
	// slot: a constant, a different stack local, or an argument slot.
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
	if exit <= body || exit > len(code) {
		return nil, 0
	}
	block, ok := code[body].(*numericBlock)
	if !ok || block.finish != blockCompare || !block.push || len(block.writes) == 0 {
		return nil, 0
	}
	blockEnd := body + block.skip + 1
	if blockEnd+3 >= len(code) {
		return nil, 0
	}
	jne, ok := code[blockEnd].(jneP)
	if !ok {
		return nil, 0
	}
	upd := blockEnd + int(jne)
	// The escape path between the jneP and the update: either a bare
	// jump to the exit, or a boolean flag store and a jump to the exit.
	flag := int32(-1)
	var flagVal Value
	if j, ok := code[blockEnd+1].(jump); ok && blockEnd+1+int(j) == exit {
		if upd != blockEnd+2 {
			return nil, 0
		}
	} else {
		lv, ok1 := code[blockEnd+1].(loadVal)
		sp, ok2 := code[blockEnd+2].(storeStackP)
		j, ok3 := code[blockEnd+3].(jump)
		if !ok1 || !ok2 || !ok3 || blockEnd+3+int(j) != exit || upd != blockEnd+4 {
			return nil, 0
		}
		if _, isBool := asBool(lv.v); !isBool {
			return nil, 0
		}
		flag, flagVal = int32(sp), lv.v
		if flag == cmp.a.idx || (cmp.b.kind == rkLocal && flag == cmp.b.idx) {
			return nil, 0
		}
	}
	if upd+3 >= len(code) {
		return nil, 0
	}
	inc, ok := code[upd].(*regIncDec)
	if !ok || inc.dst.kind != cmp.a.kind || inc.dst.idx != cmp.a.idx {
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
	lj, ok := code[upd+3].(*regLoopJump)
	if !ok || inc.loop != lj || upd+3+int(lj.back) != h {
		return nil, 0
	}
	if !sameRegSrc(lj.a, cmp.a) || !sameRegSrc(lj.b, cmp.b) || lj.op != cmp.op {
		return nil, 0
	}
	// Build the input plan. Every block input must be a constant or a
	// numeric slot; a slot the block writes is loop-carried and takes
	// the register of the block's last write to it on later iterations.
	written := make(map[uint32]uint8, len(block.writes))
	for _, w := range block.writes {
		written[w.slot] = w.reg
	}
	inputs := make([]loopInput, 0, len(block.inputs))
	var carried [][2]uint8
	for _, in := range block.inputs {
		switch in.kind {
		case blockConstant:
			inputs = append(inputs, loopInput{kind: loopInputConst, reg: in.reg, constant: in.constant})
		case blockSlot:
			slot := uint32(in.index)
			if carriedReg, isCarried := written[slot]; isCarried {
				inputs = append(inputs, loopInput{kind: loopInputCarried, reg: in.reg, slot: slot, carriedReg: carriedReg})
				carried = append(carried, [2]uint8{in.reg, carriedReg})
			} else {
				inputs = append(inputs, loopInput{kind: loopInputSlot, reg: in.reg, slot: slot})
			}
		default:
			return nil, 0
		}
	}
	return &numericLoop{
		test:    code[h],
		block:   block,
		inputs:  inputs,
		carried: carried,
		wops:    buildWideOps(block, carried),
		indSrc:  cmp.a,
		indDst:  regDst{kind: cmp.a.kind, idx: cmp.a.idx},
		bound:   cmp.b,
		flagVal: flagVal,
		op:      cmp.op,
		delta:   inc.delta,
		flag:    flag,
		exitOff: int32(exit - h),
	}, exit
}
