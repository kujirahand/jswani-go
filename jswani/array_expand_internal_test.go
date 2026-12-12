package jswani

import (
	"testing"
)

// expand must leave len(values) exactly at targetLen (no overshoot from
// the multi-element append) and keep the slots beyond the old length nil.
func TestExpandInternalExactLength(t *testing.T) {
	r := New()
	v, err := r.RunString(`var a = [1, 2, 3]; a`)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := v.ToObject(r).self.(*arrayObject)
	if !ok {
		t.Fatalf("expected *arrayObject, got %T", v.ToObject(r).self)
	}
	if !a.expand(9) {
		t.Fatal("expand(9) returned false on a dense array")
	}
	if len(a.values) != 10 {
		t.Fatalf("len(values) = %d, want 10", len(a.values))
	}
	for i := 3; i < 10; i++ {
		if !a.values[i].IsZero() {
			t.Fatalf("values[%d] = %v, want nil hole", i, a.values[i])
		}
	}
	// Sequential single-element growth must also stay exact.
	for idx := uint32(10); idx < 5000; idx++ {
		if !a.expand(idx) {
			t.Fatalf("expand(%d) returned false", idx)
		}
		if len(a.values) != int(idx)+1 {
			t.Fatalf("after expand(%d): len(values) = %d", idx, len(a.values))
		}
		a.values[idx] = valIntRaw(int64(idx))
		a.objCount++
	}
}
