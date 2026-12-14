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

func TestArrayGrowthHolesAndLength(t *testing.T) {
	testScript(`
 const a=[];
 for(let i=0;i<12000;i+=4) a[i]=i;
 a[9001]=undefined;
 const ok=a.length===11997 && a[9000]===9000 &&
    (9001 in a) && !(9002 in a) && a[11996]===11996;
 a.length=8000;
 a.length=12000;
 ok && !(9000 in a) && !(9001 in a) && a[7996]===7996 &&
    a.push(42)===12001 && a[12000]===42;
 `, valueTrue, t)
}

func TestArrayGrowthCapacityAndMigration(t *testing.T) {
	for _, c := range []int{2048, 2049, 4096, 8191, 16384, 65536, 100000} {
		a := arrayObject{values: make([]Value, c), objCount: c}
		if !a.expand(uint32(c)) || len(a.values) != c+1 || cap(a.values) > c+c/2+511 || !a.values[c].IsZero() {
			t.Fatalf("growth from %d: len=%d cap=%d", c, len(a.values), cap(a.values))
		}
	}
	r := New()
	v, err := r.RunString(`var a=[];for(let i=0;i<=4096;i++)a.push(i); a`)
	if err != nil {
		t.Fatal(err)
	}
	o := v.ToObject(r)
	a := o.self.(*arrayObject)
	if cap(a.values) <= 4097 {
		t.Fatal("expected spare capacity")
	}
	if _, err := r.RunString(`for(let i=1;i<=4096;i++)delete a[i];a[4097]=1`); err != nil {
		t.Fatal(err)
	}
	if _, ok := o.self.(*sparseArrayObject); !ok {
		t.Fatal("spare capacity suppressed sparse migration")
	}
}
