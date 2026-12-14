# stack-fuse: loadVal+setElemLocal and loadStack+loadStack fusion (Issue #133)

[日本語版](stack-fuse-ja.md)

## What it does

Two peephole fusions in `jswani/compiler_stackfuse.go`, in the style of
numStackBin: the fused instruction replaces the first instruction of the
sequence, the remaining original stays in place, and a jump into the
middle of the sequence still runs the untouched original. Both passes
run at the end of `fuseRegOps`, so they only see stack-form sequences
that survive register fusion — the same sequences the opcount build
measures at run time.

- **setElemLocalK** fuses `loadVal; setElemLocal`, the shape of a
  constant element store (`flags[i] = true`). The fused exec pushes the
  constant (what loadVal did), steps pc onto the setElemLocal slot — so
  a throw inside the store reports the same pc as the unfused code — and
  runs the original setElemLocal, which reads the value back off the
  stack top. Stack state is identical to the original pair at every
  observable point.
- **loadStackPair** fuses `loadVal`-free `loadStack; loadStack`.
  loadStack cannot throw or call user code, so the fused exec replicates
  the two pushes directly and advances pc by two.

## Why these two

Pair counts from the opcount build (a temporary pair-counting variant of
`countOp`, base main `db1bedb`):

- nsieve: `loadVal > setElemLocal` executed 7,674,208 times — every
  loadVal and every setElemLocal in the programme — out of 35,917,342
  total instructions (21.4%).
- fannkuch-redux: `loadStack > loadStack` executed 4,464,785 times out
  of 49,488,842 (9.0%).

## Measurement

Following [the benchmark method](benchmark-method.md): instruction
counts first, then alternating rounds.

Instruction counts (opcount build, this change applied):

- nsieve: 35,917,342 → 28,243,134 total instructions (**−21.4%**).
  setElemLocalK fires 7,674,208 times; setElemLocal executions drop to
  zero and loadVal from 7,674,595 to 387.
- fannkuch-redux: 49,488,842 → 45,024,057 (**−9.0%**). loadStackPair
  fires 4,464,785 times; loadStack drops from 9,477,704 to 548,134
  (= 9,477,704 − 2 × 4,464,785).

Time (development VM, `benchmarks/tools/ab-rounds.sh`, 21 rounds,
median of per-round ratios): nsieve 0.940, fannkuch-redux 0.973. These
are **not** established effects: a control run of the base tree against
itself produced a 0.949 median for fannkuch-redux and per-round spreads
as wide as 0.63–1.15, so the VM's noise floor swallows effects of this
size. Each fusion removes one dispatch per hit while the underlying
work (the store, the pushes) remains, so a single-digit-percent effect
is the expectation; the definitive timing needs the quiet Mac, as with
previous changes. The instruction counts above are the reliable
signal, and they match the pair-count predictions exactly.

## Tests

`jswani/compiler_stackfuse_test.go`: matcher firing and non-firing,
firing on the sieve shape and on the real fannkuch-redux.js, and
fused-vs-unfused semantic equivalence for both fusions (constant stores
of several types, array growth, assignment-as-value, prototype setters,
strict-mode throw parity; local reads, `this` reads, copy loops, swaps).
Mutation checks: storing a wrong constant, swapping the pair's push
order and disabling both matchers are each caught by these tests.
