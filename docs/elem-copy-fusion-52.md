[日本語版はこちら](elem-copy-fusion-52-ja.md)

# Element-access load fusion, stage 2 (Issue #52)

Goal: finish stage 2 of Issue #52 — fuse the loads around element
accesses (the Fannkuch shape). Stage 1 (three-address numeric fusion)
landed earlier. The plain `a[i]` read/write with local receiver and
index already fused into `getElemLocal`/`setElemLocal`, and register
peephole fusion (`regGetElem`/`regSetElem`) covers generic load
sequences. What remained was the element **copy statement**:

```js
dst[d] = src[s]
```

It compiled to `<load dst> <load d> <SRC> setElemP`, with SRC a
`getElemLocal` or a `regGetElem`, and executed as 3–4 instructions.
In fannkuch-redux this shape accounted for essentially all remaining
`_setElemP` executions (4,118,420 of them in one run).

## What was implemented

A peephole fusion `elemCopy` in `jswani/compiler_stackfuse.go`, run
from `fuseRegOps` after `fuseLoadStackPair`. It matches:

- destination operands as a `loadStackPair`, or as two register
  operand loads (`regSrcOf`, receiver not a constant),
- SRC as one `*getElemLocal` (1 slot) or one `*regGetElem`
  (`skip+1` slots),
- terminator `setElemP` or `setElemStrictP` (statement forms only).

The fused instruction replaces only the first slot; the originals
stay in place for jumps into the middle. At run time it reads the
destination operands (no side effects, same order as the generic
sequence), checks `plainArrayElem` on the destination, reads the
source element through the same plain-array fast path (which runs no
user code), and stores. Any non-plain operand or element — holes,
prototype elements, getters, setters, Proxies, frozen arrays, TDZ —
deoptimises to the untouched original sequence before anything is
mutated. The element fast paths themselves (#36) are untouched.
`var enableElemCopy` gates the fusion for A/B measurement.

## Measurements (main 5528131 baseline, this VM)

opcount build, one run of each benchmark program:

| Metric (fannkuch-redux) | Before | After |
| --- | ---: | ---: |
| Total executed instructions | 41,069,092 | 32,832,402 (−20.1%) |
| `_setElemP` | 4,118,420 | 35 |
| `elemCopy` | 0 | 4,118,385 |
| `loadStackPair` | 4,464,785 | 346,400 |
| `getElemLocal` | 1,959,200 | 346,440 |
| `regGetElem` | 3,954,891 | 1,449,306 |

Sorting shows the same pattern with zero deoptimisation:
`_setElemP` 2,370,793 → 1,873,725 and `getElemLocal`
5,719,572 → 5,222,504, exactly the 497,068 `elemCopy` executions.

Time, same-tree A/B (`enableElemCopy` on/off, interleaved rounds,
medians): FannkuchRedux ≈ 833 ms vs ≈ 1,047 ms per run under load
(≈ −20%). Absolute times on this shared VM vary widely; B/op and
allocs/op are unchanged for every benchmark (e.g. FannkuchRedux
10,370 B/op, 70 allocs/op in both modes and on pristine main).
Interleaved A/B for the other benchmarks showed no deterministic
regression; per-benchmark instruction counts only decrease or stay
equal (StringConcat, where `elemCopy` never fires, is unchanged).

## Verification

- New semantic tests `jswani/tests/elem_copy_fusion_test.go`
  (29 cases, plus a TDZ stack-position test): copy loops, rotation/reversal, evaluation order with
  source getters and Proxies that mutate the destination index or
  receiver, destination setters/Proxies/plain objects, length
  extension, holes, prototype elements, frozen arrays (sloppy and
  strict), TDZ for destination/source/index, null receivers, string
  source, expression forms.
- New opcount test `jswani/tests/elem_copy_fusion_opcount_test.go`:
  the three source shapes (`a[i]`, `a[i + 1]`, `a[k - i]`) execute
  exactly 2,999 `elemCopy` and no `_setElemP` for n = 1000.
- Mutation testing (before review): 5 mutants — destination guard
  removed, value taken from the destination, source guard removed,
  `totalSlots` off by one, destination operands swapped. All killed;
  the swap mutant initially survived and a dedicated test
  (`dstOperandsNotSwapped`: numeric receiver, array-valued index)
  was added to kill it.
- `go vet ./jswani/...` clean; full `go test ./...` passes;
  Test262 full run passes (FAIL 0).
