# Test262 Conformance Baseline

Measured on 2026-12-11, against test262 pinned at commit
`3af36bec45bd4f72d4b57366653578e1e4dafef7` (the same commit grafana/sobek and
dop251/goja were last tested with).

## How to reproduce

```sh
just test262-fetch   # downloads the suite into jswani/testdata/test262 (261 MB)
just test            # full run, including Test262
just test-tc39       # Test262 only
just test-short      # unit tests only (skips Test262)
```

`just test` no longer passes `-short`, and depends on `test262-fetch`, so the
Test262 suite is fetched automatically when missing and always exercised.

## Results

First measurement (2026-12-11):

| Result | Count |
| ------ | ----- |
| PASS   | 34,497 |
| FAIL   | 0 |
| SKIP   | 12,713 |
| Total  | 47,210 |

After implementing `Array.fromAsync` (Issue #2, 2026-12-11):

| Result | Count |
| ------ | ----- |
| PASS   | 34,586 |
| FAIL   | 0 |
| SKIP   | 12,624 |
| Total  | 47,210 |

- Pass rate over all enumerated tests: **73.3%** (was 73.1%)
- `Array.fromAsync` was removed from the feature blacklist: 89 of its 95
  Test262 tests now pass. The remaining 6 are skipped individually because
  the test bodies themselves use async generators, which are not supported
  yet (Issue #3).

After implementing async generators (Issue #3, 2026-12-11):

| Result | Count |
| ------ | ----- |
| PASS   | 39,243 |
| FAIL   | 0 |
| SKIP   | 7,968 |
| Total  | 47,211 |

- Pass rate over all enumerated tests: **83.1%** (was 73.3%)
- `async-iteration` was removed from the feature blacklist: async
  generators, `for await...of` and `AsyncFromSyncIterator` are fully
  supported. Every test that actually ran passed.
- The triage of the newly enabled tests found one pre-existing parser
  bug, fixed in the same change: methods and accessors named `__proto__`
  were wrongly counted as duplicate `__proto__` entries in object
  literals (Annex B.3.1 counts only `PropertyName : AssignmentExpression`
  entries). Regression tests are in `jswani/tests/object_literal_test.go`.
- The one remaining async-related skip is
  `AsyncFunction-is-subclass.js`, blocked by the pre-existing prototype
  bug in Issue #11.

- Every test that actually ran passed (100% of executed tests). The remaining
  16.9% are skipped before execution, mainly because of the feature blacklist
  in `jswani/tc39_test.go` (RegExp unicode property escapes, Temporal,
  WeakRef, resizable ArrayBuffers and others) and the explicit skip list /
  skip prefixes.
- Full Test262 run time: about 63 seconds (in this environment).

## What this means

The zero FAIL count does not mean full conformance: known gaps are excluded
up front via `featuresBlackList` and `skipList`. Improving conformance means
removing entries from those lists feature by feature and keeping FAIL at 0.

Tracked work:

- Issue #2: `Array.fromAsync`
- Issue #3: async generators / async iteration
