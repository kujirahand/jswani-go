package jswani

import (
	"fmt"
	"testing"
)

func TestGlobalLoadCacheDifferential(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"own property changes", `
			function read() { return target; }
			globalThis.target = 1;
			var first = read();
			globalThis.target = 2;
			var second = read();
			Object.defineProperty(globalThis, "target", {value: 3, enumerable: false});
			var third = read();
			globalThis.target = 4;
			var fourth = read(), calls = 0;
			Object.defineProperty(globalThis, "target", {get() {
				if (this !== globalThis) throw new Error("receiver");
				return ++calls + 4;
			}});
			var fifth = read(), sixth = read();
			delete globalThis.target;
			Object.setPrototypeOf(globalThis, {target: 7});
			var seventh = read();
			Object.setPrototypeOf(globalThis, null);
			var missing;
			try { read(); } catch (e) { missing = e.name; }
			globalThis.target = 8;
			[first, second, third, fourth, fifth, sixth, seventh, missing, read()].join(",");`, "1,2,3,4,5,6,7,ReferenceError,8"},
		{"template deletion", `
			function read() { return Math; }
			var first = read() === Math;
			delete globalThis.Math;
			var missing;
			try { read(); } catch (e) { missing = e.name; }
			globalThis.Math = 42;
			[first, missing, read()].join(",");`, "true,ReferenceError,42"},
		{"global declarations", `
			function read() { return target; }
			globalThis.target = 1;
			var first = read();
			(0, eval)("var target = 2");
			var second = read();
			(0, eval)("function target() { return 3; }");
			[first, second, read()()].join(",");`, "1,2,3"},
		{"direct eval in outer function", `
			globalThis.target = 1;
			function outer() {
				function read() { return target; }
				var first = read();
				eval("var target = 2");
				var second = read();
				delete target;
				return [first, second, read()].join(",");
			}
			outer();`, "1,2,1"},
		{"with and unscopables", `
			globalThis.target = 1;
			var first = target, obj = {target: 2}, read;
			with (obj) { read = function () { return target; }; }
			var second = read();
			obj[Symbol.unscopables] = {target: true};
			[first, second, read()].join(",");`, "1,2,1"},
		{"suspension", `
			function* read() { yield target; yield target; }
			globalThis.target = 1;
			var it = read(), first = it.next().value;
			globalThis.target = 2;
			[first, it.next().value].join(",");`, "1,2"},
	}
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("cache=%t", enabled), func(t *testing.T) {
			previous := enableGlobalLoadCache
			enableGlobalLoadCache = enabled
			t.Cleanup(func() { enableGlobalLoadCache = previous })
			for _, tc := range tests {
				t.Run(tc.name, func(t *testing.T) {
					v, err := New().RunString(tc.src)
					if err != nil || v.String() != tc.want {
						t.Fatalf("got %v, %v, want %s", v, err, tc.want)
					}
				})
			}
			for _, decl := range []string{"let", "const"} {
				t.Run(decl+" shadows cached property", func(t *testing.T) {
					r := New()
					if _, err := r.RunString(`globalThis.target = 1; function read() { return target; } read();`); err != nil {
						t.Fatal(err)
					}
					v, err := r.RunString(`var tdz; try { read(); } catch (e) { tdz = e.name; } ` + decl +
						` target = 2; [tdz, read(), globalThis.target].join(",");`)
					if err != nil || v.String() != "ReferenceError,2,1" {
						t.Fatalf("got %v, %v", v, err)
					}
				})
			}
		})
	}
}

func TestGlobalLoadCacheSelected(t *testing.T) {
	p := MustCompile("read.js", `Math`, false)
	load, ok := p.code[0].(*loadGlobalCached)
	if !ok {
		t.Fatalf("first instruction = %T", p.code[0])
	}
	// Reuse the same Program concurrently with a different object in each Runtime.
	for i := 1; i <= 4; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			r := New()
			if err := r.Set("Math", i); err != nil {
				t.Fatal(err)
			}
			for j := 0; j < 2; j++ {
				v, err := r.RunProgram(p)
				if err != nil || v.ToInteger() != int64(i) {
					t.Fatalf("got %v, %v, want %d", v, err, i)
				}
				if r.globalLoads == nil || r.globalLoads.entries[load.slot].name != "Math" {
					t.Fatal("Math was not cached")
				}
			}
		})
	}
}

