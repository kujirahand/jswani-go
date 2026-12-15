package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// Issue #152: semantics that the Map/Set allocation reductions and the
// direct array-iterator cursor must preserve. These tests are written
// against the unoptimised implementation first; every case must keep
// passing after the optimisations land.

func runMapSetCases(t *testing.T, cases []struct{ name, body, want string }) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vm := jswani.New()
			v, err := vm.RunString("(function () {\n" + tc.body + "\n})()")
			if err != nil {
				t.Fatalf("script failed: %v", err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMapSetOrderSemantics(t *testing.T) {
	runMapSetCases(t, []struct{ name, body, want string }{
		{"orderAcrossGrowth", `
			var m = new Map();
			for (var i = 0; i < 1000; i++) { m.set(i, i * 2); }
			var ks = [];
			for (const k of m.keys()) { ks.push(k); }
			return ks.length + ":" + ks[0] + ":" + ks[255] + ":" + ks[999] + ":" + m.size;
		`, "1000:0:255:999:1000"},
		{"updateKeepsOrder", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			m.set("b", 20);
			var out = [];
			for (const [k, v] of m) { out.push(k + v); }
			return out.join(",");
		`, "a1,b20,c3"},
		{"deleteAndReaddGoesToEnd", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			m.delete("a");
			m.set("a", 10);
			var out = [];
			for (const k of m.keys()) { out.push(k); }
			return out.join(",");
		`, "b,c,a"},
		{"churnOrderAndSize", `
			var m = new Map();
			for (var i = 0; i < 5000; i++) { m.set(i, i); }
			for (var i = 0; i < 5000; i += 5) { m.delete(i); }
			for (var i = 5000; i < 8000; i++) { m.set(i, i); }
			var ks = [];
			for (const k of m.keys()) { ks.push(k); }
			return m.size + ":" + ks[0] + ":" + ks[1] + ":" + ks[3999] + ":" + ks[4000] + ":" + ks[6999];
		`, "7000:1:2:4999:5000:7999"},
		{"stringAndNumberKeysDistinct", `
			var m = new Map();
			m.set(1, "num"); m.set("1", "str"); m.set(true, "bool"); m.set(null, "null"); m.set(undefined, "undef");
			return m.size + ":" + m.get(1) + ":" + m.get("1") + ":" + m.get(true) + ":" + m.get(null) + ":" + m.get(undefined);
		`, "5:num:str:bool:null:undef"},
		{"objectKeyIdentity", `
			var a = {id: 1}, b = {id: 1};
			var m = new Map();
			m.set(a, "A"); m.set(b, "B");
			return m.size + ":" + m.get(a) + ":" + m.get(b) + ":" + m.has({id: 1});
		`, "2:A:B:false"},
		{"symbolKeys", `
			var s1 = Symbol("x"), s2 = Symbol("x");
			var m = new Map();
			m.set(s1, 1); m.set(s2, 2);
			return m.size + ":" + m.get(s1) + ":" + m.get(s2);
		`, "2:1:2"},
		{"setOrderAndDedup", `
			var s = new Set();
			s.add(3); s.add(1); s.add(2); s.add(1); s.add(3);
			var out = [];
			for (const v of s) { out.push(v); }
			return s.size + ":" + out.join(",");
		`, "3:3,1,2"},
		{"setOperations", `
			var a = new Set([1, 2, 3, 4]);
			var b = new Set([3, 4, 5]);
			var u = [], i = [], d = [];
			for (const v of a.union(b)) { u.push(v); }
			for (const v of a.intersection(b)) { i.push(v); }
			for (const v of a.difference(b)) { d.push(v); }
			return u.join(",") + "|" + i.join(",") + "|" + d.join(",");
		`, "1,2,3,4,5|3,4|1,2"},
	})
}

func TestMapSetSameValueZero(t *testing.T) {
	runMapSetCases(t, []struct{ name, body, want string }{
		{"nanKey", `
			var m = new Map();
			m.set(NaN, "nan");
			m.set(NaN, "nan2");
			return m.size + ":" + m.get(NaN) + ":" + m.has(NaN) + ":" + m.delete(NaN) + ":" + m.size;
		`, "1:nan2:true:true:0"},
		{"negZeroCanonicalised", `
			var m = new Map();
			m.set(-0, "zero");
			var k = m.keys().next().value;
			return m.has(0) + ":" + m.get(0) + ":" + Object.is(k, 0) + ":" + Object.is(k, -0);
		`, "true:zero:true:false"},
		{"posNegZeroSameKey", `
			var m = new Map();
			m.set(0, "pos");
			m.set(-0, "neg");
			return m.size + ":" + m.get(0) + ":" + m.get(-0);
		`, "1:neg:neg"},
		{"setNaNAndZero", `
			var s = new Set();
			s.add(NaN); s.add(NaN); s.add(-0); s.add(0);
			return s.size + ":" + s.has(NaN) + ":" + s.has(0) + ":" + s.has(-0);
		`, "2:true:true:true"},
		{"floatIntSameKey", `
			var m = new Map();
			m.set(1.0, "one");
			return m.get(1) + ":" + m.size;
			m.set(1.5, "x");
		`, "one:1"},
	})
}

func TestMapSetLiveIteration(t *testing.T) {
	runMapSetCases(t, []struct{ name, body, want string }{
		{"addDuringIterationVisited", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2);
			var out = [];
			for (const k of m.keys()) {
				out.push(k);
				if (k === "a") { m.set("c", 3); }
			}
			return out.join(",");
		`, "a,b,c"},
		{"deleteUnvisitedSkipped", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			var out = [];
			for (const k of m.keys()) {
				out.push(k);
				if (k === "a") { m.delete("b"); }
			}
			return out.join(",");
		`, "a,c"},
		{"deleteCurrentContinues", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			var out = [];
			for (const k of m.keys()) {
				out.push(k);
				m.delete(k);
			}
			return out.join(",") + ":" + m.size;
		`, "a,b,c:0"},
		{"deleteAndReaddDuringIteration", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			var out = [];
			for (const [k, v] of m) {
				out.push(k + v);
				if (k === "a") { m.delete("b"); m.set("b", 22); }
			}
			return out.join(",");
		`, "a1,c3,b22"},
		{"clearDuringIteration", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			var out = [];
			var cleared = false;
			for (const k of m.keys()) {
				out.push(k);
				if (!cleared) { cleared = true; m.clear(); m.set("z", 26); }
			}
			var out2 = [];
			for (const k of m.keys()) { out2.push(k); }
			return out.join(",") + "|" + out2.join(",");
			// Note: this engine's iterators keep following the live entry
			// list across clear(), so the entry added after clear() is
			// still visited (pinned by TestOrderedMapIterAddAfterClear
			// and TestOrderedMapLiveIteration in jswani/map_test.go).
		`, "a,z|z"},
		{"deleteCurrentAndNextSkipsBoth", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3); m.set("d", 4);
			var it = m.keys();
			var first = it.next().value;
			m.delete("a");
			m.delete("b");
			var second = it.next().value;
			var third = it.next().value;
			return first + "," + second + "," + third;
		`, "a,c,d"},
		{"iteratorObjectLive", `
			var m = new Map();
			m.set("a", 1);
			var it = m.keys();
			var first = it.next().value;
			m.set("b", 2);
			var second = it.next().value;
			m.delete("b");
			m.set("c", 3);
			var third = it.next().value;
			var done = it.next().done;
			return first + "," + second + "," + third + "," + done;
		`, "a,b,c,true"},
		{"forEachLive", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2); m.set("c", 3);
			var out = [];
			m.forEach(function (v, k) {
				out.push(k);
				if (k === "a") { m.delete("b"); m.set("d", 4); }
			});
			return out.join(",");
		`, "a,c,d"},
		{"forEachArgs", `
			var m = new Map();
			m.set("x", 42);
			var seen = "";
			m.forEach(function (v, k, mm) { seen = v + ":" + k + ":" + (mm === m); });
			return seen;
		`, "42:x:true"},
		{"setLiveIteration", `
			var s = new Set([1, 2, 3]);
			var out = [];
			for (const v of s) {
				out.push(v);
				if (v === 1) { s.delete(2); s.add(4); }
			}
			return out.join(",");
		`, "1,3,4"},
		{"entriesAreFreshArrays", `
			var m = new Map();
			m.set("a", 1);
			var it = m.entries();
			var p1 = it.next().value;
			p1[0] = "MUT"; p1[1] = 999;
			return m.get("a") + ":" + p1.join("/");
		`, "1:MUT/999"},
	})
}

// TestArrayIteratorCursorSemantics pins the observable behaviour of
// iterating plain arrays (for-of, destructuring, spread, Array.from),
// which the direct array cursor in getIterator must reproduce exactly:
// live length, prototype-chain holes, getters, and iterator overrides.
func TestArrayIteratorCursorSemantics(t *testing.T) {
	runMapSetCases(t, []struct{ name, body, want string }{
		{"liveLengthGrow", `
			var a = [1, 2, 3];
			var out = [];
			for (const v of a) {
				out.push(v);
				if (v === 2) { a.push(4); }
			}
			return out.join(",");
		`, "1,2,3,4"},
		{"liveLengthShrink", `
			var a = [1, 2, 3, 4];
			var out = [];
			for (const v of a) {
				out.push(v);
				if (v === 2) { a.length = 1; }
			}
			return out.join(",");
		`, "1,2"},
		{"mutationObserved", `
			var a = [1, 2, 3];
			var out = [];
			for (const v of a) {
				out.push(v);
				if (v === 1) { a[1] = 99; }
			}
			return out.join(",");
		`, "1,99,3"},
		{"holeViaPrototype", `
			var a = [10, , 30];
			Object.defineProperty(Array.prototype, "1", { value: "proto", writable: true, configurable: true });
			var out = [];
			try {
				for (const v of a) { out.push(v); }
			} finally {
				delete Array.prototype[1];
			}
			return out.join(",");
		`, "10,proto,30"},
		{"indexGetterInvoked", `
			var a = [1, 2, 3];
			var calls = 0;
			Object.defineProperty(a, "1", { get: function () { calls++; return 42; }, configurable: true });
			var out = [];
			for (const v of a) { out.push(v); }
			return out.join(",") + ":" + calls;
		`, "1,42,3:1"},
		{"destructuringBasics", `
			var [a, b = 20, , ...rest] = [1, undefined, 3, 4, 5];
			return a + "," + b + "," + rest.join("/");
		`, "1,20,4/5"},
		{"destructuringMapEntries", `
			var m = new Map();
			m.set("a", 1); m.set("b", 2);
			var out = [];
			for (const [k, v] of m) { out.push(k + v); }
			return out.join(",");
		`, "a1,b2"},
		{"spreadAndFrom", `
			var a = [1, 2, 3];
			var b = [...a];
			var c = Array.from(a);
			return b.join(",") + "|" + c.join(",");
		`, "1,2,3|1,2,3"},
		{"keysEntriesIterators", `
			var a = ["x", "y"];
			var ks = [], es = [];
			for (const k of a.keys()) { ks.push(k); }
			for (const [i, v] of a.entries()) { es.push(i + v); }
			return ks.join(",") + "|" + es.join(",");
		`, "0,1|0x,1y"},
		{"protoIteratorOverride", `
			var orig = Array.prototype[Symbol.iterator];
			var out = [];
			Array.prototype[Symbol.iterator] = function () {
				var self = this, i = 0;
				return { next: function () {
					if (i < self.length) { return { value: self[i++] * 10, done: false }; }
					return { value: undefined, done: true };
				} };
			};
			try {
				for (const v of [1, 2]) { out.push(v); }
				var [x, y] = [3, 4];
				out.push(x, y);
			} finally {
				Array.prototype[Symbol.iterator] = orig;
			}
			return out.join(",");
		`, "10,20,30,40"},
		{"ownIteratorOverride", `
			var a = [1, 2, 3];
			a[Symbol.iterator] = function () {
				var i = 0;
				return { next: function () {
					i++;
					return i <= 2 ? { value: i * 100, done: false } : { value: undefined, done: true };
				} };
			};
			var out = [];
			for (const v of a) { out.push(v); }
			return out.join(",");
		`, "100,200"},
		{"arrayIteratorProtoNextOverride", `
			var ArrayIteratorPrototype = Object.getPrototypeOf([].values());
			var origNext = ArrayIteratorPrototype.next;
			var values = [1, 2, 3, 4];
			ArrayIteratorPrototype.next = function () {
				var done = values.length === 0;
				var value = values.pop();
				return { value: value, done: done };
			};
			var out = [];
			try {
				for (const v of [9, 9]) { out.push(v); }
				var s = new Set([]);
				out.push(s.size);
			} finally {
				ArrayIteratorPrototype.next = origNext;
			}
			return out.join(",");
		`, "4,3,2,1,0"},
		{"returnPropertyNotCalledOnBreak", `
			var a = [1, 2, 3];
			var called = false;
			a.return = function () { called = true; };
			for (const v of a) { break; }
			return String(called);
		`, "false"},
		{"arraySubclass", `
			class MyArr extends Array {}
			var a = new MyArr();
			a.push(7, 8);
			var out = [];
			for (const v of a) { out.push(v); }
			return out.join(",") + ":" + (a instanceof MyArr);
		`, "7,8:true"},
		{"nestedDestructuringInLoop", `
			var pairs = [[1, 2], [3, 4]];
			var s = 0;
			for (const [x, y] of pairs) { s += x * 10 + y; }
			return String(s);
		`, "46"},
	})
}

// Regression cases from the PR #153 review: the @@iterator value must
// be fetched exactly once per GetIterator, the cursor must keep
// re-reading the live length even when the array migrates to the
// sparse representation mid-iteration, and an exhausted cursor must
// behave like an exhausted array iterator (stays done, and closing it
// never consults the array for a "return" method).
func TestArrayCursorReviewRegressions(t *testing.T) {
	runMapSetCases(t, []struct{ name, body, want string }{
		{"iteratorGetterReadOnce", `
			var n = 0;
			var a = [1, 2, 3];
			Object.defineProperty(a, Symbol.iterator, {
				get: function() {
					n++;
					return function() {
						var i = 0;
						return { next: function() {
							return i < a.length ? { value: a[i++], done: false } : { value: undefined, done: true };
						} };
					};
				}
			});
			var s = 0;
			for (var v of a) { s += v; }
			return n + ":" + s;
		`, "1:6"},
		{"sparseGrowthDuringIteration", `
			var a = [1, 2, 3];
			var count = 0;
			for (var v of a) {
				count++;
				if (v === 1) { a[100000] = 1; }
			}
			return count + ":" + a.length;
		`, "100001:100001"},
		{"sparseShrinkAfterMigration", `
			var a = [1, 2, 3];
			var count = 0;
			for (var v of a) {
				count++;
				if (v === 1) { a[100000] = 1; }
				if (v === 2) { a.length = 2; }
			}
			return count + ":" + a.length;
		`, "2:2"},
		{"noReturnConsultedAfterDoneOnThrow", `
			var hit = 0;
			var a = [1];
			a.return = function() { hit++; return {}; };
			try {
				var [x, y = (function() { throw 7; })()] = a;
			} catch (e) {
				return hit + ":" + e;
			}
			return "no-throw";
		`, "0:7"},
		{"stepPastDoneStaysDone", `
			var it = Iterator.from([1]);
			it.next();
			var d1 = it.next();
			var d2 = it.next();
			return String(d1.done) + ":" + String(d2.done);
		`, "true:true"},
	})
}

// Delegation (yield*) and early generator exit consume the iterator
// record's methods directly, so these pin the materialisation of the
// direct array cursor used for plain arrays.
func TestArrayDelegationSemantics(t *testing.T) {
	runMapSetCases(t, []struct{ name, body, want string }{
		{"syncYieldStar", `
			function* g() { yield* [1, 2, 3]; }
			var out = [];
			for (const v of g()) { out.push(v); }
			return out.join(",");
		`, "1,2,3"},
		{"syncYieldStarReturnEarly", `
			var a = [1, 2, 3];
			var called = false;
			a.return = function () { called = true; };
			function* g() { yield* a; }
			var it = g();
			var first = it.next().value;
			it.return(99);
			return first + ":" + called + ":" + it.next().done;
		`, "1:false:true"},
		{"syncYieldStarThrow", `
			function* g() {
				try { yield* [1, 2, 3]; } catch (e) { return "caught:" + e; }
			}
			var it = g();
			it.next();
			return it.throw("X").value;
			// Per spec, throwing into a yield* whose inner iterator has
			// no "throw" method raises a TypeError in the generator
			// instead of propagating the original value.
		`, "caught:TypeError: The iterator does not provide a 'throw' method"},
		{"destructuringAssignment", `
			var a, b;
			[a, b] = [5, 6];
			var c = 0;
			for ([a, b] of [[7, 8], [9, 10]]) { c += a + b; }
			return a + "," + b + "," + c;
		`, "9,10,34"},
		{"arrayFromWithMapFn", `
			var a = Array.from([1, 2, 3], function (x) { return x * 2; });
			return a.join(",");
		`, "2,4,6"},
	})
}

func TestArrayAsyncDelegationSemantics(t *testing.T) {
	vm := jswani.New()
	_, err := vm.RunString(`
		var log = [];
		async function* g() { yield* [10, 20, 30]; }
		(async function () {
			for await (const v of g()) { log.push(v); }
			for await (const v of [1, 2]) { log.push(v); }
		})();
	`)
	if err != nil {
		t.Fatalf("script failed: %v", err)
	}
	items, ok := vm.Get("log").Export().([]interface{})
	if !ok {
		t.Fatalf("log is not an array: %T", vm.Get("log").Export())
	}
	want := []interface{}{int64(10), int64(20), int64(30), int64(1), int64(2)}
	if len(items) != len(want) {
		t.Fatalf("got %v, want %v", items, want)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Fatalf("got %v, want %v", items, want)
		}
	}
}

func TestArrayForAwaitStillWorks(t *testing.T) {
	vm := jswani.New()
	_, err := vm.RunString(`
		var log = [];
		(async function () {
			for await (const v of [10, 20, 30]) { log.push(v); }
			var [x, y] = await Promise.resolve([1, 2]);
			log.push(x + y);
		})();
	`)
	if err != nil {
		t.Fatalf("script failed: %v", err)
	}
	items, ok := vm.Get("log").Export().([]interface{})
	if !ok {
		t.Fatalf("log is not an array: %T", vm.Get("log").Export())
	}
	want := []interface{}{int64(10), int64(20), int64(30), int64(3)}
	if len(items) != len(want) {
		t.Fatalf("got %v, want %v", items, want)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Fatalf("got %v, want %v", items, want)
		}
	}
}
