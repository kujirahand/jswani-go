# Map and Set insertion and iteration (#115)

[日本語](map-set-115-ja.md)

In a two-iteration baseline MapSet alloc_space profile, orderedMap.insert
accounted for about 56% of allocated bytes. Replace the Go map and secondary
collision list with buckets rebuilt from the insertion-order list. A growing
insert takes linear time but leaves entry addresses and iteration order intact.

Mixing every hash with a per-table seed initially slowed 4,096 consecutive
integer updates from about 45 to 62 µs. Interpret the canonical hash as a
float and index directly for nonnegative integers below capacity. Mix other
hashes with the seed. Compare both hash and key on collisions, and use the
same indexing rule when growing.

Embedding the cursor saves one allocation per Map or Set iterator. Observable
result objects and pair arrays remain distinct.

## Measurements

Medians of three alternating pairs on Apple M4 with one Go CPU, comparing
fe6394e with the change. The first 19 rows use ./benchmarks with one iteration.
The last five use BenchmarkOrderedMapPhases in ./jswani for 150 ms with
the same benchmark added to the baseline. Insert, update and traversal use
4,096 integer keys. The last two rows measure construction and exhaustion via
4,096 calls to values().next() on an empty collection. A single allocation
figure indicates equal medians.

| Workload | Before ms | After ms | Change | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BinaryTrees | 536.5295 | 533.9512 | -0.48% | 172697392 | 1349124 |
| FannkuchRedux | 251.8783 | 252.7481 | +0.35% | 14680 → 14568 | 128 → 127 |
| Mandelbrot | 170.6804 | 170.0851 | -0.35% | 4672 | 23 |
| NBody | 388.4287 | 379.6263 | -2.27% | 24424 | 210 |
| NSieve | 327.3539 | 334.5476 | +2.20% | 36467032 → 36466920 | 353 → 352 |
| PartialSums | 334.9605 | 337.6023 | +0.79% | 23968 → 23856 | 200 → 199 |
| Recursive | 311.6634 | 306.6397 | -1.61% | 396792 | 42 |
| SpectralNorm | 388.0873 | 388.7645 | +0.17% | 123624 → 123512 | 158 → 157 |
| StringConcat | 603.6021 | 594.5410 | -1.50% | 210838056 → 210838040 | 1677231 |
| StringOps | 528.3827 | 502.3045 | -4.94% | 179181056 → 179265880 | 1089368 → 1089393 |
| StringRegexp | 630.5191 | 634.3960 | +0.61% | 596919136 → 596921128 | 4432131 → 4432153 |
| ObjectAccess | 462.1699 | 452.9524 | -1.99% | 142022528 | 975840 |
| Sorting | 402.2175 | 403.8500 | +0.41% | 6014920 → 6014808 | 53055 → 53054 |
| ArrayOps | 693.5968 | 686.4993 | -1.02% | 316969376 → 316969248 | 2186931 → 2186930 |
| StringLarge | 709.6194 | 719.5412 | +1.40% | 736029016 → 736036224 | 77533 → 77555 |
| JSON | 537.7305 | 538.8475 | +0.21% | 397290496 → 397290400 | 3439211 → 3439210 |
| Closure | 685.3604 | 678.8066 | -0.96% | 615890096 | 3076900 |
| MapSet | 697.3773 | 653.9639 | -6.23% | 210227272 → 175657704 | 2452798 → 2444103 |
| AsyncPromise | 640.7031 | 636.1028 | -0.72% | 1059123856 → 1059123120 | 9439583 → 9439577 |
| OrderedMapPhases/Insert | 0.3326 | 0.1672 | -49.74% | 558264 → 332160 | 4144 → 4107 |
| OrderedMapPhases/Update | 0.0446 | 0.0268 | -39.79% | 0 | 0 |
| OrderedMapPhases/Iterate | 0.0140 | 0.0113 | -19.47% | 0 | 0 |
| OrderedMapPhases/MapIterator | 1.3095 | 1.2477 | -4.72% | 1180591 → 1180544 | 16394 → 12296 |
| OrderedMapPhases/SetIterator | 1.3132 | 1.2681 | -3.43% | 1180621 → 1180577 | 16394 → 12297 |

Retain the change because MapSet improved in all three pairs and allocated
16.44% fewer bytes. The sum of 19 medians was 9,300.86 → 9,205.77 ms
(−1.02%). Unrelated workloads also varied, so the aggregate difference
cannot be attributed solely to this change.
