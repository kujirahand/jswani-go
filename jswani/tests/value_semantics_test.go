package tests

// Issue #37 stage 0: safety-net tests that pin down JS-observable value
// semantics before the value representation is migrated (see
// docs/value-representation-ja.md). Nothing here may change when the
// internal representation of values changes.

import (
	"math"
	"math/big"
	"strings"
	"sync"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

type valueSemanticsCase struct {
	name, script, want string
}

func runValueSemantics(t *testing.T, tests []valueSemanticsCase) {
	t.Helper()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.script)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := v.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValueSemanticsNegZero(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"objectIsNegZeroZero", `String(Object.is(-0, 0))`, "false"},
		{"objectIsZeroZero", `String(Object.is(0, 0))`, "true"},
		{"objectIsNegZeroNegZero", `String(Object.is(-0, -0))`, "true"},
		{"objectIsNaN", `String(Object.is(NaN, NaN))`, "true"},
		{"objectIsNaNZero", `String(Object.is(NaN, 0))`, "false"},
		{"strictEqNegZero", `String(-0 === 0)`, "true"},
		{"looseEqNegZero", `String(-0 == 0)`, "true"},
		{"strictEqNaN", `String(NaN === NaN)`, "false"},
		{"looseEqNaN", `String(NaN == NaN)`, "false"},
		{"notEqNaN", `String(NaN != NaN)`, "true"},
		{"reciprocalNegZero", `String(1 / -0)`, "-Infinity"},
		{"reciprocalZero", `String(1 / 0)`, "Infinity"},
		{"reciprocalVarNegZero", `var z = -0; String(1 / z)`, "-Infinity"},
		{"stringNegZero", `String(-0)`, "0"},
		{"templateNegZero", "`${-0}`", "0"},
		{"jsonNegZero", `JSON.stringify(-0)`, "0"},
		{"jsonNegZeroInArray", `JSON.stringify([-0, 0])`, "[0,0]"},
		{"negZeroToFixed", `(-0).toFixed(1)`, "0.0"},
		{"mulNegZero", `String(1 / (-1 * 0))`, "-Infinity"},
		{"mulNegZeroVars", `var a = -1, b = 0; String(1 / (a * b))`, "-Infinity"},
		{"divNegZero", `String(1 / (0 / -1))`, "-Infinity"},
		{"divNegZeroVars", `var a = 0, b = -1; String(1 / (a / b))`, "-Infinity"},
		{"negateZero", `var z = 0; String(1 / -z)`, "-Infinity"},
		{"negNegZero", `var z = -0; String(1 / -z)`, "Infinity"},
		{"addNegZeros", `var z = -0; String(1 / (z + z))`, "-Infinity"},
		{"addNegZeroZero", `var z = -0; String(1 / (z + 0))`, "Infinity"},
		{"subZeroZero", `var z = 0; String(1 / (z - z))`, "Infinity"},
		{"subNegZeroZero", `var z = -0; String(1 / (z - 0))`, "-Infinity"},
		{"remNegDividend", `var a = -4, b = 2; String(1 / (a % b))`, "-Infinity"},
		{"mathRoundNegZero", `String(1 / Math.round(-0.4))`, "-Infinity"},
		{"mathCeilNegZero", `String(1 / Math.ceil(-0.5))`, "-Infinity"},
		{"mathMinZeros", `String(1 / Math.min(0, -0))`, "-Infinity"},
		{"mathMaxZeros", `String(1 / Math.max(-0, 0))`, "Infinity"},
		{"mathSignNegZero", `String(1 / Math.sign(-0))`, "-Infinity"},
		{"parseFloatNegZero", `String(1 / parseFloat("-0"))`, "-Infinity"},
		{"numberNegZeroString", `String(1 / Number("-0"))`, "-Infinity"},
		{"bitOrDropsNegZero", `var z = -0; String(1 / (z | 0))`, "Infinity"},
		{"negZeroFalsy", `String(!-0)`, "true"},
		{"negZeroKey", `var o = {}; o[-0] = "x"; Object.keys(o).join(",") + "/" + o[0]`, "0/x"},
		{"negZeroTypedArray", `var f = new Float64Array(1); f[0] = -0; String(Object.is(f[0], -0))`, "true"},
		{"nanFromDiv", `String(0 / 0)`, "NaN"},
		{"nanFromDivVars", `var z = 0; String(z / z)`, "NaN"},
		{"nanFromSqrt", `String(Math.sqrt(-1))`, "NaN"},
		{"nanFromString", `String(Number("abc"))`, "NaN"},
		{"nanFromParseInt", `String(parseInt("x1"))`, "NaN"},
		{"nanFromUndefined", `String(undefined + 1)`, "NaN"},
		{"nanFromInfMinusInf", `var i = Infinity; String(i - i)`, "NaN"},
		{"nanFromZeroTimesInf", `var i = Infinity; String(0 * i)`, "NaN"},
		{"nanFromRemZero", `var a = 5, b = 0; String(a % b)`, "NaN"},
		{"nanTypeof", `typeof NaN`, "number"},
		{"nanCompare", `String(NaN < 1) + String(NaN > 1) + String(NaN <= NaN) + String(NaN >= NaN)`, "falsefalsefalsefalse"},
		{"nanIsNaN", `String(isNaN(NaN)) + String(Number.isNaN("x")) + String(isNaN("x"))`, "truefalsetrue"},
		{"nanBitOps", `var n = NaN; String((n | 0) + "," + (n >>> 0) + "," + (n << 1))`, "0,0,0"},
		{"nanJson", `JSON.stringify([NaN, Infinity, -Infinity])`, "[null,null,null]"},
		{"nanFalsy", `String(!NaN)`, "true"},
		{"nanSwitch", `var r = "none"; switch (NaN) { case NaN: r = "hit"; break; } r`, "none"},
	})
}

