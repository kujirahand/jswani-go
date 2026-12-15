package tests

import (
	"testing"
)

// Tests for the Promise combinator fast paths, the value-based job
// queue and the suspend/resume buffer reuse (Issue #144). The fast
// paths must be indistinguishable from the generic paths, including
// when user code replaces the intrinsics they bypass.

func TestPromiseAllFastPathBasic(t *testing.T) {
	expectLog(t, `
Promise.all([Promise.resolve(1), 2, Promise.resolve(3)]).then(function(v) { log.push(v.join(",")); });
Promise.all([]).then(function(v) { log.push("empty:" + v.length); });
var slow = new Promise(function(res) { setTimeoutLike(res, 9); });
function setTimeoutLike(res, v) { Promise.resolve().then(function() { res(v); }); }
Promise.all([slow, Promise.resolve(8)]).then(function(v) { log.push(v.join(",")); });
Promise.all([Promise.reject("no"), Promise.resolve(1)]).then(
  function() { log.push("unexpected"); },
  function(r) { log.push("rej:" + r); });
`, "empty:0", "1,2,3", "rej:no", "9,8")
}

func TestPromiseRaceFastPathBasic(t *testing.T) {
	expectLog(t, `
Promise.race([Promise.resolve(1), Promise.resolve(2)]).then(function(v) { log.push("r1:" + v); });
Promise.race([Promise.reject("x"), Promise.resolve(2)]).then(
  function() { log.push("unexpected"); },
  function(r) { log.push("r2:" + r); });
Promise.race([42]).then(function(v) { log.push("r3:" + v); });
var never = new Promise(function() {});
var later = Promise.resolve().then(function() { return 7; });
Promise.race([never, later]).then(function(v) { log.push("r4:" + v); });
`, "r1:1", "r2:x", "r3:42", "r4:7")
}

func TestPromiseCombinatorReplacedThen(t *testing.T) {
	// Replacing Promise.prototype.then must turn the fast path off:
	// the replacement observes every combinator attachment.
	expectLog(t, `
var calls = 0;
var origThen = Promise.prototype.then;
Promise.prototype.then = function(a, b) { calls++; return origThen.call(this, a, b); };
Promise.all([Promise.resolve(1), Promise.resolve(2)]).then(function(v) { log.push("all:" + v.join(",") + ":" + calls); });
Promise.race([Promise.resolve(3)]).then(function(v) { log.push("race:" + v + ":" + calls); });
`, "all:1,2:5", "race:3:5")
}

func TestPromiseCombinatorOwnThen(t *testing.T) {
	// A promise with an own "then" property is not plain: the own
	// property wins over the prototype method.
	expectLog(t, `
var p = Promise.resolve(5);
p.then = function(res) { log.push("own-then"); res(6); };
Promise.race([p]).then(function(v) { log.push("v:" + v); });
`, "own-then", "v:6")
}

func TestPromiseAllSubclass(t *testing.T) {
	// Species: Promise.all on a subclass returns a subclass instance
	// and uses the subclass resolve.
	expectLog(t, `
class MyPromise extends Promise {}
var mp = MyPromise.all([MyPromise.resolve(4), 5]);
log.push("inst:" + (mp instanceof MyPromise));
mp.then(function(v) { log.push("vals:" + v.join(",")); });
var plain = Promise.all([Promise.resolve(1)]);
log.push("plainInst:" + (plain instanceof Promise) + ":" + (plain instanceof MyPromise));
`, "inst:true", "plainInst:true:false", "vals:4,5")
}

func TestPromiseAllCustomResolve(t *testing.T) {
	// An overridden Promise.resolve must be used by the combinators.
	expectLog(t, `
var used = 0;
var origResolve = Promise.resolve;
Promise.resolve = function(v) { used++; return origResolve.call(Promise, v); };
Promise.all([1, 2]).then(function(v) { log.push("all:" + v.join(",") + ":" + used); });
Promise.race([3]).then(function(v) { log.push("race:" + v + ":" + used); });
`, "all:1,2:3", "race:3:3")
}

