[日本語版はこちら](test262-skiplist-181-ja.md)

# Test262 skipList reduction (Issue #181)

This document records the work on the Test262 tests that `jswani/tc39_test.go`
used to skip via `skipList` (67 entries) and the feature blacklist.

## Audit (2026-12-17)

All 67 skipList entries were run with the skip list cleared:

- 9 entries already passed with the current implementation.
- 58 entries failed, grouped by cause:
  - Outdated tests (see below): 15
  - JSON parse-with-source: 6
  - RegExp `v` flag (CharacterClassEscapes): 12
  - Modules (ambiguous star exports, missing early errors, top-level await): 10
  - RegExp unicode-mode restricted syntax: 6
  - RegExp `source` text for lone surrogates: 6
  - `new` with `import()`: 1
  - RegExp quantifier integer limit: 1
  - Date/UTC floating-point evaluation order: 1

The 15 outdated entries are the `++`/`--` and compound-assignment tests
listed as out-of-date in the skipList comment (tc39/test262#3407). They
fail in Node 24 as well, so they are not an implementation target; the
skip stays, with that reason.

A separate check also found `skipPrefixes`: 31 effective tests
(RegExp literal `u-*` 29, for-await-of `let` newline 2), of which 29
already pass. Whether to include those in this effort is tracked in
Issue #181.

## Batch 1: already-passing entries + JSON parse-with-source

- Removed 9 skipList entries that already pass: the three Date
  `toISOString` tests, `optional-chaining/member-expression`,
  the two destructuring function-arguments-length tests,
  `hashbang/function-constructor`, `Object/seal/seal-asyncgeneratorfunction`,
  and `RegExp/unicode_restricted_octal_escape`.
- Implemented the JSON.parse reviver context argument (ES2025
  "json-parse-with-source"): the reviver is now called with a third
  argument, a plain object. For a primitive value that still is the value
  parsed from the text, the context has a `source` property holding the
  exact raw JSON text of that value. For arrays and objects the context
  has no own properties, and a value that was replaced or added by the
  reviver during the walk gets no `source`.
  - The fast-path scanner (`builtin_json_scanner.go`) builds a source
    tree parallel to the parsed value, but only when a reviver is
    present. The legacy `encoding/json` fallback builds no tree, so
    contexts from that path have no `source`.
  - `builtinJSON_reviveWalk` drops a value's source node when the
    current value no longer matches the parsed one (object identity for
    objects, `SameAs` for primitives).
- This unskips the remaining 6 JSON entries: the five reviver tests
  under `built-ins/JSON/parse/` and
  `built-ins/JSON/rawJSON/bigint-raw-json-can-be-stringified.js`.
- Regression tests: `jswani/tests/json_parse_source_test.go`.
- Mutation testing: 3 mutants (dropping the replaced-value check,
  giving containers a `source`, never marking scanner nodes as
  primitive) were all detected by the new tests.
- Review fix: extracting the reviver before parsing initially made
  `JSON.parse("{", null)` throw a TypeError instead of a SyntaxError.
  A non-callable reviver is now ignored as the spec requires (only a
  callable object is used), which also makes `JSON.parse("1", null)`
  return 1. Covered by `TestJSONParseNonCallableReviver`.
- Verification: all 15 unskipped Test262 tests pass; the three Date
  tests were additionally run under TZ=UTC, America/Los_Angeles,
  America/New_York, Pacific/Kiritimati, Australia/Sydney and
  Asia/Tokyo. The full test suite (`go test ./...`, including the full
  Test262 run) passes.

## Remaining batches

The other groups from the audit (RegExp `v` flag, modules, RegExp
unicode restrictions, lone-surrogate `source` text, `new`+`import()`,
quantifier limit, Date floating point) are tracked in Issue #181.

## Batch 2: skipPrefixes removal + RegExp unicode-mode validation

`skipPrefixes` skipped 31 more tests without listing them individually:
RegExp literal `u-*` (29) and for-await-of `let` newline (2). An audit
run with the prefixes cleared showed 29 already passed; the two
failures were both unicode-mode syntax validation cases.

This batch implements unicode-mode pattern validation
(`validateUnicodeRegexp` in `jswani/regexp_unicode_validate.go`),
invoked from `compileRegexp` when the `u` flag is set, on the original
pattern before the regexp2 conversion. It checks the restrictions the
regexp2 engine is lenient about: identity escapes (only syntax
characters, `/`, and `-` in classes), the valid escape letters and
their operand shapes (`\c`, `\x`, `\u`, `\k`, `\p`), decimal escapes
bounded by the capture-group count, complete `{n,m}` quantifiers with
a quantifiable preceding token, and unbalanced `]`, `}` or groups.

With it, all 31 prefix-skipped tests and 6 more skipList entries pass
(37 in total), so the three prefix entries and those skipList entries
are removed.

- Regression tests: `jswani/tests/regexp_unicode_validate_test.go`.
- Mutation testing: 3 mutants (dropping the backreference bound,
  allowing `\B` in classes, dropping the quantifier completeness
  check) were all detected.

Review notes (strict review, Claude Opus): the review found one real
false positive — group names written with `\u` escapes
(`(?<\u0041>.)\k<A>`) were compared raw and rejected, although they
compile on main. Names are now decoded on both sides
(`decodeRegexpGroupName`). It also spotted a pre-existing bug in the
same function: a duplicate `u` flag was silently accepted because the
error was overwritten; `compileRegexp` now returns there, with a
regression test. Remaining leniency (quantified assertions such as
`\b{2}`, class-escape ranges such as `[a-\d]`) is currently caught by
regexp2 itself and left as-is.

## Batch 3: basic RegExp `v` flag support

The 12 CharacterClassEscapes tests were skipped not for their class
escape semantics but because the engine rejected the `v` flag itself.
This batch adds basic `v` (unicodeSets) support: the flag parses
(duplicates and the `u`+`v` combination are errors), matching uses the
unicode code path (a new `regexpPattern.unicodeMode()` covers the
match entry points, and the two places that derived fullUnicode from
the flags string now accept `v` too), and the flag surface is correct
(`flags` emits `v`, `unicodeSets` getter added, `unicode` stays false,
`toString` includes `v`). The v-mode class set operations (`&&`, `--`,
nested classes, `\q`, properties of strings) are NOT implemented;
patterns using them still fail in regexp2, and the `regexp-v-flag`
feature blacklist (about 187 tests) stays in place.

With this, the 12 CharacterClassEscapes tests pass and are unskipped.

- Regression tests: `jswani/tests/regexp_v_flag_test.go`.
- Mutation testing: 2 mutants (unicodeMode ignoring unicodeSets,
  allowing the `u`+`v` combination) were both detected; the first one
  initially survived, which led to an added astral-dot test.

Review notes (strict review, Claude Opus): two generic paths
(matchAll iterator and Symbol.replace) still derived fullUnicode from
a flags-string check for `u` only; both now accept `v` as well, with a
regression test using a custom `exec` on an astral string. The review
also pointed out that `v` patterns skipped validation entirely, so
`[a&&b]` silently matched with the legacy meaning; the validator now
runs for `v` too, and the unimplemented set syntax (nested classes,
`&&`, `--`, and the syntax characters `v` reserves inside classes) is
rejected with a SyntaxError instead. Benchmark check: interleaved A/B
runs of StringRegexp and StringOps against main showed no slowdown
(allocations identical; medians within the noise of a busy machine).

## Batch 4: three single-test fixes

- **RegExp quantifier integer limit**: regexp2 rejects counts above
  2147483647 ("capture group number out of range"), but ECMAScript
  allows any count. `clampRegexpQuantifiers`
  (`jswani/regexp_clamp.go`) rewrites complete `{n}` / `{n,}` /
  `{n,m}` quantifiers outside classes, clamping each count to
  2147483647 — still far beyond any matchable repetition.
- **Date.UTC evaluation order**: `Date.UTC` now computes with float64
  in the spec's exact order (`makeDateUTCSpec` in
  `jswani/builtin_date.go`): MakeTime is `h*3600000 + m*60000 +
  s*1000 + ms` with the products rounded individually, which is
  observable for huge arguments. The local-time path is unchanged.
