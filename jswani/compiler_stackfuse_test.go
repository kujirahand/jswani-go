package jswani

import (
	"os"
	"reflect"
	"testing"
)

func TestSetElemLocalKFusesPattern(t *testing.T) {
	code := []instruction{loadVal{v: valueTrue}, &setElemLocal{pop: true}}
	if n := fuseSetElemLocalKAt(code, 0); n != 1 {
		t.Fatalf("skip = %d, want 1", n)
	}
	f, ok := code[0].(*setElemLocalK)
	if !ok {
		t.Fatalf("code[0] is %T, want *setElemLocalK", code[0])
	}
	if f.v.String() != "true" {
		t.Fatalf("fused value = %v, want true", f.v)
	}
	// Only the first instruction is replaced.
	if _, ok := code[1].(*setElemLocal); !ok {
		t.Fatalf("code[1] changed to %T", code[1])
	}
}

func TestSetElemLocalKDoesNotFire(t *testing.T) {
	cases := map[string][]instruction{
		"loadVal then other": {loadVal{v: valueTrue}, loadUndef},
		"other then setElem": {loadUndef, &setElemLocal{pop: true}},
		"truncated":          {loadVal{v: valueTrue}},
	}
	for name, code := range cases {
		if n := fuseSetElemLocalKAt(code, 0); n != 0 {
			t.Errorf("%s: fused (skip %d)", name, n)
		}
		if _, fused := code[0].(*setElemLocalK); fused {
			t.Errorf("%s: code[0] was modified", name)
		}
	}
}

func TestLoadStackPairFusesPattern(t *testing.T) {
	code := []instruction{loadStack(1), loadStack(2), loadUndef}
	if n := fuseLoadStackPairAt(code, 0); n != 1 {
		t.Fatalf("skip = %d, want 1", n)
	}
	p, ok := code[0].(loadStackPair)
	if !ok {
		t.Fatalf("code[0] is %T, want loadStackPair", code[0])
	}
	if p.a != loadStack(1) || p.b != loadStack(2) {
		t.Fatalf("pair = (%d, %d), want (1, 2)", p.a, p.b)
	}
	if _, ok := code[1].(loadStack); !ok {
		t.Fatalf("code[1] changed to %T", code[1])
	}
}

func TestLoadStackPairDoesNotFire(t *testing.T) {
	cases := map[string][]instruction{
		"single loadStack":   {loadStack(1)},
		"loadStack then val": {loadStack(1), loadVal{v: valueTrue}},
		"val then loadStack": {loadVal{v: valueTrue}, loadStack(1)},
	}
	for name, code := range cases {
		if n := fuseLoadStackPairAt(code, 0); n != 0 {
			t.Errorf("%s: fused (skip %d)", name, n)
		}
		if _, fused := code[0].(loadStackPair); fused {
			t.Errorf("%s: code[0] was modified", name)
		}
	}
}

// countFused walks a compiled program and its nested programs counting
// instructions of the two fused types.
func countFused(prg *Program) (k, pair int) {
	prg.walkPrograms(func(p *Program) {
		for _, ins := range p.code {
			switch ins.(type) {
			case *setElemLocalK:
				k++
			case loadStackPair:
				pair++
			}
		}
	})
	return
}

func TestStackFuseFiresOnSieveShape(t *testing.T) {
	const src = `function nsieve(m) {
		var flags = new Array(m + 1);
		var i;
		for (i = 2; i <= m; i++) { flags[i] = true; }
		var count = 0;
		for (i = 2; i <= m; i++) {
			if (flags[i]) {
				for (var k = i + i; k <= m; k += i) { flags[k] = false; }
				count++;
			}
		}
		return count;
	}`
	k, _ := countFused(MustCompile("sieve.js", src, false))
	if k == 0 {
		t.Fatal("setElemLocalK did not fire on the sieve shape")
	}
}

func TestStackFuseFiresOnFannkuchShape(t *testing.T) {
	// The real benchmark: its permutation code leaves adjacent loadStack
	// instructions after register fusion (4,464,785 executions of the pair
	// in the opcount build).
	src, err := os.ReadFile("../benchmarks/fannkuch-redux.js")
	if err != nil {
		t.Fatal(err)
	}
	_, pair := countFused(MustCompile("fannkuch-redux.js", string(src), false))
	if pair == 0 {
		t.Fatal("loadStackPair did not fire on fannkuch-redux.js")
	}
}