func TestPromiseJobOrderPreserved(t *testing.T) {
	expectLog(t, `
var p = Promise.resolve(0);
for (var i = 1; i <= 5; i++) {
  (function(n) { p = p.then(function() { log.push("t" + n); }); })(i);
}
Promise.all([Promise.resolve("a"), Promise.resolve("b")]).then(function() { log.push("all-done"); });
`, "t1", "t2", "all-done", "t3", "t4", "t5")
}

func TestPromiseThenableStillResolvedViaJob(t *testing.T) {
	expectLog(t, `
var thenable = { then: function(res) { log.push("thenable-then"); res(11); } };
Promise.resolve(thenable).then(function(v) { log.push("v:" + v); });
var bad = { then: function() { throw new Error("boom"); } };
Promise.resolve(bad).then(
  function() { log.push("unexpected"); },
  function(e) { log.push("bad:" + e.message); });
`, "thenable-then", "v:11", "bad:boom")
}

func TestAwaitTryStackAcrossSuspends(t *testing.T) {
	// The first await is inside a try block, the second is not. An
	// exception thrown after the second await must not be routed
	// into the first (already exited) catch: this pins the suspend
	// path's handling of saved try frames across buffer reuse.
	expectLog(t, `
async function f() {
  try { await Promise.resolve(1); } catch (e) { log.push("c1"); }
  await Promise.resolve(2);
  throw new Error("x");
}
f().then(function() { log.push("unexpected"); }, function(e) { log.push("caught:" + e.message); });
async function g() {
  await Promise.resolve(1);
  try { await Promise.reject(new Error("y")); } catch (e) { log.push("c2:" + e.message); }
}
g();
`, "c2:y", "caught:x")
}

func TestGeneratorTryFinallyAcrossYields(t *testing.T) {
	expectLog(t, `
function* gen() {
  try { yield 1; } finally { log.push("f1"); }
  yield 2;
  try { yield 3; } finally { log.push("f2"); }
  yield 4;
}
var it = gen();
log.push("n:" + it.next().value);
log.push("n:" + it.next().value);
log.push("n:" + it.next().value);
var r = it.return("done");
log.push("ret:" + r.value + ":" + r.done);
`, "n:1", "f1", "n:2", "n:3", "f2", "ret:done:true")
}

func TestGeneratorThrowAcrossYields(t *testing.T) {
	expectLog(t, `
function* gen() {
  try {
    yield 1;
    yield 2;
  } catch (e) {
    log.push("caught:" + e.message);
    yield 3;
  }
}
var it = gen();
log.push("n:" + it.next().value);
var r = it.throw(new Error("inj"));
log.push("after:" + r.value + ":" + r.done);
`, "n:1", "caught:inj", "after:3:false")
}

func TestAsyncGeneratorBufferReuse(t *testing.T) {
	expectLog(t, `
async function* agen() {
  try { yield 1; } finally { log.push("af1"); }
  yield 2;
  try { yield 3; } finally { log.push("af2"); }
}
(async function() {
  var it = agen();
  log.push("a:" + (await it.next()).value);
  log.push("a:" + (await it.next()).value);
  log.push("a:" + (await it.next()).value);
  var r = await it.return("fin");
  log.push("aret:" + r.value + ":" + r.done);
})();
`, "a:1", "af1", "a:2", "a:3", "af2", "aret:fin:true")
}

func TestPromiseAllSettledAndAnyIntrinsicResolve(t *testing.T) {
	expectLog(t, `
Promise.allSettled([Promise.resolve(1), Promise.reject("e")]).then(function(v) {
  log.push(v.map(function(x) { return x.status; }).join(","));
});
Promise.any([Promise.reject("a"), Promise.resolve(2)]).then(function(v) { log.push("any:" + v); });
Promise.any([Promise.reject("a"), Promise.reject("b")]).then(
  function() { log.push("unexpected"); },
  function(e) { log.push("anyrej:" + e.errors.join(",")); });
`, "fulfilled,rejected", "any:2", "anyrej:a,b")
}
