package jswani

import (
	"testing"
)

const fromAsyncTestLib = `
function asyncIterableOf(iter) {
	return {[Symbol.asyncIterator]() { return iter; }};
}

// An async iterator yielding the given values which records calls to next() and return().
function countingAsyncIter(log, values) {
	var i = 0;
	return {
		next() {
			log.push("next");
			return Promise.resolve(i < values.length ? {value: values[i++], done: false} : {value: undefined, done: true});
		},
		return() {
			log.push("return:" + arguments.length);
			return Promise.resolve({done: true});
		}
	};
}

// A sync iterable yielding the given values which records calls to next() and return().
function countingSyncIter(log, values) {
	var i = 0;
	var iter = {
		next() {
			log.push("next");
			return i < values.length ? {value: values[i++], done: false} : {value: undefined, done: true};
		},
		return() {
			log.push("return:" + arguments.length);
			return {done: true};
		}
	};
	return {[Symbol.iterator]() { return iter; }, iter: iter};
}

async function caught(f) {
	try {
		await f();
	} catch (e) {
		return e;
	}
	throw new Test262Error("Expected an exception");
}
`

func testFromAsync(src string, t *testing.T) {
	t.Helper()
	r := New()
	if _, err := r.RunString(fromAsyncTestLib); err != nil {
		t.Fatal(err)
	}
	r.testAsyncFuncWithTestLib(src, _undefined, t)
}

func TestArrayFromAsyncBasic(t *testing.T) {
	testFromAsync(`
	// async iterable
	var res = await Array.fromAsync(asyncIterableOf(countingAsyncIter([], [0, 1, 2])));
	assert(compareArray(res, [0, 1, 2]));

	// sync iterable (Array, Set, generator, custom)
	res = await Array.fromAsync([0, 1, 2]);
	assert(compareArray(res, [0, 1, 2]));
	res = await Array.fromAsync(new Set([0, 1, 2]));
	assert(compareArray(res, [0, 1, 2]));
	function* gen() { yield 0; yield 1; yield 2; }
	res = await Array.fromAsync(gen());
	assert(compareArray(res, [0, 1, 2]));
	res = await Array.fromAsync(countingSyncIter([], [0, 1, 2]));
	assert(compareArray(res, [0, 1, 2]));

	// array-like
	res = await Array.fromAsync({length: 3, 0: 0, 1: 1, 2: 2});
	assert(compareArray(res, [0, 1, 2]));
	res = await Array.fromAsync({length: 0});
	assert(compareArray(res, []));
	res = await Array.fromAsync({});
	assert(compareArray(res, []));
	res = await Array.fromAsync("abc");
	assert(compareArray(res, ["a", "b", "c"]));

	// returns a Promise resolving to an Array
	var p = Array.fromAsync([0, 1, 2]);
	assert(p instanceof Promise, "returns a Promise");
	assert.sameValue(Object.getPrototypeOf(p), Promise.prototype);
	assert(compareArray(await p, [0, 1, 2]));

	// built-in shape
	assert.sameValue(typeof Array.fromAsync, "function");
	assert.sameValue(Array.fromAsync.length, 1);
	assert.sameValue(Array.fromAsync.name, "fromAsync");
	assert(!("prototype" in Array.fromAsync), "no prototype property");
	assert.throws(TypeError, () => new Array.fromAsync(), "not a constructor");
	`, t)
}

func TestArrayFromAsyncMapFnAwaiting(t *testing.T) {
	testFromAsync(`
	// sync mapFn on an async iterable, receives (value, index)
	var res = await Array.fromAsync(asyncIterableOf(countingAsyncIter([], [1, 2, 3])),
		(v, i) => v * 10 + i);
	assert(compareArray(res, [10, 21, 32]));

	// async mapFn results are awaited, exactly once per element
	var awaits = 0;
	res = await Array.fromAsync([1, 2, 3], v => ({
		then(resolve) { awaits++; resolve(v * 2); }
	}));
	assert(compareArray(res, [2, 4, 6]));
	assert.sameValue(awaits, 3, "mapFn results awaited once");

	// async mapFn on a sync iterable and on an array-like
	res = await Array.fromAsync([1, 2, 3], async v => v + 1);
	assert(compareArray(res, [2, 3, 4]));
	res = await Array.fromAsync({length: 2, 0: 1, 1: 2}, async v => v * 3);
	assert(compareArray(res, [3, 6]));

	// thisArg is bound as the this-value of mapFn
	var myThis = {};
	await Array.fromAsync([1], function() {
		assert.sameValue(this, myThis, "thisArg");
	}, myThis);

	// without mapFn, values from an async iterable are NOT awaited...
	var prom = Promise.resolve(1);
	res = await Array.fromAsync(asyncIterableOf(countingAsyncIter([], [prom])));
	assert.sameValue(res[0], prom, "async iterable values are not awaited");

	// ...but elements of an array-like ARE awaited
	res = await Array.fromAsync({length: 2, 0: Promise.resolve(1), 1: 2});
	assert(compareArray(res, [1, 2]));
	`, t)
}

