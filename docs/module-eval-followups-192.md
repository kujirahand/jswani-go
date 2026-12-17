# Module evaluation follow-ups (Issue #192)

[日本語版はこちら](module-eval-followups-192-ja.md)

Two pre-existing deviations in ES module evaluation, found in the
Opus review of PR #189 (issue #181, batch 6), and their fixes.

## 1. Evaluating a non-root cycle member did not switch to the cycle root

Per the spec, `CyclicModuleRecord.Evaluate` proceeds with
`module.[[CycleRoot]]` when the module is part of a cycle that is
evaluating or evaluating-async, so the returned promise is the cycle
root's top-level capability. The implementation instead created a
fresh capability for the member itself; because the member's instance
already existed and its own `asyncEvaluation` order was 0, that
capability resolved immediately — before the cycle root's top-level
await had completed. A dynamic import of such a member therefore
resolved too early.

Fix: `CyclicModuleRecordEvaluate` now checks, before creating a
capability, whether the record already has an instance whose
`cycleRoot` points at a different module, and if so delegates to
evaluating the cycle root's record.

## 2. A rejected async module kept its async evaluation order

`AsyncModuleExecutionRejected` sets `[[AsyncEvaluation]]` to false in
the spec, but `asyncModuleExecutionRejected` never cleared
`state.asyncEvaluation[c]`. A later evaluation of a module depending
on the rejected module (directly, or through the cycle-root fallback
for one of its cycle members) counted it as a pending async
dependency and never completed — a dynamic import of such a graph
hung forever.

Fixes:

- `asyncModuleExecutionRejected` now clears
  `state.asyncEvaluation[c] = 0`, mirroring the fulfilled path.
- `innerModuleEvaluation` now propagates a stored
  `[[EvaluationError]]` (converted by the new `storedEvaluationError`
  helper) instead of silently succeeding, at all three points where
  the spec returns it:
  - the early return for an already-instantiated module,
  - a required module whose status is already Evaluated,
  - a required module replaced by its cycle root (the root's stored
    error is returned).

An Opus review of the first version of this fix pointed out that
clearing the async order alone turned the hang into a wrong success
for the cycle-root case; the error checks above are the spec
mechanism, and the clear remains as a harmless complement.

## Regression tests

`jswani/modules_cycle_root_test.go`:

- `TestModuleEvaluateNonRootCycleMemberWaitsForRoot` — evaluating a
  non-root cycle member stays pending until the root's gated
  top-level await completes, then fulfills.
- `TestModuleRejectedAsyncDependencyDoesNotHangLaterEvaluation` — a
  later dependent of a rejected async module rejects with the
  original error instead of hanging.
- `TestModuleRejectedCycleRootDoesNotHangLaterEvaluation` — a later
  dependent of an executed member of a rejected cycle rejects with
  the cycle root's error instead of waiting for it.
- `TestModuleEvaluateRejectedModuleDirectlyRejects` — calling
  Evaluate directly on an already-rejected module, and on a non-root
  member of a rejected cycle, rejects with the stored error.

Mutation checks: disabling the cycle-root delegation, removing the
async-evaluation clear on rejection, and disabling each of the error
propagation points each make the corresponding test fail.
