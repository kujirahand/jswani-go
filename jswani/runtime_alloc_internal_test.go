package jswani

import (
	"strconv"
	"testing"

	"github.com/kujirahand/jswani-go/unistring"
)

// Allocation checks for issue #100. Each test pins down one of the allocations that were removed, so
// that a later change which brings one back is noticed.

func TestSortCompareDoesNotAllocate(t *testing.T) {
	cmp := func(call FunctionCall) Value {
		return intToValue(call.Argument(0).ToInteger() - call.Argument(1).ToInteger())
	}
	ctx := &arraySortCtx{compare: cmp}
	x, y := intToValue(3), intToValue(5)
	allocs := testing.AllocsPerRun(100, func() {
		if ctx.sortCompare(x, y) >= 0 {
			t.Fatal("3 should sort before 5")
		}
	})
	if allocs != 0 {
		t.Fatalf("sortCompare allocates %.1f times per call, want 0", allocs)
	}
	if !isEmptyValue(ctx.args[0]) || !isEmptyValue(ctx.args[1]) {
		t.Fatal("the argument buffer must not keep the compared values")
	}
}

func TestSortWithComparatorReentrant(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		var inner = [];
		var a = [5, 1, 4, 2, 3];
		a.sort(function (x, y) {
			// A nested sort uses its own argument buffer.
			var b = [y, x, 0];
			b.sort(function (p, q) { return q - p; });
			inner.push(b[2]);
			return x - y;
		});
		var t = new Int32Array([9, 7, 8]);
		t.sort(function (x, y) { return x - y; });
		a.join(",") + ":" + Array.prototype.join.call(t, ",") + ":" + (inner.length > 0)
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "1,2,3,4,5:7,8,9:true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFunctionAllocs(t *testing.T) {
	r := New()
	f := func(FunctionCall) Value { return _undefined }

	native := testing.AllocsPerRun(100, func() {
		r.newNativeFunc(f, "", 1)
	})
	if native != 1 {
		t.Fatalf("newNativeFunc allocates %.1f times, want 1", native)
	}
	js := testing.AllocsPerRun(100, func() {
		r.newFunc("", 1, false)
	})
	if js != 1 {
		t.Fatalf("newFunc allocates %.1f times, want 1", js)
	}
	arrow := testing.AllocsPerRun(100, func() {
		r.newArrowFunc("", 1, false)
	})
	if arrow != 1 {
		t.Fatalf("newArrowFunc allocates %.1f times, want 1", arrow)
	}
}

func TestFunctionNameAndLengthProperties(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		function foo(a, b) {}
		var out = [foo.name, foo.length];
		var d = Object.getOwnPropertyDescriptor(foo, "name");
		out.push(d.writable, d.enumerable, d.configurable);
		Object.defineProperty(foo, "name", { value: "bar" });
		out.push(foo.name);
		delete foo.name;
		out.push(foo.hasOwnProperty("name"), foo.name);
		var g = function () {};
		out.push(g.name, Object.getOwnPropertyNames(g).sort().join("|"));
		out.push(Promise.resolve.name, (() => 1).name === "");
		out.join(",")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "foo,2,false,false,true,bar,false,,g,length|name|prototype,resolve,true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestAllocStash(t *testing.T) {
	for n := uint32(0); n <= 12; n++ {
		s := allocStash(n)
		if s.values == nil || uint32(len(s.values)) != n || uint32(cap(s.values)) != n {
			t.Fatalf("n=%d: len=%d cap=%d", n, len(s.values), cap(s.values))
		}
		for i, v := range s.values {
			if !isEmptyValue(v) {
				t.Fatalf("n=%d: value %d is not empty", n, i)
			}
		}
		if n >= 1 && n <= 8 {
			allocs := testing.AllocsPerRun(20, func() { allocStash(n) })
			if allocs != 1 {
				t.Fatalf("n=%d: allocStash allocates %.1f times, want 1", n, allocs)
			}
		}
	}
	// Growing the values must not write past the stash's own storage.
	s := allocStash(2)
	s.values[0] = intToValue(1)
	s.values = append(s.values, intToValue(3))
	if len(s.values) != 3 || s.values[0].ToInteger() != 1 || s.values[2].ToInteger() != 3 {
		t.Fatalf("values after append: %v", s.values)
	}
}

