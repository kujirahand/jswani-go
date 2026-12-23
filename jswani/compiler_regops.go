package jswani

// Register-operand instructions (Issue #90, stages A-C).
//
// fuseRegOps rewrites short stack sequences whose operands are frame
// locals or constants into single instructions that read the operands in
// place, the way a register machine names them:
//
//	X Y op            -> regBin      (result pushed)
//	X Y cmp jneP/jeqP -> regCmpJump  (compare and branch)
//	X Y op storeP d   -> regBin      (result stored, not pushed)
//	L inc/dec storeP L -> regIncDec  (i++ / i-- as a statement)
//
// The stores cover var (storeStackP/storeStack1P) and let
// (storeStackLexP/storeStack1LexP) bindings.
//
// A second step (threadLoopEnds) shortens the end of a loop:
//
//	jump -> regCmpJump   -> regLoopJump (tests the condition in place)
//	regIncDec + jump     -> one regIncDec that also takes the jump
//
// where X and Y are each a loadStack/loadStack1/loadStackLex/
// loadStack1Lex/loadVal.
//
// Like fuseNumericOps, the fused instruction replaces only the FIRST
// instruction of the sequence and jumps past the rest, so no pc moves,
// jump targets and the srcMap stay valid, and a jump into the middle of
// a sequence runs the untouched originals.
//
// Semantics are preserved by construction: the fast path runs only when
// every operand is already present (not a TDZ hole) and the operation
// cannot have a side effect or throw (numbers for arithmetic and
// relational operators; any value for strict equality). In every other
// case the instruction executes the original first instruction it
// replaced and returns, so the untouched remainder of the sequence runs
// exactly as before (deoptimisation by fall-through). Reading the
// operands later than the original loads did is unobservable because
// nothing runs between those loads and the operator.

var enableRegOps = true

// enableCallPreamble fuses `_loadUndef; loadStashLex`, the two loads that
// precede a call of a function from an enclosing scope.
var enableCallPreamble = true

// enableIntCompare specialises a condition that compares a slot with an
// int constant.
var enableIntCompare = true

// enableRegElem fuses element reads and writes whose array, index and
// value are register operands (Issue #90 round 25).
var enableRegElem = true

type regKind uint8

const (
	rkConst  regKind = iota // loadVal
	rkLocal                 // loadStack l (l > 0)
	rkLocal1                // loadStack1 l (l > 0)
	rkLex                   // loadStackLex l (var, arg or this, TDZ-checked)
	rkLex1                  // loadStack1Lex l
)

type regSrc struct {
	k    Value
	idx  int32
	kind regKind
}

func regSrcOf(ins instruction) (regSrc, bool) {
	// Type assertions rather than a type switch: repr_guard_test caps the
	// type-switch spelling.
	if v, ok := ins.(loadVal); ok && !isEmptyValue(v.v) {
		return regSrc{kind: rkConst, k: v.v}, true
	}
	if v, ok := ins.(loadStack); ok && v > 0 {
		return regSrc{kind: rkLocal, idx: int32(v)}, true
	}
	if v, ok := ins.(loadStack1); ok && v > 0 {
		return regSrc{kind: rkLocal1, idx: int32(v)}, true
	}
	if v, ok := ins.(loadStackLex); ok {
		return regSrc{kind: rkLex, idx: int32(v)}, true
	}
	if v, ok := ins.(loadStack1Lex); ok {
		return regSrc{kind: rkLex1, idx: int32(v)}, true
	}
	return regSrc{}, false
}

// get reads the operand. ok is false when the slot holds the empty
// value (an uninitialised binding), which the caller handles by
// deoptimising: the original load decides between undefined and a
// ReferenceError.
func (s *regSrc) get(vm *vm) (Value, bool) {
	// Normalize the offset once instead of issuing a slot load through
	// each arm; keep argument defaulting and lexical fallback unchanged.
	i := int(s.idx)
	switch s.kind {
	case rkConst:
		return s.k, true
	case rkLocal:
		i += vm.args
	case rkLex:
		if i <= 0 {
			i = -i
			if i > vm.args {
				return _undefined, true
			}
		} else {
			i += vm.args
		}
	case rkLocal1, rkLex1:
		// The offset is idx itself (no fallthrough to default).
	default:
		return Value{}, false
	}
	v := vm.stack[vm.sb+i]
	return v, !isEmptyValue(v)
}

