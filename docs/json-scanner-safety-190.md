[日本語版はこちら](json-scanner-safety-190-ja.md)

# Version-independent TestJSONScannerSafetyNet (Issue #190)

## Problem

`TestJSONScannerSafetyNet` compared the full `SyntaxError` message of
every rejected input. Those messages come from `encoding/json` (the
legacy fallback), and their wording differs between Go versions. On Go
1.26.0, 22 subtests failed deterministically, while they passed on Go
1.27. Examples:

- A raw control character in a string: `... in string literal` (1.26)
  vs `... in string` (1.27).
- A bad escape: different phrases for the same input.
- `{"a":}`: `missing value after object key` (1.27) vs a generic
  `invalid character '}' looking for beginning of value` (1.26).

## Fix

Rejected cases now declare an expected error *category*. The test
classifies the actual message with ordered, version-agnostic rules
(`classifyJSONError`, first match wins) and requires equality.

Categories: `catEOF`, `catInvalidChar`, `catInvalidLiteral`,
`catInvalidString`, `catInvalidEscape`, `catTrailing`, `catOverflow`.

Still verified for every rejected case: the error name is exactly
`SyntaxError`, the message is non-empty, and the category matches.
Accepted cases still compare the full `OK|<typeof>|<JSON.stringify>`
string, because that is jswani's own behaviour.

No longer pinned: the literal wording of the message, since it belongs
to `encoding/json` and changes between Go releases. The CI `-skip` for
this test was removed.

## Verification

- Go 1.26.0: `TestJSONScannerSafetyNet` passes, and
  `go test -short ./...` passes for the whole module with no `-skip`.
- Go 1.27.3: `TestJSONScannerSafetyNet` passes, and
  `go test -short ./...` passes for the whole module.
- Mutation checks (each reverted after the run): accepting bad string
  escapes, accepting number overflow, accepting raw control characters
  in strings, and accepting trailing content each make the rewritten
  test fail in the corresponding cases, so the category-based checks
  keep their detection power.
