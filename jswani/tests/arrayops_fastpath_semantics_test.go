package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestArrayOpsFastPathSemantics pins the Array semantics that the Issue #156
// fast paths must preserve: a dense-append fast path in push, direct fills
// of preallocated storage in fill, direct result construction in
// slice/splice/concat/flat/filter, a hoisted plain-descriptor return in
// defineOwnProperty, and numeric indexOf/includes loops. The cases are
// chosen to fall off the fast paths in specific ways (prototype setters and
// indexed prototype properties, frozen/non-extensible arrays, holes,
// species constructors returning pre-shaped arrays, callback mutation) and
// must behave exactly like the generic paths.
func TestArrayOpsFastPathSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- push ---
		// An indexed data property on Array.prototype is shadowed by an
		// own property when pushing past it.
		{"pushProtoDataShadow", `
Array.prototype[2] = 'P';
var a = [0, 1];
var n = a.push('v');
var res = [n, a[2], a.hasOwnProperty('2'), a.length].join('|');
delete Array.prototype[2];
res;`, "3|v|true|3"},
		// An indexed setter on Array.prototype at the append position
		// must intercept the push: the setter runs, no own element is
		// created, and push still advances the length itself.
		{"pushProtoSetter", `
var seen = [];
Object.defineProperty(Array.prototype, '2', { set: function (v) { seen.push(v); }, configurable: true });
var a = [1, 2];
a.push(99);
var res = [seen.join(','), a.length, (2 in a), a.hasOwnProperty('2')].join('|');
delete Array.prototype[2];
res;`, "99|3|true|false"},
		// Push on a frozen array must throw (length is not writable).
		{"pushFrozenThrows", `
var a = Object.freeze([1, 2]);
var out;
try { a.push(3); out = 'no-throw'; } catch (e) { out = e.name; }
out + '|' + a.length;`, "TypeError|2"},
		// Push on a non-extensible array must throw.
		{"pushNonExtensibleThrows", `
var a = Object.preventExtensions([1, 2]);
var out;
try { a.push(3); out = 'no-throw'; } catch (e) { out = e.name; }
out + '|' + a.length;`, "TypeError|2"},
		// Push appends after trailing holes without filling them.
		{"pushAfterHoles", `
var a = [1, , 3];
var n = a.push(4);
[n, a.length, a[3], (1 in a), a[0]].join('|');`, "4|4|4|false|1"},
		// Push onto a long preallocated (all-holes) array converts to
		// sparse storage, exactly like the generic path.
		{"pushOntoPreallocSparse", `
var a = new Array(5000);
a.push(1);
[a.length, a[5000], (4999 in a), (5000 in a)].join('|');`, "5001|1|false|true"},
		// Multi-argument push onto a preallocated array.
		{"pushMultiOntoPrealloc", `
var a = new Array(3);
var n = a.push(10, 20);
[n, a.length, a[3], a[4], (0 in a)].join('|');`, "5|5|10|20|false"},
		// Push on an array that already holds an accessor element must
		// not disturb it (the append slot itself is fresh).
		{"pushWithAccessorElement", `
var a = [1, 2];
Object.defineProperty(a, '0', { get: function () { return 42; }, configurable: true });
var n = a.push(3);
[n, a[0], a[2], a.length].join('|');`, "3|42|3|3"},

		// --- defineOwnProperty with a plain data descriptor ---
		{"definePlainIndexOnArray", `
var a = [1, 2];
Object.defineProperty(a, '5', { value: 42, writable: true, enumerable: true, configurable: true });
[a.length, a[5], Object.keys(a).join(','), (2 in a)].join('|');`, "6|42|0,1,5|false"},
		{"definePlainOverwritesValue", `
var a = [1, 2];
Object.defineProperty(a, '0', { value: 9, writable: true, enumerable: true, configurable: true });
a.join(',');`, "9,2"},
		{"definePlainOnFrozenThrows", `
var a = Object.freeze([1, 2]);
var out;
try { Object.defineProperty(a, '0', { value: 9, writable: true, enumerable: true, configurable: true }); out = 'no-throw'; }
catch (e) { out = e.name; }
out + '|' + a[0];`, "TypeError|1"},
		{"definePlainNonExtensibleThrows", `
var a = Object.preventExtensions([1, 2]);
var out;
try { Object.defineProperty(a, '2', { value: 9, writable: true, enumerable: true, configurable: true }); out = 'no-throw'; }
catch (e) { out = e.name; }
out + '|' + a.length;`, "TypeError|2"},
		// A descriptor that is plain except for configurable:false must
		// NOT be stored as a bare value: the non-configurable attribute
		// has to survive (descriptor reads configurable:false and a
		// redefinition that flips it is rejected).
		{"definePlainExceptConfigurable", `
var a = [1, 2];
Object.defineProperty(a, '0', { value: 9, writable: true, enumerable: true, configurable: false });
var d = Object.getOwnPropertyDescriptor(a, '0');
var out;
try { Object.defineProperty(a, '0', { value: 10, writable: true, enumerable: true, configurable: true }); out = 'no-throw'; }
catch (e) { out = e.name; }
[a[0], d.configurable, out].join('|');`, "9|false|TypeError"},
		// Redefining an existing non-configurable property with a plain
		// descriptor must still be rejected.
		{"definePlainOverNonConfigurable", `
var a = [1, 2];
Object.defineProperty(a, '0', { value: 1, writable: false, enumerable: true, configurable: false });
var out;
try { Object.defineProperty(a, '0', { value: 2, writable: true, enumerable: true, configurable: true }); out = 'no-throw'; }
catch (e) { out = e.name; }
out + '|' + a[0];`, "TypeError|1"},

		// --- slice / splice result construction ---
		{"sliceBasic", `
[1, 2, 3, 4].slice(1, 3).join(',') + '|' + [1, 2, 3].slice().join(',');`, "2,3|1,2,3"},
		{"sliceNegativeAndEmpty", `
var a = [1, 2, 3, 4];
[a.slice(-2).join(','), a.slice(2, 1).length, a.slice(10).length].join('|');`, "3,4|0|0"},
		// A species constructor returning a pre-shaped array (length set,
		// extra elements) must keep the generic result: only the copied
		// range is defined, the preset length survives.
		{"sliceSpeciesPreshaped", `
function C(n) { var a = [9, 9, 9, 9]; return a; }
Object.defineProperty(C, Symbol.species, { get: function () { return C; } });
var src = [1, 2, 3];
Object.defineProperty(src, 'constructor', { value: C });
var out = src.slice(0, 2);
[out.length, out.join(',')].join('|');`, "4|1,2,9,9"},
		// A subclass species produces a subclass instance with the
		// copied elements.
		{"sliceSubclassSpecies", `
class Sub extends Array {}
var s = Sub.from([1, 2, 3, 4]);
var out = s.slice(1, 3);
[(out instanceof Sub), out.join(','), out.length].join('|');`, "true|2,3|2"},
		{"spliceBasic", `
var a = [1, 2, 3, 4, 5];
var del = a.splice(1, 2);
[del.join(','), a.join(','), del.length, a.length].join('|');`, "2,3|1,4,5|2|3"},
		{"spliceInsertOnly", `
var a = [1, 2, 3];
var del = a.splice(1, 0, 'x', 'y');
[del.length, a.join(',')].join('|');`, "0|1,x,y,2,3"},
		{"spliceSpeciesPreshaped", `
function C(n) { var a = [9, 9, 9, 9]; return a; }
Object.defineProperty(C, Symbol.species, { get: function () { return C; } });
var src = [1, 2, 3, 4];
Object.defineProperty(src, 'constructor', { value: C });
var del = src.splice(1, 2);
[del.length, del.join(','), src.join(',')].join('|');`, "2|2,3|1,4"},
		// A species constructor that shrinks the source before
		// returning must not let the direct copy read past the
		// source's new storage: indices deleted by the constructor
		// stay holes in the result.
		{"sliceSpeciesShrinksSource", `
var a = [1, 2, 3, 4];
a.constructor = {[Symbol.species]: function (n) { delete a[3]; delete a[2]; a.length = 2; return new Array(n); }};
var r = a.slice(0, 4);
[r.length, r.join(','), (2 in r)].join('|');`, "4|1,2,,|false"},
		// Same for splice: the result keeps the pre-shrink length
		// with holes, and the source ends up empty.
		{"spliceSpeciesShrinksSource", `
var a = [1, 2, 3, 4];
a.constructor = {[Symbol.species]: function (n) { delete a[3]; delete a[2]; a.length = 2; return new Array(n); }};
var r = a.splice(0, 4);
[r.length, r.join(','), (2 in r), a.length].join('|');`, "4|1,2,,|false|0"},
		// Shrinking via a nested splice (which restores the source's
		// internal counts) must behave the same.
		{"spliceSpeciesShrinksSourceViaSplice", `
var a = [1, 2, 3, 4];
var done = false;
a.constructor = {[Symbol.species]: function (n) { if (!done) { done = true; a.splice(2, 2); } return new Array(n); }};
var r = a.splice(0, 4);
[r.length, r.join(','), (2 in r), a.length].join('|');`, "4|1,2,,|false|0"},

		// --- filter ---
		{"filterDense", `
[1, 2, 3, 4, 5, 6, 7, 8, 9, 10].filter(function (x) { return x % 2 === 0; }).join(',');`, "2,4,6,8,10"},
		// Elements deleted by the callback before being visited are
		// skipped; the visited length is the snapshot.
		{"filterCallbackDeletes", `
var a = [1, 2, 3, 4];
var out = a.filter(function (x, i) { if (i === 0) { delete a[2]; } return true; });
out.join(',');`, "1,2,4"},
		// Elements appended by the callback are not visited.
		{"filterCallbackAppends", `
var a = [1, 2, 3];
var out = a.filter(function (x) { a.push(99); return true; });
out.join(',') + '|' + a.length;`, "1,2,3|6"},

		// --- concat ---
		{"concatBasic", `
[1, 2].concat([3, 4], 5, [[6]]).join(',');`, "1,2,3,4,5,6"},
		// Holes in a spread source stay holes in the result (the
		// prototype is not consulted by the fast path because the
		// source is not dense, so this goes through the generic path;
		// pin the result either way).
		{"concatHolesStayHoles", `
var out = [1, , 3].concat([4]);
[out.length, (1 in out), out[3]].join('|');`, "4|false|4"},
		{"concatNonSpreadable", `
var o = { length: 2, 0: 'a', 1: 'b' };
o[Symbol.isConcatSpreadable] = false;
var out = [0].concat(o);
[out.length, out[1] === o].join('|');`, "2|true"},
		{"concatSpreadableArrayLike", `
var o = { length: 2, 0: 'a', 1: 'b' };
o[Symbol.isConcatSpreadable] = true;
[0].concat(o).join(',');`, "0,a,b"},

		// --- flat ---
		{"flatBasic", `
[1, [2, [3, [4]]]].flat(Infinity).join(',') + '|' + [1, [2, [3, [4]]]].flat().length;`, "1,2,3,4|3"},
		{"flatDepth", `
var out = [1, [2, [3, [4]]]].flat(2);
[out.length, out[0], out[1], out[2], Array.isArray(out[3])].join('|');`, "4|1|2|3|true"},
		// A hole in a nested array resolves through Array.prototype on
		// the generic path; the fast path must not swallow it.
		{"flatNestedHoleProto", `
Array.prototype[1] = 'P';
var out = [[0, , 2]].flat();
var res = out.join(',');
delete Array.prototype[1];
res;`, "0,P,2"},
		// Same for a hole in the outer array itself.
		{"flatOuterHoleProto", `
Array.prototype[1] = 'P';
var out = [0, , 2].flat();
var res = out.join(',');
delete Array.prototype[1];
res;`, "0,P,2"},
		{"flatSkipsHoles", `
var out = [1, , [2, , 3]].flat();
[out.length, out.join(','), (1 in out)].join('|');`, "3|1,2,3|true"},
		// A species result that already has elements keeps its tail:
		// the generic algorithm only overwrites the flattened prefix.
		{"flatSpeciesNonEmptyTarget", `
var src = [[1], [2]];
src.constructor = {[Symbol.species]: function () { return [9, 9, 9, 9]; }};
var r = src.flat();
[r.length, r.join(',')].join('|');`, "4|1,2,9,9"},
		// A non-extensible species result makes CreateDataProperty
		// throw instead of being silently replaced.
		{"flatSpeciesNonExtensibleTarget", `
var src = [[1], [2]];
src.constructor = {[Symbol.species]: function () { return Object.preventExtensions([]); }};
var out;
try { src.flat(); out = 'no-throw'; } catch (e) { out = e.name; }
out;`, "TypeError"},
		{"flatSpeciesFrozenTarget", `
var src = [[1], [2]];
src.constructor = {[Symbol.species]: function () { return Object.freeze([]); }};
var out;
try { src.flat(); out = 'no-throw'; } catch (e) { out = e.name; }
out;`, "TypeError"},

		// --- fill ---
		{"fillPrealloc", `
new Array(5).fill(7).join(',');`, "7,7,7,7,7"},
		{"fillPartialRange", `
var a = [1, 2, 3, 4];
a.fill(9, 1, 3);
a.join(',');`, "1,9,9,4"},
		{"fillHoleBecomesOwn", `
var a = [1, , 3];
a.fill(9, 1, 2);
[a.join(','), (1 in a)].join('|');`, "1,9,3|true"},
		{"fillFrozenThrows", `
var out;
try { Object.freeze([1, 2, 3]).fill(9); out = 'no-throw'; } catch (e) { out = e.name; }
out;`, "TypeError"},
		// Filling a frozen preallocated array (all holes, storage shorter
		// than length) must throw rather than write the holes directly.
		{"fillFrozenPreallocThrows", `
var out;
try { Object.freeze(new Array(5)).fill(9); out = 'no-throw'; } catch (e) { out = e.name; }
out;`, "TypeError"},
		// A setter for an index on Array.prototype must intercept the
		// fill of a hole at that index.
		{"fillProtoSetter", `
var seen = [];
Object.defineProperty(Array.prototype, '1', { set: function (v) { seen.push(v); }, configurable: true });
var a = [0, , 0];
try { a.fill(5, 1, 2); } finally { delete Array.prototype[1]; }
[seen.join(','), a.hasOwnProperty('1')].join('|');`, "5|false"},
		// fill on a preallocated array keeps the remaining holes.
		{"fillPreallocPartial", `
var a = new Array(6);
a.fill(1, 0, 2);
[a.length, a[0], a[1], (2 in a), (5 in a)].join('|');`, "6|1|1|false|false"},
		// A start-index valueOf that shrinks the array must not stop
		// fill from covering the original length: the [[Set]]s for
		// the cut-off indices re-extend the length.
		{"fillStartValueOfShrinksPrealloc", `
var a = new Array(5);
a.fill(1, {valueOf(){ a.length = 2; return 0; }});
[a.length, a.join(',')].join('|');`, "5|1,1,1,1,1"},
		{"fillStartValueOfShrinksDense", `
var a = [1, 2, 3, 4, 5];
a.fill(9, {valueOf(){ a.length = 2; return 0; }});
[a.join(','), a.length].join('|');`, "9,9,9,9,9|5"},
		// Same, with a shrink that keeps the array's internal counts
		// consistent (delete + length), which the dense direct write
		// would otherwise run past the end of the storage.
		{"fillStartValueOfShrinksConsistent", `
var a = [1, 2, 3, 4, 5];
a.fill(9, {valueOf(){ delete a[4]; delete a[3]; delete a[2]; a.length = 2; return 0; }});
[a.join(','), a.length].join('|');`, "9,9,9,9,9|5"},

		// --- join ---
		{"joinBasic", `
[[1, 2, 3].join(), [1, null, undefined, 2].join('-'), [].join(), [undefined].join()].join('|');`, "1,2,3|1---2||"},
		// A hole resolves through Array.prototype in join.
		{"joinHoleProto", `
Array.prototype[1] = 'P';
var out = [0, , 2].join('-');
delete Array.prototype[1];
out;`, "0-P-2"},
		// A hole created mid-join (an element's toString deletes a
		// later slot) also resolves through the prototype chain.
		{"joinToStringDeletesLaterSlot", `
var a = [{toString(){ delete a[2]; Array.prototype[2] = 'P'; return 'x'; }}, 1, 2];
var out = a.join('-');
delete Array.prototype[2];
out;`, "x-1-P"},

		// --- indexOf / includes ---
		{"indexOfCrossKind", `
[[1.5, 2, 3].indexOf(2), [1, 2, 3].indexOf(2.0), [1.0].indexOf(1), [1, 2].indexOf(3)].join('|');`, "1|1|0|-1"},
		{"indexOfNaNAndZero", `
[[NaN].indexOf(NaN), [NaN].includes(NaN), [-0].indexOf(0), [0].includes(-0), [5].includes(5.0)].join('|');`, "-1|true|0|true|true"},
		{"indexOfStrings", `
[['a', 'b', 'c'].indexOf('b'), ['a', 'b'].indexOf('z'), ['x'].includes('x')].join('|');`, "1|-1|true"},
		{"indexOfFromIndex", `
[[1, 2, 3, 2].indexOf(2, 2), [1, 2, 3].indexOf(1, -2), [1, 2, 3].lastIndexOf(3)].join('|');`, "3|-1|2"},
		{"includesHoleIsUndefined", `
[[,].includes(undefined), [,].indexOf(undefined)].join('|');`, "true|-1"},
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