// regDst is the local slot a popping store writes. The zero value means
// "no store": the result is pushed.
type regDst struct {
	idx  int32
	kind regKind // rkLocal, rkLocal1, rkLex or rkLex1
}

// regDstOf recognises a popping store into a frame slot.
func regDstOf(ins instruction) (regDst, bool) {
	if v, ok := ins.(storeStackP); ok && v > 0 {
		return regDst{kind: rkLocal, idx: int32(v)}, true
	}
	if v, ok := ins.(storeStack1P); ok && v > 0 {
		return regDst{kind: rkLocal1, idx: int32(v)}, true
	}
	if v, ok := ins.(storeStackLexP); ok && v != 0 {
		return regDst{kind: rkLex, idx: int32(v)}, true
	}
	if v, ok := ins.(storeStack1LexP); ok && v > 0 {
		return regDst{kind: rkLex1, idx: int32(v)}, true
	}
	return regDst{}, false
}

// slot returns the destination's stack slot, mirroring storeStack,
// storeStack1, storeStackLex and storeStack1Lex. ok is false for an
// uninitialised lexical binding, whose store must throw.
func (d *regDst) slot(vm *vm) (*Value, bool) {
	var i int
	switch d.kind {
	case rkLocal:
		return &vm.stack[vm.sb+vm.args+int(d.idx)], true
	case rkLocal1:
		return &vm.stack[vm.sb+int(d.idx)], true
	case rkLex:
		if d.idx < 0 {
			i = vm.sb - int(d.idx)
		} else {
			i = vm.sb + vm.args + int(d.idx)
		}
	default:
		i = vm.sb + int(d.idx)
	}
	p := &vm.stack[i]
	return p, !isEmptyValue(*p)
}

// Operators.
const (
	rAdd uint8 = iota
	rSub
	rMul
	rMod
	rLt
	rLte
	rGt
	rGte
	rSeq
	rSneq
)

func regOpOf(ins instruction) (uint8, bool) {
	switch ins {
	case instruction(add):
		return rAdd, true
	case instruction(sub):
		return rSub, true
	case instruction(mul):
		return rMul, true
	case instruction(mod):
		return rMod, true
	case instruction(op_lt):
		return rLt, true
	case instruction(op_lte):
		return rLte, true
	case instruction(op_gt):
		return rGt, true
	case instruction(op_gte):
		return rGte, true
	case instruction(op_strict_eq):
		return rSeq, true
	case instruction(op_strict_neq):
		return rSneq, true
	}
	return 0, false
}

func isRegCompare(op uint8) bool { return op >= rLt }

// regNum returns v as a float when it is an int or a float.
func regNum(v Value) (float64, bool) {
	if i, ok := asInt(v); ok {
		return float64(i), true
	}
	return asFloat(v)
}

// regArith computes a op b for an arithmetic op on two numbers, giving
// exactly the value the generic instruction gives. ok is false when an
// operand is not an int or a float.
func regArith(op uint8, a, b Value) (Value, bool) {
	ai, aInt := asInt(a)
	bi, bInt := asInt(b)
	if aInt && bInt {
		switch op {
		case rAdd:
			return intToValue(ai + bi), true
		case rSub:
			return intToValue(ai - bi), true
		case rMul:
			return mulInts(valueInt(ai), valueInt(bi)), true
		case rMod:
			if bi == 0 {
				return _NaN, true
			}
			r := ai % bi
			if r == 0 && ai < 0 {
				return _negativeZero, true
			}
			return intToValue(r), true
		}
		return Value{}, false
	}
	if op == rMod {
		// Float remainder has its own rules (sign, infinities); leave it
		// to _mod.
		return Value{}, false
	}
	af, ok := regNum(a)
	if !ok {
		return Value{}, false
	}
	bf, ok := regNum(b)
	if !ok {
		return Value{}, false
	}
	switch op {
	case rAdd:
		return floatToValue(af + bf), true
	case rSub:
		return floatToValue(af - bf), true
	case rMul:
		return floatToValue(af * bf), true
	}
	return Value{}, false
}

