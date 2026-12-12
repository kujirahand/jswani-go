package jswani

import (
	"fmt"
	"testing"
)

// arrayElemScripts exercise element reads and writes for every kind of
// receiver, index and value that leaves the fast paths of round 25
// (Issue #90): holes, prototype elements and accessors, non-arrays,
// out-of-range, negative, fractional and non-number indices, frozen
// arrays, and arrays made by new Array(n).
var arrayElemScripts = []string{
	// The swap loop of fannkuch-redux and the sieve of nsieve.
	`(function () {
		function swap(perm, k) { var k2 = (k + 1) >> 1, i; for (i = 0; i < k2; i++) { var tmp = perm[i]; perm[i] = perm[k - i]; perm[k - i] = tmp; } return perm.join(); }
		function sieve(m) { var f = new Array(m + 1), i, k, c = 0; for (i = 2; i <= m; i++) { f[i] = true; } for (i = 2; i <= m; i++) { if (f[i]) { for (k = i + i; k <= m; k += i) { f[k] = false; } c++; } } return c; }
		return swap([0, 1, 2, 3, 4, 5], 5) + " " + sieve(5000) + " " + sieve(120000);
	})()`,
}

func init() {
	recvs := []string{
		`[10, 20, 30, 40]`, `[10, , 30]`, `new Array(4)`, `new Array(100001)`, `[]`,
		`Object.freeze([10, 20, 30])`, `"abcd"`, `{0: "o0", 1: "o1", length: 2}`,
		`new Int8Array([1, 2, 3])`, `(function () { return arguments; })(7, 8, 9)`,
		`(function () { var a = [10, 20, 30]; Object.defineProperty(a, 1, {get: function () { log += "g"; return 99; }, set: function (v) { log += "s" + v; }}); return a; })()`,
	}
	idxs := []string{"0", "1", "2", "-1", "1.5", "4", "'1'", "null", "undefined", "2n", "{valueOf: function () { log += 'v'; return 1; }}"}
	for _, r := range recvs {
		for _, k := range idxs {
			arrayElemScripts = append(arrayElemScripts, fmt.Sprintf(`
			var log = "";
			Object.defineProperty(Array.prototype, 3, {get: function () { log += "P"; return "proto"; }, set: function (v) { log += "S" + v; }, configurable: true});
			(function () {
				function rd(a, k) { return a[k]; }
				function rdSum(a, k) { var d = 1; return a[k + d]; }
				function wr(a, k, v) { a[k] = v; return a[k]; }
				function wrSub(a, k, v) { var d = 1; a[k - d] = v; return a[k - d]; }
				function wrStrict(a, k, v) { "use strict"; a[k] = v; return a[k]; }
				var out = [];
				[rd, rdSum, wr, wrSub, wrStrict].forEach(function (f) {
					var a = %s, k = %s;
					try { out.push(f.name + " " + String(f(a, k, "x")) + " " + String(f(a, k, "y")) + " " + String(a[0]) + String(a[1]) + String(a[2]) + String(a[3])); }
					catch (e) { out.push(f.name + " " + e.name); }
				});
				delete Array.prototype[3];
				return out.join("\n") + "\n" + log;
			})()`, r, k))
		}
	}
}

func arrayElemRun(t *testing.T, src string, on bool) string {
	t.Helper()
	defer func(a, b, c bool) { enableRegElem, enableSetElemFast, enableArrayPrealloc = a, b, c }(enableRegElem, enableSetElemFast, enableArrayPrealloc)
	enableRegElem, enableSetElemFast, enableArrayPrealloc = on, on, on
	return regOpsRun(t, src, true)
}

func TestArrayElemDifferential(t *testing.T) {
	for i, src := range arrayElemScripts {
		off, on := arrayElemRun(t, src, false), arrayElemRun(t, src, true)
		if off != on {
			line, a, b := firstDiffLine(off, on)
			t.Errorf("script %d differs at line %d:\noff: %s\non:  %s\nscript:\n%s", i, line, a, b, src)
		}
	}
}

func TestArrayElemEmitted(t *testing.T) {
	p, err := Compile("elem.js", `(function () {
		function f(perm, k) { var i = 0, tmp = perm[i]; perm[i] = perm[k - i]; perm[k - i] = tmp; return perm[k + 1]; }
		return f([1, 2, 3], 1);
	})()`, false)
	if err != nil {
		t.Fatal(err)
	}
	var gets, sets int
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*regGetElem); ok {
				gets++
			}
			if _, ok := ins.(*regSetElem); ok {
				sets++
			}
		}
	})
	// perm[k - i] and perm[k + 1] are reads (perm[i] is a getElemLocal);
	// perm[k - i] = tmp is the one write with register operands only.
	if gets != 2 || sets != 1 {
		t.Fatalf("regGetElem=%d, regSetElem=%d", gets, sets)
	}
}

// new Array(n) reserves capacity without materializing holes only up to arrayPreallocMax.
func TestArrayPrealloc(t *testing.T) {
	r := New()
	for _, c := range []struct {
		n    int
		want int
	}{{0, 0}, {5, 5}, {arrayPreallocMax, arrayPreallocMax}, {arrayPreallocMax + 1, 0}} {
		v, err := r.RunString(fmt.Sprintf("new Array(%d)", c.n))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := asObject(v)
		a := o.self.(*arrayObject)
		if len(a.values) != 0 || cap(a.values) != c.want || a.length != uint32(c.n) || a.objCount != 0 {
			t.Errorf("new Array(%d): len(values)=%d cap(values)=%d length=%d objCount=%d", c.n, len(a.values), cap(a.values), a.length, a.objCount)
		}
	}
}

// A high isolated write must still take the sparse path. Otherwise even a
// single property makes Object.keys scan the entire preallocated backing store.
func TestArrayPreallocPreservesSparseGrowth(t *testing.T) {
	r := New()
	v, err := r.RunString(`var a = new Array(100000); a[99999] = 1; a`)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := asObject(v)
	if _, ok := o.self.(*sparseArrayObject); !ok {
		t.Fatalf("isolated write stayed dense: %T", o.self)
	}
	keys, err := r.RunString(`JSON.stringify([a.length, Object.keys(a), a[99999], 0 in a])`)
	if err != nil {
		t.Fatal(err)
	}
	if got := keys.String(); got != `[100000,["99999"],1,false]` {
		t.Fatal(got)
	}
}