- **`new` with a parenthesised `import()`**: the parser only rejects
  the bare `new import('')`; `new (import(''))` parses and throws a
  TypeError at runtime because a Promise is not a constructor.

Mutation testing: 3 mutants (clamp disabled, DayFromYear leap term
dropped, parenthesised-import allowance removed) were all detected.

Review fixes: an out-of-order huge range such as
`{2147483648,2147483647}` is left unclamped so it stays a syntax
error, `Date.UTC` with an extreme month can no longer index out of
range (float64 modulo drift is treated as an invalid date), and
explicit float64 conversions keep the compiler from fusing the
MakeTime products into an FMA on arm64.

## Batch 5: lone surrogates (RegExp source) and module string names

- **RegExp `.source` via eval (6 tests)**: `escapeInvalidUtf16`
  turned a raw lone surrogate in eval source into `\uXXXX` text, so a
  literal's source showed the escape instead of the raw character,
  and a backslash before a surrogate was mishandled in both
  directions (an extra backslash was added, corrupting strings and
  patterns). The escaper now drops a backslash that escapes the
  surrogate (odd backslash runs) and keeps even runs, and reports
  where each escape was inserted (`escapeInvalidUtf16WithPositions`).
  `Runtime.eval` passes those positions to the parser
  (`parser.WithRawSurrogateEscapes`), which restores the raw
  character in the new `RegExpLiteral.Source` field used for the
  object's source. A genuinely written `/\ud800/` keeps its escape
  text as source. Two in-repo tests that had encoded the old
  behaviour (`TestRegexpUTF16` #11/#12, `TestEscapeInvalidUtf16`)
  were corrected.
- **Module string names (5 tests)**: the parser now rejects a
  string-literal module export/import name whose value is not
  well-formed Unicode (unpaired surrogate), and rejects
  `export { "name" as ... }` without a `from` clause, both as parse
  errors per the arbitrary-module-namespace-names early-error rules.

Mutation testing: 3 mutants (backslash-parity inverted, the parser's
backslash restoration disabled, the module name check disabled) were
all detected. Opus review approved the change; its performance note
was addressed by making the parser's restoration a single forward
pass with a binary search over the recorded escapes.

## Batch 6: module evaluation semantics (final batch)

- **Dead entry**: `test/language/dynamic-import/for-await-resolution-and-error.js`
  never matched a file (the test lives under
  `test/language/expressions/dynamic-import/` and already passed);
  the entry and its commented-out twin are removed.
- **early-dup-top-function**: the parser now reports duplicate
  top-level declarations in modules at parse time. Module top-level
  function declarations are lexical, so duplicates within the
  lexical set (imports, let/const, class, functions) or between the
  lexical and var sets are a SyntaxError while parsing.
- **namespace-unambiguous star exports (2 tests)**: `ResolveExport`
  now resolves a local export entry through the import binding it
  refers to, so the same underlying binding (e.g. the namespace
  object of one module) reached via different modules compares
  equal instead of "ambiguous".
- **pending-async-dep-from-cycle**: the DFS ancestor index update in
  `innerModuleEvaluation` was applied to the wrong module (the
  required ancestor instead of the current module), so members of a
  cycle popped as their own cycle roots and dependents waited on a
  single member instead of the whole cycle. The update now follows
  the spec: the current module's ancestor index is lowered to the
  ancestor's.
- **Dynamic import rejection type**: moving the duplicate check to
  parse time surfaced a latent bug — a dynamically imported module
  that failed to parse rejected with the raw Go error instead of a
  SyntaxError. `continueDynamicImport` now converts a
  `CompilerSyntaxError` load failure into a SyntaxError exception
  (16 dynamic-import catch tests cover this).
- **module-graphs-does-not-hang**: a synchronously executed module
  kept its (stale) async evaluation order, so a later dynamic import
  of a graph depending on it waited forever for a fulfillment that
  had already happened. `asyncModuleExecutionFulfilled` now clears
  the async evaluation order of modules it executes synchronously.

The skip list now contains only the 15 outdated tests that also
fail in current Node (test262 issue #3407).

Mutation testing: 3 mutants (ancestor update reverted, async order
reset removed, export resolution chase disabled) were all detected.
