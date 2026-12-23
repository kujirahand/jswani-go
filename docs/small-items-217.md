# Small-items round: Issue #205 proposal 6 leftovers (Issue #217)

[日本語版はこちら](small-items-217-ja.md)

Base: main `f524e4b` (PRs #207/#208/#211/#212 merged). Each item was
measured before implementation, given a pre-set criterion, and only
implemented when the target was real and dominant. Implementation by
Claude Code Opus; verification, mutation testing and measurement by
the reviewer. Wall-clock figures are from the shared development VM,
which has large code-layout noise (±10%); interleaved A/B medians are
quoted, and Mac (M4) confirmation is still pending — the VM numbers
below should be re-checked there before the PRs are merged.

## (a) Numeric local slots for `let`/`const` — implemented (PR: perf/issue-217-let-numslot)

Pre-measurement (instruction dump): the `var` version of
`function f(n){ var a=0.0; for(var k=1;k<=n;k++){ a+=1.0/k; } return a; }`
is fully slotted (`storeSlotP`, `loadNumSlot`, `numericBlock`), while
the identical `let` version compiled to `noNumSlots=true` with generic
`loadStackLex` / `_div` / `_add` / `storeStackLexP` per iteration.
PartialSums' own accumulators are `var` and were verified slotted on
current main; the leftover was the lexical side.

Criterion: clear executed-instruction reduction on the let micro
shape plus ≥3% time, no regression on the 19 benchmarks.

Result: lexical bindings on the stack are now slot-eligible under
the var balance rule plus a TDZ program-order rule (exactly one
initialisation in the same program, every other access point after
it; switch-body and catch scopes excluded; const targets stay on the
generic assignment path). Non-slotted lexical bindings use new
TDZ-checked `loadNumStackLex`/`storeNumStackLex` forms.

- Let micro shape, executed instructions: 16,013 → 14,013 (−12.5%);
  the generic `_add`/`_div` are gone. The remaining gap to the `var`
  shape (4,011) is the loop variable's `loadNumStackLex` and the
  numeric block not forming over a stack-resident loop variable.
- Time (VM, interleaved, median of 5 rounds of 3 runs):
  31.63 ms → 27.86 ms (−11.9%) per 200k-iteration run.
- A representation-guard failure found in verification (two new
  `.(type)` switches over instruction types) was fixed by rewriting
  them as comma-ok assertions, keeping the cap at 79.
- Mutation testing: 3/3 mutants killed (program-order rule removal,
  switch-body exclusion removal, `loadNumStackLex` TDZ check
  removal).

## (b) Numeric compound assignment for `%=` — implemented (`**=` withdrawn after the Mac measurement below) (PR: perf/issue-217-mod-compound)

Pre-measurement (instruction dump): `a %= 7` compiled to
`loadSlotBoxed` / `loadVal` / `_mod` / `storeSlotP`, while `a += k`
used the numeric slot forms. No benchmark program uses `%=`/`**=`,
so judgement is by micro shape. Bitwise compound assignments are out
of scope (ToInt32 is a different machine).

Criterion: ≥3% on the micro shapes, no regression elsewhere.

Result: `tryEmitNumericCompoundAssign` accepts REMAINDER and
EXPONENT and emits `_nMod`/`_nPow`; `numericBinaryVals` gained `%`
and `^`, with `modValues`/`expValues` extracted from `_mod`/`_exp`
as the shared generic fallback, so BigInt mixing, RangeError and
−0 semantics are identical. A first version was ~10% *slower* on the
int-heavy micro shape because the float path called `math.Mod`
where `_mod` uses an int64 `%`; the float fast path now takes an
integer path for integral operands, matching `_mod`.

- Executed instructions per iteration are unchanged in count
  (26,013 total for the mod shape on both sides), but the generic
  `_mod`/`_exp` plus boxing `loadSlotBoxed`/`storeSlotP` are
  replaced by `loadNumSlot`/`_nMod`/`_nPow`/`storeNumSlot`.
- Time (VM, interleaved, median of 7 rounds): mod shape
  31.07 ms → 28.80 ms (−7.3%); pow shape 60.64 ms → 48.39 ms
  (−20.2%). Variance between rounds is large; Mac confirmation
  pending.
- Mutation testing: 2/2 mutants killed (operand swap in
  `math.Mod`, `_nMod` replaced by `_nDiv`).

## (c) More `stackStrCall` specialisations — skipped (recorded)

StringOps executes `stackStrCall` 3,078,540 times. Estimated split
from the benchmark source: charCodeAt ≈740k, slice/substring ≈720k,
startsWith/endsWith ≈720k, trim ≈480k — about 86% already
specialised. The unspecialised remainder is toUpperCase/toLowerCase
≈380k and indexOf/includes ≈50k, whose generic fused bodies are
already thin wrappers over `strings.ToUpper` / `asciiString.index`
(itself `strings.Index`); a specialisation would only remove one
switch dispatch and a `toString()` conversion, an estimated <1% of
StringOps against a −3% criterion. Not implemented.

## (d) Simple-pattern RegExp bypass — implemented (PR: perf/issue-217-regexp-bypass)

Pre-measurement: StringRegexp 3,468,923 allocs/op (VM, 1x);
pprof put regexp2's `FindRunesMatches` at ~34.5% cumulative CPU.
Most benchmark patterns are literal or simple (`/ERROR/`,
`/status=5\d\d/`, `/\d+/g`, `/user\d+/g`, `/[ =]+/`, `/status/`,
`/ms$/`).

Criterion: ≥3% on StringRegexp as a whole, with exact semantics
(lastIndex, sticky, /g empty-match advance, captures, $ replacement).

Result: patterns made only of literal runs, character classes and
simple quantifiers pass a greedy-safety (disjointness) proof and are
matched by a small hand-written matcher (`regexp_simple.go`) on
pure-ASCII targets; hooks are `findSubmatchIndex`,
`findAllSubmatchIndex`, `findAllMatchPairs` and `forEachMatchPair`
(the find-all hooks only when the pattern cannot match empty).
Everything else falls back to regexp2. One test expectation written
during implementation (`\d+[a-z]?x`) contradicted the disjointness
rule and was corrected: such patterns stay on regexp2.

- StringRegexp result string is byte-identical to the expected
  value in the benchmark header.
- Allocs (deterministic): 3,468,461 → 3,276,770 (−5.5%);
  B/op 396.8 MB → 325.6 MB (−17.9%). VM wall-clock was too noisy
  under sibling load to quote; Mac confirmation pending.
- Mutation testing: 2/2 mutants killed (greedy-safety check
  disabled; the cannot-match-empty restriction on find-all hooks
  removed — the latter hangs the find-all loop, as designed).

## Verification (all three PR branches)

- `go vet ./...` clean.
- `go test -short ./...` all packages pass.
- `go test -race -short ./jswani/ ./jswani/tests/` pass.
- Full Test262 (`TestTC39`) passes on each branch.
- Benchmark programs' expected results unchanged (StringRegexp
  verified explicitly; the opcount suite's result strings were
  checked for PartialSums/StringOps/StringRegexp during
  pre-measurement).

## Mac confirmation (2026-12-23, kujiramac / Apple M4, interleaved, median of 5 rounds)

- (a) let/const micro shape: 6,733,506 → 4,938,550 ns/op
  (**−26.5%**, allocs unchanged). Criterion met.
- (b) mod shape: 6,104,269 → 5,634,508 ns/op (**−7.7%**).
  But the pow shape **regressed +13.7%** on the Mac
  (2,500,321 → 2,842,194 ns/op), contradicting the VM figure.
  Per the Mac-wins rule, `**=` was withdrawn from the numeric
  path (commit `9ee4194`); `%=` alone remains. Re-measurement
  after the withdrawal: mod 6,048,423 → 5,649,760 ns/op
  (**−6.6%**, criterion met); the pow shape is generic on both
  sides and back within layout noise.
- (d) StringRegexp: 451,976,750 → 373,811,833 ns/op
  (**−17.3%**, allocs −5.5%, B/op −17.9%). Criterion met.
- The full 19-benchmark suite (jswani only, 1x spot run) showed
  no regression beyond noise for any of the three branches.