func TestGlobalLoadCacheReplaceObject(t *testing.T) {
	r := New()
	p := MustCompile("read.js", `target`, false)
	if err := r.Set("target", 1); err != nil {
		t.Fatal(err)
	}
	check := func(want int64) {
		t.Helper()
		v, err := r.RunProgram(p)
		if err != nil || v.ToInteger() != want {
			t.Fatalf("got %v, %v, want %d", v, err, want)
		}
	}
	check(1)
	original := r.GlobalObject()
	var traps string
	proxy := r.NewProxy(original, &ProxyTrapConfig{
		Has: func(*Object, string) bool { traps += "has "; return true },
		Get: func(*Object, string, Value) Value { traps += "get "; return r.ToValue(2) },
	})
	r.SetGlobalObject(mustObject(r.ToValue(proxy)))
	check(2)
	check(2)
	if traps != "has get has get " {
		t.Fatalf("traps = %q", traps)
	}
	if err := original.Set("target", 3); err != nil {
		t.Fatal(err)
	}
	r.SetGlobalObject(original)
	check(3)
}

func BenchmarkGlobalLoadCache(b *testing.B) {
	for _, tc := range []struct{ name, setup, body string }{
		{"Hit", "", `out = Math; out = Math;`},
		{"Collision", `globalThis.a = 1; globalThis.A = 2;`, `out = a; out = A;`},
		{"Accessor", `Object.defineProperty(globalThis, "key", {get() { return 1; }});`, `out = key; out = key;`},
		{"With", `var obj = {Math: 1};`, `with (obj) { out = Math; out = Math; }`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r := New()
			if _, err := r.RunString(tc.setup); err != nil {
				b.Fatal(err)
			}
			p := MustCompile("bench.js", `var out; (function () {
				var out; for (var i = 0; i < 10000; i++) {`+tc.body+`}
				return out;
			})();`, false)
			if _, err := r.RunProgram(p); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.RunProgram(p); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestGlobalLoadCacheCollisionInvalidatesEitherSlot(t *testing.T) {
	r := New()
	if globalLoadSlot("a") != globalLoadSlot("A") {
		t.Fatal("test names must collide")
	}
	v, err := r.RunString(`
		globalThis.a = 1;
		globalThis.A = 2;
		function read() { return [a, A].join(","); }
		read();
	`)
	if err != nil || v.String() != "1,2" {
		t.Fatalf("warmup: %v, %v", v, err)
	}
	if r.globalLoads == nil {
		t.Fatal("cache was not constructed")
	}
	slot := globalLoadSlot("a")
	if r.globalLoads.entries[slot].name != "a" ||
		r.globalLoads.entries[slot^(globalLoadCacheSize/2)].name != "A" {
		t.Fatal("colliding names should both remain cached")
	}
	v, err = r.RunString(`
		globalThis.a = 10;
		Object.defineProperty(globalThis, "A", {get() {return this.a + 1}, configurable: true});
		const first = read();
		delete globalThis.A;
		Object.setPrototypeOf(globalThis, {A: 20});
		const second = read();
		[first, second].join(";");
	`)
	if err != nil || v.String() != "10,11;10,20" {
		t.Fatalf("mutation: %v, %v", v, err)
	}
	v, err = r.RunString(`globalThis.A = 22; read();`)
	if err != nil || v.String() != "10,22" {
		t.Fatalf("recreate: %v, %v", v, err)
	}
	v, err = r.RunString(`
		let before;
		try { read(); } catch(e) { before = e.name; }
		let A = 30;
		[before, read()].join(";");
	`)
	if err != nil || v.String() != "ReferenceError;10,30" {
		t.Fatalf("lexical shadow: %v, %v", v, err)
	}
}

func TestGlobalLoadCacheAccessorCanReplaceItself(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("cache=%t", enabled), func(t *testing.T) {
			old := enableGlobalLoadCache
			enableGlobalLoadCache = enabled
			t.Cleanup(func() { enableGlobalLoadCache = old })
			v, err := New().RunString(`
				var calls = 0;
				Object.defineProperty(globalThis, "target", {
					configurable: true,
					get() {
						if (this !== globalThis) throw new Error("receiver");
						++calls;
						if (calls === 2) {
							Object.defineProperty(globalThis, "target", {value: 42});
						}
						return calls;
					}
				});
				function read() { return target; }
				[read(), read(), read(), calls].join(",");
			`)
			if err != nil || v.String() != "1,2,42,2" {
				t.Fatalf("got %v, %v", v, err)
			}
		})
	}
}
