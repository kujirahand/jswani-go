package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

func runPushScript(t *testing.T, src string) jswani.Value {
	t.Helper()
	r := jswani.New()
	v, err := r.RunString(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return v
}

func TestArrayPushBasic(t *testing.T) {
	v := runPushScript(t, `
var a = [1, 2];
var r1 = a.push(3);
var r2 = a.push(4, 5, 6);
var e = [];
var r3 = e.push('x');
var r4 = e.push();
[r1, r2, r3, r4, a.length, a.join(','), e.length, e[0]].join('|');
`)
	if got, want := v.String(), "3|6|1|1|6|1,2,3,4,5,6|1|x"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArrayPushRespectsProtoSetter(t *testing.T) {
	v := runPushScript(t, `
var calls = [];
Object.defineProperty(Array.prototype, '2', {
  set: function (x) { calls.push(x); },
  configurable: true
});
var a = [0, 1];
var n;
try {
  n = a.push('v');
} finally {
  delete Array.prototype[2];
}
[calls.join(','), a.hasOwnProperty('2'), n, a.length].join('|');
`)
	// The setter runs and no own property is created; length is still advanced by push.
	if got, want := v.String(), "v|false|3|3"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArrayPushFrozenThrows(t *testing.T) {
	v := runPushScript(t, `
var a = Object.freeze([1, 2]);
var name = 'none';
try { a.push(3); } catch (e) { name = e.constructor.name; }
name + '|' + a.length;
`)
	if got, want := v.String(), "TypeError|2"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArrayPushArrayLike(t *testing.T) {
	v := runPushScript(t, `
var o = {length: 1, 1: 'x'};
var n = Array.prototype.push.call(o, 'a', 'b');
[n, o.length, o[0], o[1], o[2]].join('|');
`)
	if got, want := v.String(), "3|3||a|b"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArrayPushLong(t *testing.T) {
	v := runPushScript(t, `
var a = [];
for (var i = 0; i < 5000; i++) { a.push(i * 2); }
[a.length, a[0], a[4999]].join('|');
`)
	if got, want := v.String(), "5000|0|9998"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArrayPushAfterSparseConversion(t *testing.T) {
	v := runPushScript(t, `
var a = [];
a[100000] = 1;
var n = a.push(2);
[n, a.length, a[100000], a[100001]].join('|');
`)
	if got, want := v.String(), "100002|100002|1|2"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestArrayPushSetterThrowsMidway(t *testing.T) {
	v := runPushScript(t, `
var a = [1, 2];
Object.defineProperty(Array.prototype, "3", {
  configurable: true,
  set: function (v) { throw new RangeError("boom"); }
});
var err = 'none';
try { a.push(3, 4); } catch (e) { err = e.constructor.name; }
delete Array.prototype["3"];
[err, a.length, a[2], "3" in a].join('|');
`)
	if got, want := v.String(), "RangeError|3|3|false"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
