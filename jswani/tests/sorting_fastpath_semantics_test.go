package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestSortingFastPathSemantics pins the Array.prototype.sort / toSorted
// semantics that the Issue #171 snapshot fast path must preserve or, where
// noted, establish. The fast path applies to fully dense plain arrays
// (checkStdArrayObj): the elements are copied to a snapshot, sorted with
// slices.SortStableFunc using the existing arraySortCtx.sortCompare
// conversion rules, and written back (directly when the array is
// untouched, through the generic write-back otherwise).
//
// Cases marked SPEC CHANGE intentionally differ from the pre-#171
// in-place implementation and follow the spec's SortIndexedProperties
// snapshot semantics instead:
//   - a comparator exception leaves the array completely unmodified
//     (previously it stayed partially permuted);
//   - elements deleted by the comparator do not affect the result
//     (previously they turned into trailing holes);
//   - the comparator observes the original array throughout the sort
//     (previously it observed the partially sorted array);
//   - a comparator that shrinks the array via length no longer crashes
//     the process with a Go index-out-of-range panic (previously it did).
//
// Behaviours that are pinned as-is even where they deviate from the
// spec, because existing tests depend on them: a comparator returning
// -0 is treated as negative (see TestSortComparatorReturnValueNegZero).
func TestSortingFastPathSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- comparator path: basics ---
		{"cmpBasic", `
var a = [5, 3, 8, 1, 9, 2, 7];
a.sort(function (x, y) { return x - y; });
a.join(',');`, "1,2,3,5,7,8,9"},
		{"cmpDescending", `
var a = [5, 3, 8, 1, 9, 2, 7];
a.sort(function (x, y) { return y - x; });
a.join(',');`, "9,8,7,5,3,2,1"},
		{"cmpStable", `
var a = [];
for (var i = 0; i < 50; i++) a.push({ k: i % 5, id: i });
a.sort(function (x, y) { return x.k - y.k; });
var ok = true;
for (var i = 1; i < a.length; i++) {
  if (a[i].k === a[i - 1].k && a[i].id < a[i - 1].id) ok = false;
}
ok + '|' + a.length;`, "true|50"},
		{"cmpUndefinedLast", `
var a = [3, undefined, 1, undefined, 2];
var calls = 0;
a.sort(function (x, y) { calls++; if (x === undefined || y === undefined) throw new Error('cmp saw undefined'); return x - y; });
a.map(String).join(',') + '|' + a.length + '|' + (2 in a);`, "1,2,3,undefined,undefined|5|true"},
		{"cmpNaNIsZero", `
var a = [3, 1, 2];
a.sort(function (x, y) { return NaN; });
a.join(',');`, "3,1,2"},
		// Pinned current behaviour (not the spec): -0 from the
		// comparator is treated as a negative result.
		{"cmpNegZeroPinned", `
var a = [2, 1];
a.sort(function (a, b) { return a > b ? 0 : -0; });
a.join(',');`, "1,2"},
		{"cmpStringResult", `
var a = [2, 3, 1];
a.sort(function (x, y) { return x < y ? '-1' : '1'; });
a.join(',');`, "1,2,3"},
		{"cmpReentrant", `
var inner = [];
var a = [5, 1, 4, 2, 3];
a.sort(function (x, y) {
  var b = [y, x, 0];
  b.sort(function (p, q) { return q - p; });
  inner.push(b[2]);
  return x - y;
});
a.join(',') + ':' + (inner.length > 0);`, "1,2,3,4,5:true"},
		{"cmpLargeRandom", `
var seed = 987654321;
function next() { seed = (seed * 48271) % 2147483647; return seed; }
var a = [];
var sum = 0, sq = 0;
for (var i = 0; i < 5000; i++) { var v = next() % 1000; a.push(v); sum += v; sq += v * v; }
a.sort(function (x, y) { return x - y; });
var ok = a.length === 5000;
var s2 = 0, q2 = 0;
for (var i = 0; i < a.length; i++) { if (i > 0 && a[i - 1] > a[i]) ok = false; s2 += a[i]; q2 += a[i] * a[i]; }
ok + '|' + (s2 === sum) + '|' + (q2 === sq);`, "true|true|true"},

		// --- comparator path: mutation during sort (SPEC CHANGE) ---
		{"cmpThrowLeavesArrayUnchanged", `
var a = [5, 3, 8, 1, 9, 2, 7];
var n = 0, name = '';
try {
  a.sort(function (x, y) { if (++n === 4) throw new Error('boom'); return x - y; });
} catch (e) { name = e.message; }
name + '|' + a.join(',');`, "boom|5,3,8,1,9,2,7"},
		{"cmpDeleteDoesNotAffectResult", `
var a = [5, 3, 8, 1, 9, 2, 7, 4, 6, 0];
var n = 0;
a.sort(function (x, y) { if (++n === 3) { delete a[5]; delete a[6]; } return x - y; });
a.join(',') + '|' + a.length;`, "0,1,2,3,4,5,6,7,8,9|10"},
		{"cmpPushStaysAtEnd", `
var a = [4, 2, 5, 1, 3];
var n = 0;
a.sort(function (x, y) { if (++n === 2) { a.push(0); } return x - y; });
a.length + '|' + a.join(',');`, "6|1,2,3,4,5,0"},
		{"cmpShrinkDoesNotCrash", `
var a = [];
for (var i = 0; i < 100; i++) a.push(100 - i);
var n = 0;
a.sort(function (x, y) { if (++n === 5) { a.length = 3; } return x - y; });
var ok = a.length === 100;
for (var i = 1; i < a.length; i++) { if (a[i - 1] > a[i]) ok = false; }
[a.length, a[0], a[99], ok].join('|');`, "100|1|100|true"},
		{"cmpShrinkAndRegrowWritesAllBack", `
var a = [];
for (var i = 0; i < 100; i++) a.push(100 - i);
var n = 0;
a.sort(function (x, y) { if (++n === 5) { a.length = 3; a.push(1000); a.push(1001); } return x - y; });
var ok = a.length === 100;
for (var i = 1; i < a.length; i++) { if (a[i - 1] > a[i]) ok = false; }
[a.length, a[0], a[99], ok].join('|');`, "100|1|100|true"},
		{"cmpSpliceShrinkWritesAllBack", `
var a = [];
for (var i = 0; i < 100; i++) a.push(100 - i);
var n = 0;
a.sort(function (x, y) { if (++n === 5) { a.splice(0, 50); } return x - y; });
var ok = a.length === 100;
for (var i = 1; i < a.length; i++) { if (a[i - 1] > a[i]) ok = false; }
[a.length, a[0], a[99], ok].join('|');`, "100|1|100|true"},
		{"cmpObservesOriginalArray", `
var a = [3, 1, 2];
var seen = [];
a.sort(function (x, y) { seen.push(a.join('/')); return x - y; });
seen.every(function (s) { return s === '3/1/2'; }) + '|' + a.join(',');`, "true|1,2,3"},
		{"cmpFreezeThrowsOnWriteBack", `
var a = [3, 1, 2];
var name = '';
try {
  a.sort(function (x, y) { Object.freeze(a); return x - y; });
} catch (e) { name = e.name; }
name + '|' + a.join(',');`, "TypeError|3,1,2"},

		// --- default comparison path ---
		{"defaultNumbersAreStringOrdered", `
var a = [10, 9, 80, 100, 25];
a.sort();
a.join(',');`, "10,100,25,80,9"},
		{"defaultStringsUTF16Order", `
var a = ['b', 'A', 'a', 'B', 'ä', 'z'];
a.sort();
a.join(',');`, "A,B,a,b,z,ä"},
		{"defaultMixedPrimitives", `
var a = [10, '9', 80, true, null];
a.sort();
a.map(function (v) { return typeof v + ':' + String(v); }).join(',');`, "number:10,number:80,string:9,object:null,boolean:true"},
		{"defaultBigInts", `
var a = [10n, 9n, 80n];
a.sort();
a.join(',');`, "10,80,9"},
		{"defaultUndefinedDecorated", `
var a = [3, undefined, 10, 1];
a.sort();
a.map(String).join(',') + '|' + (3 in a);`, "1,10,3,undefined|true"},
		// Objects are not decoratable: their toString must run on
		// every comparison (the spec's SortCompare converts each
		// time), never just once per element.
		{"defaultObjectToStringPerComparison", `
var calls = 0;
var a = [];
for (var i = 0; i < 10; i++) {
  (function (k) {
    a.push({ toString: function () { calls++; return 'k' + (9 - k); } });
  })(i);
}
a.sort();
(calls >= 15) + '|' + a.map(String).join(',');`, "true|k0,k1,k2,k3,k4,k5,k6,k7,k8,k9"},
		{"defaultObjectsUseToString", `
var a = [{ toString: function () { return 'pear'; } }, { toString: function () { return 'apple'; } }, { toString: function () { return 'plum'; } }];
a.sort();
a.map(String).join(',');`, "apple,pear,plum"},
		{"defaultUndefinedAndHoles", `
var a = [3, undefined, , 1, undefined, 2];
a.sort();
var parts = [];
for (var i = 0; i < a.length; i++) parts.push(i in a ? String(a[i]) : 'HOLE');
parts.join(',');`, "1,2,3,undefined,undefined,HOLE"},

		// --- non-fast-path receivers keep generic behaviour ---
		{"frozenThrows", `
var out = [];
var a = Object.freeze([3, 1, 2]);
try { a.sort(); out.push('no-throw'); } catch (e) { out.push(e.name); }
var b = Object.freeze([3, 1, 2]);
try { b.sort(function (x, y) { return x - y; }); out.push('no-throw'); } catch (e) { out.push(e.name); }
out.join('|') + '|' + a.join(',');`, "TypeError|TypeError|3,1,2"},
		{"nonWritableElementThrows", `
var a = [3, 1, 2];
Object.defineProperty(a, '1', { value: 1, writable: false });
var name = '';
try { a.sort(); } catch (e) { name = e.name; }
name;`, "TypeError"},
		{"sealedSorts", `
var a = Object.seal([3, 1, 2]);
a.sort();
a.join(',');`, "1,2,3"},
		{"arrayLikeObject", `
var o = { 0: 3, 1: 1, 2: 2, length: 3 };
Array.prototype.sort.call(o, function (x, y) { return x - y; });
[o[0], o[1], o[2], o.length].join('|');`, "1|2|3|3"},
		{"sparseArraySort", `
var a = [3, , 1, , 2];
a.sort(function (x, y) { return x - y; });
var parts = [];
for (var i = 0; i < a.length; i++) parts.push(i in a ? String(a[i]) : 'HOLE');
parts.join(',') + '|' + a.length;`, "1,2,3,HOLE,HOLE|5"},
		{"protoIndexedProperty", `
Object.defineProperty(Array.prototype, '2', { value: 999, configurable: true });
var a = [3, , 1];
a.sort();
var res = [a.length, a[0], a[1], a[2], (2 in a), a.hasOwnProperty(2)].join('|');
delete Array.prototype[2];
res;`, "3|1|3|999|true|false"},

		{"cmpReentrantToSortedDefault", `
var a = [5, 1, 4, 2, 3];
a.sort(function (x, y) {
  var b = [30, 4, 100].toSorted();
  if (b.join(',') !== '100,30,4') throw new Error('inner toSorted wrong: ' + b);
  return x - y;
});
a.join(',');`, "1,2,3,4,5"},
		{"repeatedSortsBufferReuse", `
var out = [];
var sizes = [3, 1000, 5, 500, 0, 1, 2000, 17];
for (var s = 0; s < sizes.length; s++) {
  var n = sizes[s];
  var a = [];
  for (var i = 0; i < n; i++) a.push(n - i);
  a.sort(function (x, y) { return x - y; });
  var ok = a.length === n;
  for (var i = 1; i < n; i++) { if (a[i - 1] > a[i]) ok = false; }
  var b = [];
  for (var i = 0; i < n; i++) b.push(String(n - i));
  b.sort();
  for (var i = 1; i < n; i++) { if (b[i - 1] > b[i]) ok = false; }
  out.push(ok);
}
out.join(',');`, "true,true,true,true,true,true,true,true"},

		// --- toSorted ---
		// The decorated-entry buffer is pooled per Runtime and must be
		// cleared when returned (putSortEntries): takeSortEntries
		// leaves the key slots of undefined values untouched, so a
		// stale key from a previous sort in the same Runtime would
		// otherwise leak into the ordering of undefined, which must
		// always sort after every defined value.
		{"defaultDecoratedBufferReuseUndefinedFirst", `
var a = [9, 1];
a.sort();
var b = [undefined, 5];
b.sort();
b.map(String).join(',');`, "5,undefined"},
		{"defaultDecoratedBufferReuseUndefinedMiddle", `
var a = [30, 10, 20];
a.sort();
var b = [7, undefined, 42];
b.sort();
b.map(String).join(',') + '|' + b.length;`, "42,7,undefined|3"},
		// When the comparator changed the array's shape (here: it
		// turned index 1 into an accessor), the write-back goes
		// through the generic path and must write the sorted items
		// back in ascending index order: the setter installed by the
		// comparator observes index 0 already holding its sorted
		// value and index 2 still holding its original value.
		{"cmpWriteBackAscendingOrderObservedBySetter", `
var a = [30, 10, 20];
var observed = '';
var installed = false;
a.sort(function (x, y) {
  if (!installed) {
    installed = true;
    Object.defineProperty(a, '1', {
      configurable: true,
      enumerable: true,
      set: function (v) { observed = a[0] + '|' + a[2] + '|' + v; }
    });
  }
  return x - y;
});
observed;`, "10|20|20"},

		{"toSortedDoesNotMutate", `
var a = [3, 1, 2];
var b = a.toSorted(function (x, y) { return x - y; });
a.join(',') + '|' + b.join(',');`, "3,1,2|1,2,3"},
		{"toSortedDefaultStringOrder", `
var a = [10, 9, 80];
var b = a.toSorted();
b.join(',');`, "10,80,9"},
		{"toSortedThrowLeavesSource", `
var a = [2, 1];
var name = '';
try {
  a.toSorted(function (x, y) { throw new Error('nope'); });
} catch (e) { name = e.message; }
name + '|' + a.join(',');`, "nope|2,1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := v.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
