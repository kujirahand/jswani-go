package tests

// Tests for Runtime.InterruptCatchable: a soft (catchable) interrupt with
// staged escalation to the uncatchable finally-propagating form and then
// to an immediate abort (asagao-browser Issue #814).

import (
	"errors"
	"testing"
	"time"

	"github.com/kujirahand/jswani-go/jswani"
)

func catchableAt(r *jswani.Runtime, d time.Duration, v interface{}) {
	time.AfterFunc(d, func() { r.InterruptCatchable(v) })
}

func plainAt(r *jswani.Runtime, d time.Duration, v interface{}) {
	time.AfterFunc(d, func() { r.Interrupt(v) })
}

func runOK(t *testing.T, r *jswani.Runtime, src string) {
	t.Helper()
	if _, err := r.RunString(src); err != nil {
		t.Fatalf("expected no error, got %T: %v", err, err)
	}
}

func expectEval(t *testing.T, r *jswani.Runtime, src, want string) {
	t.Helper()
	if got := evalString(t, r, src); got != want {
		t.Fatalf("%s: got %q, want %q", src, got, want)
	}
}

// 1. A soft interrupt is caught by a JS catch block.
func TestInterruptCatchableCaughtByJS(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "soft-halt")
	runOK(t, r, `
var caught = null, after = false;
try { for (;;) {} } catch (e) { caught = (e instanceof Error) + ":" + e.name + ":" + e.message; }
after = true;
`)
	expectEval(t, r, `caught`, "true:InterruptError:soft-halt")
	expectEval(t, r, `String(after)`, "true")
}

const schedulerSrc = `
var ctx = 0, retry = false, handled = [], rendered = [];
function workLoop() { for (;;) {} }
function handleError(e) { handled.push(e.name); retry = false; }
function render(name, busy) {
	if (ctx !== 0) { throw new Error("already rendering"); }
	ctx = 1;
	do {
		try {
			if (busy) { workLoop(); }
			rendered.push(name);
		} catch (e) {
			handleError(e);
		}
	} while (retry);
	ctx = 0;
}
`

// 2. The React-like scheduler pattern recovers after a soft interrupt.
func TestInterruptCatchableSchedulerRecovers(t *testing.T) {
	r := jswani.New()
	runOK(t, r, schedulerSrc)
	catchableAt(r, 80*time.Millisecond, "halt")
	runOK(t, r, `render("a", true);`)
	expectEval(t, r, `ctx`, "0")
	expectEval(t, r, `handled.join(",")`, "InterruptError")
	runOK(t, r, `render("b", false);`)
	expectEval(t, r, `rendered.join(",")`, "b")
}

// 3. An uncaught soft interrupt reaches Go as *InterruptedError with the
// original value; finally blocks ran.
func TestInterruptCatchableUncaught(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "orig")
	err := runInterrupted(t, r, `
var log = [];
try { for (;;) {} } finally { log.push("f"); }
`)
	var ie *jswani.InterruptedError
	if !errors.As(err, &ie) || ie.Value() != "orig" {
		t.Fatalf("wrong error: %v", err)
	}
	expectEval(t, r, `log.join(",")`, "f")
}

// 4. catch and finally both run, in order.
func TestInterruptCatchableCatchThenFinally(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "x")
	runOK(t, r, `
var log = [];
try { for (;;) {} } catch (e) { log.push("c"); } finally { log.push("f"); }
log.push("done");
`)
	expectEval(t, r, `log.join(",")`, "c,f,done")
}

// 5. A script that swallows the soft interrupt and loops again is stopped
// by a second InterruptCatchable, which JS catch does not see.
func TestInterruptCatchableSwallowerDies(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 60*time.Millisecond, "t")
	catchableAt(r, 160*time.Millisecond, "t")
	start := time.Now()
	runInterrupted(t, r, `
var log = [];
while (true) {
	try { for (;;) {} } catch (e) { log.push(e.name); } finally { log.push("f"); }
}
`)
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("took too long: %v", el)
	}
	expectEval(t, r, `log.join(",")`, "InterruptError,f,f")
}

// 6. A finally block that loops forever during the hard unwind is
// abandoned by the third InterruptCatchable.
func TestInterruptCatchableThirdStageAbandonsFinally(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 60*time.Millisecond, "t")
	catchableAt(r, 160*time.Millisecond, "t")
	catchableAt(r, 260*time.Millisecond, "t")
	start := time.Now()
	runInterrupted(t, r, `
var inFinally = false;
try { for (;;) {} } catch (e) {}
try { for (;;) {} } finally { inFinally = true; for (;;) {} }
`)
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("took too long: %v", el)
	}
	expectEval(t, r, `String(inFinally)`, "true")
}

