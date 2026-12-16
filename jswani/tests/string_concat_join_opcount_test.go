//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringConcatJoinPreallocOpCount proves the Issue #173 join
// preallocation pass actually executes for a dense array of plain
// strings, and does not execute when an element is not a plain string
// (the builder then grows through the writes as before).
func TestStringConcatJoinPreallocOpCount(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()

	// All elements are plain strings (plus null/undefined, which
	// contribute nothing): the preallocation pass must fire once.
	if _, err := r.RunString(`
var a = ['aa', 'bb', null, undefined, 'cc'];
a.join('--');`); err != nil {
		t.Fatal(err)
	}
	if n := jswani.JoinPreallocCount(); n != 1 {
		t.Fatalf("JoinPreallocCount() = %d, want 1 (all-string dense join preallocates)", n)
	}

	// A numeric element disqualifies the pass: no user code may run
	// during preallocation, and a number's string length is only known
	// after conversion, so the join must fall back to growing writes.
	if _, err := r.RunString(`
var b = ['aa', 42, 'cc'];
b.join('--');`); err != nil {
		t.Fatal(err)
	}
	if n := jswani.JoinPreallocCount(); n != 1 {
		t.Fatalf("JoinPreallocCount() = %d, want 1 (mixed-type join must not preallocate)", n)
	}

	// A String object element is not a plain string: the pass must
	// not fire for it either.
	if _, err := r.RunString(`
var c = ['aa', new String('bb')];
c.join('--');`); err != nil {
		t.Fatal(err)
	}
	if n := jswani.JoinPreallocCount(); n != 1 {
		t.Fatalf("JoinPreallocCount() = %d, want 1 (String object element must not preallocate)", n)
	}

	// Unicode string elements do qualify: the pass fires and grows
	// the builder's unicode side.
	if _, err := r.RunString(`
var d = ['あ', 'い', 'う'];
d.join('--');`); err != nil {
		t.Fatal(err)
	}
	if n := jswani.JoinPreallocCount(); n != 2 {
		t.Fatalf("JoinPreallocCount() = %d, want 2 (unicode dense join preallocates)", n)
	}
}

// TestStringConcatJoinPreallocSkipsWrappedLengths proves the pass
// does not fire when the recorded string lengths cannot be trusted:
// repeated rope doubling wraps a concatString's length field (it can
// go negative) without allocating the bytes, and two such lengths
// can sum back into the range a naive total check would accept. The
// join itself must still fail with the usual RangeError when the
// write loop flattens the first element.
func TestStringConcatJoinPreallocSkipsWrappedLengths(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()

	v, err := r.RunString(`
var p = [];
var cur = "a".repeat(64);
p.push(cur);
for (var i = 1; i <= 56; i++) { cur = cur + cur; p.push(cur); }
var t = p[56];
for (var i = 55; i >= 0; i--) t = t + p[i];
t = t + "a".repeat(63);
var neg = "a" + t; // recorded length is negative (wrapped)
var out;
try { [neg, neg].join(p[22]); out = "no-throw"; } catch (e) { out = e.name; }
out;`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "RangeError" {
		t.Fatalf("join of wrapped-length ropes = %q, want RangeError", got)
	}
	if n := jswani.JoinPreallocCount(); n != 0 {
		t.Fatalf("JoinPreallocCount() = %d, want 0 (wrapped lengths must skip preallocation)", n)
	}
}