// regCompare computes a comparison. Relational operators need two
// numbers (ints compare as ints, anything else as IEEE floats, where NaN
// is false for all four, as in cmp); strict equality takes any values.
func regCompare(op uint8, a, b Value) (bool, bool) {
	switch op {
	case rSeq, rSneq:
		// Two ints are strictly equal exactly when their payloads are;
		// everything else goes through StrictEquals (Issue #90 round 24).
		eq := false
		if ai, ok := asInt(a); ok {
			if bi, ok := asInt(b); ok {
				eq = ai == bi
			} else {
				eq = a.StrictEquals(b)
			}
		} else {
			eq = a.StrictEquals(b)
		}
		return eq == (op == rSeq), true
	}
	if ai, ok := asInt(a); ok {
		if bi, ok := asInt(b); ok {
			switch op {
			case rLt:
				return ai < bi, true
			case rLte:
				return ai <= bi, true
			case rGt:
				return ai > bi, true
			default:
				return ai >= bi, true
			}
		}
	}
	af, ok := regNum(a)
	if !ok {
		return false, false
	}
	bf, ok := regNum(b)
	if !ok {
		return false, false
	}
	switch op {
	case rLt:
		return af < bf, true
	case rLte:
		return af <= bf, true
	case rGt:
		return af > bf, true
	default:
		return af >= bf, true
	}
}

// regBin is X Y op, optionally followed by a popping store into a local.
type regBin struct {
	a, b  regSrc
	orig  instruction // the replaced first instruction (deopt)
	dst   regDst
	store bool // write to dst instead of pushing
	op    uint8
	skip  int32
}

func (r *regBin) exec(vm *vm) {
	a, ok := r.a.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	b, ok := r.b.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	var res Value
	if isRegCompare(r.op) {
		c, ok := regCompare(r.op, a, b)
		if !ok {
			r.orig.exec(vm)
			return
		}
		res = valBool(c)
	} else {
		res, ok = regArith(r.op, a, b)
		if !ok {
			r.orig.exec(vm)
			return
		}
	}
	if !r.store {
		vm.push(res)
	} else if p, ok := r.dst.slot(vm); ok {
		*p = res
	} else {
		r.orig.exec(vm)
		return
	}
	vm.pc += int(r.skip) + 1
}

// regCmpJump is X Y cmp followed by jneP (jump when false) or jeqP (jump
// when true). off is the jump's offset, relative to the jump itself at
// pc+3.
type regCmpJump struct {
	a, b   regSrc
	orig   instruction
	off    int32
	op     uint8
	onTrue bool
}

func (r *regCmpJump) exec(vm *vm) {
	a, ok := r.a.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	b, ok := r.b.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	c, ok := regCompare(r.op, a, b)
	if !ok {
		r.orig.exec(vm)
		return
	}
	if c == r.onTrue {
		vm.pc += 3 + int(r.off)
	} else {
		vm.pc += 4
	}
}

// regIncDec is `loadX l; _inc/_dec; storeXP l` on the same local: the
// statement form of l++ / l--.
type regIncDec struct {
	orig  instruction
	dst   regDst
	delta int8

	// The instruction following the statement, when it is a jump that
	// this one takes itself: loop if it was threaded onto the loop
	// condition, else a plain jump by jmp if hasJmp.
	hasJmp bool
	jmp    int32
	loop   *regLoopJump
}

// finish moves past the three instructions of the statement and takes the
// absorbed jump, whose offsets are relative to its own pc.
func (r *regIncDec) finish(vm *vm) {
	vm.pc += 3
	if r.loop != nil {
		r.loop.exec(vm)
	} else if r.hasJmp {
		vm.pc += int(r.jmp)
	}
}

func (r *regIncDec) exec(vm *vm) {
	// An uninitialised let slot holds neither an int nor a float, so it
	// deoptimises and the original load throws.
	if p, ok := r.dst.slot(vm); ok {
		if n, ok := asInt(*p); ok {
			*p = intToValue(n + int64(r.delta))
			r.finish(vm)
			return
		}
		if f, ok := asFloat(*p); ok {
			// _inc/_dec store the raw float without normalising.
			*p = valFloatRaw(f + float64(r.delta))
			r.finish(vm)
			return
		}
	}
	r.orig.exec(vm)
}

