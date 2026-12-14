package jswani

import (
	"testing"
)

var plainObjectSink []*baseObject

// A plain object with up to three properties must need a single allocation: the Object and its baseObject
// are allocated together and the first slots live in baseObject.inl.
func TestPlainObjectAllocs(t *testing.T) {
	r := New()
	proto := r.global.ObjectPrototype
	one, two, three := intToValue(1), intToValue(2), intToValue(3)

	const n = 100
	sink := make([]*baseObject, n)
	build := func() {
		for i := range sink {
			o := r.newBaseObject(proto, classObject)
			o._put("a", one)
			o._put("b", two)
			o._put("c", three)
			sink[i] = o
		}
	}
	// AllocsPerRun also does a warm-up run, which creates the shapes.
	allocs := testing.AllocsPerRun(20, build)
	plainObjectSink = sink

	if perObj := allocs / n; perObj > 1.2 {
		t.Fatalf("%.2f allocs per object, want at most 1.2", perObj)
	}
	for _, o := range sink {
		if o.val.self != objectImpl(o) {
			t.Fatal("object and baseObject are not linked")
		}
		if got := o.val.Get("a"); !got.StrictEquals(one) {
			t.Fatalf("a = %v", got)
		}
		if got := o.val.Get("b"); !got.StrictEquals(two) {
			t.Fatalf("b = %v", got)
		}
		if got := o.val.Get("c"); !got.StrictEquals(three) {
			t.Fatalf("c = %v", got)
		}
	}
}

func TestPlainObjectMoreThanInlineSlots(t *testing.T) {
	r := New()
	o := r.newBaseObject(r.global.ObjectPrototype, classObject)
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for i, name := range names {
		if err := o.val.Set(name, i); err != nil {
			t.Fatal(err)
		}
	}
	if o.dict() {
		t.Fatal("object should still be in shape mode")
	}
	if o.slotCount() != len(names) {
		t.Fatalf("len(slots) = %d, want %d", o.slotCount(), len(names))
	}
	for i, name := range names {
		if got := o.val.Get(name).ToInteger(); got != int64(i) {
			t.Fatalf("%s = %d, want %d", name, got, i)
		}
	}
	if got := o.val.Keys(); len(got) != len(names) || got[0] != "a" || got[len(got)-1] != "i" {
		t.Fatalf("keys = %v", got)
	}
}

