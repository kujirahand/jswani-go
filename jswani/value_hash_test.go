package jswani

import (
	"hash/maphash"
	"math"
	"testing"
)

// Issue #85: Map/Set key hashes must not depend on whether a number is
// stored as int kind or float kind, because orderedMap only compares
// keys whose hashes are equal.
func TestNumberHashRepresentationIndependent(t *testing.T) {
	h := &maphash.Hash{}
	pairs := []struct {
		name string
		a, b Value
	}{
		{"2^53 int vs float", intToValue(9007199254740992), valFloatRaw(9007199254740992)},
		{"-2^53 int vs float", intToValue(-9007199254740992), valFloatRaw(-9007199254740992)},
		{"small int vs float", intToValue(3), valFloatRaw(3)},
		{"zero int vs -0 float", intToValue(0), valFloatRaw(math.Copysign(0, -1))},
		{"NaN payloads", valFloatRaw(math.Float64frombits(0x7ff8000000000001)), valFloatRaw(math.Float64frombits(0xfff8000000000000))},
		{"NaN payload vs canonical NaN", valFloatRaw(math.Float64frombits(0x7ff8000000000001)), _NaN},
	}
	for _, tc := range pairs {
		if ha, hb := tc.a.hash(h), tc.b.hash(h); ha != hb {
			t.Errorf("%s: hash(%v) = %d, hash(%v) = %d, want equal", tc.name, tc.a, ha, tc.b, hb)
		}
	}
	distinct := []struct {
		name string
		a, b Value
	}{
		{"2^53 vs 2^53+2", intToValue(9007199254740992), valFloatRaw(9007199254740994)},
		{"int vs different float", intToValue(3), valFloatRaw(3.5)},
	}
	for _, tc := range distinct {
		if ha, hb := tc.a.hash(h), tc.b.hash(h); ha == hb {
			t.Errorf("%s: hashes both = %d, want different (this pins that the canonical encoding stays injective for distinct numeric values)", tc.name, ha)
		}
	}
}

// Issue #85: valueInt.SameAs must be symmetric with valueFloat.SameAs for
// numerically equal int/float pairs, while keeping SameValue semantics
// for zero (int 0 is +0, so float -0 differs).
func TestValueIntSameAsFloatSymmetry(t *testing.T) {
	cases := []struct {
		name string
		a, b Value
		want bool
	}{
		{"2^53", intToValue(9007199254740992), valFloatRaw(9007199254740992), true},
		{"2^53 distinct", intToValue(9007199254740992), valFloatRaw(9007199254740994), false},
		{"+0 vs +0", intToValue(0), valFloatRaw(0), true},
		{"+0 vs -0", intToValue(0), valFloatRaw(math.Copysign(0, -1)), false},
		{"small", intToValue(-42), valFloatRaw(-42), true},
		{"int vs NaN", intToValue(1), _NaN, false},
		{"int vs +Inf", intToValue(1), valFloatRaw(math.Inf(1)), false},
		{"int vs -Inf", intToValue(1), valFloatRaw(math.Inf(-1)), false},
	}
	for _, tc := range cases {
		if got := tc.a.SameAs(tc.b); got != tc.want {
			t.Errorf("%s: int.SameAs(float) = %v, want %v", tc.name, got, tc.want)
		}
		if got := tc.b.SameAs(tc.a); got != tc.want {
			t.Errorf("%s: float.SameAs(int) = %v, want %v", tc.name, got, tc.want)
		}
	}
}
