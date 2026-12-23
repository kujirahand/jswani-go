# ObjectAccess round 2: dictionary-mode property add/delete (S6) (Issue #213)

[日本語版はこちら](dict-add-delete-213-ja.md)

## Goal

Issue #213 is the item left over from the closed tracking Issue #205.
The previous round (PR #212, [hasown-fusion-210.md](hasown-fusion-210.md))
profiled section S6 of `benchmarks/object-access.js` (adding and
deleting properties) at roughly 162 ms and recorded it as the next
candidate. This round targets only S6.

## Profile before the change

An S6-only program, CPU profile, cumulative:

- `deleteProp` → `baseObject.deleteStr`/`_delete`: about 31.8%. This
  includes `toDict` (about 13.6%) and Go map `Delete` (about 13.6%).
- `setPropP` → `setIC.setPropSlow` → `baseObject.setOwnStr`: about
  27.3%.
- `baseObject.ownProp`: about 18.2%. Go map hash matching is near the
  top (`maps.ctrlGroup.matchH2` flat 18.2%, `runtime.strequal` flat
  9.1%).

## Root cause

- `Rec` objects hold 6 shape-mode properties. S6 adds `extra` (7th)
  and `extra2` (8th, last), then deletes `extra` first. `_delete` only
  handled deleting the **last** property in shape mode, so deleting
  `extra` demoted the object to dictionary mode permanently
  (`toDict`). After that, `propIC.load` and `setIC.store` both decline
  dictionary objects. Every add went through `setOwnStr` with a
  prototype `setForeignStr` walk, and all storage went through the Go
  map.
- The add inline cache (`setIC.addStore`/`recordAdd`) only served the
  inline slots (the first 3). Adds of a 7th or 8th property never hit
  it, even in shape mode.

## Changes

1. `jswani/object.go`: `baseObject._delete` now handles deleting the
   second-to-last property (`i == s.n-2`) in shape mode through the
   new helper `deleteSecondToLast`. The last property's raw slot value
   moves into the freed slot, and the object takes the shape
   `child(prefixShape(i), lastName)`. Only the last element moves, so
   the enumeration order of the surviving properties is preserved.

   Guards (each falls back to the previous `toDict` path):

   - `o.val == nil`.
   - The last slot is empty.
   - The transition shape cannot be created (shape table full).
   - The object is an array (`classArray`). After a sparse-array
     migration, a for-in iterator may refer to a pre-migration copy
     that keeps the old shape while sharing slot storage. Moving a
     slot value would corrupt what it reads. This was an actual test
     failure found during development
     (`TestObjectAuxDictionaryAfterArrayMigration`).
   - The object carries auxiliary state (`o.extra() != nil`: symbol
     properties, private elements, dictionary-era name lists).
     `TestPlainObjectSymbolsAndPrivateElements` pins the demotion for
     such objects.

2. `jswani/vm_set_add.go`: the add cache now covers overflow slots.
   `recordAdd` allows shapes up to `shapeMaxProps` (before: only up to
   the 3 inline slots) and reads the recorded value via `shapeSlot`.
   `addStore` performs the store and the transition through the
   existing `addSlot` after its prototype guards pass. Growing the
   overflow storage may allocate, but no user code runs.

## Tests

- `jswani/tests/dict_add_delete_test.go`: semantic cases. They cover
  the S6 pattern, second-to-last deletes, a re-added property going
  last, a moved property keeping its attributes and accessor
  behaviour, a constructor-loop checksum, for-in while deleting, a
  middle delete that still demotes and stays correct, a
  non-configurable delete, overflow adds, a prototype setter after the
  add cache is warm, and a non-extensible receiver. A dedicated case
  deletes the third-to-last property (added after mutation testing,
  see below).
- `jswani/dict_delete_internal_test.go`: after the add-two/delete-first
  loop the object is still in shape mode with the expected shape
  names. A middle delete still demotes to dictionary mode.

## Mutation testing (before review)

Mutants were restored from backup copies.

- Removing the slot move in `deleteSecondToLast`: killed by both test
  suites.
- Changing the fast-path condition from `n-2` to `n-3` only: killed by
  the internal test (unexpected demotion).
- Widening the condition to also cover `n-3`: **initially survived**
  the semantic tests, because no case deleted exactly the
  third-to-last property of a small object. A dedicated
  `thirdToLastDelete` case was added, and the mutant is now killed.
- Making `addStore` add under a wrong property name: killed by the
  semantic tests and the PropertyAdd tests.

## Measurements (interleaved A/B, median, `-benchtime=3x`)

The adoption decision uses the Mac numbers. The development VM has
code-layout noise of roughly ±10% and was heavily loaded during the
final re-check; its allocs figures matched the Mac exactly.

Mac (macbook2025, arm64, go1.27.3), ObjectAccess, 7 rounds:

| | median | allocs/op | B/op |
|---|---:|---:|---:|
| base `f524e4b` | 295.2M ns/op | 51,336 | 104.5 MB |
| this change | 278.6M ns/op | 33,327 | 101.9 MB |

**−5.6%**.

Mac, S6-only program, 3 rounds:

| | median | allocs/op |
|---|---:|---:|
| base | 52.0M ns/op | 35,034 |
| this change | 30.8M ns/op | 17,024 |

**−40.8%**.

VM (reference; earlier session, 9 rounds, unguarded first version):
ObjectAccess median 966.2M → 863.3M ns/op = **−10.6%**. The guards do
not affect the S6 path, and allocs were identical after the guards
were added.

The pre-set adoption line (ObjectAccess −5% or more, allocs not worse,
full tests green) is met on the Mac figures.

## Verification

- Full test suite (including Test262): passed.
- `go test -race -short ./...`: the engine packages (`jswani`,
  `jswani/tests`, `parser`, …) passed with no data race reported. The
  `benchmarks` package hit the 10-minute test timeout in
  `TestBenchmarkProgramsRun` under shared-VM load (a rerun with a
  longer timeout was interrupted by a runtime restart); the
  object-access program itself passed a focused `-race -short` run.
- `go vet ./...` (also with `-tags jswani_opcount`): clean.
