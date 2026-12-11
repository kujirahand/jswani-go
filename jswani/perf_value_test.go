package jswani

import "testing"

var perfSinkValue Value

func TestIntToValueCachedNoAlloc(t *testing.T) {
	for _, n := range []int64{0, 42, 1023, -256} {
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

func TestIntToValueOutsideCache(t *testing.T) {
	for _, n := range []int64{1024, -257} {
		perfSinkValue = intToValue(n)
		if v, ok := perfSinkValue.(valueInt); !ok || int64(v) != n {
			t.Errorf("intToValue(%d) = %v", n, perfSinkValue)
		}
	}
}
