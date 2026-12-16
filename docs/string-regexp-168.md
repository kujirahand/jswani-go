[日本語版はこちら](string-regexp-168-ja.md)

# StringRegexp improvement (Issue #168)

Goal: cut the waste in the regular-expression paths exercised by
the StringRegexp benchmark. Beating the go-quickjs interpreter was
not the goal; this round is an improvement pass.

## Baseline (main 67c0ebe)

- BenchmarkStringRegexp: 675.7 MB/op, 3,992,066 allocs/op
  (deterministic). Wall time on this shared VM varies widely
  (1,947 ms/op at analysis time; ~2,530 ms/op in a loaded 1x run),
  so time is judged only by alternating-rounds A/B medians.
- Ratio to the go-quickjs interpreter: about 2.68x at analysis
  time (about 3.2x in this session's loaded 1x runs — the quickjs
  numbers move with the machine load too).

Section breakdown (each section includes the program prologue;
base, benchtime 3x for B/op and allocs):

| Section | B/op | allocs/op |
| --- | --- | --- |
| test | 63.6 MB | 513k |
| exec | 98.9 MB | 841k |
| match | 293.7 MB | 937k |
| replace | 106.9 MB | 1,534k |
| split | 109.7 MB | 746k |
| search | 68.4 MB | 841k |

## Where the bytes and time went

Profiling (allocation profile of the full benchmark, CPU profile
of the match section) separated "path waste" from "engine wall":

Path waste (fixed below):

- `matchPairCollector.add` alone accounted for 31% of all bytes
  allocated by the benchmark (197 MB). Its first chunk is 256
  ints (2 KB) no matter how few matches a scan finds; a typical
  global match over one line of text finds a handful.
- The single-match path converted the target string to UTF-16
  into a fresh buffer on every call (86 MB in the test section
  alone, 69% of it): the wrapper cache was *cleared* whenever a
  call did not match, so exec/test/search loops over distinct
  strings never reused anything.
- `split` materialised full capture results for every match even
  when the pattern has no capture groups and only the match
  ranges are needed.

Engine wall (not addressed):

- The regexp2 engine itself: `Runner.scan` is ~37% of the match
  section's cumulative CPU. jswani delegates matching to
  regexp2; its per-step cost is structural.
- replace: dominated by the replacement-callback call cost
  (~570k calls) and the engine — the section is unchanged by
  this round.
- Every regex literal evaluation constructs a RegExp object
  (spec-required); the construction cost is shared by all
  sections.

## Changes

All three changes are in `jswani/regexp.go` and
`jswani/builtin_regexp.go`; no benchmark-specific tuning.

### A. Smaller first chunk in the match-pair collector

`matchPairCollector` now starts with a 32-int chunk and keeps
doubling up to the existing 16,384-int cap. Large scans reach
the cap in a few steps; small scans stop paying 2 KB up front.

### B. Recycle the single-match conversion buffer

`findSubmatchIndexUTF16` used to call `s.utf16Runes()` (a fresh
allocation) on every cache miss, and dropped the cache entry
whenever a call did not match. Now:

- On a miss, the previous entry is detached (kept in a local)
  and its rune buffer is refilled for the new target by the new
  `fillRunes` helper, which is exactly `s.utf16Runes()`'s
  conversion written into a caller-owned buffer
  (`devirtualizeString` flattens every representation, including
  concat strings). Detaching first keeps a panic during
  matching from leaving a live entry pointing at runes that no
  longer belong to its target.
- The conversion is cached whether or not the call matched: it
  is a pure function of the target, and every cache reader
  guards on `target.SameAs` (plus `posMap == nil` for the
  UTF-16 path), so a cached conversion can never be used for
  the wrong string. The entry struct itself is reused when the
  result is stored.

Two designs were tried and rejected on measurement:

- A scratch-buffer field on `regexp2Wrapper`: the wrapper is
  cloned on every regex literal evaluation
  (`regexpPatternAlloc`), so +24 bytes per wrapper made the
  search section *worse* (+3 MB) — the literal-construction
  cost is per-evaluation, not per-object-lifetime.
- Collecting split's pairs first and converting them to
  capture results afterwards: the intermediate slice plus the
  result objects cost more than the collected path (split
  +9.5 MB). See C for the design that worked.

### C. Streaming split for patterns without capture groups

`RegExp.prototype[Symbol.split]` now streams match ranges
through `regexpPattern.forEachMatchPair` into a new
`splitFieldBuilder` when the pattern has no capture groups,
instead of materialising a `regexpResult` (with group strings)
per match. The builder mirrors the collected path's field
construction step for step, including the empty-match hack.
Two subtleties:

