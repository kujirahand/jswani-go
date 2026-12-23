package jswani

import (
	"math"
	"math/big"
)

// Numeric expression mode instructions (Issue #21, PR-0).
//
// These instructions operate on vm.fusedTmp slots, which hold plain
// Values. Numeric values are kept in raw float form (valFloatRaw, never
// normalized to int-kind) via numericTmp; tmpValue converts a slot back
// to a normalized Value. They are not emitted by the compiler yet; PR-1
// wires them up.
//
// pc handling follows the fused instructions: setFusedTmp advances
// vm.pc, and instructions that only push a result advance it themselves.

// nCmpOp identifies the relational operation performed by _nCmp.
type nCmpOp uint8

const (
	nCmpLT nCmpOp = iota
	nCmpLE
	nCmpGT
	nCmpGE
)

// numericTmp prepares a Value for storage in a fusedTmp slot: int-kind
// values become raw float-kind Values (valFloatRaw), float-kind values are
// kept as they are, and everything else is kept unchanged. No conversion
// (ToNumber/valueOf) is performed.
func numericTmp(v Value) Value {
	if i, ok := asInt(v); ok {
		return valFloatRaw(float64(i))
	}
	return v
}

// tmpValue returns a fusedTmp slot as a normalized Value: a raw float
// becomes int-kind when integral, any other Value is returned as is.
func tmpValue(v Value) Value {
	if f, ok := asFloat(v); ok {
		return floatToValue(f)
	}
	return v
}

type _toNum struct {
	idx uint32
}

func (t _toNum) exec(vm *vm) {
	vm.setFusedTmp(t.idx, numericTmp(vm.pop()))
}

type _nConst struct {
	idx uint32
	f   float64
}

func (t _nConst) exec(vm *vm) {
	vm.setFusedTmp(t.idx, valFloatRaw(t.f))
}

func (vm *vm) numericBinary(idx uint32, op byte) {
	res := vm.numericBinaryVals(vm.fusedTmp[idx], vm.fusedTmp[idx+1], op)
	vm.setFusedTmp(idx, res)
}

// numericBinaryVals computes a binary arithmetic operation on slot-form
// operands. It is shared by numericBinary and the fused _nOp3. op is
// '+', '-', '*', '/', '%' or '^' (exponentiation; '^' rather than 'p',
// which _nOp3 uses for unary plus).
func (vm *vm) numericBinaryVals(left, right Value, op byte) Value {
	lf, lok := asFloat(left)
	rf, rok := asFloat(right)
	if lok && rok {
		var f float64
		switch op {
		case '+':
			f = lf + rf
		case '-':
			f = lf - rf
		case '*':
			f = lf * rf
		case '/':
			f = lf / rf
		case '%':
			// Integral operands take the integer path, like _mod:
			// math.Mod on floats is much slower than an int64 %.
			// Otherwise math.Mod gives the result the sign of lf (so
			// -4 % 2 is -0) and NaN for a zero divisor, matching _mod.
			if rf != 0 && lf == math.Trunc(lf) && rf == math.Trunc(rf) &&
				lf > -9.223372036854776e18 && lf < 9.223372036854776e18 &&
				rf > -9.223372036854776e18 && rf < 9.223372036854776e18 {
				r := int64(lf) % int64(rf)
				f = float64(r)
				if f == 0 && math.Signbit(lf) {
					f = math.Copysign(0, lf)
				}
			} else {
				f = math.Mod(lf, rf)
			}
		case '^':
			// pow handles the cases where JS differs from math.Pow
			// (1 ** NaN, (+-1) ** Infinity) and the integer fast path.
			return numericTmp(pow(floatToValue(lf), floatToValue(rf)))
		}
		return valFloatRaw(f)
	}

	var v Value
	switch op {
	case '+':
		v = addValues(tmpValue(left), tmpValue(right))
	case '-':
		v = subValues(tmpValue(left), tmpValue(right))
	case '*':
		v = mulValues(tmpValue(left), tmpValue(right))
	case '/':
		v = vm.divValues(tmpValue(left), tmpValue(right))
	case '%':
		v = vm.modValues(tmpValue(left), tmpValue(right))
	case '^':
		v = vm.expValues(tmpValue(left), tmpValue(right))
	}
	return numericTmp(v)
}

