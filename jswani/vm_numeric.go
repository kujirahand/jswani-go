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
	switch v := v.(type) {
	case valueInt:
		return fusedTmpVal{f: float64(v), isFloat: true}
	case valueFloat:
		return fusedTmpVal{f: float64(v), isFloat: true}
	default:
		return fusedTmpVal{v: v}
	}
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
	left, right := vm.fusedTmp[idx], vm.fusedTmp[idx+1]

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
		vm.setFusedTmp(idx, fusedTmpVal{f: f, isFloat: true})
		return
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
	vm.setFusedTmp(idx, numericTmp(v))
}

// divValues is the generic path of the _div instruction, returning the
// result instead of writing it to the stack.
func (vm *vm) divValues(leftValue, rightValue Value) Value {
	if !isIntOrFloat(leftValue) || !isIntOrFloat(rightValue) {
		leftValue = toNumeric(leftValue)
		rightValue = toNumeric(rightValue)
	}

	if left, ok := leftValue.(*valueBigInt); ok {
		if right, ok := rightValue.(*valueBigInt); ok {
			if (*big.Int)(right).Cmp(big0) == 0 {
				panic(vm.r.newError(vm.r.getRangeError(), "Division by zero"))
			}
			if (*big.Int)(left).CmpAbs((*big.Int)(right)) < 0 {
				return (*valueBigInt)(big0)
			}
			i, _ := new(big.Int).QuoRem((*big.Int)(left), (*big.Int)(right), &big.Int{})
			return (*valueBigInt)(i)
		}
		panic(errMixBigIntType)
	} else if _, ok := rightValue.(*valueBigInt); ok {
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
	switch n := toNumeric(operand).(type) {
	case *valueBigInt:
		return (*valueBigInt)(new(big.Int).Neg((*big.Int)(n)))
	case valueInt:
		if n == 0 {
			return _negativeZero
		}
		return -n
	default:
		f := operand.ToFloat()
		if !math.IsNaN(f) {
			f = -f
		}
		return valueFloat(f)
	}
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
	v := vm.fusedTmp[t.idx]
	if v.isFloat {
		vm.setFusedTmp(t.idx, fusedTmpVal{f: -v.f, isFloat: true})
		return
	}
	vm.setFusedTmp(t.idx, numericTmp(negValue(v.value())))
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
	vm.setFusedTmp(t.idx, numericTmp(v.value().ToNumber()))
}

// numericLess mirrors _op_lt: operands are converted with
// toPrimitiveNumber (left first) before cmp is consulted. It reports
// whether left < right; valid is false when cmp returns undefined
// (a NaN or unparseable BigInt comparison), which makes every
// relational operator false.
func numericLess(left, right Value) (less, valid bool) {
	v := cmp(toPrimitiveNumber(left), toPrimitiveNumber(right))
	if v == _undefined {
		return false, false
	}
	return v == valueTrue, true
}

type _nCmp struct {
	idx uint32
	op  nCmpOp
}

func (t _nCmp) exec(vm *vm) {
	left, right := vm.fusedTmp[t.idx], vm.fusedTmp[t.idx+1]

	var result bool
	if left.isFloat && right.isFloat {
		switch t.op {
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
		switch t.op {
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

	if result {
		vm.push(valueTrue)
	} else {
		vm.push(valueFalse)
	}
	vm.pc++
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
