package jswani

import (
	"math"
	"math/big"
	"reflect"
	"testing"
)

func numericVM() *vm {
	return &vm{}
}

func numericBox(t *testing.T, vm *vm, idx uint32) Value {
	t.Helper()
	(_nBox{idx: idx}).exec(vm)
	return vm.pop()
}

func numericPanic(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	f()
}

func TestNumericNegPreservesNegativeZero(t *testing.T) {
	vm := numericVM()

	(_nConst{idx: 0, f: 0}).exec(vm)
	(_nNeg{idx: 0}).exec(vm)
	negativeZero := numericBox(t, vm, 0).ToFloat()
	if !math.Signbit(negativeZero) || !math.IsInf(1/negativeZero, -1) {
		t.Fatalf("got %v, want -0", negativeZero)
	}

	(_nConst{idx: 0, f: math.Copysign(0, -1)}).exec(vm)
	(_nNeg{idx: 0}).exec(vm)
	positiveZero := numericBox(t, vm, 0).ToFloat()
	if math.Signbit(positiveZero) || !math.IsInf(1/positiveZero, 1) {
		t.Fatalf("got %v, want +0", positiveZero)
	}
}

func TestNumericFloatArithmetic(t *testing.T) {
	vm := numericVM()

	tests := []struct {
		name string
		op   instruction
		a, b float64
		want float64
	}{
		{"nan", _nAdd{idx: 0}, math.NaN(), 1, math.NaN()},
		{"positive infinity", _nMul{idx: 0}, math.Inf(1), 2, math.Inf(1)},
		{"negative infinity", _nDiv{idx: 0}, math.Inf(-1), 2, math.Inf(-1)},
		{"2^53", _nAdd{idx: 0}, math.Exp2(53), 1, math.Exp2(53)},
		{"2^53-1", _nAdd{idx: 0}, math.Exp2(53) - 1, 1, math.Exp2(53)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			(_nConst{idx: 0, f: tc.a}).exec(vm)
			(_nConst{idx: 1, f: tc.b}).exec(vm)
			tc.op.exec(vm)
			got := numericBox(t, vm, 0).ToFloat()

			if math.IsNaN(tc.want) {
				if !math.IsNaN(got) {
					t.Fatalf("got %v, want NaN", got)
				}
			} else if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNumericBoxCanonicalizesIntegralFloats(t *testing.T) {
	vm := numericVM()

	(_nConst{idx: 0, f: 42}).exec(vm)
	if numericBox(t, vm, 0).kind() != kindInt {
		t.Fatalf("integral float was not boxed as valueInt")
	}

	(_nConst{idx: 0, f: 42.5}).exec(vm)
	if numericBox(t, vm, 0).kind() != kindFloat {
		t.Fatalf("fractional float was not boxed as valueFloat")
	}
}

func TestNumericAddUsesGenericSemantics(t *testing.T) {
	vm := numericVM()

	vm.setFusedTmp(0, numericTmp(valStr(newStringValue("a"))))
	vm.setFusedTmp(1, numericTmp(valIntRaw(1)))
	(_nAdd{idx: 0}).exec(vm)
	if got := numericBox(t, vm, 0).String(); got != "a1" {
		t.Fatalf("got %q, want %q", got, "a1")
	}

	leftBig := (*valueBigInt)(big.NewInt(7))
	rightBig := (*valueBigInt)(big.NewInt(8))
	vm.setFusedTmp(0, numericTmp(valBig(leftBig)))
	vm.setFusedTmp(1, numericTmp(valBig(rightBig)))
	(_nAdd{idx: 0}).exec(vm)
	gotBig, ok := asBigInt(numericBox(t, vm, 0))
	if !ok || (*big.Int)(gotBig).Cmp(big.NewInt(15)) != 0 {
		t.Fatalf("got %v, want 15n", gotBig)
	}

	numericPanic(t, func() {
		addValues(valBig(leftBig), valIntRaw(1))
	})
	numericPanic(t, func() {
		vm.setFusedTmp(0, numericTmp(valBig(leftBig)))
		vm.setFusedTmp(1, numericTmp(valIntRaw(1)))
		(_nAdd{idx: 0}).exec(vm)
	})
}

func TestNumericAddPreservesObjectConversionOrder(t *testing.T) {
	r := New()
	var order []string

	if err := r.Set("leftMark", func(FunctionCall) Value {
		order = append(order, "left")
		return _undefined
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("rightMark", func(FunctionCall) Value {
		order = append(order, "right")
		return _undefined
	}); err != nil {
		t.Fatal(err)
	}

	left, err := r.RunString(`({valueOf: function() { leftMark(); return 2; }})`)
	if err != nil {
		t.Fatal(err)
	}
	right, err := r.RunString(`({valueOf: function() { rightMark(); return 3; }})`)
	if err != nil {
		t.Fatal(err)
	}

	if got := addValues(left, right).ToFloat(); got != 5 {
		t.Fatalf("generic add got %v, want 5", got)
	}
	genericOrder := append([]string(nil), order...)

	order = nil
	vm := numericVM()
	vm.setFusedTmp(0, numericTmp(left))
	vm.setFusedTmp(1, numericTmp(right))
	(_nAdd{idx: 0}).exec(vm)
	if got := numericBox(t, vm, 0).ToFloat(); got != 5 {
		t.Fatalf("numeric add got %v, want 5", got)
	}
	if !reflect.DeepEqual(order, genericOrder) {
		t.Fatalf("conversion order got %v, want %v", order, genericOrder)
	}
}

func TestNumericComparisons(t *testing.T) {
	vm := numericVM()

	for _, op := range []nCmpOp{nCmpLT, nCmpLE, nCmpGT, nCmpGE} {
		(_nConst{idx: 0, f: math.NaN()}).exec(vm)
		(_nConst{idx: 1, f: 1}).exec(vm)
		(_nCmp{idx: 0, op: op}).exec(vm)
		if got := vm.pop(); !identical(got, valueFalse) {
			t.Fatalf("NaN comparison op %d got %v, want false", op, got)
		}
	}

	vm.setFusedTmp(0, numericTmp(valStr(newStringValue("b"))))
	vm.setFusedTmp(1, numericTmp(valStr(newStringValue("a"))))
	(_nCmp{idx: 0, op: nCmpGT}).exec(vm)
	if got := vm.pop(); !identical(got, valueTrue) {
		t.Fatalf("string comparison got %v, want true", got)
	}
}

func TestNumericToNumTagsValues(t *testing.T) {
	vm := numericVM()

	// Since stage 7 of issue #37 a fusedTmp slot is a plain Value: numeric
	// values are stored in raw float form, everything else as itself.
	tmpFloat := func(idx int) (float64, bool) {
		return asFloat(vm.fusedTmp[idx])
	}

	vm.push(valFloatRaw(1.5))
	(_toNum{idx: 0}).exec(vm)
	if f, ok := tmpFloat(0); !ok || f != 1.5 {
		t.Fatalf("_toNum(valueFloat) got %+v, want float 1.5", vm.fusedTmp[0])
	}

	vm.push(valIntRaw(3))
	(_toNum{idx: 0}).exec(vm)
	if f, ok := tmpFloat(0); !ok || f != 3 {
		t.Fatalf("_toNum(valueInt) got %+v, want float 3", vm.fusedTmp[0])
	}

	s := newStringValue("x")
	vm.push(valStr(s))
	(_toNum{idx: 0}).exec(vm)
	if _, ok := tmpFloat(0); ok || !identical(vm.fusedTmp[0], valStr(s)) {
		t.Fatalf("_toNum(string) got %+v, want untagged string", vm.fusedTmp[0])
	}
}

func TestNumericFloatComparisons(t *testing.T) {
	vm := numericVM()
	cases := []struct {
		op   nCmpOp
		a, b float64
		want Value
	}{
		{nCmpLT, 1, 2, valueTrue},
		{nCmpLT, 2, 1, valueFalse},
		{nCmpLE, 2, 2, valueTrue},
		{nCmpGT, 3, 2, valueTrue},
		{nCmpGT, 2, 3, valueFalse},
		{nCmpGE, 2, 2, valueTrue},
		{nCmpGE, 1, 2, valueFalse},
	}
	for _, tc := range cases {
		(_nConst{idx: 0, f: tc.a}).exec(vm)
		(_nConst{idx: 1, f: tc.b}).exec(vm)
		(_nCmp{idx: 0, op: tc.op}).exec(vm)
		if got := vm.pop(); !identical(got, tc.want) {
			t.Fatalf("cmp op %d (%v, %v) got %v, want %v", tc.op, tc.a, tc.b, got, tc.want)
		}
	}
}