// 7. A plain Interrupt while a caught soft interrupt is looping
// escalates to the hard form.
func TestInterruptPlainEscalatesCaughtSoft(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 60*time.Millisecond, "t")
	plainAt(r, 160*time.Millisecond, "p")
	runInterrupted(t, r, `
var log = [];
while (true) {
	try { for (;;) {} } catch (e) { log.push(e.name); } finally { log.push("f"); }
}
`)
	expectEval(t, r, `log.join(",")`, "InterruptError,f,f")
}

// 8. Plain Interrupt stays uncatchable: the scheduler pattern is not
// rescued by catch (which is why InterruptCatchable exists).
func TestInterruptPlainSchedulerNotCaught(t *testing.T) {
	r := jswani.New()
	runOK(t, r, schedulerSrc)
	plainAt(r, 80*time.Millisecond, "halt")
	runInterrupted(t, r, `render("a", true);`)
	expectEval(t, r, `handled.length`, "0")
	expectEval(t, r, `ctx`, "1")
}

// 9. Async functions.
func TestInterruptCatchableAsync(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "async")
	runOK(t, r, `
var out = [];
async function a() {
	try { for (;;) {} } catch (e) { out.push("caught:" + e.name); }
	await null;
	out.push("after");
	return 1;
}
a().then(function (v) { out.push("res" + v); });
`)
	expectEval(t, r, `out.join(",")`, "caught:InterruptError,after,res1")

	r2 := jswani.New()
	catchableAt(r2, 80*time.Millisecond, "async2")
	runOK(t, r2, `
var rec = [];
async function b() { for (;;) {} }
b().catch(function (e) { rec.push(e.name); });
`)
	expectEval(t, r2, `rec.join(",")`, "InterruptError")
}

// 10. Generators.
func TestInterruptCatchableGenerator(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "gen")
	runOK(t, r, `
var out = [];
function* g() {
	try { for (;;) {} } catch (e) { out.push("g:" + e.name); }
	yield 1;
	return 2;
}
var it = g();
out.push(it.next().value);
out.push(it.next().value);
`)
	expectEval(t, r, `out.join(",")`, "g:InterruptError,1,2")

	r2 := jswani.New()
	catchableAt(r2, 80*time.Millisecond, "gen2")
	runOK(t, r2, `
var out = [];
function* h() { for (;;) {} }
try { h().next(); } catch (e) { out.push("outer:" + e.name); }
`)
	expectEval(t, r2, `out.join(",")`, "outer:InterruptError")
}

// 11. JS -> Go -> JS callback: the inner JS catches the soft interrupt.
func TestInterruptCatchableHostBoundary(t *testing.T) {
	r := jswani.New()
	if err := r.Set("callInner", func(cb jswani.Callable) (jswani.Value, error) {
		return cb(jswani.Undefined())
	}); err != nil {
		t.Fatal(err)
	}
	catchableAt(r, 80*time.Millisecond, "boundary")
	runOK(t, r, `
var result;
function inner() {
	try { for (;;) {} } catch (e) { return "inner:" + e.name; }
}
function outer() { result = callInner(inner) + "|outer-done"; }
outer();
`)
	expectEval(t, r, `result`, "inner:InterruptError|outer-done")
}

// 12. The stage state resets after a job: the next soft interrupt on the
// same runtime is soft again.
func TestInterruptCatchableStageResetsAfterJob(t *testing.T) {
	r := jswani.New()
	for i := 0; i < 2; i++ {
		catchableAt(r, 80*time.Millisecond, "again")
		runOK(t, r, `
var name = null;
try { for (;;) {} } catch (e) { name = e.name; }
`)
		expectEval(t, r, `name`, "InterruptError")
		runOK(t, r, `name = null;`)
	}
}

// 13. InterruptCatchable while idle interrupts the next run. The
// interrupt fires before the script's first instruction, so the
// script's own try/catch is not entered yet and the Go caller receives
// the InterruptedError, exactly as with a plain Interrupt requested
// before a run.
func TestInterruptCatchableWhileIdle(t *testing.T) {
	r := jswani.New()
	runOK(t, r, `var caught = false;`)
	r.InterruptCatchable("idle")
	err := runInterrupted(t, r, `
try { for (;;) {} } catch (e) { caught = true; }
`)
	var ie *jswani.InterruptedError
	if errors.As(err, &ie) && ie.Value() != "idle" {
		t.Fatalf("wrong interrupt value: %v", ie.Value())
	}
	expectEval(t, r, `caught`, "false")
}