// divValues is the generic path of the _div instruction, returning the
// result instead of writing it to the stack.
func (vm *vm) divValues(leftValue, rightValue Value) Value {
	if !isIntOrFloat(leftValue) || !isIntOrFloat(rightValue) {
		leftValue = toNumeric(leftValue)
		rightValue = toNumeric(rightValue)
	}

	if left, ok := asBigInt(leftValue); ok {
		if right, ok := asBigInt(rightValue); ok {
			if (*big.Int)(right).Cmp(big0) == 0 {
				panic(vm.r.newError(vm.r.getRangeError(), "Division by zero"))
			}
			if (*big.Int)(left).CmpAbs((*big.Int)(right)) < 0 {
				return valBig((*valueBigInt)(big0))
			}
			i, _ := new(big.Int).QuoRem((*big.Int)(left), (*big.Int)(right), &big.Int{})
			return valBig((*valueBigInt)(i))
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(rightValue); ok {
		panic(errMixBigIntType)
	}
	left, right := leftValue.ToFloat(), rightValue.ToFloat()

	if math.IsNaN(left) || math.IsNaN(right) {
		return _NaN
	}
	if math.IsInf(left, 0) && math.IsInf(right, 0) {
		return _NaN
	}
	if left == 0 && right == 0 {
		return _NaN
	}
	if math.IsInf(left, 0) {
		if math.Signbit(left) == math.Signbit(right) {
			return _positiveInf
		}
		return _negativeInf
	}
	if math.IsInf(right, 0) {
		if math.Signbit(left) == math.Signbit(right) {
			return _positiveZero
		}
		return _negativeZero
	}
	if right == 0 {
		if math.Signbit(left) == math.Signbit(right) {
			return _positiveInf
		}
		return _negativeInf
	}
	return floatToValue(left / right)
}

// negValue is the generic path of the _neg instruction.
func negValue(operand Value) Value {
	num := toNumeric(operand)
	if n, ok := asBigInt(num); ok {
		return valBig((*valueBigInt)(new(big.Int).Neg((*big.Int)(n))))
	}
	if n, ok := asInt(num); ok {
		if n == 0 {
			return _negativeZero
		}
		return valIntRaw(-n)
	}
	f := operand.ToFloat()
	if !math.IsNaN(f) {
		f = -f
	}
	return valFloatRaw(f)
}

type _nAdd struct {
	idx uint32
}

func (t _nAdd) exec(vm *vm) {
	vm.numericBinary(t.idx, '+')
}

type _nSub struct {
	idx uint32
}

func (t _nSub) exec(vm *vm) {
	vm.numericBinary(t.idx, '-')
}

type _nMul struct {
	idx uint32
}

func (t _nMul) exec(vm *vm) {
	vm.numericBinary(t.idx, '*')
}

type _nDiv struct {
	idx uint32
}

func (t _nDiv) exec(vm *vm) {
	vm.numericBinary(t.idx, '/')
}

// _nMod and _nPow are emitted only by tryEmitNumericCompoundAssign
// (%= and **=); numeric trees do not use them.
type _nMod struct {
	idx uint32
}

func (t _nMod) exec(vm *vm) {
	vm.numericBinary(t.idx, '%')
}

type _nPow struct {
	idx uint32
}

func (t _nPow) exec(vm *vm) {
	vm.numericBinary(t.idx, '^')
}

type _nNeg struct {
	idx uint32
}

func (t _nNeg) exec(vm *vm) {
	vm.setFusedTmp(t.idx, numericNegVal(vm.fusedTmp[t.idx]))
}

// numericNegVal negates a slot-form operand.
func numericNegVal(v Value) Value {
	if f, ok := asFloat(v); ok {
		return valFloatRaw(-f)
	}
	return numericTmp(negValue(tmpValue(v)))
}

type _nPlus struct {
	idx uint32
}

func (t _nPlus) exec(vm *vm) {
	v := vm.fusedTmp[t.idx]
	if _, ok := asFloat(v); ok {
		vm.pc++
		return
	}
	vm.setFusedTmp(t.idx, numericPlusVal(v))
}

// numericPlusVal applies unary plus to a slot-form operand.
func numericPlusVal(v Value) Value {
	if _, ok := asFloat(v); ok {
		return v
	}
	return numericTmp(v.ToNumber())
}

// numericLess mirrors _op_lt: operands are converted with
// toPrimitiveNumber (left first) before cmp is consulted. It reports
// whether left < right; valid is false when cmp returns undefined
// (a NaN or unparseable BigInt comparison), which makes every
// relational operator false.
func numericLess(left, right Value) (less, valid bool) {
	v := cmp(toPrimitiveNumber(left), toPrimitiveNumber(right))
	if isUndefinedValue(v) {
		return false, false
	}
	return identical(v, valueTrue), true
}

type _nCmp struct {
	idx uint32
	op  nCmpOp
}

func (t _nCmp) exec(vm *vm) {
	if numericCmpVals(vm.fusedTmp[t.idx], vm.fusedTmp[t.idx+1], t.op) {
		vm.push(valueTrue)
	} else {
		vm.push(valueFalse)
	}
	vm.pc++
}

// numericCmpVals evaluates a relational operator on slot-form operands.
func numericCmpVals(left, right Value, op nCmpOp) bool {
	var result bool
	lf, lok := asFloat(left)
	rf, rok := asFloat(right)
	if lok && rok {
		switch op {
		case nCmpLT:
			result = lf < rf
		case nCmpLE:
			result = lf <= rf
		case nCmpGT:
			result = lf > rf
		case nCmpGE:
			result = lf >= rf
		}
	} else {
		a, b := tmpValue(left), tmpValue(right)
		switch op {
		case nCmpLT:
			result, _ = numericLess(a, b)
		case nCmpLE:
			if greater, valid := numericLess(b, a); valid {
				result = !greater
			}
		case nCmpGT:
			result, _ = numericLess(b, a)
		case nCmpGE:
			if less, valid := numericLess(a, b); valid {
				result = !less
			}
		}
	}
	return result
}

type _nBox struct {
	idx uint32
}

func (t _nBox) exec(vm *vm) {
	vm.push(tmpValue(vm.fusedTmp[t.idx]))
	vm.pc++
}

// --- Numeric local slots (Issue #21 PR-2) ---
//
// loadNumVar and storeNumVar are access-point placeholders: the
// compiler emits them for numeric reads and writes of var bindings,
// and finaliseVarAlloc rewrites each one to the stack, stack1, stash
// or slot form below, so they never execute as-is.

type loadNumVar struct {
	tmp uint32
}

func (l loadNumVar) exec(vm *vm) {
	panic("loadNumVar was not rewritten by finaliseVarAlloc")
}

type storeNumVar struct {
	tmp uint32
	pop bool
}

func (s storeNumVar) exec(vm *vm) {
	panic("storeNumVar was not rewritten by finaliseVarAlloc")
}

// Slot forms: the binding lives in the fusedTmp frame at an absolute
// index (numTmpDepth + slot number), tagged, with epoch checking.

type loadSlotBoxed struct {
	abs uint32
}

func (l loadSlotBoxed) exec(vm *vm) {
	vm.push(tmpValue(vm.numSlot(l.abs)))
	vm.pc++
}

type storeSlot struct {
	abs uint32
}

func (s storeSlot) exec(vm *vm) {
	vm.setNumSlot(s.abs, numericTmp(vm.stack[vm.sp-1]))
}

type storeSlotP struct {
	abs uint32
}

func (s storeSlotP) exec(vm *vm) {
	vm.setNumSlot(s.abs, numericTmp(vm.stack[vm.sp-1]))
	vm.sp--
}

type loadNumSlot struct {
	tmp uint32
	abs uint32
}

func (l loadNumSlot) exec(vm *vm) {
	vm.setFusedTmp(l.tmp, vm.numSlot(l.abs))
}

type storeNumSlot struct {
	abs uint32
	tmp uint32
	pop bool
}

func (s storeNumSlot) exec(vm *vm) {
	v := vm.fusedTmp[s.tmp]
	vm.setNumSlot(s.abs, v)
	if !s.pop {
		vm.push(tmpValue(v))
	}
}

// copyNumSlot is the fused form of a loadNumSlot/storeNumSlot pair for a
// plain variable-to-variable copy (Issue #5 candidate 4, produced by
// fuseNumericOps). It copies the source slot straight into the
// destination slot, preserving the pair's semantics exactly: the read
// goes through numSlot (epoch check, unwritten slots read as undefined),
// the write through setNumSlot (epoch marking), and a non-pop store
// still pushes the copied value as the assignment expression's result.
type copyNumSlot struct {
	src  uint32 // source slot absolute index
	dst  uint32 // destination slot absolute index
	push bool   // push the copied value (storeNumSlot with pop == false)
	skip int    // following instructions replaced by this one
}

func (c copyNumSlot) exec(vm *vm) {
	v := vm.numSlot(c.src)
	vm.setNumSlot(c.dst, v)
	if c.push {
		vm.push(tmpValue(v))
	}
	vm.pc += c.skip
}

// Stack forms: box and unbox at the boundary, no allocation beyond
// what the generic store would do.

type loadNumStack struct {
	tmp uint32
	idx int
}

func (l loadNumStack) exec(vm *vm) {
	vm.setFusedTmp(l.tmp, numericTmp(nilSafe(vm.stack[vm.sb+vm.args+l.idx])))
}

type loadNumStack1 struct {
	tmp uint32
	idx int
}

func (l loadNumStack1) exec(vm *vm) {
	vm.setFusedTmp(l.tmp, numericTmp(nilSafe(vm.stack[vm.sb+l.idx])))
}

type storeNumStack struct {
	tmp uint32
	idx int
	pop bool
}

func (s storeNumStack) exec(vm *vm) {
	v := tmpValue(vm.fusedTmp[s.tmp])
	vm.stack[vm.sb+vm.args+s.idx] = v
	vm.pc++
	if !s.pop {
		vm.push(v)
	}
}

type storeNumStack1 struct {
	tmp uint32
	idx int
	pop bool
}

func (s storeNumStack1) exec(vm *vm) {
	v := tmpValue(vm.fusedTmp[s.tmp])
	vm.stack[vm.sb+s.idx] = v
	vm.pc++
	if !s.pop {
		vm.push(v)
	}
}

// Lexical stack forms (Issue #217): the same addressing as the forms
// above, plus the TDZ check of loadStackLex/storeStackLex.

type loadNumStackLex struct {
	tmp uint32
	idx int
}

func (l loadNumStackLex) exec(vm *vm) {
	v := vm.stack[vm.sb+vm.args+l.idx]
	if isEmptyValue(v) {
		vm.throw(errAccessBeforeInit)
		return
	}
	vm.setFusedTmp(l.tmp, numericTmp(v))
}

type loadNumStack1Lex struct {
	tmp uint32
	idx int
}

func (l loadNumStack1Lex) exec(vm *vm) {
	v := vm.stack[vm.sb+l.idx]
	if isEmptyValue(v) {
		vm.throw(errAccessBeforeInit)
		return
	}
	vm.setFusedTmp(l.tmp, numericTmp(v))
}

type storeNumStackLex struct {
	tmp uint32
	idx int
	pop bool
}

func (s storeNumStackLex) exec(vm *vm) {
	p := &vm.stack[vm.sb+vm.args+s.idx]
	if isEmptyValue(*p) {
		panic(errAccessBeforeInit)
	}
	v := tmpValue(vm.fusedTmp[s.tmp])
	*p = v
	vm.pc++
	if !s.pop {
		vm.push(v)
	}
}

type storeNumStack1Lex struct {
	tmp uint32
	idx int
	pop bool
}

func (s storeNumStack1Lex) exec(vm *vm) {
	p := &vm.stack[vm.sb+s.idx]
	if isEmptyValue(*p) {
		panic(errAccessBeforeInit)
	}
	v := tmpValue(vm.fusedTmp[s.tmp])
	*p = v
	vm.pc++
	if !s.pop {
		vm.push(v)
	}
}

// Stash forms: idx packs the stash level in the top byte, as in
// loadStash/storeStash.

type loadNumStash struct {
	tmp uint32
	idx uint32
}

func (l loadNumStash) exec(vm *vm) {
	level := int(l.idx >> 24)
	idx := uint32(l.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	vm.setFusedTmp(l.tmp, numericTmp(nilSafe(stash.getByIdx(idx))))
}

type storeNumStash struct {
	tmp uint32
	idx uint32
	pop bool
}

func (s storeNumStash) exec(vm *vm) {
	level := int(s.idx >> 24)
	idx := uint32(s.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	v := tmpValue(vm.fusedTmp[s.tmp])
	stash.initByIdx(idx, v)
	vm.pc++
	if !s.pop {
		vm.push(v)
	}
}

// loadNumStashLex and storeNumStashLex are the stash forms for lexical
// bindings (Issue #217), with the TDZ check of loadStashLex/storeStashLex.

type loadNumStashLex struct {
	tmp uint32
	idx uint32
}

func (l loadNumStashLex) exec(vm *vm) {
	level := int(l.idx >> 24)
	idx := uint32(l.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	v := stash.getByIdx(idx)
	if isEmptyValue(v) {
		vm.throw(errAccessBeforeInit)
		return
	}
	vm.setFusedTmp(l.tmp, numericTmp(v))
}

type storeNumStashLex struct {
	tmp uint32
	idx uint32
	pop bool
}

func (s storeNumStashLex) exec(vm *vm) {
	level := int(s.idx >> 24)
	idx := uint32(s.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	if isEmptyValue(stash.getByIdx(idx)) {
		panic(errAccessBeforeInit)
	}
	v := tmpValue(vm.fusedTmp[s.tmp])
	stash.initByIdx(idx, v)
	vm.pc++
	if !s.pop {
		vm.push(v)
	}
}

// --- Fused 3-address numeric instructions (Issue #52 stage 1) ---
//
// Produced by Program.fuseNumericOps. Each replaces the first
// instruction of a loadNumSlot/_n*/storeNumSlot sequence and skips the
// remaining ones.

const (
	nSrcTmp  byte = 0 // fusedTmp index
	nSrcSlot byte = 1 // numeric slot absolute index
)

func (vm *vm) numericSrc(kind byte, idx uint32) Value {
	if kind == nSrcSlot {
		return vm.numSlot(idx)
	}
	return vm.fusedTmp[idx]
}

type _nOp3 struct {
	op    byte   // '+', '-', '*', '/'; 'n' = neg, 'p' = plus (unary, uses a only)
	dst   uint32 // fusedTmp index receiving the result when store < 0
	aKind byte
	aIdx  uint32
	bKind byte
	bIdx  uint32
	store int32 // -1: write to fusedTmp[dst]; >= 0: setNumSlot(store, result)
	push  bool  // only when store >= 0: also push the result
	skip  int   // following instructions replaced by this one
}

func (t _nOp3) exec(vm *vm) {
	a := vm.numericSrc(t.aKind, t.aIdx)
	var res Value
	switch t.op {
	case 'n':
		res = numericNegVal(a)
	case 'p':
		res = numericPlusVal(a)
	default:
		res = vm.numericBinaryVals(a, vm.numericSrc(t.bKind, t.bIdx), t.op)
	}
	if t.store >= 0 {
		vm.setNumSlot(uint32(t.store), res)
		if t.push {
			vm.push(tmpValue(res))
		}
	} else {
		vm.setFusedTmp(t.dst, res)
	}
	vm.pc += t.skip
}

type _nCmp3 struct {
	op    nCmpOp
	aKind byte
	aIdx  uint32
	bKind byte
	bIdx  uint32
	skip  int
}

func (t _nCmp3) exec(vm *vm) {
	a := vm.numericSrc(t.aKind, t.aIdx)
	b := vm.numericSrc(t.bKind, t.bIdx)
	if numericCmpVals(a, b, t.op) {
		vm.push(valueTrue)
	} else {
		vm.push(valueFalse)
	}
	vm.pc++
	vm.pc += t.skip
}

// --- Numeric capture fusion (Issue #5 candidate 2) ---
//
// Produced by Program.fuseNumericOps: an element/property load directly
// followed by _toNum is replaced by one of these instructions, which
// stores numericTmp(result) into the fusedTmp slot instead of pushing
// the value and letting _toNum pop it back. The load itself is identical
// to the unfused instruction (same fast path, same generic path, same
// evaluation order and exceptions); _toNum performs no ToNumber
// conversion either (non-numeric values are converted later by the
// generic operand paths), so semantics are unchanged.

type getElemLocalNum struct {
	recv, idx               localSlotRef
	recvBinding, idxBinding *binding
	tmp                     uint32
	skip                    int
}

func (g *getElemLocalNum) exec(vm *vm) {
	v, ok := loadLocalSlot(vm, g.recv)
	if !ok {
		return
	}
	key, ok := loadLocalSlot(vm, g.idx)
	if !ok {
		return
	}
	if arr, i, ok := plainArrayElem(v, key); ok {
		vm.setFusedTmp(g.tmp, numericTmp(arr.values[i]))
		vm.pc += g.skip
		return
	}
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", key))
		return
	}
	propName := toPropertyKey(key)
	vm.setFusedTmp(g.tmp, numericTmp(nilSafe(obj.get(propName, v))))
	vm.pc += g.skip
}

type getElemNum struct {
	tmp  uint32
	skip int
}

func (g getElemNum) exec(vm *vm) {
	v := vm.stack[vm.sp-2]
	key := vm.stack[vm.sp-1]
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", key))
		return
	}
	propName := toPropertyKey(key)
	res := nilSafe(obj.get(propName, v))
	vm.sp -= 2
	vm.setFusedTmp(g.tmp, numericTmp(res))
	vm.pc += g.skip
}

// captureNum wraps a single stack load (local/stash/slot) that a
// numeric expression needs: it replaces load+_toNum. The inner load
// runs unchanged (including TDZ throws, which leave sp untouched and
// pc/exception state set by the load itself); on success the pushed
// value is captured into the fusedTmp slot and the _toNum is skipped.
type captureNum struct {
	inner instruction
	tmp   uint32
}

func (c captureNum) exec(vm *vm) {
	sp := vm.sp
	c.inner.exec(vm)
	if vm.sp != sp+1 {
		return
	}
	v := vm.stack[vm.sp-1]
	vm.sp--
	// The inner load already advanced pc onto the absorbed _toNum;
	// setFusedTmp advances it past it.
	vm.setFusedTmp(c.tmp, numericTmp(v))
}

// callNum is a plain `call` whose result a numeric expression needs:
// it replaces call+_toNum. It arms vm.numCapture before delegating to
// the callee's vmCall, which either switches frames (the capture is
// saved into the caller's context by saveCtx and performed by _ret) or
// completes synchronously — native, async, generator and bound
// callees — leaving the result on the stack top with pc advanced past
// this instruction, in which case the capture happens here. Both paths
// verify that the next instruction really is the absorbed _toNum.
type callNum struct {
	numargs call
	tmp     uint32
}

func (c callNum) exec(vm *vm) {
	n := int(c.numargs)
	v := vm.stack[vm.sp-n-1]
	depth := len(vm.callStack)
	if o, ok := asObject(v); ok {
		// Issue #78: the direct path always switches frames, so pushCtx
		// saves numCapture and _ret performs the capture, exactly as
		// with vmCall.
		vm.numCapture = int32(c.tmp) + 1
		if vm.callDirect(o, n) {
			return
		}
		vm.numCapture = 0
	}
	obj := vm.toCallee(v) // panics on a non-callable, exactly like call
	vm.numCapture = int32(c.tmp) + 1
	obj.self.vmCall(vm, n)
	if len(vm.callStack) != depth {
		// Frame switched: _ret performs the capture on return.
		return
	}
	if vm.numCapture != 0 {
		tmp := uint32(vm.numCapture - 1)
		vm.numCapture = 0
		if vm.pc >= 0 && vm.pc < len(vm.prg.code) {
			if tn, ok := vm.prg.code[vm.pc].(_toNum); ok && tn.idx == tmp {
				res := vm.stack[vm.sp-1]
				vm.sp--
				vm.setFusedTmp(tmp, numericTmp(res)) // advances pc past the _toNum
			}
		}
	}
}

type getPropNum struct {
	propIC
	tmp  uint32
	skip int
}

func (g *getPropNum) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	if res, ok := g.loadFast(v); ok {
		vm.sp--
		vm.setFusedTmp(g.tmp, numericTmp(res))
		vm.pc += g.skip
		return
	}
	if res, ok := g.loadStrPrim(v, vm.r); ok {
		vm.sp--
		vm.setFusedTmp(g.tmp, numericTmp(res))
		vm.pc += g.skip
		return
	}
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", g.name))
		return
	}
	res := nilSafe(obj.self.getStr(g.name, v))
	g.record(v)
	g.recordStrPrim(v, vm.r)
	vm.sp--
	vm.setFusedTmp(g.tmp, numericTmp(res))
	vm.pc += g.skip
}
