package jswani

import (
	"testing"
)

func TestAppendGuardTemplateHasIdxProp(t *testing.T) {
	tmpl := newObjectTemplate()
	tmpl.putStr("foo", func(r *Runtime) Value { return valIntRaw(1) })
	if tmpl.hasIdxProp {
		t.Fatal("hasIdxProp set for a non-index name")
	}
	tmpl.putStr("5", func(r *Runtime) Value { return valIntRaw(1) })
	if !tmpl.hasIdxProp {
		t.Fatal("hasIdxProp not set after registering an index name")
	}
}

// A template that itself carries an index-like name must make every object
// built from it report hasNoIdxProps() == false, even though nothing was ever
// materialised into propNames (idxPropCount cannot see template properties).
func TestAppendGuardTemplateWithIdxName(t *testing.T) {
	r := New()
	tmpl := newObjectTemplate()
	tmpl.putStr("5", func(r *Runtime) Value { return valIntRaw(1) })
	o := r.newTemplatedObject(tmpl, nil)
	if o.hasNoIdxProps() {
		t.Fatal("object built from a template with an index name: hasNoIdxProps() = true")
	}
}

func TestAppendGuardFastPathSelection(t *testing.T) {
	r := New()
	// ArrayPrototype is populated lazily when the global "Array" property is
	// materialised, so obtain both prototypes through JS.
	arrVal, err := r.RunString(`Array.prototype`)
	if err != nil {
		t.Fatal(err)
	}
	objVal, err := r.RunString(`Object.prototype`)
	if err != nil {
		t.Fatal(err)
	}
	arrProto := mustObject(arrVal)
	objProto := mustObject(objVal)

	if _, ok := arrProto.self.(*templatedArrayObject); !ok {
		t.Fatalf("Array.prototype self is %T, want *templatedArrayObject", arrProto.self)
	}
	if _, ok := objProto.self.(*templatedObject); !ok {
		t.Fatalf("Object.prototype self is %T, want *templatedObject", objProto.self)
	}
	arr := arrProto.self.(*templatedArrayObject)
	obj := objProto.self.(*templatedObject)
	if !arr.hasNoIdxProps() {
		t.Fatal("fresh Array.prototype: hasNoIdxProps() = false")
	}
	if !obj.hasNoIdxProps() {
		t.Fatal("fresh Object.prototype: hasNoIdxProps() = false")
	}

	if _, err := r.RunString(`Array.prototype[5] = 1;`); err != nil {
		t.Fatal(err)
	}
	if arr.hasNoIdxProps() {
		t.Fatal("Array.prototype with own index 5: hasNoIdxProps() = true")
	}
	if _, err := r.RunString(`delete Array.prototype[5];`); err != nil {
		t.Fatal(err)
	}
	if !arr.hasNoIdxProps() {
		t.Fatal("Array.prototype after delete: hasNoIdxProps() = false")
	}

	if _, err := r.RunString(`Object.defineProperty(Object.prototype, "7", {set: function(v){}, configurable: true});`); err != nil {
		t.Fatal(err)
	}
	if obj.hasNoIdxProps() {
		t.Fatal("Object.prototype with own index 7: hasNoIdxProps() = true")
	}
	if _, err := r.RunString(`delete Object.prototype[7];`); err != nil {
		t.Fatal(err)
	}
	if !obj.hasNoIdxProps() {
		t.Fatal("Object.prototype after delete: hasNoIdxProps() = false")
	}
}