- The scan runs to completion even after the limit is reached,
  because the legacy RegExp properties (`RegExp.lastMatch`,
  `RegExp.$1`, …) reflect the *last match of the whole scan*
  on the collected path — verified against the base engine
  (`"a1b2c3".split(/\d/, 1)` leaves `RegExp.lastMatch === "3"`).
  The builder therefore records `limitReached` and keeps
  scanning without appending fields.
- A pattern with capture groups makes the pair scan report
  failure before the callback observes a single match, so the
  collected path takes over; the streamed fields are local to
  the call, so abandoning the attempt is invisible.

A `SplitStreamCount` opcount counter (build tag
`jswani_opcount`, same pattern as `NewMicroCount`) lets tests
assert the streaming path actually runs.

## Results

Alternating-rounds A/B (7 rounds, GOMAXPROCS=1, median of
per-round ratios; <1 is faster):

| Benchmark | ratio |
| --- | --- |
| BenchmarkStringRegexp | 0.930 |
| Section test | 0.780 |
| Section match | 0.786 |
| Section exec | 0.836 |
| Section search | 0.877 |
| Section split | 0.904 |
| Section replace | 1.020 (path untouched) |

Deterministic totals for the full benchmark: B/op
677.9 MB → 394.8 MB (−41.8%), allocs/op 3,992,368 → 3,571,886
(−10.5%). Per section, B/op: test −80.1%, match −60.4%,
split −28.2%, exec −24.5%, replace +0.1%, search +0.1%.

Same-session 1x head-to-head: jswani 2,530 → 2,071 ms against
the go-quickjs interpreter's 794 → 914 ms in the same runs,
i.e. the ratio moved from ~3.2x to ~2.3x. These single runs
are load-sensitive; the controlled figure is the −7% A/B time
median and the −41.8% bytes above. This is an improvement,
not a win: the interpreter is still more than twice as fast,
and the remaining gap is the regexp2 engine's scan cost, the
replacement-callback call cost in replace, and per-literal
RegExp construction — none of which this round touches.

The other 18 benchmarks show no allocation changes beyond
±0.4% single-run jitter (B/op and allocs compared per
benchmark), and adjacent-benchmark time A/B medians are
StringOps 1.000, StringLarge 1.006, JSON 1.044 (identical
B/op and allocs; within this VM's spread of 0.96–1.24) and
Mandelbrot 0.968 — the Mandelbrot and StringLarge wins over
the interpreter are unaffected. The benchmark's expected
result string is unchanged (verified by
TestBenchmarkProgramsRun and TestCompareProgramsRun).

## Verification

- Semantics were pinned *before* optimising, in
  `jswani/tests/regexp_fastpath_semantics_test.go`: global
  match across collector chunks, empty and sticky matches,
  one RegExp object interleaved over different strings
  (lastIndex progression, non-ASCII and surrogate-pair
  indices, concat-string targets, end anchors), split with
  empty matches / limits / capture groups, and the legacy
  RegExp properties after match and after split on both the
  streaming and collected paths. All cases pass on the
  pre-change engine except where noted in the file; one
  pre-existing deviation (`"".split(/x*/)` → `[]`) is pinned
  as-is and is out of scope.
- `jswani/tests/regexp_split_stream_opcount_test.go`
  (tag `jswani_opcount`) asserts the streaming split path
  fires for group-less patterns and does not fire for grouped
  ones.
- The white-box `TestRegexpConsecutiveMatchCache` pinned the
  old "non-match clears the cache" invariant; it now pins the
  new one (the cache holds the last attempted target's
  conversion, match or not) for the non-unicode path. The
  unicode path's behaviour is unchanged.
- Mutation testing (mutants restored from backup copies):
  dropping the collector's final chunk in `pairs()`,
  not refilling the recycled buffer, using a stale buffer,
  taking the matcher's legacy properties from the first
  match, and never reaching the split limit are all detected.
  The `fillRunes` unicode off-by-one survived at first; an
  end-anchor case (`execUnicodeEndAnchor`) was added and now
  detects it. One mutant is equivalent by construction:
  removing `mstart == 0` from the split empty-match skip —
  `lastIndex` starts at 0 and match positions are
  non-decreasing, so `mstart == lastIndex` already covers it
  (the same redundancy exists in the collected path).
- `go vet ./...`, `go test -short ./...`, the full Test262
  suite (`go test ./jswani -run TestTC39`), and race runs over
  the tests package and the regexp tests all pass.
