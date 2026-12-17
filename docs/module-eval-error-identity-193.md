# Module evaluation error identity (Issue #193)

[日本語版はこちら](module-eval-error-identity-193-ja.md)

Follow-up from the Opus review of issue #192: when a module failed,
the promise returned by `Evaluate` did not reject with the value
that was thrown. Several places converted the error with
`Runtime.ToValue`, which has no `*Exception` case and therefore
wrapped the Go struct in a new reflect object. The rejection reason
was that wrapper — it prints like the error, but it is not the
thrown object, so `===` against the thrown value (and between the
reasons observed by different importers) failed, contrary to the
spec's `[[EvaluationError]]` semantics.

## Fix

- A new helper, `evaluationErrorReason`, converts an evaluation
  error back to the JS value it must be reported with: an
  `*Exception` becomes its `val`, and anything else goes through
  `Runtime.ToValue` (which already returns a `Value` or `*Object`
  unchanged). It is used at every site that turns an evaluation
  error into a promise rejection: both rejects in
  `CyclicModuleRecordEvaluate`, `asyncModuleExecutionRejected`,
  both rejects in `continueDynamicImport`, and the instantiation
  failure reject in `SourceTextModuleRecord.Instantiate`.
- `executeAsyncModule` no longer passes `NewPromise`'s reject
  directly to `ExecuteModule`: that reject converts its argument
  with `ToValue`, so an `*Exception` argument became a wrapper
  before `asyncModuleExecutionRejected` ever saw it. The reject is
  now wrapped in a closure that converts through
  `evaluationErrorReason` first.
- `storedEvaluationError` no longer `Export()`s a stored `Value`:
  exporting unwraps a reflect wrapper to a raw Go error, and
  converting that back would create a different wrapper. A stored
  `Value` now always becomes `&Exception{val: v}`, preserving the
  value across re-evaluation hops.
- `innerModuleEvaluation`'s non-cyclic branch uses
  `storedEvaluationError(p.Result())` instead of the panicking
  `p.Result().Export().(error)` assertion.

## Consequences for Go consumers

The evaluation promise's `Result()` is now the thrown JS value
itself. Code that recovered the Go error with
`Result().Export().(*Exception)` must instead convert the value
(the in-package tests use `vm.exceptionFromValue`). Three existing
tests and the Test262 module runner were adapted this way; their
assertions are unchanged.

## Tests

Regression test `TestModuleEvalErrorIdentity` with four subtests:
entry module throws, static dependency throws, async dependency
throws, and dynamic import (the dynamic-import case already passed
because the promise machinery unwraps the exception there; it is
kept as a guard). A mutation that removes the `*Exception`
unwrap fails three of the four subtests.

Known remaining gap: a rejection reason that reaches the engine
already wrapped by a host (outside module evaluation) keeps that
wrapper; only values produced by module evaluation itself are
covered here.