// runStackFuseJS runs src with the given fusion on or off and returns the
// string form of the completion value plus whether it threw.
func runStackFuseJS(t *testing.T, src string, which string, fuse bool) (string, bool) {
	t.Helper()
	var saved *bool
	switch which {
	case "k":
		saved = &enableSetElemLocalK
	case "pair":
		saved = &enableLoadStackPair
	}
	old := *saved
	*saved = fuse
	defer func() { *saved = old }()
	res, err := New().RunProgram(MustCompile("stackfuse.js", src, false))
	if err != nil {
		return err.Error(), true
	}
	return res.String(), false
}

func TestSetElemLocalKSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"fill true", `(function () {
			var a = new Array(5);
			for (var i = 0; i < 5; i++) { a[i] = true; }
			return a.join(",");
		})()`, "true,true,true,true,true"},
		{"fill mixed constants", `(function () {
			var a = [];
			a[0] = 1.5; a[1] = "x"; a[2] = null; a[3] = false;
			return a.join(",");
		})()`, "1.5,x,,false"},
		{"grow sparse", `(function () {
			var a = [];
			a[3] = 7;
			return a.length + ":" + a[3] + ":" + (0 in a);
		})()`, "4:7:false"},
		{"assignment value used", `(function () {
			var a = [0];
			var x = (a[0] = 7);
			return x + ":" + a[0];
		})()`, "7:7"},
		{"setter on prototype", `(function () {
			var log = "";
			var proto = {};
			Object.defineProperty(proto, "0", { set: function (v) { log += "set" + v; } });
			var a = Object.create(proto), i = 0;
			a[i] = 1;
			return log;
		})()`, "set1"},
		{"index from loop var, value const", `(function () {
			var a = new Array(4), s = "";
			for (var i = 0; i < 4; i++) { a[i] = false; }
			for (var j = 0; j < 4; j++) { s += a[j] ? "1" : "0"; }
			return s;
		})()`, "0000"},
	}
	for _, tc := range tests {
		on, onErr := runStackFuseJS(t, tc.src, "k", true)
		off, offErr := runStackFuseJS(t, tc.src, "k", false)
		if on != off || onErr != offErr {
			t.Errorf("%s: fused = (%q, %v), unfused = (%q, %v)", tc.name, on, onErr, off, offErr)
			continue
		}
		if onErr {
			t.Errorf("%s: unexpected error: %s", tc.name, on)
			continue
		}
		if on != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, on, tc.want)
		}
	}
}

func TestSetElemLocalKStrictThrowParity(t *testing.T) {
	// Storing a constant element on a non-object in strict mode throws in
	// both forms, with the same error.
	const src = `"use strict";
	(function () {
		var a = 1;
		var i = 0;
		try { a[i] = true; return "no-throw"; } catch (e) { return e.name; }
	})()`
	on, failed := runStackFuseJS(t, src, "k", true)
	off, _ := runStackFuseJS(t, src, "k", false)
	if on != off {
		t.Fatalf("fused = %q, unfused = %q", on, off)
	}
	if failed || on != "TypeError" {
		t.Fatalf("expected a caught TypeError, got %q", on)
	}
}

func TestLoadStackPairSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"two locals in expression", `(function () {
			var a = 3, b = 4;
			function sink(x) {}
			sink(a); sink(b);
			return a * 10 + b;
		})()`, "34"},
		{"copy loop", `(function () {
			var src = [1, 2, 3, 4], dst = [0, 0, 0, 0];
			for (var j = 0; j < 4; j++) { dst[j] = src[j]; }
			return dst.join(",");
		})()`, "1,2,3,4"},
		{"this and var", `(function () {
			var o = { x: 5, f: function () { var y = 2; return this.x + y; } };
			return o.f();
		})()`, "7"},
		{"swap via temps", `(function () {
			var a = 1, b = 2;
			var t = a; a = b; b = t;
			return a + "," + b;
		})()`, "2,1"},
	}
	for _, tc := range tests {
		on, onErr := runStackFuseJS(t, tc.src, "pair", true)
		off, offErr := runStackFuseJS(t, tc.src, "pair", false)
		if on != off || onErr != offErr {
			t.Errorf("%s: fused = (%q, %v), unfused = (%q, %v)", tc.name, on, onErr, off, offErr)
			continue
		}
		if onErr {
			t.Errorf("%s: unexpected error: %s", tc.name, on)
			continue
		}
		if on != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, on, tc.want)
		}
	}
}

