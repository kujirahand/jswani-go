package jswani

import "testing"

func BenchmarkPlainFunctionPrototypeLookup(b *testing.B) {
	r := New()
	v, err := r.RunString("(function C() {})")
	if err != nil {
		b.Fatal(err)
	}
	o, ok := asObject(v)
	if !ok {
		b.Fatal("expected a function object")
	}
	f := o.self.(*funcObject)
	if isEmptyValue(f.getOwnPropStr("prototype")) {
		b.Fatal("expected lazy prototype")
	}
	b.ReportAllocs()
	for b.Loop() {
		f.getOwnPropStr("prototype")
	}
}

// BenchmarkPlainConstructorBatch measures construction and the first two
// property writes without mixing in a recursive tree traversal.
func BenchmarkPlainConstructorBatch(b *testing.B) {
	r := New()
	if _, err := r.RunString(`
		function C(left, right) { this.left = left; this.right = right; }
		function constructBatch() {
			var last;
			for (var i = 0; i < 1000; i++) last = new C(i, null);
			return last.left;
		}
	`); err != nil {
		b.Fatal(err)
	}
	p, err := Compile("constructor-batch.js", "constructBatch()", false)
	if err != nil {
		b.Fatal(err)
	}
	if v, err := r.RunProgram(p); err != nil || !v.StrictEquals(intToValue(999)) {
		b.Fatalf("unexpected batch result: %v, %v", v, err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.RunProgram(p); err != nil {
			b.Fatal(err)
		}
	}
}