func TestPlainObjectOverflowDeleteAndDemote(t *testing.T) {
	r := New()
	o := r.newBaseObject(r.global.ObjectPrototype, classObject)
	for i, key := range []string{"a", "b", "c", "d", "e"} {
		if err := o.val.Set(key, i+1); err != nil {
			t.Fatal(err)
		}
	}
	if o.dict() || o.val.aux.overflow == nil || len(o.val.aux.overflow.slots) != 2 {
		t.Fatal("fourth and fifth property should use shape overflow")
	}
	for _, key := range []string{"e", "d", "c"} {
		if err := o.val.Delete(key); err != nil {
			t.Fatal(err)
		}
	}
	if o.dict() || o.slotCount() != 2 ||
		!isEmptyValue(o.val.aux.overflow.slots[0]) || !isEmptyValue(o.val.aux.overflow.slots[1]) {
		t.Fatal("last-property deletes should clear slots across the inline boundary")
	}
	for i, key := range []string{"c", "d", "e"} {
		if err := o.val.Set(key, i+30); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.val.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if !o.dict() || o.val.aux.overflow != nil || o.slotCount() != 0 {
		t.Fatal("dictionary conversion should drop the shape and its overflow")
	}
	keys := o.val.Keys()
	for i, key := range []string{"a", "c", "d", "e"} {
		if len(keys) != 4 || keys[i] != key {
			t.Fatalf("property order after dictionary conversion: %v", keys)
		}
		if got, want := o.val.Get(key).ToInteger(), [...]int64{1, 30, 31, 32}[i]; got != want {
			t.Fatalf("%s = %d, want %d", key, got, want)
		}
	}
}

func TestPlainObjectDictionaryMode(t *testing.T) {
	r := New()
	o := r.newBaseObject(r.global.ObjectPrototype, classObject)
	for i, name := range []string{"a", "b", "c"} {
		if err := o.val.Set(name, i); err != nil {
			t.Fatal(err)
		}
	}
	// Deleting a property that is not the last one demotes the object to dictionary mode.
	if err := o.val.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if !o.dict() {
		t.Fatal("object should be in dictionary mode")
	}
	if o.slotCount() != 0 || o.val.aux.overflow != nil {
		t.Fatal("shape slots must be empty in dictionary mode")
	}
	if err := o.val.Set("d", 3); err != nil {
		t.Fatal(err)
	}
	if got := o.val.Keys(); len(got) != 3 || got[0] != "b" || got[1] != "c" || got[2] != "d" {
		t.Fatalf("keys = %v", got)
	}
	if a := o.val.Get("a"); !isEmptyValue(a) && !isUndefinedValue(a) {
		t.Fatal("a was not deleted")
	}
	if got := o.val.Get("d").ToInteger(); got != 3 {
		t.Fatalf("d = %d", got)
	}
	if !o.dict() {
		t.Fatal("dictionary mode must be permanent")
	}
}

func TestPlainObjectSymbolsAndPrivateElements(t *testing.T) {
	r := New()
	o := r.newBaseObject(r.global.ObjectPrototype, classObject)
	if o.extra() != nil {
		t.Fatal("extra must be allocated lazily")
	}
	if err := o.val.Set("x", 1); err != nil {
		t.Fatal(err)
	}
	if o.extra() != nil {
		t.Fatal("string properties in shape mode must not allocate extra")
	}

	sym := NewSymbol("s")
	if err := o.val.SetSymbol(sym, 42); err != nil {
		t.Fatal(err)
	}
	if o.extra() == nil || o.dict() {
		t.Fatal("a symbol property needs extra but keeps shape mode")
	}
	if got := o.val.GetSymbol(sym).ToInteger(); got != 42 {
		t.Fatalf("symbol value = %d", got)
	}
	if syms := o.val.Symbols(); len(syms) != 1 || syms[0] != sym {
		t.Fatalf("symbols = %v", syms)
	}

	typ := &privateEnvType{numFields: 2}
	if o.getPrivateEnv(typ, false) != nil {
		t.Fatal("private env must not exist yet")
	}
	env := o.getPrivateEnv(typ, true)
	if env == nil || len(env.fields) != 2 {
		t.Fatalf("env = %v", env)
	}
	if o.getPrivateEnv(typ, false) != env {
		t.Fatal("private env was not stored")
	}
	if o.dict() {
		t.Fatal("private elements must not switch to dictionary mode")
	}

	// Properties added after extra exists still go to shape mode, and the symbol survives a demotion.
	if err := o.val.Set("y", 2); err != nil {
		t.Fatal(err)
	}
	if o.dict() {
		t.Fatal("object should still be in shape mode")
	}
	if err := o.val.Delete("x"); err != nil {
		t.Fatal(err)
	}
	if !o.dict() {
		t.Fatal("object should be in dictionary mode")
	}
	if got := o.val.GetSymbol(sym).ToInteger(); got != 42 {
		t.Fatalf("symbol value after toDict = %d", got)
	}
	if got := o.val.Get("y").ToInteger(); got != 2 {
		t.Fatalf("y = %d", got)
	}
	if o.getPrivateEnv(typ, false) != env {
		t.Fatal("private env lost after toDict")
	}
}

// Converting between standard and sparse arrays copies the baseObject; the slots must not keep pointing
// into the inline storage of the discarded copy.
func TestArraySparseMigrationKeepsProperties(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		var a = [1, 2, 3];
		a.foo = "bar";
		a.pad1 = 1;
		a.pad2 = 2;
		a.spill = 3;
		a[100000] = 1;
		a.spill += 3;
		a.baz = 7;
		var s = a.foo + a.baz + a.length;
		a.length = 3;
		a.length = 5;
		s += ":" + a.foo + a.baz + a.length + ":" + a.spill;
		s
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "bar7100001:bar75:6"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArraySparseMigrationWhileEnumeratingOverflow(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		var a = [1];
		a.a = 1;
		a.b = 2;
		a.c = 3;
		a.d = 4;
		a.e = 5;
		var keys = [];
		for (var k in a) {
			keys.push(k);
			if (k === "0") {
				a[100000] = 1;
				delete a.e;
			}
		}
		keys.join(",")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "0,a,b,c,d"; got != want {
		t.Fatalf("keys = %q, want %q", got, want)
	}
}

// A dense/sparse array migration copies the inline values into a new implementation.
func TestInlineSlotsAfterCopy(t *testing.T) {
	r := New()
	src := r.newBaseObject(r.global.ObjectPrototype, classObject)
	src._put("a", intToValue(1))
	cp := *src
	*cp.shapeSlot(0) = intToValue(10)
	if !src.shapeSlot(0).StrictEquals(intToValue(1)) {
		t.Fatal("write through the copy leaked into the source's inline storage")
	}
}

// The sparse -> standard direction of the array migration (which needs at
// least 1024 sparse items) must also keep the named properties that live in
// the inline slots, and later writes must go to the converted object.
func TestArraySparseToStandardMigration(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		var a = [];
		for (var i = 0; i < 1030; i++) a[i * 10] = i;
		a.foo = "bar";
		a.baz = 7;
		a.overflow = 15;
		a[5] = 999;
		a.foo = "quux";
		a.overflow += 6;
		a
	`)
	if err != nil {
		t.Fatal(err)
	}
	o := v.ToObject(r)
	if _, ok := o.self.(*arrayObject); !ok {
		t.Fatalf("expected conversion back to a standard array, got %T", o.self)
	}
	if got := o.Get("foo").String(); got != "quux" {
		t.Fatalf("foo = %q, want quux", got)
	}
	if got := o.Get("baz").ToInteger(); got != 7 {
		t.Fatalf("baz = %d, want 7", got)
	}
	if got := o.Get("overflow").ToInteger(); got != 21 {
		t.Fatalf("overflow = %d, want 21", got)
	}
	if got := o.Get("5").ToInteger(); got != 999 {
		t.Fatalf("a[5] = %d, want 999", got)
	}
	if got := o.Get("10290").ToInteger(); got != 1029 {
		t.Fatalf("a[10290] = %d, want 1029", got)
	}
	if got := o.Get("length").ToInteger(); got != 10291 {
		t.Fatalf("length = %d, want 10291", got)
	}
}

func TestObjectAuxTransitions(t *testing.T) {
	testScript(`
 const sym = Symbol(), wm = new WeakMap();
 for (const first of ["weak", "overflow", "symbol"]) {
   const o = {a:1,b:2,c:3};
   if (first === "weak") wm.set(o, 42);
   if (first === "symbol") o[sym] = 99;
   o.d = 4; o.e = 5; o.f = 6; o.g = 7;
   if (first !== "weak") wm.set(o, 42);
   if (first !== "symbol") o[sym] = 99;
   Object.setPrototypeOf(o, {x:8});
   delete o.b;
   o.b = 9;
   if (o.x !== 8 || o.d !== 4 || o.g !== 7 || o[sym] !== 99 ||
       wm.get(o) !== 42 || Object.keys(o).join() !== "a,c,d,e,f,g,b")
     throw Error(first);
 }
 const arr = [];
 wm.set(arr, 123);
 arr.x=1; arr.y=2; arr.z=3; arr.w=4;
 arr[100000]=5;
 delete arr.y;
 wm.get(arr)===123 && arr.w===4 && arr[100000]===5;
 `, valueTrue, t)
}

func TestObjectAuxRelease(t *testing.T) {
	r := New()
	for _, count := range []int{4, 7} {
		o := r.newBaseObject(r.global.ObjectPrototype, classObject)
		for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"}[:count] {
			if err := o.val.Set(name, r.NewObject()); err != nil {
				t.Fatal(err)
			}
		}
		overflow := o.val.aux.overflow
		if count == 7 && !overflow.inl[0].IsZero() {
			t.Fatal("spill retained a stale reference")
		}
		o.toDict()
		if overflow.slots != nil || !overflow.inl[0].IsZero() {
			t.Fatal("dictionary retained stale storage")
		}
		if !o.val.Get("d").ToBoolean() {
			t.Fatal("lost property on dictionary conversion")
		}
	}
}

func TestObjectAuxDictionaryAfterArrayMigration(t *testing.T) {
	testScript(`
 const a=[0]; a.a=1; a.b=2; a.c=3; a.d=4; a.e=5;
 const seen=[];
 for(const name in a){
   seen.push(name);
   if(name==="a"){
     a[100000]=6;
     delete a.d;
   }
 }
 seen.join(",")==="0,a,b,c,e" && a.e===5 && !("d" in a);
 `, valueTrue, t)
}

func TestObjectAuxDictionaryCache(t *testing.T) {
	testScript(`
 const proto={x:1};
 function read(o){return o.x}
 function write(o){o.x=3}
 for(let i=0;i<20;i++){
   const o=Object.create(proto);
   if(read(o)!==1)throw Error("prototype");
   write(o);
 }
 const o=Object.create(proto);
 o.a=1;o.x=2;delete o.a;
 if(read(o)!==2)throw Error("dictionary shadow");
 write(o);
 o.x===3 && Object.keys(o).join()==="x";
 `, valueTrue, t)
}

func TestObjectAuxEnumerationHint(t *testing.T) {
	testScript(`
 function make(){
   const obj={get a(){delete this.b; this.c=3;return 1},b:2};
   Object.defineProperty(obj,"hidden",{value:4});
   return obj;
 }
 const values=Object.values(make());
 const entries=Object.entries(make());
 values.push(5);
 const big={};
 for(let i=0;i<1100;i++)big["p"+i]=i;
 values.join()==="1,5" && JSON.stringify(entries)==='[["a",1]]' &&
 Object.entries(big).length===1100 && Object.values(big)[1099]===1099;
 `, valueTrue, t)
}