func TestStackConsumers(t *testing.T) {
	cases := []struct {
		name, src, want string
		op              instruction
	}{
		{"callee", `var o={x:3,get f(){return function(){return this.x}}}; return o.f();`, "3", stackCallee{}},
		{"store", `var a=[1],i=0,v=42; a[i]=v; return a[0];`, "42", stackStore{}},
		{"branch", `var a=[false,true],n=0; for(var i=0;i<2;i++){if(a[i])n+=i+1}return n;`, "2", elemJumpFalse{}},
		{"init", `var a=[19],i=0; var val=a[i]; return val;`, "19", elemInit{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := MustCompile("pair.js", "(function(){"+tc.src+"})()", false)
			found := false
			p.walkPrograms(func(p *Program) {
				for _, op := range p.code {
					if reflect.TypeOf(op) == reflect.TypeOf(tc.op) {
						found = true
					}
				}
			})
			if !found {
				t.Errorf("missing %T", tc.op)
			}
			v, err := New().RunProgram(p)
			if err != nil || v.String() != tc.want {
				t.Fatalf("got %v, %v", v, err)
			}
		})
	}
}

func TestStackConsumerFallbacks(t *testing.T) {
	for _, src := range []string{
		`var a=[0],i=0; a[i]=true; return a[0] && (a[i]=3)===3;`,
		`var a=[],i=0,v=42,n; Object.defineProperty(a,0,{set(x){n=x}}); a[i]=v; return n===42;`,
		`var a=[1],i=0; Object.defineProperty(a,0,{get(){throw 7}}); try{if(a[i])return false}catch(e){return e===7}`,
		`var o=null; try{o.f()}catch(e){return e instanceof TypeError}`,
		`var a=[1],i=0; Object.defineProperty(a,0,{get(){throw 7}}); try{var x=a[i]}catch(e){return e===7}`,
	} {
		v, err := New().RunString("(function(){" + src + "})()")
		if err != nil || !v.ToBoolean() {
			t.Errorf("%s: %v %v", src, v, err)
		}
	}
}

func TestIterationValueMutation(t *testing.T) {
	for _, method := range []string{"forEach", "map", "filter", "reduce"} {
		src := `(function(){
            var a=[1,2,3,4,5], seen=[];
            Object.setPrototypeOf(a,{2:30});
            function visit(v,i){
                seen.push(v);
                if(i===0){
                    Object.defineProperty(a,1,{get(){return 20}});
                    delete a[2];
                    a.length=4;
                    a[3]=40;
                    a[1000000]=9;
                }
            }
            var method="` + method + `";
            Array.prototype[method].call(a,method==="reduce"?function(acc,v,i){visit(v,i)}:visit,0);
            return seen.join(",");
        })()`
		v, err := New().RunString(src)
		if err != nil || v.String() != "1,20,30,40" {
			t.Errorf("%s: %v %v", method, v, err)
		}
	}
}

func TestDiscardedStoreSkipsStack(t *testing.T) {
	r := New()
	a := r.NewArray(false)
	dst := &setElemLocal{recv: localSlotRef{idx: 1}, idx: localSlotRef{idx: 2}, pop: true}
	for _, op := range []instruction{&setElemLocalK{orig: dst, v: valueTrue}, stackStore{3, dst}} {
		if err := a.Set("0", false); err != nil {
			t.Fatal(err)
		}
		m := vm{r: r, stack: valueStack{_undefined, valObj(a), valInt(0), valueTrue, valueFalse}, sp: 4}
		op.exec(&m)
		if m.pc != 2 || m.sp != 4 || m.stack[4].ToBoolean() || !a.Get("0").ToBoolean() {
			t.Fatalf("%T: expected a direct overwrite without a temporary push", op)
		}
	}
}