// The 2^53 Map/Set key identity deviation (int vs float hash mismatch) was
// fixed in Issue #85; the map*/set*2p53 cases below pin the fixed behavior.
func TestValueSemanticsSameValueZero(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"mapNegZeroKey", `String(new Map([[-0, "a"]]).get(0))`, "a"},
		{"mapZeroKeyNegZeroLookup", `String(new Map([[0, "a"]]).get(-0))`, "a"},
		{"mapNegZeroKeyNormalised", `String(Object.is([...new Map([[-0, 1]]).keys()][0], 0))`, "true"},
		{"mapNaNKey", `String(new Map([[NaN, "n"]]).get(NaN))`, "n"},
		{"mapNaNHas", `String(new Map([[NaN, 1]]).has(NaN))`, "true"},
		{"mapNaNSingleEntry", `var m = new Map(); m.set(NaN, 1); m.set(NaN, 2); String(m.size) + m.get(NaN)`, "12"},
		{"setNaNDedup", `String(new Set([NaN, NaN]).size)`, "1"},
		{"setZeroDedup", `String(new Set([0, -0]).size)`, "1"},
		{"setNegZeroNormalised", `String(Object.is([...new Set([-0])][0], 0))`, "true"},
		{"setIntFloatSame", `String(new Set([1, 1.0, 0.5 + 0.5]).size)`, "1"},
		{"setStringVsNumber", `String(new Set([1, "1"]).size)`, "2"},
		{"mapSafeIntKeys", `var m = new Map(); m.set(9007199254740991, "a"); String(m.get(9007199254740991))`, "a"},
		{"mapComputedFloatKey", `var m = new Map(); m.set(1.5 + 1.5, "a"); String(m.get(3))`, "a"},
		{"map2p53LiteralForward", `var m = new Map([[9007199254740992, "a"]]); String(m.get(9007199254740993))`, "a"},
		{"map2p53LiteralReverse", `var m = new Map([[9007199254740993, "a"]]); String(m.get(9007199254740992))`, "a"},
		{"map2p53HasForward", `String(new Map([[9007199254740992, 1]]).has(9007199254740993))`, "true"},
		{"map2p53HasReverse", `String(new Map([[9007199254740993, 1]]).has(9007199254740992))`, "true"},
		{"map2p53Negative", `var m = new Map([[-9007199254740992, "a"]]); String(m.get(-9007199254740993)) + String(new Map([[-9007199254740993, "b"]]).get(-9007199254740992))`, "ab"},
		{"set2p53Dedup", `String(new Set([9007199254740992, 9007199254740993]).size)`, "1"},
		{"set2p53DedupReverse", `String(new Set([9007199254740993, 9007199254740992]).size)`, "1"},
		{"set2p53NegativeDedup", `String(new Set([-9007199254740992, -9007199254740993]).size)`, "1"},
		{"set2p53Has", `var s = new Set([9007199254740992]); String(s.has(9007199254740993))`, "true"},
		{"map2p53Overwrite", `var m = new Map(); m.set(9007199254740993, "a"); m.set(9007199254740992, "b"); String(m.size) + m.get(9007199254740993)`, "1b"},
		{"set2p53Overwrite", `var s = new Set(); s.add(9007199254740993); s.add(9007199254740992); String(s.size)`, "1"},
		{"map2p53Delete", `var m = new Map([[9007199254740992, "a"]]); String(m.delete(9007199254740993)) + String(m.size)`, "true0"},
		{"set2p53Delete", `var s = new Set([9007199254740993]); String(s.delete(9007199254740992)) + String(s.size)`, "true0"},
		{"map2p53ArithKey", `var m = new Map(); m.set(9007199254740991 + 1, "a"); String(m.get(9007199254740993))`, "a"},
		{"map2p53PowKey", `var m = new Map(); m.set(Math.pow(2, 53), "a"); String(m.get(9007199254740993))`, "a"},
		{"set2p53ArithDedup", `String(new Set([9007199254740991 + 1, Math.pow(2, 53), 9007199254740993]).size)`, "1"},
		{"map2p53FloatBeyond", `var m = new Map([[9007199254740994, "a"]]); String(m.get(9007199254740992 + 2))`, "a"},
		{"set2p53DistinctValues", `String(new Set([9007199254740992, 9007199254740994]).size)`, "2"},
		{"map2p53DistinctValues", `var m = new Map([[9007199254740992, "a"]]); String(m.has(9007199254740994))`, "false"},
		{"setNaNDifferentSources", `String(new Set([NaN, 0 / 0, Math.sqrt(-1), Number("x")]).size)`, "1"},
		{"mapNaNPayloadKey", `var b = new ArrayBuffer(8); var dv = new DataView(b); dv.setUint32(0, 2146959361); dv.setUint32(4, 7); var np = dv.getFloat64(0); var m = new Map([[np, "a"]]); String(Number.isNaN(np)) + String(m.get(NaN)) + String(new Set([np, NaN]).size)`, "truea1"},
		{"objectIs2p53Symmetric", `String(Object.is(9007199254740992, 9007199254740993)) + String(Object.is(9007199254740993, 9007199254740992))`, "truetrue"},
		{"objectIs2p53Distinct", `String(Object.is(9007199254740992, 9007199254740994)) + String(Object.is(9007199254740994, 9007199254740992))`, "falsefalse"},
		{"objectIsIntFloatZeroSign", `String(Object.is(0, -0)) + String(Object.is(-0, 0)) + String(Object.is(0, 0.0))`, "falsefalsetrue"},
		{"includes2p53FloatElementIntSearch", `String([9007199254740993].includes(9007199254740992))`, "true"},
		{"includes2p53IntElementFloatSearch", `String([9007199254740992].includes(9007199254740993))`, "true"},
		{"includesNaN", `String([NaN].includes(NaN))`, "true"},
		{"indexOfNaN", `String([NaN].indexOf(NaN))`, "-1"},
		{"lastIndexOfNaN", `String([NaN].lastIndexOf(NaN))`, "-1"},
		{"includesNegZero", `String([0].includes(-0))`, "true"},
		{"indexOfNegZero", `String([0].indexOf(-0))`, "0"},
		{"includesUndefinedInHole", `String([,].includes(undefined))`, "true"},
		{"indexOfUndefinedInHole", `String([,].indexOf(undefined))`, "-1"},
		{"findIndexNaN", `String([1, NaN].findIndex(Number.isNaN))`, "1"},
		{"typedArrayIncludesNaN", `String(new Float64Array([NaN]).includes(NaN))`, "true"},
		{"typedArrayIndexOfNaN", `String(new Float64Array([NaN]).indexOf(NaN))`, "-1"},
	})
}

