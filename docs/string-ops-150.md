# StringOps speedups: closing on the quickjs interpreter (Issue #150)

[日本語版はこちら](string-ops-150-ja.md)

## Goal

Beat the go-quickjs **interpreter** (no JIT) on the StringOps
benchmark. No claim is made against the JIT build. **Result: not a
win yet** — the gap closed from 2.03x to 1.36x (jswani 804 → 538 ms
against the interpreter's 397 ms, interleaved medians). The remaining
gap is the per-call dispatch cost of short string methods, analysed
at the end.

## Starting point (this VM, linux/amd64, Go 1.27.3, main e22dc9d)

StringOps: jswani 818 ms vs the go-quickjs interpreter 505 ms in a
single `benchtime=1s` run (1.62x); in the interleaved duel protocol
used below the same code measured 804 ms vs 397 ms (2.03x). One run
allocated 83 MB in 1.09M allocations (the interpreter: 197 MB in
2.21M allocations — jswani already allocated less; the problem was
bytes in the regexp replace path and per-call overhead).

## Profile first (measured, not guessed)

Section timings of string-ops.js as standalone scripts (CLI,
best of 3, main):

| Section | Time |
|---|---:|
| s7 `"  " + word + " "` + trim | 217 ms |
| s5 slice / substring | 166 ms |
| s9 startsWith / endsWith | 130 ms |
| s8 charCodeAt loop | 121 ms |
| s3 replace (regexp) | 77 ms |
| s4 indexOf / includes | 53 ms |
| s6 toUpperCase / toLowerCase | 43 ms |
| s1 split / join | 35 ms |
| s2 replace (string) | 21 ms |

The dominant cost is **not** the regexp: it is the per-call price of
native string methods (a charCodeAt micro-loop cost 195 ns/call vs
the interpreter's 24 ns; the method body itself is ~10 ns — the call
machinery around it, `toCallee`, context push/pop and `FunctionCall`
construction, dominates). Allocation bytes were the other half:
~50% came from the regexp replace path (`findAllMatchPairsUTF16`
growing its pairs slice by repeated copying), and ~89% of allocated
objects were the eager intermediate concatenations in the trim
section.

## Changes

1. **`stackStrCall`: a fused string-method call instruction**
   (`jswani/compiler_strcall.go`, `jswani/string_method_fast.go`).
   The final-code pattern
   `[receiver load][getPropCallee][pure argument loads][call/callNum]`
   is fused into one instruction. At run time it executes the method
   directly only when the receiver is a string primitive **and** the
   callee the string IC resolved is the standard `String.prototype`
   method object itself (identity table built per `Runtime`). No
   context push/pop, no `FunctionCall`, no `toCallee`. Anything else
   replays the original first instruction and falls back to the
   untouched original sequence (the original instructions stay in
   place, so jumps into the middle remain correct).
   - Methods: charCodeAt, charAt, codePointAt, at, indexOf,
     lastIndexOf, includes, startsWith, endsWith, slice, substring,
     trim, trimStart, trimEnd (trimLeft/trimRight are the same
     objects), toUpperCase, toLowerCase (the toLocale\* variants
     share the same implementation in this engine).
   - Argument gate: position arguments must be int/float/undefined
     and search arguments strings — the subset where the conversions
     are side-effect free. Everything else (objects with valueOf,
     RegExp arguments, …) falls back to the generic path, which
     converts and throws exactly as before.
   - Absorbable argument loads: stack/local/stash loads (via
     `loadLocalSlot`; a TDZ read aborts the instruction before any
     stack or pc change), constants, boxed numeric slots,
     `loadStackPair`, plain-array `getElemLocal` reads (only the
     pure prefix; the generic path can run getters), and
     non-storing `regBin` (skipping the slots of the instructions it
     replaced).
   - A `callNum` fusion leaves its result on the stack for the
     absorbed `_toNum`, mirroring `callNum`'s synchronous path.
   - Profiling showed the callee→kind map lookup costing ~20% of
     the charCodeAt loop, so the instruction memoises the last
     resolved callee object (identity comparison in the steady
     state; a different callee re-resolves through the table).
2. **ASCII byte-scan trim** (`builtin_string.go`). For ASCII
   strings, trim/trimStart/trimEnd scan bytes against the ASCII
   whitespace set {0x09–0x0D, 0x20} instead of the rune-wise cutset
   scan of `strings.TrimLeft/Right`. The remaining entries of
   `WhitespaceChars` are non-ASCII code points, which can never
   occur in an ASCII string, so the scan is exact; non-ASCII strings
   keep the original path. The result stays a substring view.
3. **Streaming regexp replace** (`regexp.go`, `builtin_string.go`,
   `builtin_regexp.go`). The pair scan behind `findAllMatchPairs`
   was refactored into a callback form (`forEachMatchPair`, both the
   UTF-16 and the full-Unicode paths). The global,
   no-`$`-replacement, group-free replace path now streams matches
   straight into the result builder (`stringReplaceEach`) instead of
   materialising the ranges; patterns with capture groups report
   failure before anything observable happens and take the general
   path, and the legacy `RegExp.$&`/`$\``/`$'` properties still
   receive the last match. The collecting form now gathers ranges in
   bounded chunks (`matchPairCollector`, the pattern
   `findAllSubmatchIndexUTF16` already used), flattened once at the
   end instead of copied on every growth step.
4. **`concatChain3`: a fused `a + b + c`** (`compiler_strcall.go`).
   When all three operands are flat ASCII strings at run time, the
   chain builds with a single allocation instead of an intermediate
   string plus a second concatenation. The fusion is restricted at
   compile time to chains whose third operand is an ASCII string
   literal (the `prefix + value + "suffix"` shape): the same
   instruction shape matches numeric chains, and an unrestricted
   version measurably slowed the Closure benchmark (+8%) by putting
   an extra dispatch in front of hot numeric adds. The stacked
   operands are inspected before the middle load is read, so a
   non-string chain replays the original `_add` with its original
   evaluation order.

## Results (compare harness, benchtime=1x, interleaved, medians of 9)

| | main e22dc9d | this change | go-quickjs interpreter |
|---|---:|---:|---:|
| StringOps | 804 ms | **538 ms** | 397 ms |
| B/op | 83 MB | 41 MB | 197 MB |
| allocs/op | 1.09M | 0.61M | 2.21M |

Ratio to the interpreter: 2.03x → **1.36x**. Section timings after
the change (standalone scripts, best of 3): s7 217→109 ms,
s5 166→112, s9 130→90, s8 121→83, s3 77→67, s4 53→50, s6 43→43,
s1 35→33, s2 21→21.

The benchmark's expected result string is unchanged
(`TestBenchmarkProgramsRun` passes).

## Side effects on the other benchmarks (medians, same protocol family)

- **StringLarge: 865 → 737 ms, B/op −42%** — the chunked pair
  collection also serves `match()`; the existing win over the
  interpreter grows.
- StringRegexp: 1847 → 1807 ms, B/op −0.8% (an initial chunk-size
  regression was caught by the sweep and fixed).
- Mandelbrot duel ratio unchanged (1.005 → 1.006, a tie within
  noise in this window); the win recorded in Issue #139 is not
  regressed by these changes (both engines drifted together).
- Closure and ArrayOps showed +8% in the first sweep; interleaved
  re-measurement traced Closure's share to the unrestricted
  `concatChain3` (fixed by the literal restriction above) and
  ArrayOps' to run-order drift. Final interleaved medians are at
  parity. All other benchmarks: within noise, allocations
  unchanged.

## Verification

- `go vet ./...`, `go test -short ./...`, full `go test ./jswani`
  including the full Test262 suite (via the main tree's checkout),
  and race runs over the string/regexp paths: all pass.
- New semantics tests (`jswani/tests/string_fastpath_test.go`) cover
  the fused calls (prototype override, TDZ receiver, argument
  conversion fallbacks, RegExp arguments), the ASCII trim set
  (every ASCII whitespace byte, NBSP/em-space/BOM through the
  general path), concat chains (object/unicode/rope fallbacks,
  evaluation order), and the streaming replace (1000 matches across
  chunk boundaries, empty matches, sticky, groups fallback, legacy
  properties, lastIndex reset). An op-count test
  (`jswani_opcount` tag) proves both fused instructions execute.
- Mutation testing (backup-copy restore, per house rules): mutants
  in the ASCII whitespace set (dropping `\r`), the match end index
  (+1), the charCodeAt/charAt bounds (`>=` → `>`), the
  concatChain3 kind gate, and the streaming gap range were all
  killed by the new tests. The whitespace mutant had survived the
  pre-existing suite — the new trim tests close that hole. One
  mutant (pair-collector chunk threshold `< 2` → `< 1`) survived
  and is semantically equivalent: `append` growth still produces
  correct pairs, only the copy-avoidance property degrades.
- `TestReprGuardValueAssertions`: the three instruction type
  switches in `compiler_strcall.go` are exempted by exact line,
  following the existing precedent for instruction switches (they
  never operate on the Value representation); the cap is unchanged.

## Remaining gap

The interpreter still wins StringOps by ~1.36x. What is left is the
floor of the fused dispatch itself: receiver read, IC resolution,
kind dispatch and the method body run ~40–60 ns per call against
the interpreter's ~15–25 ns direct C calls, and the loop machinery
around them is shared. The largest remaining sections are slice /
substring (112 ms), the trim section (109 ms) and startsWith /
endsWith (90 ms). Closing the rest would need per-method
specialised instructions (e.g. folding charCodeAt directly into
numeric expressions) rather than the generic fused call — a bigger
step, left for a future round.
