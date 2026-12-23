package jswani

import (
	"slices"
	"testing"

	"github.com/kujirahand/jswani-go/unistring"
)

func runBaseObject(t *testing.T, src string) *baseObject {
	t.Helper()
	r := New()
	v, err := r.RunString(src)
	if err != nil {
		t.Fatal(err)
	}
	o, ok := asObject(v)
	if !ok {
		t.Fatalf("result is not an object: %v", v)
	}
	b, ok := o.self.(*baseObject)
	if !ok {
		t.Fatalf("result is not a baseObject: %T", o.self)
	}
	return b
}

// Deleting the second-to-last property (the Issue #213 add-two/delete-first pattern) must keep the object in
// shape mode, with the last property moved into the freed slot.
func TestDeleteSecondToLastKeepsShapeMode(t *testing.T) {
	b := runBaseObject(t, `
function Rec(i) { this.a = i; this.b = i; this.c = i; this.d = i; this.e = i; this.f = i; }
var o = new Rec(1);
for (var i = 0; i < 10; i++) {
	o.extra = i;
	o.extra2 = i * 2;
	delete o.extra;
	if (i < 9) delete o.extra2;
}
o;`)
	if b.dict() {
		t.Fatal("object was demoted to dictionary mode")
	}
	want := []unistring.String{"a", "b", "c", "d", "e", "f", "extra2"}
	if got := b.shape.names; !slices.Equal(got, want) {
		t.Fatalf("shape names = %v, want %v", got, want)
	}
	if got := b.val.Get("extra2"); !got.StrictEquals(intToValue(18)) {
		t.Fatalf("extra2 = %v, want 18", got)
	}
	if got := b.val.Get("f"); !got.StrictEquals(intToValue(1)) {
		t.Fatalf("f = %v, want 1", got)
	}
}

// Deleting a property that is neither the last nor the second-to-last still demotes to dictionary mode.
func TestDeleteMiddleDemotesToDict(t *testing.T) {
	b := runBaseObject(t, `
var o = { a: 1, b: 2, c: 3, d: 4, e: 5 };
delete o.b;
o;`)
	if !b.dict() {
		t.Fatal("object should be in dictionary mode")
	}
	want := []unistring.String{"a", "c", "d", "e"}
	if got := b.ownNames(); !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
}
