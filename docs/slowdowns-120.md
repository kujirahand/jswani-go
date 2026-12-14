# Re-checking small slowdowns in Closure, StringOps and StringLarge (#120)

[日本語](slowdowns-120-ja.md) · [Original measurements (Issue 91)](issue91-optimizations.md)

## Decision

- **The three slowdowns recorded in #113 do not reproduce.** The difference between
  the implementation (42f0e52) and the previous revision (99668da) is comparable to
  an A/A control using the same binary.
- **Current main (7d417e5) is slower on StringOps and Closure for other reasons.**
  - StringOps (+13.8%) started with #117. It appears with `GOMAXPROCS=1` and `GOGC=100`
    and comes from GC behavior.
  - Closure (+3.0%) started with #118. It is small, persists across several settings,
    and the responsible operation has not been identified.
- **No production changes.** Keep the allocation savings of #117 and #118.

## Method

Apple M4, Go 1.27.3 darwin/arm64, GOMAXPROCS=1, GOGC=100, three iterations per sample.
Seven configurations ran in separate processes for 14 rounds in rotating order.
Changes are medians of per-round changes.

## Before, after introduction, and now

| Benchmark | 99668da ms | 42f0e52 ms | Change | main ms | Change |
|---|---:|---:|---:|---:|---:|
| Closure | 667.17 | 671.98 | +0.08% | 683.84 | +3.03% |
| StringOps | 518.94 | 516.73 | -0.01% | 594.53 | +13.81% |
| StringLarge | 680.97 | 693.58 | +1.49% | 592.36 | -12.39% |

| Benchmark | B/op (99668da → 42f0e52 → main) | allocs/op |
|---|---:|---:|
| Closure | 615,888,432 → 615,888,432 → 588,425,648 | 3,076,886 → 3,076,886 → 3,076,886 |
| StringOps | 179,089,937 → 179,103,520 → 90,002,901 | 1,089,052 → 1,089,049 → 1,086,524 |
| StringLarge | 735,990,894 → 735,984,818 → 266,925,200 | 77,250 → 77,236 → 74,062 |

Toggling the features of 42f0e52. Values are changes relative to 99668da.
None of the three scripts executes a numeric block, and instruction counts are
identical across the three revisions.

| Benchmark | A/A | Numeric blocks off | Property adds off | Both off |
|---|---:|---:|---:|---:|
| Closure | +0.23% | +0.56% | +0.14% | +1.14% |
| StringOps | +0.70% | -0.85% | -0.26% | -0.30% |
| StringLarge | -0.05% | +1.51% | -1.39% | +2.04% |

## Responsible commits

Medians (ms) over 10 rounds of six revisions in merge order.

| Revision | StringOps | Closure |
|---|---:|---:|
| #113 (7f5d49a) | 518.66 | 671.95 |
| #114 | 518.39 | 677.90 |
| #115 | 520.98 | 672.94 |
| #116 | 518.14 | 672.48 |
| #117 | 583.02 | 670.08 |
| #118 | 588.56 | 696.20 |

## StringOps (#117)

StringOps medians in ms, three runs each.

| Setting | #116 | #117 |
|---|---:|---:|
| GOMAXPROCS=1, GOGC=50 | 579 | 495 |
| GOMAXPROCS=1, GOGC=100 | 533 | 589 |
| GOMAXPROCS=1, GOGC=200 | 494 | 486 |
| GOMAXPROCS=1, GOGC=400 | 480 | 445 |
| GOMAXPROCS=1, GOGC=off | 427 | 413 |
| GOMAXPROCS=10, GOGC=100 | 429 | 417 |

- Neither of the two changes in #117 (regexp match offset collection, preallocated
  replacement output) causes a slowdown on its own.
- In GC traces over 20 iterations, the live heap stayed near 1 MB with a 4 MB goal,
  GC cycles fell from 1421 to 758, mark time per cycle rose from 0.8 to 1.5 ms and
  total mark time from 3038 to 4501 ms. CPU profiles show `gcWriteBarrier` rising
  from 1.08 to 1.98 s.
- Inference: fewer allocations mean less mark assist, so marking (with write barriers
  enabled) lasts longer. This has not been verified directly.

No change: the only evident fix restores the allocations, and #117 is as fast or
faster under the other settings. Note that measurements with a small heap and
`GOMAXPROCS=1` are sensitive to GC behavior.

## Closure (#118)

- Across 10 linker layouts (`-randlayout`), #118 was slower in 10 of 10 (median +2.44%).
- A separate comparison of six runs each gave medians of 671 → 675 ms with GOGC=100,
  413 → 420 ms with GOGC=off and 419 → 428 ms with GOMAXPROCS=10. The size varies
  between sessions, from +0.7% to +3.2%.
- Diagnostic builds removing either the array branch of `dict()` or the optional-state
  lookup in `init()` did not consistently remove the gap. GC cycle counts and mark
  time per cycle are almost unchanged.

Accept the gap of about 4–26 ms/op: #118 cuts Closure allocations by about
27.5 MB/op (−4.5%) and also reduces BinaryTrees allocations.
This matches the +1.02% and +1.78% in the [#118 record](tree-objects-118.md).

## Reproduction

```sh
d=$(mktemp -d)
for rev in 99668da 42f0e52 9ded171 7d417e5 8edb158; do
  mkdir "$d/$rev"; git archive "$rev" | tar -x -C "$d/$rev"
  (cd "$d/$rev" && go test -c -o "$d/$rev.test" ./benchmarks)
done
GOMAXPROCS=1 GOGC=100 "$d/7d417e5.test" -test.run '^$' \
  -test.bench '^Benchmark(Closure|StringOps|StringLarge)$' -test.benchtime=3x -test.benchmem
# Layout check: repeat with several seeds.
(cd "$d/7d417e5" && go test -c -ldflags=-randlayout=1 -o "$d/layout1.test" ./benchmarks)
```
