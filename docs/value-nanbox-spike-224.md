# NaN-boxing spike (Issue #224, candidate 2)

[Japanese version](value-nanbox-spike-224-ja.md)

## Question

Issue #224 candidate 2 asked what removing the current value
representation's overhead would buy. Note the starting point is
*not* the old interface `Value`: Issue #37 already replaced it
with a 16-byte tagged struct `{p unsafe.Pointer, bits uint64}`
(`jswani/value_repr.go`), which allocates nothing for numbers.
The spike therefore compares that struct against a NaN-boxed
float64, on numeric kernels only.

The spike code is in `docs/spikes/nanbox/` (a standalone module;
run `go test -bench . -run '^$'` there).

## Kernels

- **Array**: streaming read of 1M mixed int/float values with a
  multiply-accumulate (current `Value` with its `kind()` anchor
  check vs NaN-boxed vs raw `[]float64`).
- **NBody-like**: 2,000 bodies with 7 numeric fields each; the
  inner loop reads positions/masses and read-modify-writes
  velocities through the value cells — the pattern the real
  NBody benchmark spends its time in.

## Results

Array streaming (ns/op, lower is better):

| Env | current 16B | NaN-boxed | raw float64 |
| --- | --- | --- | --- |
| Linux VM | 561,931 | 563,257 | 570,001 |
| Mac (M4) | 426,367 | 443,225 | 585,442 |

No difference: the loop is memory-bound and the current
representation's float extraction is already cheap.

NBody-like kernel (ns/op):

| Env | current 16B | NaN-boxed | raw struct fields |
| --- | --- | --- | --- |
| Linux VM | 48,376,099 | 27,915,042 | 29,404,808 |
| Mac (M4) | 14,105,275 | 7,450,675 | 3,986,033 |

**NaN-boxed cells are 1.73x (VM) to 1.89x (Mac) faster than the
current representation** for read-modify-write numeric property
cells. The cost being removed is the per-access `kind()` pointer
-anchor arithmetic plus the int/float branch, and the 16-byte
stride. Raw struct fields are still faster on the Mac (direct
field access, no unbox check), so the value layer is not the
only remaining cost even under NaN-boxing.

## The blocker: Go's GC

Full NaN-boxing encodes object pointers in NaN payloads, which
makes them **invisible to Go's GC** — exactly what Issue #37
recorded as a hard constraint ("never hold a pointer in a form
the GC cannot see"). A NaN-boxed object reference would not keep
the object alive. The usual workarounds all give the win back:

- A handle table (values hold an index into a root table) adds
  an indirection to every object access, and the table roots
  objects until entries are recycled.
- A parallel shadow slice of the pointers doubles the memory
  traffic the change was meant to halve.

Two further mismatches: a NaN-box int tag is 32-bit (or ints are
stored as doubles, exact only to 2^53), while the current
representation keeps full int64 payloads; and every `Value` in
the engine (stack, slots, stash, constants) changes size, so
this is a rewrite on the scale of Issue #37 itself.

## Conclusion

- The numeric ceiling of NaN-boxing is real but bounded:
  **~1.7–1.9x on numeric read-modify-write kernels, ~1.0x on
  streaming reads.**
- Full adoption is blocked by the GC constraint, not by the
  numbers.
- The viable form is **numeric-only NaN-boxing**: number-only
  storage (numeric slots / fused temporaries, packed numeric
  arrays) can use plain float64 cells — no pointers are ever
  stored there, so the GC constraint does not apply — while the
  general `Value` stays the 16-byte tagged struct. This pairs
  with Issue #224 candidates 1 and 3 as the value-layer design
  for any second-generation or second-tier code, where new
  storage is introduced anyway.
