package jswani

import (
	"math/big"
	"testing"
)

// TestStage5NegValueSafetyNet pins the semantics of negValue (the generic
// path of numeric negation in vm_numeric.go, rewritten in stage 5a of
// issue #37 from a type switch to asBigInt/asInt accessors). Its int branch
// is not reached by the JS-level tests or Test262 (a mutation that dropped
// the negation survived both), so it is covered directly here.
func TestStage5NegValueSafetyNet(t *testing.T) {
	if got := negValue(valIntRaw(5)); !identical(got, valIntRaw(-5)) {
		t.Errorf("negValue(5) = %v, want -5", got)
	}
	if got := negValue(valIntRaw(-3)); !identical(got, valIntRaw(3)) {
		t.Errorf("negValue(-3) = %v, want 3", got)
	}
	if got := negValue(valIntRaw(0)); !isNegZeroValue(got) {
		t.Errorf("negValue(0) = %v, want -0", got)
	}
	if got := negValue(valFloatRaw(1.5)); !identical(got, valFloatRaw(-1.5)) {
		t.Errorf("negValue(1.5) = %v, want -1.5", got)
	}
	bi := (*valueBigInt)(big.NewInt(7))
	gotBig, ok := asBigInt(negValue(valBig(bi)))
	if !ok || (*big.Int)(gotBig).Cmp(big.NewInt(-7)) != 0 {
		t.Errorf("negValue(7n) = %v, want -7n", negValue(valBig(bi)))
	}
}