func TestValueSemanticsIntegerBoundaries(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"maxSafeInteger", `String(Number.MAX_SAFE_INTEGER)`, "9007199254740991"},
		{"minSafeInteger", `String(Number.MIN_SAFE_INTEGER)`, "-9007199254740991"},
		{"pow53", `String(Math.pow(2, 53))`, "9007199254740992"},
		{"pow53Minus1", `String(Math.pow(2, 53) - 1)`, "9007199254740991"},
		{"pow53Plus1Rounds", `var a = Math.pow(2, 53); String(a + 1)`, "9007199254740992"},
		{"pow53Plus2", `var a = Math.pow(2, 53); String(a + 2)`, "9007199254740994"},
		{"maxSafePlus1", `var a = Number.MAX_SAFE_INTEGER; String(a + 1)`, "9007199254740992"},
		{"maxSafePlus2", `var a = Number.MAX_SAFE_INTEGER; String(a + 2)`, "9007199254740992"},
		{"maxSafePlus3", `var a = Number.MAX_SAFE_INTEGER; String(a + 3)`, "9007199254740994"},
		{"minSafeMinus2", `var a = Number.MIN_SAFE_INTEGER; String(a - 2)`, "-9007199254740992"},
		{"minSafeMinus1", `var a = Number.MIN_SAFE_INTEGER; String(a - 1)`, "-9007199254740992"},
		{"incrementAcrossBoundary", `var a = 9007199254740991; a++; a++; String(a)`, "9007199254740992"},
		{"decrementAcrossBoundary", `var a = -9007199254740991; a--; a--; String(a)`, "-9007199254740992"},
		{"compoundAddBoundary", `var a = 9007199254740991; a += 2; String(a)`, "9007199254740992"},
		{"literal2p53Plus1", `String(9007199254740993)`, "9007199254740992"},
		{"literal2p53Plus3", `String(9007199254740995)`, "9007199254740996"},
		{"literal2p63", `String(9223372036854775807)`, "9223372036854776000"},
		{"literal2p63Exact", `String(9223372036854775808)`, "9223372036854776000"},
		{"literalNegative2p63", `String(-9223372036854775808)`, "-9223372036854776000"},
		{"pow63", `String(Math.pow(2, 63))`, "9223372036854776000"},
		{"pow64", `String(Math.pow(2, 64))`, "18446744073709552000"},
		{"isSafeInteger", `String(Number.isSafeInteger(9007199254740991)) + String(Number.isSafeInteger(9007199254740992))`, "truefalse"},
		{"isInteger", `String(Number.isInteger(9007199254740993)) + String(Number.isInteger(5.0)) + String(Number.isInteger(5.5))`, "truetruefalse"},
		{"intMulOverflowToFloat", `var a = 3037000500; String(a * a)`, "9223372037000250000"},
		{"intMulExactSmall", `var a = 94906265; String(a * a)`, "9007199136250225"},
		{"intMulBeyond2p53", `var a = 94906267; String(a * a)`, "9007199515875288"},
		{"intAddOverflow32", `var a = 2147483647; String(a + 1)`, "2147483648"},
		{"intSubUnderflow32", `var a = -2147483648; String(a - 1)`, "-2147483649"},
		{"intMulBig", `var a = 4294967296; String(a * a)`, "18446744073709552000"},
		{"intNegateMin32", `var a = -2147483648; String(-a)`, "2147483648"},
		{"intNegateBigFloat", `var a = -9223372036854775808; String(-a)`, "9223372036854776000"},
		{"intDivExact", `var a = 6, b = 3; String(a / b)`, "2"},
		{"intDivFrac", `var a = 7, b = 2; String(a / b)`, "3.5"},
		{"intRem", `var a = -7, b = 3; String(a % b)`, "-1"},
		{"intRemFloat", `var a = 5.5, b = 2; String(a % b)`, "1.5"},
		{"intPow", `String(2 ** 10) + "," + String(2 ** 53) + "," + String(2 ** -1)`, "1024,9007199254740992,0.5"},
		{"bitOr0Small", `var x = 5.7; String(x | 0)`, "5"},
		{"bitOr0Negative", `var x = -5.7; String(x | 0)`, "-5"},
		{"bitOr0Pow32", `var x = 4294967296; String(x | 0)`, "0"},
		{"bitOr0Pow32Plus5", `var x = 4294967301; String(x | 0)`, "5"},
		{"bitOr0Pow31", `var x = 2147483648; String(x | 0)`, "-2147483648"},
		{"bitOr0MaxSafe", `var x = 9007199254740991; String(x | 0)`, "-1"},
		{"bitOr0Pow53", `var x = 9007199254740992; String(x | 0)`, "0"},
		{"bitOr0Pow63", `var x = Math.pow(2, 63); String(x | 0)`, "0"},
		{"bitOr0Infinity", `var x = Infinity; String(x | 0)`, "0"},
		{"bitOr0NegInfinity", `var x = -Infinity; String(x | 0)`, "0"},
		{"bitOr0Large1e20", `var x = 1e20; String(x | 0)`, "1661992960"},
		{"shiftRightUnsignedNeg", `var x = -1; String(x >>> 0)`, "4294967295"},
		{"shiftRightUnsignedPow32", `var x = 4294967296; String(x >>> 0)`, "0"},
		{"shiftRightUnsignedMaxSafe", `var x = 9007199254740991; String(x >>> 0)`, "4294967295"},
		{"shiftRightUnsignedNegSmall", `var x = -2147483649; String(x >>> 0)`, "2147483647"},
		{"shiftRightUnsignedPow53", `var x = 9007199254740992; String(x >>> 0)`, "0"},
		{"shiftRightUnsignedFloat", `var x = 3.9; String(x >>> 0)`, "3"},
		{"shiftRightSigned", `var x = -8; String(x >> 1) + "," + String(x >>> 28)`, "-4,15"},
		{"shiftLeftOverflow", `var x = 1; String(x << 31) + "," + String(x << 32) + "," + String(x << 33)`, "-2147483648,1,2"},
		{"bitAndLarge", `var x = 4294967295; String(x & 0xFFFF)`, "65535"},
		{"bitXorNot", `var x = 5; String(x ^ -1) + "," + String(~x)`, "-6,-6"},
		{"bitNotFloat", `var x = 2147483648; String(~x)`, "2147483647"},
		{"mathImul", `String(Math.imul(4294967295, 5))`, "-5"},
		{"stringExp1e21", `String(1e21)`, "1e+21"},
		{"stringExp1e20", `String(1e20)`, "100000000000000000000"},
		{"stringExp1e21Minus", `String(-1e21)`, "-1e+21"},
		{"stringExpSmall", `String(1e-6) + "," + String(1e-7)`, "0.000001,1e-7"},
		{"stringExpFromArith", `var a = 1e20; String(a * 10)`, "1e+21"},
		{"stringExpFromPow", `String(Math.pow(10, 21)) + "," + String(Math.pow(10, 20))`, "1e+21,100000000000000000000"},
		{"stringFloatWholeNumber", `var a = 0.5; String(a + a) + "," + String(a * 4)`, "1,2"},
		{"floatCollapsesToInt", `var a = 0.1 * 10; String(a === 1) + String(a)`, "true1"},
		{"floatAccumulation", `var a = 0.1 + 0.2; String(a) + "," + String(a === 0.3)`, "0.30000000000000004,false"},
		{"floatSumToIntEq", `var a = 0.25 + 0.75; String(a === 1) + String(Object.is(a, 1))`, "truetrue"},
		{"intFloatMixedAdd", `var a = 1, b = 0.5; String(a + b) + "," + String(a + b + b)`, "1.5,2"},
		{"intFloatMixedCompare", `var a = 3, b = 3.0; String(a === b) + String(a == "3") + String(a < 3.5)`, "truetruetrue"},
		{"intFloatMapKey", `var m = new Map(); m.set(3, "x"); String(m.get(6 / 2))`, "x"},
		{"intFloatObjectKey", `var o = {}; o[1.0] = "a"; o[0.5 * 2] = "b"; Object.keys(o).join(",") + "/" + o[1]`, "1/b"},
		{"floatKeyFraction", `var o = {}; o[1.5] = "a"; Object.keys(o).join(",")`, "1.5"},
		{"floatArrayIndex", `var a = [10, 20, 30]; var i = 4 / 2; String(a[i])`, "30"},
		{"floatArrayFractionalIndex", `var a = [10, 20, 30]; String(a[1.5])`, "undefined"},
		{"largeArrayIndexIsProperty", `var a = []; a[4294967295] = 1; String(a.length) + "," + String(Object.keys(a).join(","))`, "0,4294967295"},
		{"arrayMaxIndex", `var a = []; a[4294967294] = 1; String(a.length)`, "4294967295"},
		{"toFixedBig", `(9007199254740993).toFixed(0)`, "9007199254740992"},
		{"parseIntBig", `String(parseInt("9007199254740993"))`, "9007199254740992"},
		{"numberStringBig", `String(Number("9007199254740993"))`, "9007199254740992"},
		{"numberHexBig", `String(0xFFFFFFFFFFFFF800)`, "18446744073709550000"},
		{"toStringRadix", `(255).toString(16) + "," + (2 ** 53).toString(2).length + "," + (-255).toString(2)`, "ff,54,-11111111"},
		{"bigintInteropNumber", `String(Number(9007199254740993n)) + "," + String(typeof 1n)`, "9007199254740992,bigint"},
		{"bigintExact", `String(9007199254740993n + 1n)`, "9007199254740994"},
		{"unaryPlusString", `String(+"12") + "," + String(+"1e3") + "," + String(+"") + "," + String(+" 7 ")`, "12,1000,0,7"},
		{"stringNumberConcat", `String(1 + "2") + "," + String("3" - 1) + "," + String("3" * "4")`, "12,2,12"},
	})
}

