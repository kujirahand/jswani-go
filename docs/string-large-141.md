# String processing speedups: beating the quickjs interpreter on StringLarge (Issue #141)

[日本語版はこちら](string-large-141-ja.md)

## Goal

Beat the go-quickjs **interpreter** (no JIT) on the StringLarge
benchmark, the closest remaining benchmark after Mandelbrot
(Issue #139). No claim is made against the JIT build.

## Starting point (this VM, linux/amd64, Go 1.27.3, main 2c1fd18)

`just bench` (benchtime=1s): StringLarge jswani 1096.69 ms/op, goja
2297.89, quickjs interpreter 979.41 — a 1.12x gap. A single run of the
benchmark allocated 303 MB/op in 74k allocations.

## Profile first (measured, not guessed)

Section timings of string-large.js (setup subtracted, approximate):

| Section | Time | Share |
|---|---:|---:|
| (1) indexOf scans (672k method calls) | ≈203 ms | 18% |
| (2) includes | ≈20 ms | 2% |
| (3) split("\n") / split(" ") | ≈184 ms | 17% |
| (4) replace(/dog/g) + indexOf | ≈227 ms | 21% |
| (5) match / replace (regexp) | ≈273 ms | 25% |
| (6) slice + charCodeAt (1.12M method calls) | ≈278 ms | 25% |

CPU profile findings:

- `getPropCallee` was cum 27% of section (1) and 32% of section (6).
  **Named reads on primitive strings were never served by the propIC**
  (it only handles objects), so all ~1.79M method calls created a
  String wrapper object and walked String.prototype → Object.prototype.
- Allocation profile: `stringproto_split` cum 44% (the intermediate
  `[]string` built by `strings.SplitN` dominates; the pieces are then
  copied again into `[]Value`), regexp find-all collection cum 40%
  (one 40-byte `regexpResult` header per match, ~1.34M matches/op).
- The regexp2 scan itself is a cost both engines share; it was left
  alone.

## Changes

1. **Primitive string inline cache** (`propIC.scache`,
   `loadStrPrim`/`recordStrPrim` in compiler_regprops.go). A named
   read on a primitive string resolves to an own data property of
   String.prototype (depth 0) or of its prototype (depth 1); both are
   templatedObjects, so — following the tmplEntry precedent — the
   entry is keyed on their identity and `propGen`, which every
   own-property mutation path bumps (setOwnStr,
   defineOwnPropertyStr, deleteStr). A cached `*valueProperty` is
   re-read on each hit, accessors are never cached (a getter still
   runs with the primitive as receiver via the slow path), a
   prototype swap is caught by the identity check, and "length" is
   excluded (served by the existing isLength fast path). The cache is
   consulted only on a `loadFast` miss, so object hit paths pay
   nothing. Call sites: getProp, getPropCallee, getPropRecv,
   getPropRecvCallee, getPropNum and the fused regGetProp family.
2. **Direct ASCII split** (`splitASCII` in builtin_string.go). The
   ASCII/ASCII case of `String.prototype.split` builds `[]Value`
   directly with the same semantics as `strings.SplitN` (including
   the empty separator and the limit+1-then-truncate behaviour),
   removing the intermediate `[]string` and one copy pass.
3. **Flat match ranges for regexp replace/match**
   (`findAllMatchPairs` in regexp.go, `stringReplacePairs` in
   builtin_string.go). A global replace whose replacement string
   contains no `$` never uses capture groups, and a global match only
   needs the matched ranges; both now collect flat start/end pairs
   instead of `[]regexpResult` when the pattern reports no capture
   groups (grouped patterns fall back to the general path). The
   legacy RegExp properties are updated from a synthetic group-less
   result for the last match, which is identical to the real one for
   such patterns; lastIndex handling is unchanged.

New tests in `jswani/tests/string_large_141_test.go` pin the
observable behaviour of all three: prototype mutation / getters /
shadowing / deletion after cache warm-up, the SplitN corner cases
(empty string, empty separator, limits), and the pairs paths
(lastIndex, legacy props, sticky chains, empty matches, unicode,
group fallbacks).

## Results (this VM, interleaved A/B, medians)

StringLarge, main vs this change (5 rounds, benchtime=3x):

| | main | after |
|---|---:|---:|
| median | 1119 ms/op | **871 ms/op** |
| B/op | ≈303 MB | ≈253 MB |

Head-to-head against the go-quickjs interpreter
(benchmarks/compare, benchtime=3x, two independent 5-round series):

| series | jswani median | quickjs median | rounds won |
|---|---:|---:|---:|
| 1 | 892.6 ms | 964.5 ms | 5/5 |
| 2 | 913.9 ms | 972.5 ms | 4/5 |

**Verdict: win** (median ratio 0.925–0.940x across the two series).
The margin is real but modest, and this VM is noisy; the result
string matches the expected value across all three engines
(TestCompareProgramsRun/string-large.js).

Side effects (19-benchmark A/B, jswani only): StringOps also improved
substantially (0.787x median in a 2-round sweep) thanks to the string
IC, StringConcat 0.937x, JSON 0.926x. Suspected regressions in
AsyncPromise / MapSet / NBody from the first sweep did not reproduce
under 5-round interleaved measurement (1.014x / 0.975x / 0.903x —
noise). Mandelbrot still beats the interpreter (161.6 vs 168.3 ms
median, 10x, 5 rounds) and is unchanged against main (1.000x).

## Mutation testing

Four mutants, all detected, all restored from backup copies:

1. Drop the `propGen` check in `loadStrPrim` → TestStrPrimIC*
   failed (stale value served after String.prototype gained a
   shadowing property).
2. Off-by-one in `splitASCII`'s separator skip → TestSplitASCIIDirect
   failed.
3. Match end +1 in `findAllMatchPairsUTF16` →
   TestRegexpMatchPairsPaths failed.
4. Swap gap/replacement write order in `stringReplacePairs` →
   TestRegexpMatchPairsPaths failed.

## Verification

- `go vet ./...` clean; changed files gofmt-clean (the files
  `gofmt -l` flags are pre-existing on main).
- `go test -short ./...` all pass; full `go test ./jswani`
  (including Test262 at the pinned commit) passes.
- Race detector: the new tests plus the string/regexp test subsets
  pass under `-race`.

## Costs and limits

- The string IC is a third propIC cache flavour, guarded by the same
  propGen mechanism as the tmpl IC; it covers string primitives only
  (number/boolean primitives still take the wrapper path).
- `findAllMatchPairs` duplicates the find-all iteration for the
  group-less case (UTF-16 and Unicode variants); grouped patterns pay
  one aborted scan before falling back.
- The remaining StringLarge cost is dominated by work both engines
  share (regexp2 scanning, spec-required result arrays in split and
  match).