// regLoopJump replaces a `jump` whose target is a regCmpJump (the back
// edge of a loop) and evaluates that condition itself. All offsets are
// relative to the jump's pc. If the fast path does not apply it moves to
// the target and runs the instruction the regCmpJump there replaced, as
// the regCmpJump's own fallback would, so the operands are not checked a
// second time (review of PR #93).
type regLoopJump struct {
	a, b            regSrc
	orig            instruction // the original first instruction at the target
	back            int32
	ifTrue, ifFalse int32
	op              uint8
}

func (r *regLoopJump) exec(vm *vm) {
	if a, ok := r.a.get(vm); ok {
		if b, ok := r.b.get(vm); ok {
			if c, ok := regCompare(r.op, a, b); ok {
				if c {
					vm.pc += int(r.ifTrue)
				} else {
					vm.pc += int(r.ifFalse)
				}
				return
			}
		}
	}
	vm.pc += int(r.back)
	r.orig.exec(vm)
}

// threadLoopEnds rewrites jumps that lead to a regCmpJump, then lets each
// regIncDec absorb the jump that follows it. The rewritten jump stays in
// place, so it still works when reached from elsewhere.
func threadLoopEnds(code []instruction) {
	for i, ins := range code {
		j, ok := ins.(jump)
		if !ok {
			continue
		}
		t := i + int(j)
		if t < 0 || t >= len(code) {
			continue
		}
		c, ok := code[t].(*regCmpJump)
		if k, isK := code[t].(*regCmpJumpK); isK {
			c, ok = &k.gen, true
		}
		if !ok {
			continue
		}
		// c skips its jneP/jeqP at t+3: body at t+4, jump target t+3+off.
		body, target := int32(j)+4, int32(j)+3+c.off
		r := &regLoopJump{a: c.a, b: c.b, orig: c.orig, op: c.op, back: int32(j), ifTrue: body, ifFalse: target}
		if c.onTrue {
			r.ifTrue, r.ifFalse = target, body
		}
		code[i] = r
	}
	for i, ins := range code {
		r, ok := ins.(*regIncDec)
		if !ok || i+3 >= len(code) {
			continue
		}
		if l, ok := code[i+3].(*regLoopJump); ok {
			r.loop = l
		} else if j, ok := code[i+3].(jump); ok {
			r.jmp, r.hasJmp = int32(j), true
		}
	}
}

// fuseRegOpsTree fuses p and every Program nested in it. It runs once
// the top-level compilation is complete: a nested function's access
// points are still rewritten by its enclosing scopes' finaliseVarAlloc
// after the function itself has been compiled, so fusing earlier would
// hide them from that rewrite.
func (p *Program) fuseRegOpsTree() {
	if !enableRegOps && !enableNumSpecialize {
		return
	}
	p.walkPrograms(func(q *Program) { q.fuseRegOps() })
}

// walkPrograms calls f for p and, recursively, for every Program its
// code creates (functions, class constructors and field initialisers),
// the same set _dumpCode visits.
func (p *Program) walkPrograms(f func(*Program)) {
	if p == nil {
		return
	}
	f(p)
	for _, ins := range p.code {
		if v, ok := ins.(newFuncInstruction); ok {
			v.getPrg().walkPrograms(f)
		} else if v, ok := ins.(*newDerivedClass); ok {
			v.initFields.walkPrograms(f)
			v.ctor.walkPrograms(f)
		} else if v, ok := ins.(*newClass); ok {
			v.initFields.walkPrograms(f)
			v.ctor.walkPrograms(f)
		} else if v, ok := ins.(*newStaticFieldInit); ok {
			v.initFields.walkPrograms(f)
		}
	}
}