func TestClosuresKeepTheirScopes(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		var fns = [];
		for (let i = 0; i < 3; i++) {
			let a = i, b = i * 2, c = i * 3, d = i * 4, e = i * 5, f = i * 6, g = i * 7, h = i * 8, k = i * 9;
			fns.push(function () { return a + b + c + d + e + f + g + h + k; });
			fns.push(() => i);
		}
		function counter() { let n = 0; return function () { return ++n; }; }
		var c1 = counter(), c2 = counter();
		c1(); c1();
		var out = fns.map(function (f) { return f(); });
		out.push(c1(), c2());
		try { throw 7; } catch (err) { out.push(err); }
		out.join(",")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "0,0,45,1,90,2,3,1,7"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEnumerationIteratorAllocsDoNotGrowWithKeys(t *testing.T) {
	r := New()
	count := func(n int) float64 {
		o := r.newBaseObject(r.global.ObjectPrototype, classObject)
		for i := 0; i < n; i++ {
			o._put(unistring.String("k"+strconv.Itoa(i)), intToValue(int64(i)))
		}
		obj := o.val
		return testing.AllocsPerRun(20, func() {
			for _, next := iterateEnumerableStringProperties(obj)(); next != nil; _, next = next() {
			}
		})
	}
	small, large := count(4), count(64)
	if large != small {
		t.Fatalf("iterating 64 keys allocates %.1f times, 4 keys %.1f times; want the same", large, small)
	}
}

func TestPromiseAllocsKeepBehaviour(t *testing.T) {
	r := New()
	_, err := r.RunString(`
		var log = [];
		async function f(x) { var a = await x; var b = await Promise.resolve(a + 1); return a + b; }
		f(1).then(function (v) { log.push("f" + v); });
		Promise.reject(new Error("e")).then(null, function (e) { log.push(e.message); });
		Promise.resolve(2).then(function (v) { return v * 3; }).then(function (v) { log.push("t" + v); });
		new Promise(function (res, rej) { res(4); res(5); rej(6); }).then(function (v) { log.push("p" + v); });
		Promise.all([1, Promise.resolve(2)]).then(function (v) { log.push("a" + v.join("")); });
		class P extends Promise {}
		P.resolve(8).then(function (v) { log.push("s" + v); });
		var out;
		Promise.resolve().then(function () {}).then(function () {}).then(function () {}).then(function () {
			out = log.join(",");
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Get("out").String(), "e,p4,s8,t6,a12,f3"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRegexpLiteralCloneAndGroupNames(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		var out = [];
		for (var i = 0; i < 3; i++) {
			var re = /(?<y>\d{4})-(\d{2})/g;
			var m = re.exec("x 2026-12 y");
			out.push(m.groups.y, m[2], re.lastIndex);
			var n = /(\d+)-(\d+)/.exec("1-2");
			out.push(n.groups === undefined, n[1] + n[2]);
		}
		out.join(",")
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "2026,12,9,true,12,2026,12,9,true,12,2026,12,9,true,12"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestPromiseResolvingFunctionsSettleOnce pins down that resolve and reject share one
// alreadyResolved flag (createResolvingFunctions): whichever is called first wins, and a
// later resolve must not even look at a thenable it is handed.
func TestPromiseResolvingFunctionsSettleOnce(t *testing.T) {
	r := New()
	_, err := r.RunString(`
		var log = [];
		var thenCalled = [];
		function thenable(name, val) { return { then: function (res) { thenCalled.push(name); res(val); } }; }
		var res1, rej1;
		var p1 = new Promise(function (res, rej) { res1 = res; rej1 = rej; });
		rej1(new Error("first"));
		res1(thenable("p1", 1));
		p1.then(function (v) { log.push("p1-fulfilled"); }, function (e) { log.push("p1-" + e.message); });
		var res2, rej2;
		var p2 = new Promise(function (res, rej) { res2 = res; rej2 = rej; });
		res2(thenable("p2", 2));
		rej2(new Error("second"));
		p2.then(function (v) { log.push("p2-" + v); }, function (e) { log.push("p2-rejected"); });
		var out;
		var chain = Promise.resolve();
		for (var i = 0; i < 8; i++) { chain = chain.then(function () {}); }
		chain.then(function () { out = log.join(",") + "|" + thenCalled.join(","); });
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Get("out").String(), "p1-first,p2-2|p2"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInternalPromiseCapability(t *testing.T) {
	r := New()
	c := r.newPromiseCapability(r.getPromise())
	if c.resolveObj != nil || c.rejectObj != nil {
		t.Fatal("internal resolving functions escaped")
	}
	if err := r.Set("reenter", func() { c.reject(valInt(99)) }); err != nil {
		t.Fatal(err)
	}
	obj, err := r.RunString(`({get then(){reenter();return undefined}})`)
	if err != nil {
		t.Fatal(err)
	}
	c.resolve(obj)
	c.reject(valInt(100))
	p := c.promise.self.(*Promise)
	if p.State() != PromiseStateFulfilled || !p.Result().SameAs(obj) {
		t.Fatal("reentrant rejection won")
	}

	_, err = r.RunString(`
        var events=[];
        var pair=Promise.withResolvers();
        pair.promise.then(x=>events.push(x));
        pair.resolve(1);pair.reject(2);
        Promise.resolve({get then(){throw 3}}).catch(x=>events.push(x));
        var cyclic=Promise.resolve().then(()=>cyclic);
        cyclic.catch(e=>events.push(e instanceof TypeError));
        Promise.resolve({then(ok,bad){ok(4);bad(5)}}).then(x=>events.push(x));
        var out;
        Promise.resolve().then(()=>{}).then(()=>{out=events.join(",")});
    `)
	if err != nil || r.Get("out").String() != "1,3,true,4" {
		t.Fatalf("%v, %v", r.Get("out"), err)
	}
}

func TestInternalPromiseEmptyArgument(t *testing.T) {
	r := New()
	for _, reject := range []bool{false, true} {
		c := r.newPromiseCapability(r.getPromise())
		if reject {
			c.reject(Value{})
		} else {
			c.resolve(Value{})
		}
		if !isUndefinedValue(c.promise.self.(*Promise).Result()) {
			t.Fatal("empty argument must become undefined")
		}
	}
}