func TestArrayFromAsyncRejections(t *testing.T) {
	testFromAsync(`
	var err = new Test262Error("boom");

	// non-callable mapFn rejects
	for (const bad of [null, {}, "x", 1, 1n, Symbol(), true]) {
		var e = await caught(() => Array.fromAsync([], bad));
		assert(e instanceof TypeError, "mapFn: " + typeof bad);
	}

	// null/undefined input rejects with a TypeError
	e = await caught(() => Array.fromAsync(null));
	assert(e instanceof TypeError, "null input");
	e = await caught(() => Array.fromAsync(undefined));
	assert(e instanceof TypeError, "undefined input");

	// @@asyncIterator / @@iterator not callable rejects
	e = await caught(() => Array.fromAsync({[Symbol.asyncIterator]: 1}));
	assert(e instanceof TypeError, "@@asyncIterator not callable");
	e = await caught(() => Array.fromAsync({[Symbol.iterator]: 1}));
	assert(e instanceof TypeError, "@@iterator not callable");

	// getting @@asyncIterator throws rejects
	e = await caught(() => Array.fromAsync({get [Symbol.asyncIterator]() { throw err; }}));
	assert.sameValue(e, err, "@@asyncIterator getter");

	// next() throwing or rejecting rejects, without closing the iterator
	var returns = 0;
	var iter = {
		next() { throw err; },
		return() { returns++; return {}; }
	};
	e = await caught(() => Array.fromAsync(asyncIterableOf(iter)));
	assert.sameValue(e, err, "next() throws");
	assert.sameValue(returns, 0, "next() throw does not close");

	iter = {
		next() { return Promise.reject(err); },
		return() { returns++; return {}; }
	};
	e = await caught(() => Array.fromAsync(asyncIterableOf(iter)));
	assert.sameValue(e, err, "next() rejects");

	// next() returning a non-object rejects
	e = await caught(() => Array.fromAsync(asyncIterableOf({next() { return Promise.resolve(1); }})));
	assert(e instanceof TypeError, "primitive next() result");

	// mapFn throwing or rejecting rejects
	e = await caught(() => Array.fromAsync([1, 2], () => { throw err; }));
	assert.sameValue(e, err, "sync mapFn throws");
	e = await caught(() => Array.fromAsync([1, 2], async () => { throw err; }));
	assert.sameValue(e, err, "async mapFn rejects");

	// array-like length getter throwing rejects; BigInt length rejects
	e = await caught(() => Array.fromAsync({get length() { throw err; }}));
	assert.sameValue(e, err, "length getter");
	e = await caught(() => Array.fromAsync({length: 1n, 0: 0}));
	assert(e instanceof TypeError, "BigInt length");

	// array-like length out of range rejects with a RangeError
	e = await caught(() => Array.fromAsync.call({}, {length: 4294967296}));
	assert(e instanceof RangeError, "too long");

	// a rejecting array-like element rejects
	e = await caught(() => Array.fromAsync({length: 1, 0: Promise.reject(err)}));
	assert.sameValue(e, err, "element rejects");
	`, t)
}

