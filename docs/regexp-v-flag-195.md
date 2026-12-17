# RegExp v flag: full implementation plan and stage 1 (Issue #195)

[日本語版はこちら](regexp-v-flag-195-ja.md)

## Audit summary (2026-12-17)

Of the 187 Test262 files tagged `regexp-v-flag`, 89 can run today
(the other 98 are also blocked by other blacklisted features, mostly
`regexp-unicode-property-escapes` — in particular the string
properties such as `\p{RGI_Emoji}`). Before stage 1: 23 passed,
66 failed:

| Cause | Count |
|---|---:|
| Reserved punctuators / syntax characters not validated | 21 |
| Nested character classes unsupported | 14 |
| `\q{...}` string literals unsupported | 14 |
| Class subtraction `--` unsupported | 8 |
| Class intersection `&&` unsupported | 8 |
| Incidental (d flag) | 1 |

regexp2 character classes hold single characters only, so set
operations, nesting, `\q{...}` and string properties need a v-mode
translation layer (classes as range sets plus string elements).
The work is staged:

1. Validation: reject what v mode reserves inside classes.
2. Nested classes and union flattening.
3. Subtraction `--` and intersection `&&` via range arithmetic.
4. `\q{...}` and string properties (needs generated Unicode data;
   converges with `regexp-unicode-property-escapes`).

## Stage 1: validation of reserved syntax in v-mode classes

`validateUnicodeRegexpMode` (unicodeSets mode) now rejects, inside
character classes:

- an unescaped `|` (a class syntax character in v mode),
- reserved doubled punctuators: two identical consecutive unescaped
  characters from `! # $ % * + , . : ; < = > ? @ ^ ` ~ `` (an escape
  sequence between them breaks the pair, so `[$\$$]` stays valid),
- a lone `-` that is not a range operator between two
  single-character class atoms: `-` at the start of a class (also
  right after the negation `^`), at the end of a class, next to a
  class escape (`[\d-]`, `[a-\d]`), or after a completed range
  (`[a-b-c]`) is a SyntaxError. `--` remains rejected as
  "not supported" until stage 3.

Result: all 28 Test262 `breaking-change-from-u-to-v` tests pass;
the v-flag totals move from 23 to 44 passing (89 executed, 98 still
skipped on other features, 45 still failing on stages 2–4).

An Opus review of the first version, cross-checked against
Node.js, caught two false rejections, both fixed: the negation
caret must not count as the first half of a reserved pair
(`[^^]`, `[^^-a]` are valid), and `\b` inside a class is the
backspace character — a single-character atom that can be a range
endpoint (`[\b-c]` is valid).

Regression tests: `TestRegexpVFlagReservedInClass` in
`jswani/tests/regexp_v_flag_test.go`. Mutation checks: disabling
the doubled-punctuator check, the lone-dash check, or the `\b`
classification each make the test fail.
