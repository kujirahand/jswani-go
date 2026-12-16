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
