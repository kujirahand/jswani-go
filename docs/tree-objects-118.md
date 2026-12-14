# BinaryTrees object layout experiment (#118)

[日本語](tree-objects-118-ja.md)

## Layout

At 9ded171 after #117, newBaseObject accounted for 99.9% of sampled allocated
bytes in BinaryTrees on Apple M4. Preserve the single allocation for the
first three properties and move the overflow and extra pointers out of
baseObject. Replace the WeakMap pointer on Object with a pointer to optional
objectAux storage for all three. Ordinary objects without optional state
shrink from 128 to 112 bytes.

Allocate the first extra or overflow block together with objectAux. Clear stale
embedded references when the backing slice grows or the object switches to
dictionary mode. Using an object as a WeakMap key first costs an additional
objectAux allocation. Objects with four or more properties may see less benefit.

## Initial measurements

With one Go CPU, three alternating pairs of two iterations measured
BinaryTrees at 549.86 → 551.37 ms and ObjectAccess at 448.41 → 460.34 ms.
The initial layout showed no runtime improvement.

Separate GODEBUG=gctrace=1 runs excluding forced collections counted 186 → 181
collections for BinaryTrees at three iterations. The cumulative GC percentage
before the final forced collection was 6 → 5%. At 20 iterations of 32,767 nodes,
counts were 13 → 12 for allocation, 13 → 13 for initial writes, and 10 → 11
for traversal. GC counts include benchmark warm-up and setup. Phase timing
and allocation metrics exclude setup. Initial writes include child lookups in
an array. The three phases are independent experiments.

## Follow-up

For live plain objects in property caches, a non-nil shape rules out dictionary
mode. A second variant consults optional state only for nil shapes to
distinguish empty objects from dictionaries.

Medians of three alternating pairs comparing the baseline and second variant.
The first three rows use ten iterations of BenchmarkTreePhases, the others one
iteration of ./benchmarks. A single allocation figure means equal medians.

| Workload | Before ms | After ms | Change | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| TreePhases/Allocate | 5.22 | 5.04 | -3.42% | 4195006 → 3670716 | 32772 |
| TreePhases/FirstWrite | 9.20 | 10.16 | +10.44% | 175386 → 175370 | 32773 |
| TreePhases/Traverse | 5.87 | 5.49 | -6.48% | 2792 → 2776 | 11 |
| BinaryTrees | 548.41 | 532.51 | -2.90% | 172697392 → 151113936 | 1349124 |
| FannkuchRedux | 251.67 | 250.55 | -0.45% | 14568 → 14152 | 127 |
| Mandelbrot | 170.60 | 169.14 | -0.86% | 4672 → 4640 | 23 |
| NBody | 393.74 | 390.41 | -0.85% | 24424 → 24248 | 210 |
| NSieve | 338.24 | 342.87 | +1.37% | 36466920 → 36465288 | 352 |
| PartialSums | 335.03 | 345.22 | +3.04% | 23856 → 23264 | 199 |
| Recursive | 312.29 | 304.17 | -2.60% | 396792 → 396728 | 42 |
| SpectralNorm | 389.11 | 391.38 | +0.58% | 123512 → 123000 | 157 |
| StringConcat | 556.70 | 565.84 | +1.64% | 155316440 → 155315016 | 1516991 |
| StringOps | 493.79 | 515.50 | +4.40% | 90042672 → 89956272 | 1086841 → 1086838 |
| StringRegexp | 625.26 | 624.03 | -0.20% | 518602176 → 510237984 | 4431667 → 4431649 |
| ObjectAccess | 452.25 | 461.33 | +2.01% | 142030720 → 137153600 | 975840 |
| Sorting | 399.29 | 408.87 | +2.40% | 6014808 → 6012808 | 53054 |
| ArrayOps | 660.73 | 652.97 | -1.17% | 275820848 → 274852880 | 2186837 |
| StringLarge | 606.05 | 597.04 | -1.49% | 268815056 → 268812864 | 74325 → 74328 |
| JSON | 536.17 | 531.15 | -0.94% | 397314992 → 386753424 | 3439210 |
| Closure | 694.72 | 701.80 | +1.02% | 615890096 → 588427312 | 3076900 |
| MapSet | 652.78 | 681.86 | +4.45% | 175657704 → 170117928 | 2444103 |
| AsyncPromise | 636.79 | 635.31 | -0.23% | 1059123104 → 1012503184 | 9439577 |