// 14. A finally-thrown exception supersedes a SOFT interrupt (normal
// JS semantics for a catchable exception).
func TestInterruptCatchableSoftSupersededByFinallyThrow(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "soft")
	runOK(t, r, `
var caught = "";
try {
	try { for (;;) {} } finally { throw new Error("from-finally"); }
} catch (e) { caught = e.message; }
`)
	expectEval(t, r, `caught`, "from-finally")
}

// 15. A hard interrupt is not discarded by abrupt completions in a
// finally block: throw (case 14's hard counterpart is
// TestInterruptFinallyThrowSupersedes), return, or break.
func TestInterruptHardNotDiscardedByFinallyAbrupt(t *testing.T) {
	// return in finally
	r := jswani.New()
	plainAt(r, 80*time.Millisecond, "halt")
	runInterrupted(t, r, `
var out = [];
function f() {
	try { for (;;) {} } finally { return "returned"; }
}
out.push(f());
out.push("after");
`)
	expectEval(t, r, `out.length`, "0")

	// break in finally
	r2 := jswani.New()
	plainAt(r2, 80*time.Millisecond, "halt")
	runInterrupted(t, r2, `
var after = false;
while (true) {
	try { for (;;) {} } finally { break; }
}
after = true;
`)
	expectEval(t, r2, `after`, "false")
}

// 16. Two InterruptCatchable calls that accumulate before delivery
// (the job was stuck in a native call while the host's staged timers
// kept firing) are delivered hard, not soft.
func TestInterruptCatchableAccumulatedRequestsAreHard(t *testing.T) {
	r := jswani.New()
	if err := r.Set("spin", func() {
		end := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(end) {
		}
	}); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		r.InterruptCatchable("one")
		time.Sleep(50 * time.Millisecond)
		r.InterruptCatchable("two")
	}()
	runInterrupted(t, r, `
var caught = false, fin = 0;
try { spin(); for (;;) {} } catch (e) { caught = true; } finally { fin++; }
`)
	expectEval(t, r, `caught`, "false")
	expectEval(t, r, `fin`, "1")
}

// 17. The soft interrupt crosses a Go host boundary uncaught by the
// inner JS and is caught by the outer JS.
func TestInterruptCatchableCrossesHostBoundaryToOuterCatch(t *testing.T) {
	r := jswani.New()
	if err := r.Set("callInner", func(cb jswani.Callable) (jswani.Value, error) {
		return cb(jswani.Undefined())
	}); err != nil {
		t.Fatal(err)
	}
	catchableAt(r, 80*time.Millisecond, "boundary")
	runOK(t, r, `
var result;
function inner() { for (;;) {} }
function outer() {
	try { callInner(inner); result = "not-caught"; }
	catch (e) { result = "outer:" + e.name; }
}
outer();
`)
	expectEval(t, r, `result`, "outer:InterruptError")
}

// 18. Soft interrupt during a generator's resumed execution (after a
// yield) and during an async function's resumed execution (after an
// await): both are delivered with ordinary exception semantics.
func TestInterruptCatchableAfterResume(t *testing.T) {
	r := jswani.New()
	runOK(t, r, `
var out = [];
function* g() {
	yield 1;
	try { for (;;) {} } catch (e) { out.push("gen:" + e.name); }
	yield 2;
}
var it = g();
out.push(it.next().value);
`)
	catchableAt(r, 80*time.Millisecond, "gen-resume")
	runOK(t, r, `
out.push(it.next().value);
`)
	expectEval(t, r, `out.join(",")`, "1,gen:InterruptError,2")

	r2 := jswani.New()
	catchableAt(r2, 150*time.Millisecond, "async-resume")
	runOK(t, r2, `
var out = [];
async function a() {
	await null;
	try { for (;;) {} } catch (e) { out.push("async:" + e.name); }
	out.push("done");
}
a();
`)
	expectEval(t, r2, `out.join(",")`, "async:InterruptError,done")
}

// 19. After an uncaught soft interrupt ends a run abruptly, the stage
// state is reset: the next InterruptCatchable is soft again.
func TestInterruptCatchableStageResetsAfterAbrupt(t *testing.T) {
	r := jswani.New()
	catchableAt(r, 80*time.Millisecond, "first")
	runInterrupted(t, r, `for (;;) {}`)
	catchableAt(r, 80*time.Millisecond, "second")
	runOK(t, r, `
var name = null;
try { for (;;) {} } catch (e) { name = e.name; }
`)
	expectEval(t, r, `name`, "InterruptError")
}
