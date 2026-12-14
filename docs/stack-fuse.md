# Stack instruction fusion and array access (Issue #133)

[日本語版](stack-fuse-ja.md)

## Original two fusions in #134

Two peephole fusions in `jswani/compiler_stackfuse.go`, in the style of
numStackBin: the fused instruction replaces the first instruction of the
sequence, the remaining original stays in place, and a jump into the
middle of the sequence still runs the untouched original. Both passes
run at the end of `fuseRegOps`, so they only see stack-form sequences
that survive register fusion — the same sequences the opcount build
measures at run time.

- **setElemLocalK** fuses `loadVal; setElemLocal`, the shape of a
  constant element store (`flags[i] = true`). The store runs at its original pc.
  The initial implementation always pushed the constant. The follow-up
  below skips that push in a common case.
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

## Follow-up to #134

A discarded constant or local store writes directly to an existing plain
array element. For holes, accessors and out-of-range indices, it pushes
the value before entering the original generic store. Expressions that
use the assignment result retain it on the stack.

Four additional pairs keep their second instruction as a jump target.

- `stackCallee` combines a local load and method lookup, retaining the receiver and existing cache.
- `stackStore` uses the direct write described above for a local source.
- `elemJumpFalse` reads an element and branches relative to the original branch pc on a falsy value.
- `elemInit` reads an element directly into a local binding.

`forEach`, `map`, `filter` and `reduce` check the current representation and
slot on each iteration. Callbacks can change length or prototypes, so the
loop never saves the backing slice across calls. Holes and accessors use
ordinary lookup. Tests cover deletion, inheritance, getters and conversion
to sparse storage during iteration, plus instruction selection, exceptions
and the absence of a temporary stack write.

### Measurements

Compared with `e373940` on an Apple M4, one run of all 19 programs reduced
the instruction count from 709,304,347 to 690,688,393 (−2.62%). The
difference equals the sum of the following execution counts.

| Instruction | Executions |
|---|---:|
| stackCallee | 10,012,514 |
| elemInit | 5,520,028 |
| elemJumpFalse | 2,239,904 |
| stackStore | 843,508 |

Seven rounds alternated execution order with `GOMAXPROCS=1` and
`-benchtime=1x` for FannkuchRedux, NBody, NSieve, StringConcat, StringOps,
ObjectAccess, ArrayOps and StringLarge. The median per-round ratio of
total times (new/base) was 0.9792. NSieve measured 0.9401 and FannkuchRedux
0.9550. ArrayOps and StringLarge both measured 1.0086, showing no clear
improvement. These timings exclude compilation and cover only the eight
selected programs.

## Additional comparison, arithmetic and property store optimizations

- `stackCmpFalse` combines a comparison with `jneP`. It compares two integers
  directly and delegates nonnumeric relational comparisons to the original
  instruction to preserve coercion order and exception locations.
- After binding allocation, `captureLocal` reads stack and closure variables
  directly into numeric temporaries. Uninitialized bindings throw at the load.
  `captureBinary` and `constBinary` combine a right operand with arithmetic
  that consumes its temporary immediately. They preserve the temporary and
  advance to the arithmetic instruction before any coercion.
- `arithSetProp` writes numeric addition and subtraction results through the
  existing store cache. A type, shape or descriptor miss runs the original pair.
- Native calls use `pushCtxSlim`. JavaScript re-entry pushes its own frame.
- Internal built-in Promise capabilities skip resolving function objects and
  claim the resolving pair before looking up then, guarding against re-entry.
  `all`, `any`, `race`, `withResolvers` and custom constructors retain the
  functions exposed to other code.

Five alternating rounds on Apple M4 used the same settings as above and
compared each step with its immediate predecessor. Comparison fusion reduced
total time for ObjectAccess, StringOps, Sorting and MapSet by 2.12%.
Direct reads reduced SpectralNorm, Closure and MapSet by 2.28%.
Right operand fusion measured a less conclusive 0.64% reduction on those
three plus ArrayOps. AsyncPromise fell by 25.48% with internal capabilities.
Native calls reduced StringConcat, StringOps, StringLarge, MapSet and ArrayOps
by 4.58%. These percentages cover different subsets and cannot be added.
A string method cache and a profiler countdown change showed no clear
benefit and were dropped.

### Correctness checks

The Test262 case for array-like holes in `Array.fromAsync` exposed an
empty internal value reaching Promise resolution. Direct resolution and
rejection now apply `nilSafe` just like `FunctionCall.Argument`, converting
empty values to `undefined`. Regression tests also cover re-entry during
then lookup, cyclic resolution, exposed functions and native callbacks
that re-enter JavaScript in the middle of a numeric expression.

### Comparison with goja

On Apple M4 with Go 1.27.3, both runs used the same binary after the fix.
In `benchmarks/compare`, build with `go test -c -o /tmp/jswani-compare.test .`
and run `/tmp/jswani-compare.test -test.run '^$' -test.bench . -test.benchtime 1s -bench-engines jswani,goja`
twice. The ratio divides the goja sum of ms/op across 19 programs by the
corresponding jswani sum.

| Run | jswani (ms) | goja (ms) | Ratio |
|---|---:|---:|---:|
| 1 | 6,746.70 | 14,469.00 | 2.1446 |
| 2 | 6,717.20 | 14,383.96 | 2.1414 |

Both runs exceeded the 2.1 target on this machine and benchmark suite.
