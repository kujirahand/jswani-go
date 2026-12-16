[日本語版はこちら](goarch-386-build-176-ja.md)

# GOARCH=386 build failure (Issue #176)

## Problem

The repository did not build for 32-bit x86. On the base (main
f482748, after PR #175) there was exactly one error:

```
$ GOARCH=386 go build ./...
# github.com/kujirahand/jswani-go/jswani
jswani/compiler_strcall.go:647:27: 1 << 31 (untyped int constant 2147483648) overflows int
```

The site is the guard of the fused concat-chain instruction:

```go
total := len(xs) + len(ys) + len(zs)
if total < 0 || total >= 1<<31 {
```

`total` is an `int`, and the untyped constant `1<<31` is not
representable in a 32-bit `int`. (The `1 << 31` added by PR #175 in
`builtin_array.go` was already fixed inside that PR; this is the
pre-existing base occurrence the review left out of scope.)

## Fix

```go
if total < 0 || uint64(total) >= uint64(1)<<31 {
```

- On 64-bit this is exactly equivalent: for `total >= 0` the
  conversion is the identity, and for `total < 0` the first clause
  already falls back (the converted value would also be >= 2^31).
- On 386 it compiles, a non-negative `total` is always below 2^31 so
  the fast path proceeds, and a wrapped (negative) total is still
  caught by the first clause.
- No import change is needed.

A scan for the same pattern (untyped constants of 2^31 or more used
with `int`) found no other occurrences: the only other `1 << 31`,
`maskConst` in `compiler.go`, is used in unsigned contexts and
compiles fine on 386.

## Verification

- `GOARCH=386 go build ./...` passes.
- `GOARCH=386 go vet ./...` passes (this also compile-checks all test
  files for 386).
- Running 386 binaries could not be verified on this VM: even a
  trivial Go hello-world built with `GOARCH=386` dies immediately with
  `Bad system call` (SIGSYS), so 32-bit execution is blocked by the
  environment itself, not by this code. Verification is therefore at
  the build/vet level.
