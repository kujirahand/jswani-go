# Map/Set key identity at the 2^53 boundary (Issue #85)

[日本語版 (Japanese)](map-set-key-identity-ja.md)

## Symptom

Numerically equal keys were treated as different `Map`/`Set` keys near 2^53:

```js
new Map([[9007199254740992, 'a']]).get(9007199254740993); // undefined (expected 'a')
new Set([9007199254740992, 9007199254740993]).size;       // 2 (expected 1)
```

`9007199254740993 === 9007199254740992` is `true`, so SameValueZero requires one key. `delete` through the other representation failed, and `set` created duplicate entries.

## Root cause

`orderedMap` (`jswani/map.go`) hashes a key with `Value.hash()` and only calls `SameAs` on keys with the same hash. Numerically equal keys must therefore hash identically. They did not:

- `valueInt.hash()` returned `uint64(i)`.
- `valueFloat.hash()` returned `math.Float64bits(f)`.

The literal `9007199254740992` is int kind, but the same number is a raw float when it comes from the literal `9007199254740993` (rounded at parse time), `intToValue` for large int64, VM increments, numeric-mode arithmetic and Go `ToValue`. The int and float forms landed in different buckets and were never compared. Normalizing a single creation path could not fix this.

Hashing was only half of it. Fixing the hash alone fixed the float-key/int-lookup direction but not the reverse, because `valueInt.SameAs` accepted only int-kind operands while `valueFloat.SameAs` accepted both. `orderedMap` compares `entry.key.SameAs(lookupKey)`, so an int entry key never matched a float lookup key. The same asymmetry made `Object.is(9007199254740992, 9007199254740993)` return `false` while the swapped call returned `true`, and broke `Array.prototype.includes` in one direction.

## Fix

In `jswani/value.go`, numeric hashes are now representation-independent:

- `valueInt.hash()` returns `math.Float64bits(float64(i))` (0 stays 0). Int kind only holds `|i| <= 2^53`, which float64 represents exactly, so distinct ints keep distinct hashes.
- `valueFloat.hash()` keeps `+0/-0 -> 0` and canonicalizes NaN to one fixed hash, so every NaN payload is the same key.
- `valueInt.SameAs` now also accepts a float operand with the same numeric value, mirroring `valueFloat.SameAs`. Int 0 is +0, so a float -0 stays a different SameValue; `orderedMap` normalizes float zero keys to int 0 on insert and lookup, which is what makes Map/Set SameValueZero.

Value creation and the string/object/symbol/bool/BigInt hashes are unchanged.

## Verification

`TestValueSemanticsSameValueZero` in `jswani/tests/value_semantics_test.go` covers:

- literal int vs rounded literal, in both directions, and the negative boundary
- `Set` dedup, overwrite, and `delete` through the other representation
- keys produced by `9007199254740991 + 1` and `Math.pow(2, 53)`
- a float beyond the boundary (`9007199254740994` vs `9007199254740992 + 2`)
- a guard that `9007199254740992` and `9007199254740994` stay different keys
- NaN from different sources and the existing `+0/-0` cases
- `Object.is` symmetry at the boundary (and that `0`/`-0` stay distinct SameValues), plus `Array.prototype.includes` in both directions

In addition, `jswani/value_hash_test.go` pins the hash/SameAs contract directly at the Go level (including NaN payloads, which JS code cannot easily produce because most paths canonicalize NaN), and `TestOrderedMapCollision` in `jswani/map_test.go` was reworked: it used to manufacture a collision from the old int/float hash mismatch, so it now builds a genuine collision between a BigInt key and a float key whose bits equal the BigInt's hash. Mutation checks: reverting the int hash, reverting `valueInt.SameAs`, or dropping the NaN canonicalization each make the new tests fail.
