package tests

// Tests for interrupt unwinding through 'finally' blocks
// (asagao-browser Issue #814, plan 1). An interrupt must remain
// uncatchable, but finally blocks execute while it unwinds so that
// libraries (e.g. React's scheduler) can restore internal state.

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kujirahand/jswani-go/jswani"
)

func interruptAfter(r *jswani.Runtime, d time.Duration, v interface{}) {
	time.AfterFunc(d, func() { r.Interrupt(v) })
}

func runInterrupted(t *testing.T, r *jswani.Runtime, src string) error {
	t.Helper()
	_, err := r.RunString(src)
	if err == nil {
		t.Fatal("expected an InterruptedError, got nil")
	}
	var ie *jswani.InterruptedError
	if !errors.As(err, &ie) {
		t.Fatalf("expected InterruptedError, got %T: %v", err, err)
	}
	return err
}

func evalString(t *testing.T, r *jswani.Runtime, src string) string {
	t.Helper()
	v, err := r.RunString(src)
	if err != nil {
		t.Fatalf("eval %q: %v", src, err)
	}
	return v.String()
}

// The #814 acceptance case in miniature: a scheduler-like render
// function sets a "working" flag under try and clears it in finally.
// After an interrupt mid-render, a later, unrelated render must work.
func TestInterruptFinallyRestoresSchedulerState(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "halt")
	runInterrupted(t, r, `
var state = { working: false, rendered: [] };
function render(name, busy) {
	if (state.working) { throw new Error("327-like: already working"); }
	state.working = true;
	try {
		if (busy) { for (;;) {} }
		state.rendered.push(name);
	} finally {
		state.working = false;
	}
}
render("A", true);
`)
	if got := evalString(t, r, `state.working`); got != "false" {
		t.Fatalf("working flag not restored by finally: %s", got)
	}
	if got := evalString(t, r, `render("B", false); state.rendered.join(",")`); got != "B" {
		t.Fatalf("render after interrupt failed: %s", got)
	}
}

func TestInterruptFinallyRunsAndCatchDoesNotCatch(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "halt")
	err := runInterrupted(t, r, `
var log = [];
try {
	try {
		for (;;) {}
	} catch (e) {
		log.push("catch-ran");
	} finally {
		log.push("finally-ran");
	}
} catch (e) {
	log.push("outer-catch-ran");
}
`)
	if !strings.Contains(err.Error(), "halt") {
		t.Fatalf("interrupt value lost: %v", err)
	}
	if got := evalString(t, r, `log.join(",")`); got != "finally-ran" {
		t.Fatalf("catch must not run, finally must: log=%q", got)
	}
}

func TestInterruptNestedFinallyOrder(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "halt")
	runInterrupted(t, r, `
var log = [];
function inner() {
	try { for (;;) {} } finally { log.push("inner"); }
}
function outer() {
	try { inner(); } finally { log.push("outer"); }
}
outer();
`)
	if got := evalString(t, r, `log.join(",")`); got != "inner,outer" {
		t.Fatalf("nested finally order wrong: %q", got)
	}
}

func TestInterruptFinallyOnlyStatement(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "halt")
	runInterrupted(t, r, `
var ran = 0;
try { for (;;) {} } finally { ran++; }
`)
	if got := evalString(t, r, `ran`); got != "1" {
		t.Fatalf("finally-only statement did not run: ran=%s", got)
	}
}

// An exception thrown from inside a finally block must NOT supersede
// a hard interrupt: a host abort is not a JS exception, so the
// finally-thrown exception is discarded and the interrupt keeps
// unwinding (the outer catch does not run). The runtime stays usable:
// a later interrupt still unwinds through finally blocks.
func TestInterruptFinallyThrowSupersedes(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "halt")
	runInterrupted(t, r, `
var caught = "";
try {
	try { for (;;) {} } finally { throw new Error("from-finally"); }
} catch (e) { caught = e.message; }
`)
	if got := evalString(t, r, `caught`); got != "" {
		t.Fatalf("finally-thrown error must not supersede a hard interrupt: caught=%q", got)
	}
	// The discarded exception must not poison later interrupts.
	interruptAfter(r, 100*time.Millisecond, "halt2")
	runInterrupted(t, r, `
var ran = 0;
try { for (;;) {} } finally { ran++; }
`)
	if got := evalString(t, r, `ran`); got != "1" {
		t.Fatalf("second interrupt did not run finally: ran=%s", got)
	}
}

