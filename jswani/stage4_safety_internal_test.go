package jswani

import "testing"

// Stage 4c residual pin (issue #37): objectGoMapReflect passes its
// valueInt index parameter to _get/toKey without valInt, because
// valInt (= intToValue) normalizes an out-of-range valueInt into a
// valueFloat and would change the dynamic type the Go map key
// conversion sees. This test pins that a valueInt key above the
// JS safe-integer range still resolves through the reflect map.
func TestStage4GoMapReflectHugeValueIntKey(t *testing.T) {
	r := New()
	const key = int64(1)<<53 + 1 // odd, not representable as float64
	m := map[int64]string{key: "hit"}
	o, ok := asObject(r.ToValue(m))
	if !ok {
		t.Fatalf("expected *Object for Go map, got %T", r.ToValue(m))
	}
	got := o.self.getIdx(valueInt(key), Value{})
	if isEmptyValue(got) || got.String() != "hit" {
		t.Fatalf("huge valueInt key lookup = %v, want \"hit\"", got)
	}
}
