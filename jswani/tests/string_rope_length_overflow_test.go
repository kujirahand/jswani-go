package tests

import (
	"fmt"
	"math/bits"
	"testing"
)

// ropeOverflowDoublings returns the number of self-concatenations the
// prelude below performs. It is derived from the word size so that the
// constructed ropes sit just below the int overflow boundary on both
// 32-bit and 64-bit platforms.
func ropeOverflowDoublings() int {
	return bits.UintSize - 3
}

// TestStringRopeLengthOverflow pins the behaviour of string concatenation
// when the combined length of a rope (concatString) would exceed the
// maximum representable string length (Issue #177). The recorded length
// used to wrap around to a negative value, producing strings whose
// .length was negative and which were falsy despite being huge. As in
// other engines, the overflowing concatenation itself must throw a
// RangeError ("Invalid string length").
//
// The prelude builds, without allocating the content:
//   - cur: a rope of length 2^(W-2)
//   - R:   a rope of length 2^(W-1) - 2 (the largest length reachable here)
//
// W is the word size (bits.UintSize). On 64-bit platforms these lengths
// are 2^62 and 2^63 - 2; on 32-bit platforms 2^30 and 2^31 - 2.
var ropeOverflowPrelude = fmt.Sprintf(`
var cur = "ab";
var R = "ab";
for (var i = 0; i < %d; i++) { cur += cur; R += cur; }
`, ropeOverflowDoublings())

func TestStringRopeLengthOverflow(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// Lengths just below the limit keep working: no eager cap.
		{"nearLimitLengthsStayPositive", ropeOverflowPrelude + `
[R.length > 0, cur.length > 0, !!R, (R + "x").length > 0, ("x" + R).length > 0].join(",");`,
			"true,true,true,true,true"},
		// asciiString.Concat with a rope operand used to record
		// length 2 + (2^(W-1) - 2), wrapping to math.MinInt.
		{"asciiReceiverOverflow", ropeOverflowPrelude + `
try { "xy" + R; "no-throw"; } catch (e) { e.name + ": " + e.message; }`,
			"RangeError: Invalid string length"},
		// unicodeString.Concat with a rope operand, same wrap.
		{"unicodeReceiverOverflow", ropeOverflowPrelude + `
try { "éy" + R; "no-throw"; } catch (e) { e.name + ": " + e.message; }`,
			"RangeError: Invalid string length"},
		// concatString.Concat: 2^(W-2) + 2^(W-2) wraps to math.MinInt.
		// The wrapped total used to take the flatten path (totalLen <=
		// concatThreshold) and attempt to materialise the string.
		{"ropeReceiverOverflow", ropeOverflowPrelude + `
try { cur + cur; "no-throw"; } catch (e) { e.name + ": " + e.message; }`,
			"RangeError: Invalid string length"},
		// The error must be a genuine RangeError instance, and the
		// operands must be unaffected by the failed concatenation.
		{"overflowIsRangeErrorAndOperandsIntact", ropeOverflowPrelude + `
var name = "";
try { cur + cur; } catch (e) { name = (e instanceof RangeError) ? "RangeError" : "other"; }
[name, cur.length > 0, !!cur].join(",");`,
			"RangeError,true,true"},
		// Ordinary concatenation is unaffected. Variables keep the
		// expression off the compiler's constant-folding path, so the
		// runtime concatenation is what is exercised.
		{"ordinaryConcatUnaffected", `
var a = "foo", b = "bar"; a + b + "baz";`, "foobarbaz"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runTPKScript(t, tc.src, tc.want)
		})
	}
}

// TestStringProtoConcatLengthOverflow32Bit pins the 32-bit behaviour of
// String.prototype.concat when the same materialised string is passed
// many times: the argument lengths are summed without allocating new
// content per argument, so on a 32-bit platform the unchecked sum could
// wrap past a full turn and come back as a small positive number. The
// unicode path then allocated a tiny buffer and indexed past it,
// crashing the host with an unrecovered index-out-of-range panic
// instead of throwing. The accumulation now goes through concatLength,
// so the call throws a RangeError like any other over-long
// concatenation. On 64-bit platforms the same script legitimately
// attempts a huge allocation, so the case only runs on 32-bit.
func TestStringProtoConcatLengthOverflow32Bit(t *testing.T) {
	if bits.UintSize != 32 {
		t.Skip("the accumulated length only overflows int on 32-bit platforms")
	}
	runTPKScript(t, `
var s = "a".repeat(1 << 24);
var args = [];
for (var i = 0; i < 256; i++) { args.push(s); }
try { "é".concat.apply("é", args); "no-throw"; } catch (e) { e.name + ": " + e.message; }`,
		"RangeError: Invalid string length")
}
