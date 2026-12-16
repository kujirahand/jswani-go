package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringConcatSemantics pins the string-building semantics that the
// Issue #173 optimisations (join preallocation and the small-integer
// string cache) must preserve: join conversion and mutation
// rules, string immutability, UTF-16 code-unit behaviour across rope
// boundaries, conversion order and side effects of `+` / concat / template
// literals, and exact integer-to-string output.
func TestStringConcatSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- join: basics ---
		{"joinBasic", `
['a', 'b', 'c'].join(',');`, "a,b,c"},
		{"joinDefaultSep", `
['a', 'b', 'c'].join();`, "a,b,c"},
		{"joinEmptySep", `
['a', 'b', 'c'].join('');`, "abc"},
		{"joinMultiCharSep", `
['a', 'b'].join('--');`, "a--b"},
		{"joinEmptyArray", `
[].join(',');`, ""},
		{"joinSingle", `
['x'].join(',');`, "x"},
		{"joinNullUndefinedHoles", `
var a = ['a', null, undefined, , 'b'];
a.join('-');`, "a----b"},
		{"joinDenseNullUndefined", `
['a', null, undefined, 'b'].join('-');`, "a---b"},
		{"joinSepSpliceShrinksArray", `
var a = ['x', 'y', 'z'];
a.join({ toString: function () { a.splice(1, 2); return ','; } });`, "x,,"},
		{"joinNumbersBooleans", `
[1, true, 2.5, 'x'].join('|');`, "1|true|2.5|x"},
		{"joinNestedArray", `
[['a', 'b'], ['c']].join('|');`, "a,b|c"},
		{"joinUnicode", `
['あ', '😀', 'z'].join('/');`, "あ/😀/z"},
		{"joinSepObjectToString", `
var sep = { toString: function () { return '::'; } };
['a', 'b'].join(sep);`, "a::b"},
		{"joinArrayLike", `
var o = { length: 3, 0: 'p', 1: 'q', 2: 'r' };
Array.prototype.join.call(o, '+');`, "p+q+r"},
		{"joinLengthReadOnce", `
var a = ['a', 'b', 'c'];
var evil = { toString: function () { a.push('X'); return 'E'; } };
a[1] = evil;
a.join(',') + '|' + a.length;`, "a,E,c|4"},
		{"joinToStringDeletesLaterSlot", `
var a = ['a', 'b', 'c'];
var evil = { toString: function () { delete a[2]; return 'E'; } };
a[0] = evil;
a.join(',');`, "E,b,"},
		{"joinHoleFallsBackToPrototype", `
var a = ['a', , 'c'];
Object.defineProperty(Array.prototype, '1', { value: 'P', configurable: true });
var out = a.join(',');
delete Array.prototype[1];
out;`, "a,P,c"},
		{"joinCircular", `
var a = ['x'];
a.push(a);
a.join(',');`, "x,"},
		{"joinStringsWithSurrogates", `
['\uD83D', '\uDE00'].join('') === '😀' ? 'pair' : 'broken';`, "pair"},
		{"joinToStringCalledOncePerElement", `
var calls = 0;
var obj = { toString: function () { calls++; return 'X' + calls; } };
var a = ['a', obj, 'b'];
a.join(',') + '|' + calls;`, "a,X1,b|1"},
		{"joinLongStrings", `
var parts = [];
for (var i = 0; i < 100; i++) parts.push('abcdefghij');
var j = parts.join(',');
j.length + '|' + j.charCodeAt(0) + '|' + j.charCodeAt(j.length - 1);`, "1099|97|106"},

		// --- `+` / += : rope behaviour ---
		{"plusImmutability", `
var a = 'base';
var b = a + '-ext';
a + '|' + b;`, "base|base-ext"},
		{"plusChainEqualsFlat", `
var s = '';
for (var i = 0; i < 50; i++) s += 'ab';
(s === 'ab'.repeat(50)) + '|' + s.length;`, "true|100"},
		{"plusChainCharCodes", `
var s = '';
var pieces = ['p0-', 'p1-', 'p2-', 'p3-'];
for (var k = 0; k < 64; k++) s += pieces[k & 3];
var ok = true;
var expect = '';
for (var k2 = 0; k2 < 64; k2++) expect += pieces[k2 & 3];
for (var j = 0; j < s.length; j++) if (s.charCodeAt(j) !== expect.charCodeAt(j)) ok = false;
ok + '|' + s.length;`, "true|192"},
		{"plusRopeAsObjectKey", `
var s = '';
for (var i = 0; i < 40; i++) s += 'key';
var o = {};
o[s] = 42;
var flat = 'key'.repeat(40);
o[flat];`, "42"},
		{"plusRopeIndexOf", `
var s = '';
for (var i = 0; i < 30; i++) s += 'xyz';
s.indexOf('zxy') + '|' + s.lastIndexOf('zxy') + '|' + s.includes('yzx');`, "2|86|true"},
		{"plusRopeSubstring", `
var s = '';
for (var i = 0; i < 30; i++) s += 'abcd';
s.substring(5, 11) + '|' + s.slice(-4) + '|' + s.charAt(119);`, "bcdabc|abcd|d"},
		{"plusSurrogatePairAcrossBoundary", `
var s = 'a' + '\uD83D' + '\uDE00' + 'b';
s.length + '|' + s.charCodeAt(1) + '|' + s.charCodeAt(2) + '|' + s.codePointAt(1);`, "4|55357|56832|128512"},
		{"plusRopeCaseConversion", `
var s = '';
for (var i = 0; i < 20; i++) s += 'aBc';
s.toUpperCase() === 'ABC'.repeat(20) && s.toLowerCase() === 'abc'.repeat(20) ? 'ok' : 'bad';`, "ok"},
		{"plusEmptyOperands", `
var s = 'mid';
('' + s) + '|' + (s + '') + '|' + ('' + '');`, "mid|mid|"},
		{"plusConversionOrder", `
var log = [];
var L = { toString: function () { log.push('L'); return 'l'; } };
var R = { toString: function () { log.push('R'); return 'r'; } };
var out = L + R;
out + '|' + log.join('');`, "lr|LR"},
		{"plusStringNumberMix", `
('n=' + 42) + '|' + (42 + '=n') + '|' + ('f=' + 2.5) + '|' + ('b=' + true) + '|' + ('u=' + undefined) + '|' + ('z=' + null);`, "n=42|42=n|f=2.5|b=true|u=undefined|z=null"},

		// --- String.prototype.concat ---
		{"concatMethodArgs", `
'base'.concat('-a', '-b', 1, true, null, undefined);`, "base-a-b1truenullundefined"},
		{"concatMethodNoArgs", `
'base'.concat();`, "base"},
		{"concatMethodImmutability", `
var a = 'x';
var b = a.concat('y', 'z');
a + '|' + b;`, "x|xyz"},
		{"concatConversionOrder", `
var log = [];
var A = { toString: function () { log.push('A'); return 'a'; } };
var B = { toString: function () { log.push('B'); return 'b'; } };
var out = 's'.concat(A, B);
out + '|' + log.join('');`, "sab|AB"},

		// --- template literals ---
		{"templateBasic", `
var who = 'world';
` + "`hello ${who}!`" + `;`, "hello world!"},
		{"templateEvalOrder", `
var log = [];
function v(tag) { log.push(tag); return tag; }
var out = ` + "`${v('1')}-${v('2')}-${v('3')}`" + `;
out + '|' + log.join('');`, "1-2-3|123"},
		{"templateTypes", `
` + "`${42}|${2.5}|${true}|${null}|${undefined}|${'s'}`" + `;`, "42|2.5|true|null|undefined|s"},
		{"templateNested", `
var inner = ` + "`x${1 + 1}y`" + `;
` + "`[${inner}]`" + `;`, "[x2y]"},

		// --- integer to string exactness ---
		{"intToStringExact", `
[0, 7, -1, -42, 255, 999, 1000, 123456789, -987654321].map(String).join(',');`, "0,7,-1,-42,255,999,1000,123456789,-987654321"},
		{"intToStringViaConcat", `
var out = '';
for (var i = 0; i < 300; i += 37) out += i + ';';
out;`, "0;37;74;111;148;185;222;259;296;"},
		{"intToStringLargeAndFloat", `
String(9007199254740991) + '|' + String(1e21) + '|' + String(0.5) + '|' + String(-0);`, "9007199254740991|1e+21|0.5|0"},
		{"stringFunctionOnInts", `
String(5) + String(-5) + String(100) + String(200);`, "5-5100200"},
		{"intToStringCacheBoundaries", `
[-1025, -1024, -1023, 1023, 1024, 1025].map(String).join(',');`, "-1025,-1024,-1023,1023,1024,1025"},
		{"intToStringCacheBoundariesTemplate", `
` + "`${-1025}|${-1024}|${1023}|${1024}`" + `;`, "-1025|-1024|1023|1024"},

		// --- repeat ---
		{"repeatBasics", `
'ab'.repeat(3) + '|' + 'x'.repeat(0) + '|' + ''.repeat(5).length;`, "ababab||0"},
		{"repeatThenConcat", `
var r = 'ab'.repeat(40);
var s = r + '!';
s.length + '|' + (s === 'ab'.repeat(40) + '!');`, "81|true"},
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