func TestArrayFromAsyncClosesIterator(t *testing.T) {
	testFromAsync(`
	var err = new Test262Error("boom");
	var closeErr = new Error("close");

	// mapFn throwing closes an async iterator, and the original error wins
	// even if return() throws or rejects
	for (const ret of [() => { throw closeErr; }, () => Promise.reject(closeErr)]) {
		var closed = false;
		var iter = {
			next() { return Promise.resolve({value: 1, done: false}); },
			return() { closed = true; return ret(); }
		};
		var e = await caught(() => Array.fromAsync(asyncIterableOf(iter), () => { throw err; }));
		assert.sameValue(e, err, "original error wins");
		assert(closed, "async iterator closed");
	}

	// mapFn throwing closes a sync iterator
	var closed = false;
	var syncIter = countingSyncIter([], [1]);
	syncIter.iter.return = function() { closed = true; return {}; };
	var e = await caught(() => Array.fromAsync(syncIter, () => { throw err; }));
	assert.sameValue(e, err);
	assert(closed, "sync iterator closed");

	// a failing element definition closes the iterator
	function MyArray() {
		Object.defineProperty(this, 0, {enumerable: true, writable: true, configurable: false, value: 0});
	}
	closed = false;
	iter = {
		next() { return Promise.resolve({value: 1, done: false}); },
		return() { closed = true; return Promise.resolve({done: true}); },
		[Symbol.asyncIterator]() { return this; }
	};
	e = await caught(() => Array.fromAsync.call(MyArray, iter));
	assert(e instanceof TypeError, "define failure");
	assert(closed, "define failure closes");

	// the return() result is awaited before rejecting
	var order = [];
	iter = {
		next() { return Promise.resolve({value: 1, done: false}); },
		return() {
			return Promise.resolve().then(() => { order.push("closed"); return {}; });
		}
	};
	e = await caught(() => Array.fromAsync(asyncIterableOf(iter), () => { throw err; }));
	assert.sameValue(e, err);
	assert.sameValue(order.join(), "closed");
	`, t)
}

func TestArrayFromAsyncConstructor(t *testing.T) {
	testFromAsync(`
	var calls = [];
	function MyArray(...args) { calls.push(args); }

	var res = await Array.fromAsync.call(MyArray, [1, 2]);
	assert(res instanceof MyArray, "iterable: instance of constructor");
	assert.sameValue(calls.length, 1, "iterable: called once");
	assert(compareArray(calls[0], []), "iterable: called with no arguments");

	calls = [];
	res = await Array.fromAsync.call(MyArray, {length: 2, 0: 1, 1: 2});
	assert(res instanceof MyArray, "array-like: instance of constructor");
	assert.sameValue(calls.length, 1, "array-like: called once");
	assert(compareArray(calls[0], [2]), "array-like: called with length");

	// a non-constructor this-value falls back to a plain Array
	res = await Array.fromAsync.call({length: 4000}, [1, 2]);
	assert(Array.isArray(res), "non-constructor this");
	assert(compareArray(res, [1, 2]));

	// setting the length goes through Set, and a failure rejects
	class ReadonlyLength {
		constructor() {
			Object.defineProperty(this, "length", {enumerable: true, writable: false, configurable: true, value: 99});
		}
	}
	var e = await caught(() => Array.fromAsync.call(ReadonlyLength, [0, 1, 2]));
	assert(e instanceof TypeError, "read-only length");
	e = await caught(() => Array.fromAsync.call(ReadonlyLength, {length: 3, 0: 0, 1: 1, 2: 2}));
	assert(e instanceof TypeError, "read-only length, array-like");
	`, t)
}

func TestArrayFromAsyncFirstStepIsSync(t *testing.T) {
	testFromAsync(`
	// The first next() call happens synchronously during the
	// Array.fromAsync() call, so later mutations are observed, but the
	// already-read first element is not.
	var items = [1, 2, 3];
	var promise = Array.fromAsync(items);
	items.push(4);
	assert(compareArray(await promise, [1, 2, 3, 4]));

	items = [1, 2, 3];
	promise = Array.fromAsync(items);
	items[0] = 7;
	items[1] = 8;
	assert(compareArray(await promise, [1, 8, 3]));
	`, t)
}

func TestArrayFromAsyncPropertyOrder(t *testing.T) {
	testFromAsync(`
	// @@asyncIterator is tried first, then @@iterator, then length/elements.
	var actual = [];
	var items = {};
	Object.defineProperty(items, Symbol.asyncIterator, {get() { actual.push("asyncIterator"); return undefined; }});
	Object.defineProperty(items, Symbol.iterator, {get() { actual.push("iterator"); return undefined; }});
	Object.defineProperty(items, "length", {get() { actual.push("length"); return 2; }});
	Object.defineProperty(items, "0", {get() { actual.push("0"); return 2; }});
	Object.defineProperty(items, "1", {get() { actual.push("1"); return 1; }});
	var res = await Array.fromAsync(items);
	assert(compareArray(res, [2, 1]));
	assert(compareArray(actual, ["asyncIterator", "iterator", "length", "0", "1"]));

	// a null @@asyncIterator falls back to @@iterator
	actual = [];
	items = {[Symbol.asyncIterator]: null, [Symbol.iterator]: [][Symbol.iterator].bind([5, 6])};
	res = await Array.fromAsync(items);
	assert(compareArray(res, [5, 6]));
	`, t)
}