## Initial decision

The sum of 19 medians rose from 9,053.64 to 9,101.95 ms (+0.53%).
A repeat with three alternating pairs of two iterations measured BinaryTrees
at 538.84 → 534.71 ms (−0.77%) and ObjectAccess at 450.00 → 459.19 ms
(+2.04%). BinaryTrees allocated about 12.5% fewer bytes, but ObjectAccess
slowed in all three repeat pairs. Defer adoption for speed-sensitive workloads
and investigate access costs for objects with overflow slots.

## Speed-first follow-up

Each variant alternated with a fresh measurement of 9ded171. Changes compare
median times at two iterations per sample. Differences between rows do not
isolate the effect of individual changes.

| Variant | Pairs | BinaryTrees | ObjectAccess |
|---|---:|---:|---:|
| Cache dictionary mode in the object | 3 | −1.51% | +0.96% |
| Also move the overflow slice to objectAux | 3 | −1.36% | +1.34% |
| Also read the flag directly in plain-object caches | 5 | −1.88% | +1.22% |
| Also move the dictionary value map to objectAux | 5 | −0.86% | +3.45% |
| Direct flag and enumeration capacity hint, original overflow and dictionary layout | 5 | −1.02% | −1.01% |

The final variant uses existing padding for the flag. Array iterators retaining
pre-migration copies consult shared state. Object.entries and Object.values on
plain objects reserve space for the string property count capped at 1,024.
Many non-enumerable properties may leave unused capacity. Enumeration itself
is unchanged.

Five-pair medians were 537.10 → 531.59 ms and 172.68 → 151.10 MB/op for
BinaryTrees, 454.84 → 450.26 ms and 141.95 → 124.34 MB/op for ObjectAccess.
The separate full suite used three alternating pairs of one iteration.

| Workload | Before ms | After ms | Change | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BinaryTrees | 535.25 | 526.46 | -1.64% | 172697392 → 151113936 | 1349124 |
| FannkuchRedux | 251.30 | 251.11 | -0.07% | 14568 → 14152 | 127 |
| Mandelbrot | 170.26 | 174.35 | +2.40% | 4672 → 4640 | 23 |
| NBody | 382.09 | 389.01 | +1.81% | 24424 → 24248 | 210 |
| NSieve | 333.64 | 347.75 | +4.23% | 36466920 → 36465288 | 352 |
| PartialSums | 337.04 | 332.42 | -1.37% | 23856 → 23264 | 199 |
| Recursive | 307.34 | 309.84 | +0.81% | 396792 → 396728 | 42 |
| SpectralNorm | 390.05 | 385.39 | -1.19% | 123512 → 123000 | 157 |
| StringConcat | 543.88 | 556.49 | +2.32% | 155316440 → 155315016 | 1516991 |
| StringOps | 505.08 | 520.53 | +3.06% | 89960640 → 89956416 | 1086840 |
| StringRegexp | 620.42 | 617.38 | -0.49% | 518602240 → 510238536 | 4431671 → 4431653 |
| ObjectAccess | 447.52 | 451.46 | +0.88% | 142030720 → 124424000 | 975840 → 965040 |
| Sorting | 406.87 | 406.26 | -0.15% | 6014808 → 6012808 | 53054 |
| ArrayOps | 653.25 | 651.57 | -0.26% | 275820832 → 274852880 | 2186837 |
| StringLarge | 623.45 | 591.35 | -5.15% | 268815056 → 268811328 | 74325 → 74322 |
| JSON | 541.13 | 543.64 | +0.46% | 397314992 → 386753488 | 3439210 |
| Closure | 681.78 | 693.90 | +1.78% | 615890096 → 588427312 | 3076900 |
| MapSet | 657.98 | 653.66 | -0.66% | 175657704 → 170117928 | 2444103 |
| AsyncPromise | 636.80 | 635.01 | -0.28% | 1059123152 → 1012503184 | 9439577 |

The sum of 19 medians changed from 9,025.11 to 9,037.59 ms (+0.14%).
BinaryTrees improved in three of five focused pairs and two of three full
pairs. ObjectAccess improved in all five focused pairs but only one of three
full pairs. Both runs reproduced the allocation savings. Treat runtime as
essentially flat. B/op measures cumulative allocation per operation. Peak
memory usage was not measured.
