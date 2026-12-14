# Benchmark method: alternating rounds, instructions first

[日本語版](benchmark-method-ja.md)

How to measure a performance change in this repository so the number can
be trusted. The protocol follows the tuning notes of
[hajimehoshi/ekuma](https://github.com/hajimehoshi/ekuma) (`_bench/TUNING.md`),
adapted to jswani's harness.

## Why a single run is not evidence

On a shared virtual machine, wall-clock time varies by 10% or more
between runs, and a single benchmark programme has been observed to swing
by a factor of three (nsieve: 774 ms, then 1,679 ms, then 2,787 ms on the
same build, Issue #122). A change "measured" with one run of each side is
usually measuring the machine, not the code. Cross-engine totals from
`just bench` are definitive only on a quiet machine (the Apple M-series
Mac used for release numbers); a development VM produces indicative
numbers at best.

## The protocol

1. **Instructions first.** Run the opcount build
   (`go test -tags jswani_opcount -run TestOpCounts ./benchmarks`) before
   and after. A fusion or dispatch change must move the executed
   instruction count in the expected direction and amount. If the count
   does not move, a time improvement is noise until proven otherwise —
   the #122 spike cut nsieve's instructions by 32.2% and its time by only
   about 1.24x, and both numbers were needed to judge it.
2. **Build both binaries first**, from the two source trees, before any
   timing (`go test -c ./benchmarks`). Never compare a fresh build
   against a stale binary.
3. **Alternate rounds, rotating order.** Run base and new in pairs,
   swapping which goes first every round, with `-benchtime 1x` and
   `GOMAXPROCS=1`. `benchmarks/tools/ab-rounds.sh` does this: it takes
   the two directories, a benchmark regex and a round count (9 by
   default; ekuma uses 50–80 for final calls, fewer is fine for a first
   look as long as the spread is reported).
   Use a positive round count. For even counts the median averages the two middle ratios. Empty or inconsistent benchmark selections fail the run.
4. **Judge by the median of per-round ratios**, and report the min/max
   spread alongside. A median ratio inside the spread of a control run
   (the same tree passed as both sides, which measures the noise floor)
   is not an effect.
5. **Report both signals**: instruction counts and the time ratio, with
   the machine named. "Faster" without the machine and the method is not
   a result.

## Inspecting the dispatch loop

jswani's `vm.run` dispatches through each instruction's `exec` method, so
the loop's own cost is the per-instruction floor. When a change touches
the loop or a hot instruction, look at the compiled loop before trusting
a timing:

```sh
go test -c -o /tmp/jswani.test ./jswani/
go tool objdump -s 'jswani\.\(\*vm\)\.run$' /tmp/jswani.test | head -100
```

What to look for: values the loop carries (pc, the code slice, the stack
pointer) being reloaded or stored at the loop head on every iteration —
a store hoisted to the loop head by the register allocator runs before
every instruction and can erase a fusion's gains. ekuma's notes describe
the same failure mode for its switch loop; the check matters whenever
the hot loop's shape changes.

## Counting instructions with cachegrind

Where valgrind is available, cachegrind counts executed instructions
with run-to-run variation under 0.1%, which separates "fewer
instructions" from "cheaper instructions" without wall-clock noise:

```sh
go test -c -o /tmp/bench.test ./benchmarks/
for n in 2 202; do
  GOGC=off GOMAXPROCS=1 valgrind --tool=cachegrind --cache-sim=no \
    --cachegrind-out-file=/dev/null /tmp/bench.test \
    -test.run '^$' -test.bench 'BenchmarkNSieve' -test.benchtime ${n}x 2>&1 | grep 'I refs'
done
# one iteration = (count at 202x − count at 2x) / 200
```

## Rules of thumb

- An optimisation that does not reduce instructions, allocations or
  bytes touched must justify itself with an unusually clean timing.
- Measure the benchmark the change targets plus one control benchmark
  the change cannot affect; if the control moves too, the machine moved.
- Numbers for a release or an issue's conclusion are re-measured on the
  quiet Mac; VM numbers are for steering during development.
