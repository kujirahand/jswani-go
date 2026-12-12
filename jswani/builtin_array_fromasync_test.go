package jswani

import "testing"

// runFromAsync runs script, which must record its outcome in the global
// variable __out. Promise jobs are drained when RunString returns, so the
// global holds the settled outcome by the time it is read.
func runFromAsync(t *testing.T, script string) string {
	t.Helper()
	r := New()
	if _, err := r.RunString(script); err != nil {
		t.Fatalf("script failed: %v", err)
	}
	v := r.Get("__out")
	if v.IsZero() {
		t.Fatal("__out was not set; the promise did not settle")
	}
	return v.String()
}

func TestArrayFromAsyncMeta(t *testing.T) {
	const SCRIPT = `
	var p = Array.fromAsync([]);
	var __out = [
		Array.fromAsync.length,
		Array.fromAsync.name,
		p instanceof Promise,
	].join(",");
	`
	if got := runFromAsync(t, SCRIPT); got != "1,fromAsync,true" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncAsyncIterable(t *testing.T) {
	const SCRIPT = `
	var items = {
		[Symbol.asyncIterator]() {
			var i = 0;
			return {
				next() {
					i++;
					return Promise.resolve(i <= 3 ? {value: i * 10, done: false} : {done: true});
				}
			};
		}
	};
	Array.fromAsync(items).then(function (a) {
		globalThis.__out = Array.isArray(a) + ":" + a.join(",");
	});
	`
	if got := runFromAsync(t, SCRIPT); got != "true:10,20,30" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncSyncIterableWithPromises(t *testing.T) {
	const SCRIPT = `
	var log = [];
	function* gen() {
		yield Promise.resolve(1).then(function (v) { log.push("a"); return v; });
		yield Promise.resolve(2).then(function (v) { log.push("b"); return v; });
		yield 3;
	}
	Array.fromAsync(gen()).then(function (a) {
		globalThis.__out = a.join(",") + "|" + log.join("");
	});
	`
	if got := runFromAsync(t, SCRIPT); got != "1,2,3|ab" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncArrayLikeWithPromises(t *testing.T) {
	const SCRIPT = `
	var src = {length: 3, 0: Promise.resolve("x"), 1: "y", 2: Promise.resolve("z")};
	Array.fromAsync(src).then(function (a) {
		globalThis.__out = a.length + ":" + a.join("");
	});
	`
	if got := runFromAsync(t, SCRIPT); got != "3:xyz" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncPlainArray(t *testing.T) {
	const SCRIPT = `
	Array.fromAsync([1, "two", 3]).then(function (a) {
		globalThis.__out = a.join(",");
	});
	`
	if got := runFromAsync(t, SCRIPT); got != "1,two,3" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncMapFn(t *testing.T) {
	const SCRIPT = `
	var thisArg = {mul: 2};
	var sync = Array.fromAsync([1, 2, 3], function (v, i) { return v * this.mul + i; }, thisArg);
	var async = Array.fromAsync([Promise.resolve(1), 2], function (v, i) {
		return Promise.resolve(v + 100 + i);
	}, thisArg);
	Promise.all([sync, async]).then(function (r) {
		globalThis.__out = r[0].join(",") + "|" + r[1].join(",");
	});
	`
	if got := runFromAsync(t, SCRIPT); got != "2,5,8|101,103" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncMapFnThrows(t *testing.T) {
	const SCRIPT = `
	Array.fromAsync([1, 2], function () { throw new RangeError("boom"); }).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = e.name + ":" + e.message; }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "RangeError:boom" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncElementRejects(t *testing.T) {
	const SCRIPT = `
	var err = new Error("bad element");
	Array.fromAsync([1, Promise.reject(err), 3]).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = (e === err) + ""; }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "true" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncNextRejects(t *testing.T) {
	const SCRIPT = `
	var returnCalled = false;
	var err = new Error("next failed");
	var items = {
		[Symbol.asyncIterator]() {
			return {
				next() { return Promise.reject(err); },
				return() { returnCalled = true; return Promise.resolve({}); }
			};
		}
	};
	Array.fromAsync(items).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = (e === err) + ":" + returnCalled; }
	);
	`
	// A failing next() does not close the iterator.
	if got := runFromAsync(t, SCRIPT); got != "true:false" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncNonCallableMapFnRejects(t *testing.T) {
	const SCRIPT = `
	var threw = false, p;
	try {
		p = Array.fromAsync([1], 5);
	} catch (e) {
		threw = true;
	}
	p.then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = threw + ":" + (e instanceof TypeError); }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "false:true" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncClosesIteratorOnMapFnError(t *testing.T) {
	const SCRIPT = `
	var returnCalls = 0;
	var items = {
		[Symbol.asyncIterator]() {
			return {
				next() { return Promise.resolve({value: 1, done: false}); },
				return() { returnCalls++; return Promise.resolve({}); }
			};
		}
	};
	var err = new Error("map failed");
	Array.fromAsync(items, function () { throw err; }).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = (e === err) + ":" + returnCalls; }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "true:1" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncThisConstructor(t *testing.T) {
	const SCRIPT = `
	function C() { this.made = true; }
	Array.fromAsync.call(C, {length: 2, 0: "a", 1: "b"}).then(function (a) {
		globalThis.__out = (a instanceof C) + ":" + a.made + ":" + a.length + ":" + a[0] + a[1];
	});
	`
	if got := runFromAsync(t, SCRIPT); got != "true:true:2:ab" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncClosesIteratorOnDoneGetterError(t *testing.T) {
	const SCRIPT = `
	var returnCalls = 0;
	var err = new Error("done getter failed");
	var result = {};
	Object.defineProperty(result, "done", { get() { throw err; } });
	var items = {
		[Symbol.asyncIterator]() {
			return {
				next() { return Promise.resolve(result); },
				return() { returnCalls++; return Promise.resolve({}); }
			};
		}
	};
	Array.fromAsync(items).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = (e === err) + ":" + returnCalls; }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "true:1" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncClosesIteratorOnValueGetterError(t *testing.T) {
	const SCRIPT = `
	var returnCalls = 0;
	var err = new Error("value getter failed");
	var result = { done: false };
	Object.defineProperty(result, "value", { get() { throw err; } });
	var items = {
		[Symbol.asyncIterator]() {
			return {
				next() { return Promise.resolve(result); },
				return() { returnCalls++; return Promise.resolve({}); }
			};
		}
	};
	Array.fromAsync(items).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = (e === err) + ":" + returnCalls; }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "true:1" {
		t.Fatalf("got %q", got)
	}
}

func TestArrayFromAsyncReturnGetterErrorReplacesReason(t *testing.T) {
	const SCRIPT = `
	var mapErr = new Error("map failed");
	var returnErr = new Error("return getter failed");
	var iterator = {
		next() { return Promise.resolve({value: 1, done: false}); }
	};
	Object.defineProperty(iterator, "return", { get() { throw returnErr; } });
	var items = { [Symbol.asyncIterator]() { return iterator; } };
	Array.fromAsync(items, function () { throw mapErr; }).then(
		function () { globalThis.__out = "resolved"; },
		function (e) { globalThis.__out = (e === returnErr) + ":" + (e === mapErr); }
	);
	`
	if got := runFromAsync(t, SCRIPT); got != "true:false" {
		t.Fatalf("got %q", got)
	}
}
