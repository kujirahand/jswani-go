package jswani

import (
	"math"
	"math/big"
)

// Numeric expression mode instructions (Issue #21, PR-0).
//
// These instructions operate on vm.fusedTmp slots, which hold values in
// tagged form (fusedTmpVal): either an unboxed float64 or an ordinary
// Value. They are not emitted by the compiler yet; PR-1 wires them up.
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

// numericTmp tags a Value for storage in a fusedTmp slot: valueInt and
// valueFloat become unboxed floats, everything else is kept as a Value.
// No conversion (ToNumber/valueOf) is performed.
func numericTmp(v Value) fusedTmpVal {
	if i, ok := asInt(v); ok {
		return fusedTmpVal{f: float64(i), isFloat: true}
	}
	if f, ok := asFloat(v); ok {
		return fusedTmpVal{f: f, isFloat: true}
	}
	return fusedTmpVal{v: v}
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
	vm.setFusedTmp(t.idx, fusedTmpVal{f: t.f, isFloat: true})
}

func (vm *vm) numericBinary(idx uint32, op byte) {
	res := vm.numericBinaryVals(vm.fusedTmp[idx], vm.fusedTmp[idx+1], op)
	vm.setFusedTmp(idx, res)
}

// numericBinaryVals computes a binary arithmetic operation on tagged
// operands. It is shared by numericBinary and the fused _nOp3.
func (vm *vm) numericBinaryVals(left, right fusedTmpVal, op byte) fusedTmpVal {
	if left.isFloat && right.isFloat {
		var f float64
		switch op {
		case '+':
			f = left.f + right.f
		case '-':
			f = left.f - right.f
		case '*':
			f = left.f * right.f
		case '/':
			f = left.f / right.f
		}
		return fusedTmpVal{f: f, isFloat: true}
	}

	var v Value
	switch op {
	case '+':
		v = addValues(left.value(), right.value())
	case '-':
		v = subValues(left.value(), right.value())
	case '*':
		v = mulValues(left.value(), right.value())
	case '/':
		v = vm.divValues(left.value(), right.value())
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

type _nNeg struct {
	idx uint32
}

func (t _nNeg) exec(vm *vm) {
	vm.setFusedTmp(t.idx, numericNegVal(vm.fusedTmp[t.idx]))
}

// numericNegVal negates a tagged operand.
func numericNegVal(v fusedTmpVal) fusedTmpVal {
	if v.isFloat {
		return fusedTmpVal{f: -v.f, isFloat: true}
	}
	return numericTmp(negValue(v.value()))
}

type _nPlus struct {
	idx uint32
}

func (t _nPlus) exec(vm *vm) {
	v := vm.fusedTmp[t.idx]
	if v.isFloat {
		vm.pc++
		return
	}
	vm.setFusedTmp(t.idx, numericPlusVal(v))
}

// numericPlusVal applies unary plus to a tagged operand.
func numericPlusVal(v fusedTmpVal) fusedTmpVal {
	if v.isFloat {
		return v
	}
	return numericTmp(v.value().ToNumber())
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

// numericCmpVals evaluates a relational operator on tagged operands.
func numericCmpVals(left, right fusedTmpVal, op nCmpOp) bool {
	var result bool
	if left.isFloat && right.isFloat {
		switch op {
		case nCmpLT:
			result = left.f < right.f
		case nCmpLE:
			result = left.f <= right.f
		case nCmpGT:
			result = left.f > right.f
		case nCmpGE:
			result = left.f >= right.f
		}
	} else {
		a, b := left.value(), right.value()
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
	vm.push(vm.fusedTmp[t.idx].value())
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
	vm.push(vm.numSlot(l.abs).value())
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
		vm.push(v.value())
	}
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
	v := vm.fusedTmp[s.tmp].value()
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
	v := vm.fusedTmp[s.tmp].value()
	vm.stack[vm.sb+s.idx] = v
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
	v := vm.fusedTmp[s.tmp].value()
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

func (vm *vm) numericSrc(kind byte, idx uint32) fusedTmpVal {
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
	var res fusedTmpVal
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
			vm.push(res.value())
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