// A finally block that itself never finishes is abandoned when the
// host interrupts a second time.
func TestInterruptSecondInterruptAbandonsFinally(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "first")
	interruptAfter(r, 400*time.Millisecond, "second")
	start := time.Now()
	err := runInterrupted(t, r, `
var stage = "body";
try { for (;;) {} } finally { stage = "finally"; for (;;) {} }
`)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("second interrupt did not abandon the finally block (took %v)", elapsed)
	}
	var ie *jswani.InterruptedError
	if errors.As(err, &ie) && ie.Value() != "second" {
		t.Fatalf("expected the second interrupt to surface, got %v", ie.Value())
	}
	if got := evalString(t, r, `stage`); got != "finally" {
		t.Fatalf("finally should have started: stage=%q", got)
	}
}

// The unwinding crosses a Go host-function boundary: JS calls a Go
// function, which calls back into a JS function that is interrupted.
// Both the inner and the outer finally blocks run.
func TestInterruptFinallyAcrossHostBoundary(t *testing.T) {
	r := jswani.New()
	if err := r.Set("callInner", func(cb jswani.Callable) (jswani.Value, error) {
		return cb(jswani.Undefined())
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`
var log = [];
function inner() {
	try { for (;;) {} } finally { log.push("inner-finally"); }
}
function outer() {
	try { callInner(inner); } finally { log.push("outer-finally"); }
}
`); err != nil {
		t.Fatal(err)
	}
	interruptAfter(r, 100*time.Millisecond, "boundary")
	runInterrupted(t, r, `outer();`)
	if got := evalString(t, r, `log.join(",")`); got != "inner-finally,outer-finally" {
		t.Fatalf("host boundary unwinding wrong: %q", got)
	}
}

// Interrupt in the synchronous part of an async function (before any
// await) and inside a generator body: finally blocks run in both.
func TestInterruptFinallyAsyncAndGenerator(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "async")
	runInterrupted(t, r, `
var log = [];
async function f() {
	try { for (;;) {} } finally { log.push("async-finally"); }
}
f();
`)
	if got := evalString(t, r, `log.join(",")`); got != "async-finally" {
		t.Fatalf("async finally did not run: %q", got)
	}

	r2 := jswani.New()
	interruptAfter(r2, 100*time.Millisecond, "gen")
	runInterrupted(t, r2, `
var log = [];
function* g() {
	try { for (;;) {} yield 1; } finally { log.push("gen-finally"); }
}
var it = g();
it.next();
`)
	if got := evalString(t, r2, `log.join(",")`); got != "gen-finally" {
		t.Fatalf("generator finally did not run: %q", got)
	}
}

// Interrupt inside a JS function invoked directly from Go (Callable):
// finally runs and the Go caller still gets the InterruptedError.
func TestInterruptFinallyCallableFromGo(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
var log = [];
function f() {
	try { for (;;) {} } finally { log.push("fn-finally"); }
}
f;
`)
	if err != nil {
		t.Fatal(err)
	}
	fn, ok := jswani.AssertFunction(v)
	if !ok {
		t.Fatal("not a function")
	}
	interruptAfter(r, 100*time.Millisecond, "callable")
	if _, err := fn(jswani.Undefined()); err == nil {
		t.Fatal("expected InterruptedError from Callable")
	} else {
		var ie *jswani.InterruptedError
		if !errors.As(err, &ie) {
			t.Fatalf("expected InterruptedError, got %T: %v", err, err)
		}
	}
	if got := evalString(t, r, `log.join(",")`); got != "fn-finally" {
		t.Fatalf("callable finally did not run: %q", got)
	}
}

// Without any try/finally the behaviour is unchanged.
func TestInterruptWithoutFinallyUnchanged(t *testing.T) {
	r := jswani.New()
	interruptAfter(r, 100*time.Millisecond, "plain")
	err := runInterrupted(t, r, `for (;;) {}`)
	var ie *jswani.InterruptedError
	if errors.As(err, &ie) && ie.Value() != "plain" {
		t.Fatalf("wrong interrupt value: %v", ie.Value())
	}
}