// fuseRegOps runs over finalised code; see the file comment. It is
// idempotent.
func (p *Program) fuseRegOps() {
	if p.regFused {
		return
	}
	p.regFused = true
	p.fuseNumericBlocks()
	p.fuseNumStackBin()
	// Before specialiseNumeric and the register fusions: it matches the
	// generic numeric forms and the raw `R dup getProp` head.
	p.fuseRegArithSetProps()
	code := p.code
	if enableNumSpecialize {
		// Before the register fusion, which would otherwise take the
		// loadVal of a `loadVal; _toNum` pair as an operand.
		specialiseNumeric(code)
	}
	if !enableRegOps {
		return
	}
	for i := 0; i < len(code); {
		i += 1 + fuseRegAt(code, i)
	}
	threadLoopEnds(code)
	p.fuseNumericLoops()
	p.fuseSetElemLocalK()
	p.fuseLoadStackPair()
	p.fuseElemCopy()
	p.fuseStackConsumers()
	p.fuseStackStrCalls()
	p.fuseStackMathCalls()
	p.fuseHasOwnCalls()
	// Last: the array store loop matcher consumes the finalised
	// setElemLocalK and numStackBin forms, and no later pass may
	// rewrite the instructions inside a matched loop.
	p.fuseArrayStoreLoops()
}

func fuseRegAt(code []instruction, i int) int {
	at := func(j int) instruction {
		if j < len(code) {
			return code[j]
		}
		return nil
	}
	if n := fuseIncDecAt(code, i); n > 0 {
		return n
	}
	if enableCallPreamble && code[i] == instruction(loadUndef) {
		if g, ok := at(i + 1).(loadStashLex); ok {
			code[i] = &regUndefStash{g}
			return 1
		}
	}
	if enableRegElem {
		if n := fuseRegElemAt(code, i); n > 0 {
			return n
		}
	}
	if enableRegProp {
		if n := fuseRegPropAt(code, i); n > 0 {
			return n
		}
	}
	a, ok := regSrcOf(code[i])
	if !ok {
		return 0
	}
	b, ok := regSrcOf(at(i + 1))
	if !ok {
		return 0
	}
	if a.kind == rkConst && b.kind == rkConst {
		return 0
	}
	op, ok := regOpOf(at(i + 2))
	if !ok {
		return 0
	}
	if isRegCompare(op) {
		if j, ok := at(i + 3).(jneP); ok {
			c := &regCmpJump{a: a, b: b, orig: code[i], op: op, off: int32(j), onTrue: false}
			code[i] = c
			if k, ok := asInt(b.k); ok && enableIntCompare && b.kind == rkConst && a.kind != rkConst {
				code[i] = &regCmpJumpK{gen: *c, k: k}
			}
			return 3
		}
		if j, ok := at(i + 3).(jeqP); ok {
			code[i] = &regCmpJump{a: a, b: b, orig: code[i], op: op, off: int32(j), onTrue: true}
			return 3
		}
	}
	rb := &regBin{a: a, b: b, orig: code[i], op: op, skip: 2}
	if d, ok := regDstOf(at(i + 3)); ok {
		rb.dst, rb.store, rb.skip = d, true, 3
	}
	code[i] = rb
	return int(rb.skip)
}

func fuseIncDecAt(code []instruction, i int) int {
	if i+2 >= len(code) {
		return 0
	}
	var delta int8
	switch code[i+1] {
	case instruction(inc):
		delta = 1
	case instruction(dec):
		delta = -1
	default:
		return 0
	}
	src, ok := regSrcOf(code[i])
	if !ok || src.kind == rkConst {
		return 0
	}
	// The load and the store must address the same slot: same addressing
	// family, same index (an argument is -idx in both lex forms).
	dst, ok := regDstOf(code[i+2])
	if !ok || dst.kind != src.kind || dst.idx != src.idx {
		return 0
	}
	code[i] = &regIncDec{orig: code[i], dst: dst, delta: delta}
	return 2
}

type regUndefStash struct{ g loadStashLex }

func (r *regUndefStash) exec(vm *vm) {
	stash := vm.stash
	for i := int(r.g >> 24); i > 0; i-- {
		stash = stash.outer
	}
	v := stash.getByIdx(uint32(r.g & 0x00FFFFFF))
	if isEmptyValue(v) {
		vm.push(_undefined)
		vm.pc++
		return
	}
	vm.stack.expand(vm.sp + 1)
	vm.stack[vm.sp] = _undefined
	vm.stack[vm.sp+1] = v
	vm.sp += 2
	vm.pc += 2
}

// regCmpJumpK is a regCmpJump (jneP form) whose right operand is an int
// constant, such as `n < 2` or `n === 0`.
type regCmpJumpK struct {
	gen regCmpJump
	k   int64
}

