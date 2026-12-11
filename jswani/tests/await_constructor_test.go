package tests

import "testing"

// Issue #10: PromiseResolve throwing during await (e.g. a throwing 'constructor' getter) must reject the
// async function / be catchable instead of crashing the script.
const throwingPromise = `
var p = Promise.resolve(42);
Object.defineProperty(p, 'constructor', { get: function() { throw new Error('boom'); } });
`

func TestAwaitThrowingConstructorRejects(t *testing.T) {
	expectLog(t, throwingPromise+`
async function f() { var v = await p; return v; }
f().then(function(v){ log.push('fulfilled ' + v); }, function(e){ log.push('rejected: ' + e.message); });
log.push('end of script');
`, "end of script", "rejected: boom")
}

func TestAwaitThrowingConstructorCaught(t *testing.T) {
	expectLog(t, throwingPromise+`
async function f() {
  try { await p; return 'not reached'; } catch (e) { return 'caught ' + e.message; }
}
f().then(function(v){ log.push(v); });
log.push('end of script');
`, "end of script", "caught boom")
}

func TestAwaitThrowingConstructorAfterAwait(t *testing.T) {
	expectLog(t, throwingPromise+`
async function f() {
  await null;
  try { await p; } catch (e) { return 'caught ' + e.message; }
}
f().then(function(v){ log.push(v); });
`, "caught boom")
}

func TestAwaitThrowingConstructorArrowAndMethod(t *testing.T) {
	expectLog(t, throwingPromise+`
var arrow = async () => await p;
var obj = { async m() { return await p; } };
arrow().catch(function(e){ log.push('arrow ' + e.message); });
obj.m().catch(function(e){ log.push('method ' + e.message); });
log.push('end of script');
`, "end of script", "arrow boom", "method boom")
}

func TestArrayFromAsyncThrowingConstructorMapFnClosesIterator(t *testing.T) {
	// The map function returning a throwing-constructor promise must route the
	// error through closeAndReject (closing the iterator), not just reject.
	expectLog(t, throwingPromise+`
var iterable = {
  [Symbol.iterator]() {
    var i = 0;
    return {
      next() { i++; return { value: i, done: i > 2 }; },
      return() { log.push('iterator closed'); return {}; }
    };
  }
};
Array.fromAsync(iterable, function(x) { return p; }).then(
  function(v) { log.push('fulfilled'); },
  function(e) { log.push('rejected: ' + e.message); });
`, "iterator closed", "rejected: boom")
}

func TestArrayFromAsyncThrowingConstructorCloseThrows(t *testing.T) {
	// An error from calling the iterator's return() during close does not
	// replace the original reason (AsyncIteratorClose with a throw
	// completion) and must not escape either.
	expectLog(t, throwingPromise+`
var iterable = {
  [Symbol.iterator]() {
    var i = 0;
    return {
      next() { i++; return { value: i, done: i > 2 }; },
      return() { log.push('return called'); throw new Error('close failed'); }
    };
  }
};
Array.fromAsync(iterable, function(x) { return p; }).then(
  function(v) { log.push('fulfilled'); },
  function(e) { log.push('rejected: ' + e.message); });
`, "return called", "rejected: boom")
}

func TestArrayFromAsyncThrowingConstructorRejects(t *testing.T) {
	expectLog(t, throwingPromise+`
var result;
try {
  result = Array.fromAsync([p]);
  log.push('returned promise');
} catch (e) {
  log.push('threw synchronously: ' + e.message);
}
if (result) result.then(function(v){ log.push('fulfilled'); }, function(e){ log.push('rejected: ' + e.message); });
`, "returned promise", "rejected: boom")
}
