# Reducing runtime allocations (Issue #100)

[日本語](runtime-allocations-ja.md)

In [Issue #100](https://github.com/kujirahand/jswani-go/issues/100), Sorting, ObjectAccess, AsyncPromise, Closure and StringRegexp made several to dozens of times as many allocations per op as quickjs. Profiling each benchmark with `-memprofile` (`-memprofilerate 1`) showed that the allocations come from the runtime, not from the bytecode. The changes below reduce them. The `Value` representation and the bundled object allocation ([#96](object-allocation.md)) are unchanged.

## Allocation sources and fixes

### 1. Arguments of the sort comparator (Sorting)

`Array.prototype.sort` and `%TypedArray%.prototype.sort` allocated `[]Value{x, y}` for every comparison; this was 97% of Sorting's allocations. `arraySortCtx` and `typedArraySortCtx` now hold an `args [2]Value` buffer that is reused for each call and cleared afterwards, so the compared values are not retained. A JS function copies its arguments onto the VM stack, so later writes to the buffer do not affect it. This is the same approach as the callbacks of `forEach` and `map`. A sort started inside a comparator uses its own buffer.

### 2. Property enumeration iterators (ObjectAccess)

`Object.values`, `Object.entries` and `for-in` (unlike `Object.keys`) enumerate through iterators that return an `iterNextFunc`. Each iterator returned its own `next` method value with every item, and a method value allocates a closure, so every property cost one allocation per iterator layer (2 to 3). `objectPropIter`, `enumerableIter`, `enumPropertiesIter`, `recursivePropIter` and `objectAllPropIter` now create the method value once, keep it in `nextFn` and return the same value for every item. The number of allocations of an enumeration no longer depends on the number of properties.

### 3. Function objects (Closure, AsyncPromise)

Creating a function took three allocations: the `*Object`, the function itself and the `valueProperty` of its `name` property.

- `newFunc`, `newMethod`, `newArrowFunc` and `newNativeFunc` allocate the `Object` and the function in one struct (`funcObjectAlloc` and so on), like `plainObject` in [#96](object-allocation.md).
- `baseFuncObject` embeds `nameProp` for `name`, as it already did with `lenProp` for `length`. The attributes (non-writable, non-enumerable, configurable) are unchanged.

A function now takes one allocation. As with `lenProp`, a `baseFuncObject` must not be copied by value.

### 4. Scopes (stash) (Closure)

A function or block whose variables are captured by a closure allocated a `stash` and its `values` slice separately. For up to 8 values, `allocStash` allocates the `stash` and the value array together (`stashInl1` to `stashInl8`; sizes 1 to 4, 6 and 8). The slice capacity equals its length, so adding values (for example in `createBinding`) moves them to a separate array as before. `copyStash`, which copies loop variables, uses the same function.

### 5. Promises and await (AsyncPromise)

- Each `await` allocated two reactions (`promiseReaction`), two handlers (`jobCallback`) and two method values: six allocations. The handlers now live in the `asyncRunner`, and the method values are created once, at the first `await`. The two reactions are allocated together in `awaitReactions`.
- Likewise, `then` allocates its two reactions and two handlers together in `thenReactions`.
- `newPromise` allocates the `Object` and the `Promise` together. For the built-in `Promise`, `newPromiseCapability` includes the capability in the same allocation.
- `createResolvingFunctions` allocates the `alreadyResolved` state and both function objects together in `resolvingFunctions` (the two Go closures remain).

### 6. Regular expression literals (StringRegexp)

A regular expression literal creates a new object every time it is evaluated, as the specification requires.

- `newRegexpObject` allocates the `Object` and the `regexpObject` together.
- `regexpPattern.clone` allocates the pattern and its `regexp2Wrapper` together (`regexp2Wrapper.clone` was replaced by `cloneInto`).
- The group name cache belongs to each clone, so a literal inside a loop starts with an empty cache every time. `groupNamesFor` now checks for a named group first and does not allocate the names when there is none. The result is the same as before.

## Measurements

Test binaries of `./benchmarks` were built with `go test -c` for main `7d43dc7` and for this change, and run alternately for 3 pairs with `-test.bench . -test.benchmem -test.benchtime 2x`, swapping which version runs first in each pair. The machine is a shared 4-core Intel Xeon 2.30GHz VM with Go 1.26.0. ns/op is the median and varies by about ±10% on the shared VM; B/op and allocs/op are nearly constant from run to run.

| Benchmark | ms/op before | ms/op after | B/op before | B/op after | allocs/op before | allocs/op after |
|---|---:|---:|---:|---:|---:|---:|
| Sorting | 749 | 602 (-19.6%) | 75,871,908 | 6,010,684 (-92.1%) | 2,236,224 | 53,002 (-97.6%) |
| ObjectAccess | 837 | 721 (-13.9%) | 190,578,576 | 147,200,928 (-22.8%) | 3,688,798 | 975,574 (-73.6%) |
| Closure | 1,063 | 868 (-18.3%) | 670,809,504 | 670,809,776 (±0%) | 7,864,915 | 3,076,908 (-60.9%) |
| AsyncPromise | 1,296 | 1,186 (-8.5%) | 1,126,235,928 | 1,116,830,672 (-0.8%) | 19,275,292 | 9,529,460 (-50.6%) |
| StringRegexp | 1,491 | 1,424 (-4.5%) | 637,634,920 | 632,338,380 (-0.8%) | 5,385,314 | 4,435,100 (-17.6%) |

Closure's B/op is unchanged because the allocations were merged; the total size stays the same.

The other 14 benchmarks keep almost the same allocs/op and B/op. In the first 3 pairs NSieve (+14%), StringOps (+33%) and Recursive (+6%) looked slower, so they were measured again. Over 5 pairs (`-test.benchtime 3x`), NSieve, StringOps and SpectralNorm came out at −11%, −6% and −6%. Over 8 pairs (`-test.benchtime 4x -test.cpu 1`), the median of Recursive went from 428.6 to 428.2 ms/op, with no difference. None of these changed their allocations, and no slowdown was found.

### Compared with quickjs (allocs/op)

The quickjs values are from the table in Issue #100 (main `e5cc60e`, `benchmarks/compare`).

| Benchmark | quickjs | Before | After |
|---|---:|---:|---:|
| Sorting | 26,884 | 83x | 2.0x |
| ObjectAccess | 671,226 | 5.5x | 1.5x |
| AsyncPromise | 5,217,958 | 3.7x | 1.8x |
| Closure | 2,354,041 | 3.3x | 1.3x |
| StringRegexp | 1,380,300 | 3.9x | 3.2x |

## Remaining allocations

- Sorting: string concatenation and number-to-string conversion (`"key" + n` and building the result).
- ObjectAccess: the array of each `Object.entries` entry (the specification needs a new array per entry).
- Closure: one per function and one per scope. Going further would need a different representation of closures and scopes.
- AsyncPromise: the Go closures of the resolving functions, the job closures of `newPromiseReactionJob` and the microtask queue. Letting a native function have a call target other than a closure would remove more.
- StringRegexp: the result arrays of `match`/`exec`, the match index arrays, the conversion of ASCII strings to `[]rune`, and the regexp object of each literal evaluation.

## Verification

`jswani/runtime_alloc_internal_test.go` uses `testing.AllocsPerRun` to check that a comparator call does not allocate, that `newNativeFunc`/`newFunc`/`newArrowFunc` allocate once, that `allocStash` allocates once for 1 to 8 values, and that enumeration allocations do not grow with the number of keys. It also checks nested sorts, the attributes, redefinition and deletion of `name`/`length`, closures in loops, the order of Promise jobs, and regexp literals with named groups inside a loop.

All Go tests were run normally and with the race detector (`-race`). Test262 at the pinned commit `3af36bec45bd4f72d4b57366653578e1e4dafef7` had 39,218 PASS and 0 FAIL. `TestJSONScannerSafetyNet` in `jswani/tests` fails because the error text of `encoding/json` in Go 1.26.0 (`in string literal`) differs from the expected value in the test. It fails the same way on main `7d43dc7` and is unrelated to this change.