func TestValueSemanticsHolesAndMissing(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"holeIn", `var arr = [1,,3]; String(1 in arr)`, "false"},
		{"holeInPresent", `var arr = [1,,3]; String(0 in arr) + String(2 in arr)`, "truetrue"},
		{"holeRead", `var arr = [1,,3]; String(arr[1])`, "undefined"},
		{"holeLength", `var arr = [1,,3]; String(arr.length)`, "3"},
		{"holeTrailing", `var arr = [1,,]; String(arr.length) + String(1 in arr)`, "2false"},
		{"undefinedElementIn", `var arr = [1, undefined, 3]; String(1 in arr)`, "true"},
		{"holeVsUndefinedHasOwn", `var a = [,]; var b = [undefined]; String(a.hasOwnProperty(0)) + String(b.hasOwnProperty(0))`, "falsetrue"},
		{"holeKeys", `var arr = [1,,3]; Object.keys(arr).join(",")`, "0,2"},
		{"undefinedElementKeys", `var arr = [1, undefined, 3]; Object.keys(arr).join(",")`, "0,1,2"},
		{"holeJSON", `JSON.stringify([1,,3])`, "[1,null,3]"},
		{"undefinedElementJSON", `JSON.stringify([1, undefined, 3])`, "[1,null,3]"},
		{"holeForEachSkips", `var n = 0; [1,,3].forEach(function() { n++; }); String(n)`, "2"},
		{"undefinedForEachVisits", `var n = 0; [1, undefined, 3].forEach(function() { n++; }); String(n)`, "3"},
		{"holeMapKeepsHole", `var r = [1,,3].map(function(x) { return x; }); String(r.length) + String(1 in r)`, "3false"},
		{"holeForOfYieldsUndefined", `var n = 0, u = 0; for (var x of [1,,3]) { n++; if (x === undefined) u++; } String(n) + "," + String(u)`, "3,1"},
		{"holeForInSkips", `var ks = []; for (var k in [1,,3]) ks.push(k); ks.join(",")`, "0,2"},
		{"holeJoin", `[1,,3].join("-")`, "1--3"},
		{"holeFlatDrops", `String([1,,3].flat().length)`, "2"},
		{"holeSpreadFills", `var r = [...[1,,3]]; String(r.length) + String(1 in r)`, "3true"},
		{"holeFromLength", `var a = new Array(3); String(a.length) + String(0 in a)`, "3false"},
		{"holeFromLengthAssign", `var a = [1]; a.length = 3; String(a.length) + String(1 in a) + String(a[1])`, "3falseundefined"},
		{"holeFilledByAssign", `var a = [1,,3]; a[1] = 2; String(1 in a) + a.join(",")`, "true1,2,3"},
		{"holeDelete", `var a = [1,2,3]; delete a[1]; String(1 in a) + String(a.length) + String(a[1])`, "false3undefined"},
		{"holeProtoLookup", `Array.prototype[1] = "p"; var a = [1,,3]; var r = String(a[1]) + String(1 in a); delete Array.prototype[1]; r`, "ptrue"},
		{"holeSortUndefinedLast", `var a = [3, undefined, 1]; a.sort(); String(a[0]) + String(a[1]) + String(a[2])`, "13undefined"},
		{"holeSparseLarge", `var a = []; a[100000] = 1; String(a.length) + String(50 in a) + String(a[50])`, "100001falseundefined"},
		{"missingProp", `String(({}).missing)`, "undefined"},
		{"missingIn", `String("missing" in {})`, "false"},
		{"undefinedPropIn", `String("p" in {p: undefined})`, "true"},
		{"undefinedPropRead", `String({p: undefined}.p)`, "undefined"},
		{"undefinedPropHasOwn", `String({p: undefined}.hasOwnProperty("p"))`, "true"},
		{"undefinedPropKeys", `Object.keys({p: undefined, q: 1}).join(",")`, "p,q"},
		{"undefinedPropJSONDropped", `JSON.stringify({p: undefined, q: 1})`, `{"q":1}`},
		{"nullPropJSONKept", `JSON.stringify({p: null, q: 1})`, `{"p":null,"q":1}`},
		{"undefinedPropEntries", `JSON.stringify(Object.entries({p: undefined}).map(function(e) { return e[0] + ":" + typeof e[1]; }))`, `["p:undefined"]`},
		{"undefinedPropAssign", `var o = {}; o.p = undefined; String("p" in o) + Object.keys(o).length`, "true1"},
		{"deletePropMissing", `var o = {p: undefined}; delete o.p; String("p" in o) + Object.keys(o).length`, "false0"},
		{"inheritedMissing", `var o = Object.create({a: 1}); String(o.a) + String("a" in o) + String(o.hasOwnProperty("a"))`, "1truefalse"},
		{"undefinedShadowsProto", `var o = Object.create({a: 1}); o.a = undefined; String(o.a) + String("a" in o)`, "undefinedtrue"},
		{"nullVsUndefinedEq", `String(null == undefined) + String(null === undefined) + String(typeof null) + String(typeof undefined)`, "truefalseobjectundefined"},
		{"nullToNumber", `String(Number(null)) + "," + String(Number(undefined)) + "," + String(null + 1)`, "0,NaN,1"},
		{"undefinedArg", `function f(a, b) { return String(arguments.length) + String(a) + String(b); } f(1)`, "11undefined"},
		{"undefinedArgExplicit", `function f(a, b) { return String(arguments.length) + String(1 in arguments); } f(1, undefined)`, "2true"},
		{"undefinedArgMissing", `function f(a, b) { return String(1 in arguments); } f(1)`, "false"},
		{"voidResult", `String(void 0 === undefined)`, "true"},
		{"undefinedVarDefault", `var u; String(u) + typeof u`, "undefinedundefined"},
		{"defaultParamUndefinedOnly", `function f(a = "d") { return a; } f(undefined) + f(null) + f()`, "dnulld"},
		{"mapUndefinedValue", `var m = new Map([["k", undefined]]); String(m.has("k")) + String(m.get("k")) + String(m.has("z"))`, "trueundefinedfalse"},
		{"mapUndefinedKey", `var m = new Map(); m.set(undefined, 1); m.set(null, 2); String(m.get(undefined)) + String(m.get(null)) + m.size`, "122"},
		{"optionalChain", `var o = {a: {b: undefined}}; String(o?.a?.b) + String(o?.x?.y) + String(o.a.b ?? "d")`, "undefinedundefinedd"},
		{"nullishVsOr", `String(0 ?? 1) + String(0 || 1) + String(null ?? 2)`, "012"},
	})
}