func (r *regCmpJumpK) exec(vm *vm) {
	i := int(r.gen.a.idx)
	switch r.gen.a.kind {
	case rkLex:
		if i > 0 {
			i += vm.args
		} else if i = -i; i > vm.args {
			r.gen.exec(vm)
			return
		}
	case rkLocal:
		i += vm.args
	}
	v, ok := asInt(vm.stack[vm.sb+i])
	if !ok {
		r.gen.exec(vm)
		return
	}
	var c bool
	switch r.gen.op {
	case rLt:
		c = v < r.k
	case rLte:
		c = v <= r.k
	case rGt:
		c = v > r.k
	case rGte:
		c = v >= r.k
	case rSeq:
		c = v == r.k
	default:
		c = v != r.k
	}
	if c {
		vm.pc += 4
	} else {
		vm.pc += 3 + int(r.gen.off)
	}
}

// regIdx is an element index operand: a register operand, or `a op b` of
// two register operands with an arithmetic op (as in `perm[k - i]`).
type regIdx struct {
	a, b regSrc
	op   uint8
	bin  bool
}

func (x *regIdx) get(vm *vm) (Value, bool) {
	a, ok := x.a.get(vm)
	if !ok || !x.bin {
		return a, ok
	}
	b, ok := x.b.get(vm)
	if !ok {
		return Value{}, false
	}
	return regArith(x.op, a, b)
}

// regIdxAt reads an index operand starting at code[j]; n is the number of
// instructions it spans.
func regIdxAt(code []instruction, j int) (x regIdx, n int, ok bool) {
	if j >= len(code) {
		return x, 0, false
	}
	if x.a, ok = regSrcOf(code[j]); !ok {
		return x, 0, false
	}
	if j+2 < len(code) {
		if b, ok := regSrcOf(code[j+1]); ok {
			if op, ok := regOpOf(code[j+2]); ok && !isRegCompare(op) && !(x.a.kind == rkConst && b.kind == rkConst) {
				x.b, x.op, x.bin = b, op, true
				return x, 3, true
			}
		}
	}
	return x, 1, true
}

// regGetElem is `recv idx _getElem` with register operands. Off the fast
// path (not a plain array, index not an existing data element, an operand
// not readable) it runs the replaced first instruction; nothing has been
// changed by then.
type regGetElem struct {
	recv regSrc
	idx  regIdx
	orig instruction
	skip int32
}

func (r *regGetElem) exec(vm *vm) {
	v, ok := r.recv.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	k, ok := r.idx.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	arr, i, ok := plainArrayElem(v, k)
	if !ok {
		r.orig.exec(vm)
		return
	}
	vm.push(arr.values[i])
	vm.pc += int(r.skip) + 1
}

// regSetElem is `recv idx val _setElemP` (or the strict form) with
// register operands, as a statement.
type regSetElem struct {
	recv, val regSrc
	idx       regIdx
	orig      instruction
	skip      int32
}

func (r *regSetElem) exec(vm *vm) {
	v, ok := r.recv.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	k, ok := r.idx.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	x, ok := r.val.get(vm)
	if !ok {
		r.orig.exec(vm)
		return
	}
	arr, i, ok := plainArrayElem(v, k)
	if !ok {
		r.orig.exec(vm)
		return
	}
	arr.values[i] = x
	vm.pc += int(r.skip) + 1
}

func fuseRegElemAt(code []instruction, i int) int {
	recv, ok := regSrcOf(code[i])
	if !ok || recv.kind == rkConst {
		return 0
	}
	idx, n, ok := regIdxAt(code, i+1)
	if !ok {
		return 0
	}
	j := i + 1 + n
	if j >= len(code) {
		return 0
	}
	if code[j] == instruction(getElem) {
		code[i] = &regGetElem{recv: recv, idx: idx, orig: code[i], skip: int32(j - i)}
		return j - i
	}
	val, ok := regSrcOf(code[j])
	if !ok || j+1 >= len(code) {
		return 0
	}
	if st := code[j+1]; st == instruction(setElemP) || st == instruction(setElemStrictP) {
		code[i] = &regSetElem{recv: recv, idx: idx, val: val, orig: code[i], skip: int32(j + 1 - i)}
		return j + 1 - i
	}
	return 0
}
