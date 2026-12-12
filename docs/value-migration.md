# Migration guide: the struct `Value` (Issue #37)

[日本語版はこちら](value-migration-ja.md)

Since the stage-6 flip of Issue #37, `jswani.Value` is no longer an
interface. It is a 16-byte struct (`{unsafe.Pointer, uint64}`), and
`jswani.String` is a struct embedding `Value`. This is an incompatible
public API change (decision D1 on Issue #37). This guide lists the
mechanical conversions a consumer of the library needs; the design and
the measurements behind the change are in
[value-representation.md](value-representation.md).

## Code conversions

| Before (interface `Value`) | After (struct `Value`) |
|---|---|
| `v == nil` | `v.IsZero()` |
| `v != nil` | `!v.IsZero()` |
| `v.(*jswani.Object)` | `obj, ok := v.AsObject()` |
| `v.(jswani.String)` | `s, ok := v.AsString()` |
| `switch v := v.(type)` on a `Value` | the package predicates `jswani.IsUndefined(v)`, `jswani.IsNull(v)`, `jswani.IsNaN(v)`, or `AsObject` / `AsString` |
| passing a `*Object` where a `Value` is expected | `obj.Val()` (or `runtime.ToValue(obj)`) |
| `v1 == v2` on two `Value`s | does not compile; use `v1.StrictEquals(v2)` (JS `===`) or `v1.SameAs(v2)` (JS SameValue) |
| holding a `Value` in an `interface{}` / `any` field to mean "absent" | use the zero `Value{}` and test with `IsZero()` |

Notes on the assertion conversions:

- `AsObject` / `AsString` return an `ok` flag instead of panicking. At
  call sites where the old single-return assertion was itself the check
  (the value is known to be an object), keep the check explicit:
  `obj, ok := v.AsObject(); if !ok { panic(...) }`.
- A `*Object` obtained from `AsObject` is never a "typed nil interface"
  any more; test the `ok` flag, not the pointer, to decide presence.

## The zero value

- `Value{}` (the zero value) means "no value": a missing property, an
  array hole, "not found". It is **not** `undefined` and **not** `null`;
  `IsUndefined(Value{})` and `IsNull(Value{})` are both false.
- Code that used to initialise a `Value` variable and let it default to
  a nil interface now gets `Value{}`, which behaves the same way at the
  API points that used to observe the nil (for example `Object.Get`
  returning a missing property).
- `Value{}.String()` returns `"<nil>"`, matching what `fmt` printed for
  a nil `Value` interface before the flip.
- `Value` is not comparable: `==` / `!=` on two `Value`s is a compile
  error (the struct contains a `[0]func()` field on purpose). Maps keyed
  by `Value` no longer compile either; key by `Export()` output or by
  string form instead.

## `Runtime.ToValue` behaviour

`ToValue` keeps accepting the Go values it accepted before, with these
post-flip specifics:

- `ToValue(Value{})` returns `null`. A zero `Value` is the post-flip
  equivalent of the nil `Value` interface, which `ToValue(nil)` mapped
  to `null`.
- `ToValue` accepts a `String` and a `*Symbol` directly (both used to
  satisfy the `Value` interface and be caught by the `Value` case).
- A typed-nil `*Object` converts to `null`, as before.
- A `Value` or `String` stored inside a Go container (slice, map,
  struct field) is returned as-is by the reflect export path instead of
  being wrapped as a Go host object; a typed-nil `*Object` inside a
  container likewise becomes `null`.

## `String`

- `jswani.String` is a struct embedding `Value`, not an interface.
  Custom Go types can no longer implement it; build strings with the
  existing constructors (for example `StringFromUTF16`) or through
  `Runtime.ToValue(goString)`.
- The method set is unchanged (`String()`, `Concat`, `Substring`,
  `CompareTo`, `Length`, ...), and `String` values are copied by value
  like `Value`.

## What did not change

- `Undefined()`, `Null()`, `IsUndefined`, `IsNull`, `IsNaN` keep their
  signatures (only the implementation changed).
- `FunctionCall.Arguments` is still `[]Value`; `FunctionCall.Argument(i)`
  still returns `Undefined()` for a missing argument.
- `Value.Export()` return types per kind are unchanged
  (int64 / float64 / string / bool / nil / Object-dependent).
- `Value.String()` is still the JS string conversion of the value.