func TestValueSemanticsAccessors(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"getterCalled", `var o = {}; var n = 0; Object.defineProperty(o, "x", {get: function() { n++; return 5; }}); var v = o.x; String(v) + n`, "51"},
		{"getterEvaluatedEachTime", `var o = {}; var n = 0; Object.defineProperty(o, "x", {get: function() { return ++n; }}); String(o.x) + String(o.x) + String(o.x)`, "123"},
		{"getterReceivesThis", `var o = {v: 7}; Object.defineProperty(o, "x", {get: function() { return this.v; }}); String(o.x)`, "7"},
		{"getterThisOnDerived", `var p = {get x() { return this.v; }}; var o = Object.create(p); o.v = 9; String(o.x)`, "9"},
		{"setterCalled", `var o = {}; var got = []; Object.defineProperty(o, "x", {set: function(v) { got.push(v); }}); o.x = 1; o.x = 2; got.join(",")`, "1,2"},
		{"setterReceivesThis", `var o = {}; Object.defineProperty(o, "x", {set: function(v) { this.y = v * 2; }}); o.x = 4; String(o.y)`, "8"},
		{"setterOnlyReadUndefined", `var o = {}; Object.defineProperty(o, "x", {set: function(v) {}}); String(o.x)`, "undefined"},
		{"getterAndSetter", `var o = {_v: 1, get v() { return this._v; }, set v(x) { this._v = x + 1; }}; o.v = 10; String(o.v)`, "11"},
		{"getterReturnsUndefined", `var o = {get x() {}}; String(o.x) + String("x" in o)`, "undefinedtrue"},
		{"getterObjectLiteralKeys", `var o = {a: 1, get b() { return 2; }}; Object.keys(o).join(",") + JSON.stringify(o)`, `a,b{"a":1,"b":2}`},
		{"getterNonEnumerableByDefault", `var o = {}; Object.defineProperty(o, "x", {get: function() { return 1; }}); String(Object.keys(o).length) + String("x" in o)`, "0true"},
		{"getterOnlyAssignSloppy", `var o = {get x() { return 1; }}; o.x = 2; String(o.x)`, "1"},
		{"getterOnlyAssignStrictThrows", `"use strict"; var o = {get x() { return 1; }}; var r; try { o.x = 2; r = "no"; } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		{"getterOnlyAssignStrictFunction", `var o = {get x() { return 1; }}; function f() { "use strict"; o.x = 2; } var r; try { f(); r = "no"; } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		{"getterOnlyAssignViaProto", `var p = {get x() { return 1; }}; var o = Object.create(p); o.x = 5; String(o.x) + String(o.hasOwnProperty("x"))`, "1false"},
		{"nonWritableAssignSloppy", `var o = {}; Object.defineProperty(o, "x", {value: 1}); o.x = 2; String(o.x)`, "1"},
		{"nonWritableAssignStrictThrows", `var o = {}; Object.defineProperty(o, "x", {value: 1}); function f() { "use strict"; o.x = 2; } var r; try { f(); r = "no"; } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		{"getterThrowsPropagates", `var o = {get x() { throw new RangeError("boom"); }}; var r; try { o.x; } catch (e) { r = e.name + ":" + e.message; } r`, "RangeError:boom"},
		{"getterDescriptor", `var f = function() { return 1; }; var o = {}; Object.defineProperty(o, "x", {get: f, configurable: true}); var d = Object.getOwnPropertyDescriptor(o, "x"); String(d.get === f) + String(d.set) + String("value" in d)`, "trueundefinedfalse"},
		{"accessorRedefineToValue", `var o = {}; Object.defineProperty(o, "x", {get: function() { return 1; }, configurable: true}); Object.defineProperty(o, "x", {value: 2, configurable: true}); String(o.x) + String(typeof Object.getOwnPropertyDescriptor(o, "x").get)`, "2undefined"},
		{"accessorOnArrayIndex", `var a = [1, 2, 3]; var n = 0; Object.defineProperty(a, 1, {get: function() { n++; return 20; }}); String(a[1] + a[1]) + "/" + n + "/" + a.join(",")`, "40/2/1,20,3"},
		{"accessorOnClass", `class C { constructor() { this._n = 0; } get n() { return ++this._n; } set n(v) { this._n = v; } } var c = new C(); c.n = 5; String(c.n) + String(c.n)`, "67"},
		{"staticAccessor", `class C { static get s() { return "S"; } } String(C.s)`, "S"},
		{"accessorInForIn", `var o = {get a() { return 1; }, b: 2}; var ks = []; for (var k in o) ks.push(k + "=" + o[k]); ks.join(",")`, "a=1,b=2"},
		{"accessorSpread", `var n = 0; var o = {get a() { return ++n; }}; var c = {...o}; String(c.a) + String(c.a) + String(Object.getOwnPropertyDescriptor(c, "a").get)`, "11undefined"},
		{"accessorAssignThrows", `try { var o = {get a() { return 1; }}; Object.assign(o, {a: 2}); "no-throw"; } catch (e) { e.name; }`, "TypeError"},
		{"definePropertyValueDefaults", `var o = {}; Object.defineProperty(o, "x", {value: 1}); var d = Object.getOwnPropertyDescriptor(o, "x"); String(d.writable) + String(d.enumerable) + String(d.configurable)`, "falsefalsefalse"},
		{"frozenAssign", `var o = Object.freeze({a: 1}); o.a = 2; o.b = 3; String(o.a) + String(o.b) + String(Object.isFrozen(o))`, "1undefinedtrue"},
	})
}

func TestValueSemanticsUnresolvedReferences(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"typeofUndeclared", `typeof notDeclaredAnywhere`, "undefined"},
		{"typeofUndeclaredInFunction", `function f() { return typeof alsoNotDeclared; } f()`, "undefined"},
		{"readUndeclaredThrows", `var r; try { notDeclaredAnywhere; r = "no"; } catch (e) { r = e.constructor.name; } r`, "ReferenceError"},
		{"readUndeclaredMessage", `var r; try { zzz + 1; } catch (e) { r = e.message; } String(r.indexOf("zzz") >= 0)`, "true"},
		{"readUndeclaredInFunction", `function f() { return qqq; } var r; try { f(); r = "no"; } catch (e) { r = e.name; } r`, "ReferenceError"},
		{"implicitGlobalSloppy", `function f() { implicitG = 42; } f(); String(implicitG) + typeof implicitG`, "42number"},
		{"implicitGlobalOnGlobalThis", `function f() { implicitH = 1; } f(); String(Object.keys(globalThis).indexOf("implicitH") >= 0) + String(globalThis.implicitH)`, "true1"},
		{"implicitGlobalTopLevel", `implicitI = "s"; String(globalThis.implicitI)`, "s"},
		{"implicitGlobalDeletable", `implicitJ = 1; var d = delete globalThis.implicitJ; String(d) + typeof implicitJ`, "trueundefined"},
		{"implicitGlobalStrictThrows", `function f() { "use strict"; strictG = 1; } var r; try { f(); r = "no"; } catch (e) { r = e.name; } r + typeof strictG`, "ReferenceErrorundefined"},
		{"compoundAssignUndeclaredThrows", `var r; try { undeclaredC += 1; r = "no"; } catch (e) { r = e.name; } r + typeof undeclaredC`, "ReferenceErrorundefined"},
		{"incrementUndeclaredThrows", `var r; try { undeclaredD++; r = "no"; } catch (e) { r = e.name; } r`, "ReferenceError"},
		{"deleteUndeclared", `String(delete undeclaredE)`, "true"},
		{"inUndeclaredLookup", `String("undeclaredF" in globalThis)`, "false"},
		{"globalThisReadMissing", `String(globalThis.undeclaredG)`, "undefined"},
		{"hoistedVarUndefined", `var r = typeof hv + String(hv); var hv = 1; r + String(hv)`, "undefinedundefined1"},
		{"hoistedFunction", `String(hf()); function hf() { return "ok"; }`, "ok"},
		{"tdzLetThrows", `var r; try { tz; let tz = 1; r = "no"; } catch (e) { r = e.name; } r`, "ReferenceError"},
		{"tdzTypeofThrows", `var r; try { typeof tz2; let tz2 = 1; r = "no"; } catch (e) { r = e.name; } r`, "ReferenceError"},
		{"closureCapturesLater", `function mk() { return function() { return later; }; } var f = mk(); var r1; try { f(); r1 = "no"; } catch (e) { r1 = e.name; } later = 5; r1 + f()`, "ReferenceError5"},
		{"evalIndirectGlobal", `(0, eval)("var evalG = 3"); String(globalThis.evalG)`, "3"},
		{"undefinedIsNotReserved", `function f(undefined) { return undefined; } String(f(5))`, "5"},
		{"undefinedGlobalReadonly", `undefined = 5; String(undefined)`, "undefined"},
		{"nanGlobalReadonly", `NaN = 5; String(NaN)`, "NaN"},
	})
}

func TestValueSemanticsStringIdentity(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"concatEqualsLiteral", `String("a" + "b" === "ab")`, "true"},
		{"concatVarsEqualsLiteral", `var a = "a", b = "b"; String(a + b === "ab")`, "true"},
		{"concatVarsEqualsLooseLiteral", `var a = "a", b = "b"; String(a + b == "ab")`, "true"},
		{"concatNotEqual", `var a = "a", b = "b"; String(a + b === "ba") + String(a + b !== "ab")`, "falsefalse"},
		{"jsonParseEqualsLiteral", `String(JSON.parse('"hello"') === "hello")`, "true"},
		{"jsonParseKeyEquality", `var o = JSON.parse('{"key": 1}'); String(Object.keys(o)[0] === "key") + String(o.key)`, "true1"},
		{"jsonRoundTripString", `var s = "line\nquote\"uniあ"; String(JSON.parse(JSON.stringify(s)) === s)`, "true"},
		{"joinEqualsLiteral", `String(["x", "y", "z"].join("") === "xyz") + String(["x", "y"].join("-") === "x-y")`, "truetrue"},
		{"splitJoinEquals", `var s = "a,b,c"; String(s.split(",").join(",") === s)`, "true"},
		{"sliceEquals", `String("abcdef".slice(1, 3) === "bc") + String("abcdef".substring(4) === "ef")`, "truetrue"},
		{"fromCharCodeEquals", `String(String.fromCharCode(104, 105) === "hi")`, "true"},
		{"templateEquals", "var n = 5; String(`v${n}` === \"v5\")", "true"},
		{"numberToStringEquals", `String((12).toString() === "12") + String(String(1.5) === "1.5")`, "truetrue"},
		{"repeatEquals", `String("ab".repeat(3) === "ababab")`, "true"},
		{"emptyStringEquals", `var e = ""; String(e === "") + String("a".slice(1) === "") + String([].join() === "")`, "truetruetrue"},
		{"propertyKeyFromConcat", `var o = {abc: 1}; var k = "a" + "bc"; String(o[k])`, "1"},
		{"propertyKeyFromJoin", `var o = {abc: 1}; String(o[["a", "b", "c"].join("")])`, "1"},
		{"mapStringKeyFromConcat", `var m = new Map([["ab", 1]]); String(m.get("a" + "b"))`, "1"},
		{"setStringDedupFromConcat", `var s = new Set(["ab", "a" + "b", ["a", "b"].join("")]); String(s.size)`, "1"},
		{"switchOnConcat", `var k = "a" + "b"; var r; switch (k) { case "ab": r = "hit"; break; default: r = "miss"; } r`, "hit"},
		{"lessThanOrdering", `String("a" < "b") + String("B" < "a") + String("abc" < "abd") + String("ab" < "abc") + String("" < "a")`, "truetruetruetruetrue"},
		{"nonAsciiEquals", `String("日本語" === "日" + "本語")`, "true"},
		{"nonAsciiLength", `String("日本語".length) + "," + String("あ".length)`, "3,1"},
		{"nonAsciiCharAt", `"日本語".charAt(1) + "日本語"[2] + String("日本語".charCodeAt(0))`, "本語26085"},
		{"nonAsciiIndexOf", `String("日本語テキスト".indexOf("テ")) + "," + String("日本語".indexOf("x"))`, "3,-1"},
		{"nonAsciiOrdering", `String("あ" < "い") + String("z" < "あ") + String("é" > "z")`, "truetruetrue"},
		{"nonAsciiMixedConcat", `var s = "abc" + "日本" + "def"; String(s.length) + s.slice(2, 5)`, "8c日本"},
		{"nonAsciiAsKey", `var o = {"日本": 1}; var k = "日" + "本"; String(o[k]) + Object.keys(o)[0]`, "1日本"},
		{"nonAsciiMapKey", `var m = new Map([["日本", 1]]); String(m.get("日" + "本"))`, "1"},
		{"surrogatePairLength", `String("😀".length) + "," + String("a😀b".length)`, "2,4"},
		{"surrogatePairCodePoint", `String("😀".codePointAt(0)) + "," + String("😀".charCodeAt(0)) + "," + String("😀".charCodeAt(1))`, "128512,55357,56832"},
		{"surrogatePairEscapeEquals", `String("😀" === "😀") + String("😀" === "\u{1F600}")`, "truetrue"},
		{"surrogatePairFromConcat", `String("\uD83D" + "\uDE00" === "😀")`, "true"},
		{"surrogatePairSplitLength", `var s = "😀"; String(s.slice(0, 1).length) + String(s.slice(0, 1) + s.slice(1) === s)`, "1true"},
		{"surrogatePairIteration", `var n = 0; for (var c of "a😀b") n++; String(n) + "," + String([..."a😀b"].length)`, "3,3"},
		{"surrogatePairIndexOf", `String("a😀b".indexOf("b")) + "," + String("a😀b".indexOf("\uDE00"))`, "3,2"},
		{"lonelySurrogateCompare", `String("\uD800" < "￿") + String("\uD800" === "\uD800")`, "truetrue"},
		{"surrogateOrderingVsBMP", `String("😀" < "￿")`, "true"},
		{"asciiVsUnicodeSameContentEquals", `var u = "abcあ".slice(0, 3); String(u === "abc") + String(u.length)`, "true3"},
		{"unicodeToUpper", `"straße".toUpperCase() + "é".toUpperCase()`, "STRASSEÉ"},
		{"normalizeEquals", `String("é" === "é") + String("é" === "é".normalize("NFC"))`, "falsetrue"},
		{"longConcatLoopEqualsLiteral", `var s = ""; for (var i = 0; i < 1000; i++) s += "ab"; String(s === "ab".repeat(1000)) + String(s.length)`, "true2000"},
		{"longConcatLoopIndexOf", `var s = ""; for (var i = 0; i < 5000; i++) s += "x"; s += "needle"; String(s.indexOf("needle")) + "," + String(s.lastIndexOf("x")) + "," + String(s.length)`, "5000,4999,5006"},
		{"longConcatLoopCharAt", `var s = ""; for (var i = 0; i < 3000; i++) s += String(i % 10); String(s[0]) + s[1234] + s[2999] + s.charAt(10)`, "0490"},
		{"longConcatLeftGrowth", `var s = "end"; for (var i = 0; i < 2000; i++) s = "a" + s; String(s.length) + s.slice(1998)`, "2003aaend"},
		{"longConcatBothSides", `var s = "m"; for (var i = 0; i < 1500; i++) s = "L" + s + "R"; String(s.length) + s[0] + s[1500] + s[3000] + String(s === "L".repeat(1500) + "m" + "R".repeat(1500))`, "3001LmRtrue"},
		{"longConcatAsKey", `var s = ""; for (var i = 0; i < 500; i++) s += "k"; var o = {}; o[s] = 1; String(o["k".repeat(500)]) + "/" + String(Object.keys(o)[0].length)`, "1/500"},
		{"longConcatAsMapKey", `var s = ""; for (var i = 0; i < 500; i++) s += "k"; var m = new Map([["k".repeat(500), "v"]]); String(m.get(s))`, "v"},
		{"longConcatSwitch", `var s = ""; for (var i = 0; i < 300; i++) s += "ab"; var r; switch (s) { case "ab".repeat(300): r = "hit"; break; default: r = "miss"; } r`, "hit"},
		{"longConcatUnicodeMixed", `var s = ""; for (var i = 0; i < 1000; i++) s += (i % 2 ? "日" : "a"); String(s.length) + s[1] + s[2] + String(s.indexOf("日a日"))`, "1000日a1"},
		{"longConcatCompare", `var a = "", b = ""; for (var i = 0; i < 1000; i++) { a += "x"; b += "x"; } String(a === b) + String(a < b + "y") + String(a == b)`, "truetruetrue"},
		{"longConcatSplit", `var s = ""; for (var i = 0; i < 1000; i++) s += "a,"; String(s.split(",").length)`, "1001"},
		{"longConcatReplace", `var s = ""; for (var i = 0; i < 1000; i++) s += "a"; String(s.replace(/a/g, "bb").length)`, "2000"},
		{"longConcatJSON", `var s = ""; for (var i = 0; i < 1000; i++) s += "q"; String(JSON.parse(JSON.stringify(s)) === s)`, "true"},
		{"concatWithNumbersAndBooleans", `String(1 + "a" + true + null + undefined)`, "1atruenullundefined"},
		{"concatImmutable", `var a = "abc"; var b = a + "d"; var c = a + "e"; a + "," + b + "," + c`, "abc,abcd,abce"},
		{"stringIndexRead", `var s = "hello"; String(s[0]) + String(s[10]) + String(s[-1]) + String(s.length)`, "hundefinedundefined5"},
		{"stringIndexWriteIgnored", `var s = "abc"; s[0] = "z"; s`, "abc"},
		{"stringObjectEquality", `String(new String("a") == "a") + String(new String("a") === "a") + String(typeof new String("a"))`, "truefalseobject"},
		{"symbolVsString", `String(Symbol("a") === Symbol("a")) + String(typeof Symbol("a"))`, "falsesymbol"},
		{"symbolSameRef", `var s = Symbol("a"); var o = {}; o[s] = 1; String(o[s]) + String(Object.keys(o).length)`, "10"},
	})
}

// Rule pinned here (making current behavior explicit): the numeric type that
// Export returns depends on how the value was produced. A value that arrives
// as valueInt (an integer literal within int64 range, or a float result that
// floatToValue normalized within ±2^53) exports as int64. A literal that is
// rounded at parse time, such as 9007199254740993, or a float result beyond
// ±2^53 exports as float64. This path dependence is current public behavior
// and is fixed on purpose so that a value-representation migration cannot
// change it implicitly. Changing it must be a separate, explicit decision.
//
// TestValueSemanticsExport pins what Value.Export returns for each kind of
// primitive.
func TestValueSemanticsExport(t *testing.T) {
	r := jswani.New()
	eval := func(t *testing.T, src string) jswani.Value {
		t.Helper()
		v, err := r.RunString(src)
		if err != nil {
			t.Fatalf("run %q: %v", src, err)
		}
		return v
	}

	ints := []struct {
		src  string
		want int64
	}{
		{"0", 0},
		{"1", 1},
		{"-1", -1},
		{"42", 42},
		{"2147483647", 2147483647},
		{"2147483648", 2147483648},
		{"-2147483649", -2147483649},
		{"4294967296", 4294967296},
		{"9007199254740991", 9007199254740991},
		{"-9007199254740991", -9007199254740991},
		{"9007199254740992", int64(9007199254740992)},
		{"Math.pow(2, 53)", int64(9007199254740992)},
		{"3 * 4", 12},
		{"6 / 2", 3},
		{"0.5 + 0.5", 1},
		{"7 % 4", 3},
		{"Math.floor(2.7)", 2},
		{"parseInt('123')", 123},
		{"[1, 2, 3].length", 3},
		{"'abc'.length", 3},
		{"1 << 4", 16},
		{"-5 | 0", -5},
	}
	for _, tc := range ints {
		t.Run("int/"+tc.src, func(t *testing.T) {
			got := eval(t, tc.src).Export()
			i, ok := got.(int64)
			if !ok {
				t.Fatalf("Export() = %v (%T), want int64", got, got)
			}
			if i != tc.want {
				t.Errorf("Export() = %d, want %d", i, tc.want)
			}
		})
	}

	floats := []struct {
		src  string
		want float64
	}{
		{"0.5", 0.5},
		{"-1.5", -1.5},
		{"1 / 3", 1.0 / 3},
		{"0.1 + 0.2", 0.30000000000000004},
		{"9007199254740993", 9007199254740992},
		{"Math.pow(2, 63)", 9223372036854775808},
		{"1e21", 1e21},
		{"-1e300", -1e300},
		{"Infinity", math.Inf(1)},
		{"-Infinity", math.Inf(-1)},
		{"1 / 0", math.Inf(1)},
		{"Number.MAX_VALUE", math.MaxFloat64},
		{"Number.MIN_VALUE", 5e-324},
		{"Number.EPSILON", 2.220446049250313e-16},
	}
	for _, tc := range floats {
		t.Run("float/"+tc.src, func(t *testing.T) {
			got := eval(t, tc.src).Export()
			f, ok := got.(float64)
			if !ok {
				t.Fatalf("Export() = %v (%T), want float64", got, got)
			}
			if f != tc.want {
				t.Errorf("Export() = %v, want %v", f, tc.want)
			}
		})
	}

	t.Run("float/NaN", func(t *testing.T) {
		for _, src := range []string{"NaN", "0 / 0", "Math.sqrt(-1)", "Number('x')"} {
			got := eval(t, src).Export()
			f, ok := got.(float64)
			if !ok || !math.IsNaN(f) {
				t.Errorf("%s: Export() = %v (%T), want float64 NaN", src, got, got)
			}
		}
	})

	t.Run("float/negZero", func(t *testing.T) {
		got := eval(t, "-0").Export()
		f, ok := got.(float64)
		if !ok {
			t.Fatalf("Export() = %v (%T), want float64", got, got)
		}
		if f != 0 || !math.Signbit(f) {
			t.Errorf("Export() = %v, want -0", f)
		}
	})

	t.Run("string", func(t *testing.T) {
		for _, tc := range []struct{ src, want string }{
			{`"hello"`, "hello"},
			{`""`, ""},
			{`"a" + "b"`, "ab"},
			{`"日本語"`, "日本語"},
			{`"😀"`, "😀"},
			{`["x", "y"].join("-")`, "x-y"},
			{`var s = ""; for (var i = 0; i < 2000; i++) s += "ab"; s`, strings.Repeat("ab", 2000)},
		} {
			got := eval(t, tc.src).Export()
			s, ok := got.(string)
			if !ok {
				t.Fatalf("%s: Export() = %v (%T), want string", tc.src, got, got)
			}
			if s != tc.want {
				t.Errorf("%s: Export() = %q, want %q", tc.src, s, tc.want)
			}
		}
	})

	t.Run("bool", func(t *testing.T) {
		if got := eval(t, "true").Export(); got != true {
			t.Errorf("true: Export() = %v (%T)", got, got)
		}
		if got := eval(t, "1 > 2").Export(); got != false {
			t.Errorf("1 > 2: Export() = %v (%T)", got, got)
		}
	})

	t.Run("bigint", func(t *testing.T) {
		for _, tc := range []struct{ src, want string }{
			{"10n", "10"},
			{"9007199254740993n * 2n", "18014398509481986"},
		} {
			got := eval(t, tc.src).Export()
			b, ok := got.(*big.Int)
			if !ok {
				t.Fatalf("%s: Export() = %v (%T), want *big.Int", tc.src, got, got)
			}
			if b.String() != tc.want {
				t.Errorf("%s: Export() = %s, want %s", tc.src, b, tc.want)
			}
		}
	})

	t.Run("symbol", func(t *testing.T) {
		for _, tc := range []struct{ src, want string }{
			{"Symbol('desc')", "desc"},
			{"Symbol.iterator", "Symbol.iterator"},
		} {
			got := eval(t, tc.src).Export()
			if s, ok := got.(string); !ok || s != tc.want {
				t.Errorf("%s: Export() = %v (%T), want string %q", tc.src, got, got, tc.want)
			}
		}
	})

	t.Run("nullAndUndefined", func(t *testing.T) {
		for _, src := range []string{"null", "undefined", "void 0"} {
			if got := eval(t, src).Export(); got != nil {
				t.Errorf("%s: Export() = %v (%T), want nil", src, got, got)
			}
		}
	})

	t.Run("containers", func(t *testing.T) {
		arr, ok := eval(t, "[1, 'a', 2.5, null, true]").Export().([]interface{})
		if !ok || len(arr) != 5 {
			t.Fatalf("array Export() = %v (%T)", arr, arr)
		}
		if arr[0] != int64(1) || arr[1] != "a" || arr[2] != 2.5 || arr[3] != nil || arr[4] != true {
			t.Errorf("array elements = %#v", arr)
		}
		obj, ok := eval(t, "({i: 1, f: 1.5, s: 'x', b: false, n: null, u: undefined})").Export().(map[string]interface{})
		if !ok {
			t.Fatalf("object Export() type mismatch")
		}
		if obj["i"] != int64(1) || obj["f"] != 1.5 || obj["s"] != "x" || obj["b"] != false {
			t.Errorf("object = %#v", obj)
		}
		if v, present := obj["n"]; !present || v != nil {
			t.Errorf("null property should export as present nil, got %v present=%v", v, present)
		}
		if v, present := obj["u"]; !present || v != nil {
			t.Errorf("undefined property should export as present nil, got %v present=%v", v, present)
		}
	})

	t.Run("holesExportNil", func(t *testing.T) {
		arr, ok := eval(t, "[1,,3]").Export().([]interface{})
		if !ok || len(arr) != 3 {
			t.Fatalf("array Export() = %v (%T)", arr, arr)
		}
		if arr[0] != int64(1) || arr[1] != nil || arr[2] != int64(3) {
			t.Errorf("array = %#v", arr)
		}
	})

	t.Run("conversions", func(t *testing.T) {
		if got := eval(t, "5").ToInteger(); got != 5 {
			t.Errorf("ToInteger = %d", got)
		}
		if got := eval(t, "5.9").ToInteger(); got != 5 {
			t.Errorf("ToInteger(5.9) = %d", got)
		}
		if got := eval(t, "-5.9").ToInteger(); got != -5 {
			t.Errorf("ToInteger(-5.9) = %d", got)
		}
		if got := eval(t, "'12'").ToInteger(); got != 12 {
			t.Errorf("ToInteger('12') = %d", got)
		}
		if got := eval(t, "2.5").ToFloat(); got != 2.5 {
			t.Errorf("ToFloat = %v", got)
		}
		if got := eval(t, "7").ToFloat(); got != 7 {
			t.Errorf("ToFloat(7) = %v", got)
		}
		for src, want := range map[string]bool{"1": true, "0": false, "''": false, "NaN": false, "null": false, "'0'": true, "-0": false, "undefined": false} {
			if got := eval(t, src).ToBoolean(); got != want {
				t.Errorf("ToBoolean(%s) = %v, want %v", src, got, want)
			}
		}
	})
}

// TestValueSemanticsToValueRoundTrip checks Go -> JS -> Go: values given to
// Runtime.Set / ToValue behave in JS as the equivalent JS value and export
// back to the same Go type.
func TestValueSemanticsToValueRoundTrip(t *testing.T) {
	tests := []struct {
		name   string
		in     interface{}
		script string
		want   string
		export interface{} // expected Export() of the value read back
	}{
		{"int64Small", int64(5), `String(typeof v) + String(v + 1)`, "number6", int64(5)},
		{"int64Negative", int64(-5), `String(v * 2)`, "-10", int64(-5)},
		{"int64Zero", int64(0), `String(Object.is(v, 0)) + String(1 / v)`, "trueInfinity", int64(0)},
		{"int64MaxSafe", int64(9007199254740991), `String(v) + "," + String(v + 1)`, "9007199254740991,9007199254740992", int64(9007199254740991)},
		{"int64Pow32", int64(4294967296), `String(v | 0) + "," + String(v >>> 0) + "," + String(v + 1)`, "0,0,4294967297", int64(4294967296)},
		{"int64Bits", int64(2147483648), `String(v | 0) + "," + String(v >>> 0)`, "-2147483648,2147483648", int64(2147483648)},
		{"int64Negative2p31", int64(-2147483649), `String(v >>> 0) + "," + String(v)`, "2147483647,-2147483649", int64(-2147483649)},
		{"intPlain", 7, `String(v) + typeof v`, "7number", int64(7)},
		{"int32", int32(-3), `String(v) + typeof v`, "-3number", int64(-3)},
		{"uint8", uint8(200), `String(v + 100)`, "300", int64(200)},
		{"float64Frac", 1.5, `String(v) + String(v * 2)`, "1.53", 1.5},
		{"float64Pow63", math.Pow(2, 63), `String(v)`, "9223372036854776000", float64(9223372036854775808)},
		{"float64Inf", math.Inf(1), `String(v) + String(v === Infinity)`, "Infinitytrue", math.Inf(1)},
		{"float64NegInf", math.Inf(-1), `String(v)`, "-Infinity", math.Inf(-1)},
		{"float64NaN", math.NaN(), `String(v) + String(Number.isNaN(v)) + String(v === v)`, "NaNtruefalse", math.NaN()},
		{"float64NegZero", math.Copysign(0, -1), `String(Object.is(v, -0)) + String(1 / v)`, "true-Infinity", math.Copysign(0, -1)},
		{"float32", float32(0.5), `String(v)`, "0.5", 0.5},
		{"stringASCII", "hello", `String(v === "hel" + "lo") + String(v.length)`, "true5", "hello"},
		{"stringEmpty", "", `String(v === "") + String(v.length)`, "true0", ""},
		{"stringUnicode", "日本語😀", `String(v.length) + String(v === "日本語" + "😀")`, "5true", "日本語😀"},
		{"boolTrue", true, `String(v === true) + typeof v`, "trueboolean", true},
		{"boolFalse", false, `String(v === false) + String(!v)`, "truetrue", false},
		{"nilIsNull", nil, `String(v === null) + typeof v`, "trueobject", nil},
		// int64/uint64 beyond ±2^53 are rounded to a JS Number (double).
		{"int64Unsafe", int64(9007199254740993), `String(v)`, "9007199254740992", float64(9007199254740992)},
		{"int64Max", int64(math.MaxInt64), `String(v)`, "9223372036854776000", float64(9.223372036854776e+18)},
		{"int64Min", int64(math.MinInt64), `String(v)`, "-9223372036854776000", float64(-9.223372036854776e+18)},
		{"uint64Unsafe", uint64(9007199254740993), `String(v)`, "9007199254740992", float64(9007199254740992)},
		{"uint64Max", uint64(math.MaxUint64), `String(v)`, "18446744073709552000", float64(1.8446744073709552e+19)},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			r := jswani.New()
			if err := r.Set("v", c.in); err != nil {
				t.Fatalf("Set: %v", err)
			}
			v, err := r.RunString(c.script)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := v.String(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
			if exp := r.Get("v").Export(); !exportEqual(exp, c.export) {
				t.Errorf("Get(v).Export() = %v (%T), want %v (%T)", exp, exp, c.export, c.export)
			}
			if exp := r.ToValue(c.in).Export(); !exportEqual(exp, c.export) {
				t.Errorf("ToValue().Export() = %v (%T), want %v (%T)", exp, exp, c.export, c.export)
			}
		})
	}

	t.Run("roundTripThroughJS", func(t *testing.T) {
		r := jswani.New()
		for _, in := range []interface{}{int64(12), 2.5, "s", true, int64(-9007199254740991), math.Inf(1)} {
			if err := r.Set("v", in); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunString("v")
			if err != nil {
				t.Fatal(err)
			}
			if got, want := v.Export(), r.ToValue(in).Export(); !exportEqual(got, want) {
				t.Errorf("round trip of %v (%T) gave %v (%T), want %v (%T)", in, in, got, got, want, want)
			}
		}
	})

	t.Run("goFuncSeesTypes", func(t *testing.T) {
		r := jswani.New()
		var got []interface{}
		err := r.Set("sink", func(call jswani.FunctionCall) jswani.Value {
			for _, a := range call.Arguments {
				got = append(got, a.Export())
			}
			return jswani.Undefined()
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunString(`sink(1, 1.5, "s", true, null, undefined, 6 / 2, 2 ** 53, 2 ** 53 + 2)`); err != nil {
			t.Fatal(err)
		}
		want := []interface{}{int64(1), 1.5, "s", true, nil, nil, int64(3), int64(9007199254740992), float64(9007199254740994)}
		if len(got) != len(want) {
			t.Fatalf("got %d args, want %d", len(got), len(want))
		}
		for i := range want {
			if !exportEqual(got[i], want[i]) {
				t.Errorf("arg %d = %v (%T), want %v (%T)", i, got[i], got[i], want[i], want[i])
			}
		}
	})
}

func exportEqual(a, b interface{}) bool {
	if fa, ok := a.(float64); ok {
		fb, ok := b.(float64)
		if !ok {
			return false
		}
		if math.IsNaN(fa) && math.IsNaN(fb) {
			return true
		}
		return fa == fb && math.Signbit(fa) == math.Signbit(fb)
	}
	return a == b
}

// TestValueSemanticsConcurrentProgram runs one compiled Program in many
// Runtimes at the same time. A Program is immutable after compilation and
// must be safely shareable; run with -race to check.
func TestValueSemanticsConcurrentProgram(t *testing.T) {
	const src = `
(function() {
  var parts = [];
  var o = {a: 1, b: "two", c: 3.5};
  for (var i = 0; i < 200; i++) {
    o.a = o.a + i;
    parts.push(i % 7 === 0 ? "x" + i : i * 0.5);
  }
  var m = new Map([[-0, "z"], [NaN, "n"]]);
  var s = "";
  for (var j = 0; j < 300; j++) s += "日a";
  var holes = [1,,3];
  var getter = {get g() { return o.a * 2; }};
  return [
    o.a, o.b, o.c, parts.length, parts[7], parts[8],
    m.get(0), m.get(NaN), s.length, s.indexOf("a日"),
    (1 in holes), holes.length, getter.g,
    String(9007199254740993), String(1 / -0), String(2147483648 | 0),
    JSON.stringify({u: undefined, n: null, h: [1,,3]})
  ].join("|");
})()`
	prg, err := jswani.Compile("concurrent.js", src, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ref, err := jswani.New().RunProgram(prg)
	if err != nil {
		t.Fatalf("reference run: %v", err)
	}
	want := ref.String()
	const wantFixed = `19901|two|3.5|200|x7|4|z|n|600|1|false|3|39802|9007199254740992|-Infinity|-2147483648|{"n":null,"h":[1,null,3]}`
	if want != wantFixed {
		t.Fatalf("reference result = %q, want %q", want, wantFixed)
	}

	const workers = 16
	const iterations = 20
	var wg sync.WaitGroup
	errs := make(chan string, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				v, err := jswani.New().RunProgram(prg)
				if err != nil {
					errs <- "run: " + err.Error()
					return
				}
				if got := v.String(); got != want {
					errs <- "got " + got
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// TestValueSemanticsUnnormalizedPlusZero pins the behaviour of an
// unnormalized valueFloat(+0). The _inc/_dec default branch and parseFloat can
// produce a float +0 rather than an int 0 (e.g. incrementing the string "-1").
// The stage-2 isFloatZeroValue predicate must keep catching both signs of float
// zero at the Map/Set/Array key-normalization sites, exactly as the old IEEE
// comparison against the negative-zero sentinel did; a bit-exact -0-only check
// would break these cases.
func TestValueSemanticsUnnormalizedPlusZero(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"incStringMinusOneIsPlusZero",
			`var s = "-1"; s++; String(Object.is(s, 0)) + "/" + String(Object.is(s, -0))`,
			"true/false"},
		{"plusZeroFloatKeyFindsIntZero",
			`var s = "-1"; s++; var m = new Map(); m.set(s, "x"); String(m.get(0)) + "/" + String(m.get(-0)) + "/" + String(m.has(0))`,
			"x/x/true"},
		{"plusZeroFloatArrayIncludes",
			`var s = "-1"; s++; String([0].includes(s)) + "/" + String([-0].includes(s))`,
			"true/true"},
	})
}

// TestValueSemanticsSpeciesUndefinedConstructor pins that SpeciesConstructor
// falls back to the default constructor when the "constructor" property is
// undefined. Stage 2 rewrote those checks as isEmptyValue/isUndefinedValue/
// isNullValue conjunctions in Runtime.speciesConstructor and
// speciesConstructorObj; these cases pin that the undefined check was not lost
// (a version without it passes the whole existing suite but throws here).
func TestValueSemanticsSpeciesUndefinedConstructor(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"speciesUndefinedConstructorDefaults",
			`var a = [1,2,3]; Object.defineProperty(a, "constructor", {value: undefined}); String(a.map(function(x){return x*2;}).join(","))`,
			"2,4,6"},
		{"speciesUndefinedArrayBufferCtorDefaults",
			`var ab = new ArrayBuffer(8); Object.defineProperty(ab, "constructor", {value: undefined}); String(ab.slice(0,4).byteLength)`,
			"4"},
	})
}
