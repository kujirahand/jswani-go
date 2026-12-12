# Legacy RegExp Properties (Annex B)

[日本語版はこちら](regexp-legacy-ja.md)

Issue: [#84](https://github.com/kujirahand/jswani-go/issues/84)

## Summary

The legacy RegExp constructor properties defined by ECMA-262 Annex B
(the "legacy RegExp features" proposal) are now implemented. Before this
change, `RegExp.$1` and friends were always `undefined`, which broke old
scripts such as WikiMiniAtlas on Wikipedia (it reads coordinates through
`RegExp.$1`–`$9` after calling `exec`, instead of using the returned
match array).

## Properties

All of the following are accessor properties on the `RegExp` constructor
with `Enumerable=false` and `Configurable=true`. Aliases share the same
getter function object; every value is initially the empty string.

| Property | Alias | Meaning |
| --- | --- | --- |
| `$1`–`$9` | — | Capture groups 1–9; a group that did not participate, or does not exist, reads as `""` |
| `input` | `$_` | The string the last successful match was run against |
| `lastMatch` | `$&` | The whole matched substring |
| `lastParen` | `$+` | The last participating capture group, or `""` if none participated |
| `leftContext` | `` $` `` | The part of the input before the match |
| `rightContext` | `$'` | The part of the input after the match |

Only `input`/`$_` has a setter; assigning to it sets the input slot.
All other properties are read-only accessors (no setter).

Following `GetLegacyRegExpStaticProperty` /
`SetLegacyRegExpStaticProperty`, the getters and the setter throw a
`TypeError` when the receiver is not this realm's `RegExp` constructor
itself.

Known limitation: the `[[LegacyFeaturesEnabled]]` poisoning behaviour
(a `RegExp` subclass creation permanently disabling the legacy
properties for the realm) is not implemented; it is out of scope for
issue #84. Also, the `split` fast path records the last match of the
whole scan, as decided for this change, which can differ from a
step-by-step `exec` sequence when a `limit` truncates the scan.

## Update rules

- The state is stored per realm, on the `Runtime`
  (`regexpLegacyState` in `jswani/runtime.go`).
- Only a **successful** match updates the state. A failed match leaves
  the previous values untouched.
- `Runtime.updateRegExpLegacyProps(target, result)` in
  `jswani/regexp.go` computes all values from one `regexpResult`.

Hook points:

1. `regexpObject.execRegexp` — the core path used by
   `RegExp.prototype.exec`, `RegExp.prototype.test`,
   `RegExp.prototype[Symbol.search]`, non-global
   `RegExp.prototype[Symbol.match]`, and (through `regExpExec`) the
   generic `Symbol.match`/`search`/`split`/`replace` paths and the
   `matchAll` string iterator. Each successful global `exec` updates
   the state, so after iteration the values reflect the last match,
   matching browsers.
2. Fast paths that call `pattern.findAllSubmatchIndex` directly update
   once, with the last match in the result list (and do not update when
   there are no results):
   - global `regexpproto_stdMatcher`,
   - `regexpproto_stdSplitter`,
   - `regexpproto_stdReplacer`.
3. Custom `exec` objects (generic paths) do not update the state: per
   spec, only the built-in `RegExpBuiltinExec` algorithm does.
4. A plain-string search in `String.prototype.replace` is not a regexp
   match and does not update the state.

## Tests

`jswani/regexp_legacy_test.go` covers:

- initial values (all empty strings) and property descriptors,
- the two minimal reproductions from issue #84,
- `exec`/`test` (update on success, unchanged on failure),
- `String.prototype.match` (global and non-global), `matchAll`,
  `replace`, `search`, and `split`,
- `lastParen` skipping non-participating groups,
- the `input` setter and the `` $` `` / `$'` / `$&` bracket-notation
  aliases,
- a WikiMiniAtlas-equivalent script that builds coordinates solely from
  `RegExp.$1`–`$9`,
- plain-string `replace` not updating the state.

Mutation checks: swapping the left/right context computation and
dropping the `$2` update were both caught by the new tests.

## Verification

- New tests failed before the implementation and pass after it
  (11 tests in `jswani/regexp_legacy_test.go`).
- `go test -short ./...` passes for the whole repository.
- Test262 (pinned commit `3af36bec45bd4f72d4b57366653578e1e4dafef7`,
  run with `go test -v -run TestTC39 ./jswani`): 39,244 PASS / 0 FAIL,
  versus the baseline on main of 39,243 PASS / 0 FAIL. Note the harness
  blacklists the `legacy-regexp` feature, so the Test262
  `legacy-accessors` tests are not part of that run; the equivalent
  descriptor and receiver checks are covered by the unit tests above.
- A separate-model review (Copilot CLI, read-only) was performed; the
  valid findings (receiver `TypeError` check) were addressed, and the
  remaining ones are recorded as the known limitations above or were
  not applicable (the `limit == 0` split case returns before the hook).
