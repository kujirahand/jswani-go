package jswani

import (
	"math"
	"testing"
)

var perfSinkValue Value

func TestIntToValueCachedNoAlloc(t *testing.T) {
	for _, n := range []int64{0, 42, 1023, -256, -1, 255, 256} {
		n := n
		allocs := testing.AllocsPerRun(100, func() {
			perfSinkValue = intToValue(n)
		})
		if allocs != 0 {
			t.Errorf("intToValue(%d): got %v allocs, want 0", n, allocs)
		}
		if v, ok := perfSinkValue.(valueInt); !ok || int64(v) != n {
			t.Errorf("intToValue(%d) = %v", n, perfSinkValue)
		}
	}
}

func TestFloatToInt(t *testing.T) {
	tests := []struct {
		name   string
		in     float64
		wantOK bool
		want   int64
	}{
		{"+0", 0, true, 0},
		{"-0", math.Copysign(0, -1), false, 0},
		{"1.5", 1.5, false, 0},
		{"-42", -42.0, true, -42},
		{"NaN", math.NaN(), false, 0},
		{"+Inf", math.Inf(1), false, 0},
		{"-Inf", math.Inf(-1), false, 0},
		{"maxInt", float64(maxInt), true, int64(maxInt)},
		{"-maxInt", float64(-maxInt), true, int64(-maxInt)},
		{"above maxInt", math.Nextafter(float64(maxInt), math.Inf(1)), false, 0},
		{"below -maxInt", math.Nextafter(float64(-maxInt), math.Inf(-1)), false, 0},
		{"-1.5", -1.5, false, 0},
		{"maxInt*2", float64(maxInt) * 2, false, 0},
		{"2^53", 9007199254740992, true, 9007199254740992},
	}
	for _, tc := range tests {
		got, ok := floatToInt(tc.in)
		if ok != tc.wantOK || (ok && got != tc.want) {
			t.Errorf("%s: floatToInt(%v) = (%d, %v), want (%d, %v)", tc.name, tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestFloatToValue(t *testing.T) {
	negZero := math.Copysign(0, -1)

	v := floatToValue(negZero)
	if _, isInt := v.(valueInt); isInt {
		t.Errorf("floatToValue(-0) returned valueInt %v", v)
	}
	if !math.Signbit(v.ToFloat()) {
		t.Errorf("floatToValue(-0): sign lost, got %v", v.ToFloat())
	}

	if v, ok := floatToValue(0).(valueInt); !ok || v != 0 {
		t.Errorf("floatToValue(+0) = %v, want valueInt(0)", v)
	}
	if v, ok := floatToValue(-42).(valueInt); !ok || v != -42 {
		t.Errorf("floatToValue(-42) = %v, want valueInt(-42)", v)
	}
	if v := floatToValue(1.5); v.ToFloat() != 1.5 {
		t.Errorf("floatToValue(1.5) = %v", v)
	} else if _, isInt := v.(valueInt); isInt {
		t.Errorf("floatToValue(1.5) returned valueInt")
	}
	if v := floatToValue(math.NaN()); !math.IsNaN(v.ToFloat()) {
		t.Errorf("floatToValue(NaN) = %v", v)
	}
	if v := floatToValue(math.Inf(1)); !math.IsInf(v.ToFloat(), 1) {
		t.Errorf("floatToValue(+Inf) = %v", v)
	}
	if v := floatToValue(math.Inf(-1)); !math.IsInf(v.ToFloat(), -1) {
		t.Errorf("floatToValue(-Inf) = %v", v)
	}
	if v, ok := floatToValue(float64(maxInt)).(valueInt); !ok || int64(v) != int64(maxInt) {
		t.Errorf("floatToValue(maxInt) = %v, want valueInt(maxInt)", v)
	}
	if v := floatToValue(float64(maxInt) * 2); v.ToFloat() != float64(maxInt)*2 {
		t.Errorf("floatToValue(maxInt*2) = %v", v)
	} else if _, isInt := v.(valueInt); isInt {
		t.Errorf("floatToValue(maxInt*2) returned valueInt")
	}
}

func TestIntToValueOutsideCache(t *testing.T) {
	for _, n := range []int64{1024, -257} {
		perfSinkValue = intToValue(n)
		if v, ok := perfSinkValue.(valueInt); !ok || int64(v) != n {
			t.Errorf("intToValue(%d) = %v", n, perfSinkValue)
		}
	}
}
