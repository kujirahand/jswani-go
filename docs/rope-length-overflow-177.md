[日本語版はこちら](rope-length-overflow-177-ja.md)

# Rope length overflow: negative-length strings (Issue #177)

## Problem

A rope (`concatString`) records its length as the plain `int` sum of its
children's lengths and never materialises the content, so repeated
concatenation can grow the recorded length without bound. None of the
length additions checked for overflow, so once the sum passed
`math.MaxInt` it wrapped to a negative value and produced a corrupt
string. Found during the strict review of PR #175, which added a
defensive check on the `join` side only and left the rope itself out of
scope.

Measured on the base (main f482748):

```js
var cur = "ab";
var R = "ab";
for (var i = 0; i < 61; i++) { cur += cur; R += cur; }
R.length;        // 9223372036854776000 (= 2^63 - 2, still positive)
var neg = "xy" + R;
neg.length;      // -9223372036854776000 (wrapped to math.MinInt)
neg.length < 0;  // true
!!neg;           // false: a huge string is falsy
"éy" + R;        // the unicode receiver path wraps the same way
```

Observable inconsistencies of a negative-length rope:

- `.length` is negative.
- `concatString.ToBoolean()` tests `length > 0`, so the huge string is
  falsy.
- The wrap through `concatString.Concat` itself is worse: the wrapped
  negative total satisfies `totalLen <= concatThreshold`, so the code
  takes the flatten path and tries to materialise an exabyte-sized
  string — observed as a hang of 38+ seconds without a memory limit,
  or, with one, an incidental `RangeError: Invalid array or string
  length` converted from the allocator's makeslice panic. Neither is a
  clean error at the concatenation point.
- Downstream code that trusts the length (the `join` preallocation
  fixed defensively in PR #175, builders' `Grow`, and so on) inherits
  the broken invariant.

## Root cause

The recorded length is summed, unchecked, at every rope-creating site:

- `concatString.Concat` in `jswani/string_concat.go`:
  `totalLen := s.length + other.Length()`
- `asciiString.Concat` (kindConcat case) in `jswani/string_ascii.go`:
  `length: len(s) + o.length`
- `unicodeString.Concat` (kindConcat case) in
  `jswani/string_unicode.go`: `length: s.Length() + o.length`

The remaining `totalLen` sums in the ascii/unicode `Concat` methods add
lengths of flat, materialised strings; two such strings cannot overflow
in practice (both physically exist in memory), but they feed the same
rope length field when the result becomes a rope, so they were put
under the same check for uniformity.

## Fix

A single checked helper in `jswani/string_concat.go`:

```go
func concatLength(left, right int) int {
	length := left + right
	if length < 0 {
		panic(rangeError("Invalid string length"))
	}
	return length
}
```

Both operands are non-negative, so the sum overflows exactly when the
result is negative (a single addition of two non-negative ints wraps at
most once), which makes the sign test an exact overflow test. All
eleven length sums in the three `Concat` methods now go through it.

Throwing a `RangeError` at the overflowing concatenation matches other
engines (V8 throws `RangeError: Invalid string length`) and the
codebase's existing convention: `toStringLen` and
`unicodeStringBuilder.Grow` already `panic(rangeError("Invalid string
length"))`, and `safeMul` panics the same way on multiplication
overflow. No new maximum length is imposed: lengths below the
representable limit keep working (pinned by a test), only the
unrepresentable sum is rejected.

## Tests

`jswani/tests/string_rope_length_overflow_test.go` builds ropes just
below the int boundary without materialising content — lengths
2^(W-2) and 2^(W-1) - 2 for word size W (2^62 and 2^63 - 2 on 64-bit,
2^30 and 2^31 - 2 on 32-bit; the doubling count is derived from
`bits.UintSize` so the same cases pin the boundary on both) — and
pins:

- lengths just below the limit stay positive and usable;
- each of the three overflow sites (ascii receiver, unicode receiver,
  rope receiver) throws `RangeError: Invalid string length`;
- the error is a genuine `RangeError` instance and the operands are
  intact after the failed concatenation;
- ordinary concatenation is unaffected.

Before the fix, the three overflow cases failed (no throw for the
ascii/unicode receivers; the incidental allocator message for the rope
receiver). Mutation checks (restored from backup copies): removing the
negative check from `concatLength` makes all three overflow cases fail;
reverting just the ascii kindConcat site to the raw sum makes only the
ascii case fail.

## Follow-up from the strict review

The strict review of this PR checked the earlier working assumption
that `String.prototype.concat` could be left out because its
`totalLen` only sums materialised strings. That assumption is wrong:
the same materialised string can be passed repeatedly, so the sum is
not bounded by memory. On a 32-bit platform, `"é".concat` with 256
aliases of one 16 MiB string sums to 1 + 2^32, which wraps past a full
turn back to 1; the unicode path then allocated `make([]uint16, 2)`
and indexed past it, crashing the host with an unrecovered
index-out-of-range panic instead of throwing. The two accumulation
sites in `stringproto_concat` now also go through `concatLength`, and
`TestStringProtoConcatLengthOverflow32Bit` pins the behaviour (it runs
only on 32-bit platforms; in the development environment 386 binaries
cannot execute, so there it is compile-verified only).

The VM's `concatStrings` instruction was analysed as well: it flattens
ropes first and feeds the summed length only to `strings.Builder` /
`unicodeStringBuilder`, which are append-based — `Grow` is a capacity
hint, and a negative sum already panics via `toStringLen` / `Grow`. A
wrapped sum there can neither produce a wrong result nor crash, so it
was left unchanged.

## Performance

The check inlines to an add, a compare and a branch. Deterministic
metrics are unchanged: StringConcat / StringOps / StringLarge /
StringRegexp show identical B/op and allocs/op before and after.
Interleaved A/B timing medians: StringConcat about +3% in calm
conditions (within the ±4% code-layout noise band repeatedly observed
in this project; a variant with the check removed but the helper call
kept measured the same band, and StringLarge measured about 1%
faster), StringOps and StringRegexp overlapping, StringLarge slightly
faster. No benchmark's expected output changed.
