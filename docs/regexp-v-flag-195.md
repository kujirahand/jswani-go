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
2. Nested classes and union flattening. (done, see below)
3. Subtraction `--` and intersection `&&` via range arithmetic. (done, see below)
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

## Stage 2: nested classes and union flattening

The validator now tracks class state per nesting level, so a
nested class is validated with the same rules as the outer one. A
nested class counts as a non-single element at the enclosing level
(it cannot be a range endpoint: `[a-[0-9]]` and `[[0-9]-a]` are
SyntaxErrors). Negated nested classes (`[[^0-9]]`) stay rejected
until the range-set work of stage 3.

After validation, `flattenVClassUnions`
(`jswani/regexp_v_flatten.go`) splices the contents of nested
classes into the enclosing class, recursively, so
`[[0-9][a-z]]` reaches regexp2 as `[0-9a-z]`. One subtlety: a
non-negated class body never starts with a bare `^` after
flattening — an empty nested class followed by a `^` atom
(`[[]^a]`) would otherwise turn into the negation `[^a]`, so the
leading caret is escaped. That case was caught in review and is
covered by regression tests.

Result: the generated union tests pass; the v-flag totals move
from 44 to 49 passing (89 executed, 98 skipped, 40 failing on
stages 3–4 — the remaining union failures all involve `\q{...}`).

Regression tests: `TestRegexpVFlagNestedUnion`. Mutation checks:
disabling the flatten call, or the leading-caret escape, each make
the test fail.

Known remaining item (pre-existing, found in the stage 2 review):
group names in `(?<name>...)` are not validated by the validator
or by `regexpGroupInfo`; an invalid name is still rejected later
by regexp2, so this is a diagnostics gap, not a behavior bug.

## Stage 3: set operations and negated nested classes

The grammar rule that shapes this stage (verified against
Node.js): each side of `&&` or `--` must be exactly one class
operand — a single character, a class escape, or a nested class.
Multi-operand unions and ranges are only allowed inside nested
classes, so `[ab--c]`, `[a-b--c]` and `[a&&bc]` are SyntaxErrors
while `[[a-b]--c]` and `[\d--0]` are valid. Mixing `&&` and `--`
at one level is invalid; chaining the same operator is fine, and
`&&&` is invalid (a lookahead restriction in the grammar).

The validator tracks, per class level, the operand count of the
current side, whether the side contains a range, and the level's
operator, and rejects invalid shapes. Classes that use operators
or negated nested classes are left untouched by the flattening of
stage 2 and are evaluated by `expandVSetOps`
(`jswani/regexp_v_setops.go`) after `convertRegexpToUnicode`: the
class is computed as a set of code point ranges (union,
intersection, subtraction, complement over 0..0x10FFFF) and
emitted as one plain class, in complement form when that has
fewer ranges. With the `i` flag, each side is first closed under
`unicode.SimpleFold` orbits, matching the spec's
canonicalization (`/[[a-z]--[aeiou]]/vi` does not match `E`).

Two emission details matter: an empty set emits `[]` and a full
set `[^]` (both are valid for regexp2 in ECMAScript mode), and
surrogate code points are emitted in the `\u{...}` form, because
regexp2 would combine an adjacent `\uD83D\uDE00` pair into the
single astral character U+1F600. `\p{...}`, `\P{...}` and
`\q{...}` inside a class that needs set evaluation are still
rejected; `\p` support in set operations belongs to stage 4.

Result: all 18 generated difference/intersection tests pass; the
v-flag totals move from 49 to 67 passing (89 executed, 98
skipped, 22 failing — 21 involve `\q{...}` and one needs the `d`
flag's `indices` support, a separate feature).

Regression tests: `TestRegexpVFlagSetOps`,
`TestRegexpVFlagSetOpsIgnoreCase`, `TestRegexpVFlagSetOpsSurrogates`.
Mutation checks: ignoring the operator when folding sides,
dropping the validator's single-operand check, or dropping the
fold closure each fail the tests. Review also fixed: `[a&&&]` is
now rejected, and `\k<name>` inside a class is a SyntaxError (a
pre-existing validator hole).

Known limitations: matching a lone surrogate subject against any
class remains impossible in the current UTF-16 pipeline (it
predates this stage and affects the `u` flag too), and fold
closure over very large sets (e.g. `[\D&&...]` with the `i` flag)
costs compile time proportional to the set size.

## Stage 4: string literals (\q{...})

The class value in the stage-3 engine becomes a pair: a code point
range set plus a set of strings. `\q{s1|s2|...}` contributes its
alternatives — a length-1 alternative counts as a character,
longer alternatives and the empty string stay strings. Union,
intersection and subtraction apply to both components (strings
compare by equality, case-fold canonicalized under the `i` flag);
a negated class may not contain strings anywhere inside it,
which the validator rejects syntactically (the check propagates
through nested levels). A class with strings is emitted as a
non-capturing alternation group: the character class (when
non-empty) followed by one literal alternative per string.

Inside `\q`, only single-character escapes are allowed (class
escapes such as `\d` and `\p` are SyntaxErrors), an unescaped `-`
or a `&&` / `--` sequence is an error, and a `\uXXXX` surrogate
pair counts as one code point. `\q` is exactly one operand for
the operator-side rule and cannot be a range endpoint.

Result: the v-flag totals move from 67 to 89 passing (90
executed, 97 skipped, 1 failing — the remaining failure needs
the `d` flag's `indices` support, a separate feature). The 97
skipped files are blocked on other blacklisted features, mainly
`regexp-unicode-property-escapes` (including the string
properties such as `\p{RGI_Emoji}`), which are outside this
issue's scope.

The may-contain-strings analysis behind the negation rule folds
each level's operator sides (`&&`: all sides must be able to
contain strings, `--`: only the first side counts), so patterns
like `[^a--\q{ab}]` and `[^\q{ab}&&a]` are accepted, matching
the spec. Review also tightened `\q` contents (reserved double
punctuators and non-punctuator escapes are rejected) and made
ClassSetReservedPunctuator escapes (`\&`, `\!`, ...) valid in
v-mode classes generally.

Known limitation: a class that combines `\p{...}` with `\q` or
with the set operators is routed to the set engine, which does
not support property escapes yet, so such classes are rejected
with a SyntaxError. Property escapes in v-mode classes without
operators or `\q` keep working through the general rewrite.

Regression tests: `TestRegexpVFlagStringLiterals`. Mutation
checks: folding length>1 alternatives into the character set, or
making string intersection keep the left side, each fail the
tests. (Dropping the validator's negated-strings check is masked
by the engine's defensive complement error, which rejects the
same patterns one layer down.)
