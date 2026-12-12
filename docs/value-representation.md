# Value representation redesign (Issue #37)

[日本語版はこちら](value-representation-ja.md)

Design record for moving the `Value` representation from an interface to a
tagged fixed-size representation, to eliminate boxing allocations and
indirection (Issue #37). Status: **implemented** — the flip landed at
stage 6 (§10) and the stage-7 cleanup (§11) completes the migration.
Consumers of the library should read the
[migration guide](value-migration.md) instead of this design record.

- Target: jswani-go main `4dd2955` (Go 1.26.0)
- Hard constraint: **never hold a pointer in a form invisible to the Go GC**
- Acceptance criteria: all tests pass, Test262 stays at PASS 39,243 / FAIL 0,
  no regression on any of the 16 `just bench` benchmarks

## 1. Goal and current-state findings

### 1.1 `Value` and `String`

- `Value` is an interface (`jswani/value.go:83`), 16B (type word + data
  word). It has 14 methods (`ToInteger, toString, string, ToString, String,
  ToFloat, ToNumber, ToBoolean, ToObject, SameAs, Equals, StrictEquals,
  Export, ExportType`), plus the unexported `baseObject(*Runtime)` and
  `hash(*maphash.Hash)`. There are 13 implementing types.
- `String` is also an interface (`jswani/string.go:57`) and **embeds
  `Value`** (`type String interface { Value; CharAt(int) uint16; ... }`).
  The `String` → `Value` conversion is implicit and free.
- Implementing types and their cost when stored in an interface:

| Type | Go shape | Allocation when stored in an interface |
|---|---|---|
| `valueInt` | `int64` | `convT64`: 8B allocated. No allocation for 0..255 (`staticuint64s`), -256..1023 (`intCache`), or constants (static data) |
| `valueFloat` | `float64` | `convT64`: 8B allocated (effectively every time). `_NaN` / `±Inf` / `-0` are shared boxes returned by `floatToValue` |
| `valueBool` | `bool` | none |
| `valueNull`, `valueUndefined` | zero-size struct | none (`zerobase`) |
| `asciiString` | `string` (2 words) | `convTstring`: 16B allocated (none only for the empty string) |
| `unicodeString` | `[]uint16` (3 words; leading BOM) | `convTslice`: 24B allocated |
| `*Object`, `*Symbol`, `*valueBigInt`, `*concatString`, `*importedString`, `*valueProperty` | pointer | none (pointer stored directly in the data word) |
| `valueUnresolved`, `memberUnresolved` | 32B struct | 32B allocated (cold paths only, e.g. `vm.go:3443`) |

  So boxing occurs for `valueInt` outside the cache range, `valueFloat`,
  `asciiString`, and `unicodeString`.
- `intToValue` (`vm.go:495`) produces `valueInt` only for integers whose
  absolute value is at most `maxInt = 1<<53`, and `valueFloat` beyond that.
  However, direct construction `valueInt(x)` (e.g. `builtin_array.go:107,135`)
  bypasses the range check, so "`valueInt` is within ±2^53" is **a
  convention, not a type invariant**. The new representation must hold the
  full int64 range.
- `floatToValue` (`vm.go:521`) normalizes values: a float representable as an
  integer (except -0) becomes `valueInt`, and NaN becomes the shared `_NaN`.

### 1.2 Where values are held as interfaces

| Location | Type | Reference |
|---|---|---|
| VM stack | `valueStack []Value` | `vm.go:28`, `vm.go:1031-1044`, `vm.go:554` |
| Scope variables | `stash.values []Value` | `vm.go:30` |
| Constants | `loadVal{v Value}` | `vm.go:1175`, `compiler.go:70` |
| Object properties | `baseObject.slots []Value` / `values map[unistring.String]Value`. Properties with non-default attributes are stored as `*valueProperty` | `object.go:243-246` |
| Dense arrays | `arrayObject.values []Value`. **`nil` is a hole** | `array.go:70`, `array.go:107-110` |
| Sparse arrays | `sparseArrayItem{idx, value Value}` | `array_sparse.go:14` |
| Map/Set | `mapEntry{key, value Value}` | `map.go:7` |
| Function calls | `FunctionCall{This Value; Arguments []Value}` (public type) | `object.go:279` |
| Numeric slots / fused-instruction temporaries | `fusedTmpVal{f float64; v Value; isFloat bool}` (32B). Already a precedent for a tagged struct | `vm.go:47` |

### 1.3 Existing mitigations and remaining problems

- `intCache` (-256..1023), the numeric slots of #21 (local variables and
  fused-instruction temporaries are unboxed), and the instruction fusion of
  #52.
- As `docs/speedup.md` ("Candidates not yet done") concludes, the remaining
  boxing is storing value-typed locals, passing arguments, and storing
  properties, and "cannot be removed without changing the value
  representation". N-Body (854k allocs) and StringConcat are affected.

### 1.4 How nil and `==` are used (the main care point of the migration)

- A `nil` `Value` serves as a sentinel: a property does not exist (`getStr`
  returns nil; so does the public `Object.Get`), an array hole
  (`arrayObject.values[i] == nil`), `valueProperty.value == nil`, a variable
  is not found (`if val == nil` at `vm.go:4425`).
- There are about 150 `==` comparisons against sentinels in non-test code
  (`== _undefined`, `== _null`, `== _negativeZero`, `== valueTrue`, etc.;
  `builtin_regexp.go` 22, `builtin_typedarrays.go` 21, `builtin_array.go` 20,
  `vm.go` 14, ...).
- Interface `==` compares with the dynamic type's own `==` when the types
  match. Therefore:
  - two `asciiString`s are compared **by content**
  - two `valueFloat`s are compared with IEEE `==` (`NaN != NaN`,
    `+0.0 == -0.0`)
  - comparing two `unicodeString`s (slices) of the same type causes a
    **runtime panic** (current code avoids it only by accident)
- If struct `==` stayed usable in the new representation, semantics would
  change silently (strings no longer compared by content, different NaN
  handling, ...). `==` is therefore **prohibited at compile time** (§7).
- A nil `*Object` stored in a `Value` (typed nil) is a non-nil interface.
  `(*Object).StrictEquals` accounts for this with `o != nil && other != nil`
  (`value.go:760`).

### 1.5 Scale

- Non-test Go files: 60
- 2,567 mentions of `Value`, 174 type switches, 309 type assertions to
  concrete types
- Implicit conversions from concrete types to `Value` (`return obj`,
  `vm.push(asciiString(...))`, etc.) cannot be counted with grep. Stage 0's
  "shadow compile" (§5) will produce the exact count. We expect it to be in
  the low thousands, but it is unmeasured.

## 2. Why pure NaN-boxing is not adopted

Pure NaN-boxing stores a float64 in one word (`type Value uint64`) and embeds
the tag and the pointer (a 48-bit address) in unused NaN-space bits. It is
used by V8, SpiderMonkey, and LuaJIT, but **in Go it breaks memory safety**.

1. **The GC scans only words that the type information says are pointers.**
   Go's GC is precise and follows only pointer-typed words (`*T`,
   `unsafe.Pointer`, both words of an interface, the data pointers of
   slices, strings, maps, etc.). `uint64`, `float64`, and `uintptr` are
   scalars and are never inspected. An object whose only remaining reference
   lives in the bits of a `uint64` is considered unreachable and is
   reclaimed; a pointer reconstructed from those bits then points to freed
   memory or memory reused as a different type.
2. **Converting `uintptr` → `unsafe.Pointer` is essentially invalid under the
   rules.** Storing a `uintptr` in a variable or field and converting it
   back later is explicitly invalid (`go vet` also warns).
3. **No write barrier.** Writes to a `uint64` carry no barrier, so if a
   reference is swapped during marking, the marker may miss it.
4. **Stack movement and escape analysis.** When a stack grows, only
   pointer-typed slots are adjusted. Escape analysis does not see leaks
   through `uintptr`, so stale addresses can remain after the stack moves.
5. **The reverse (putting numeric bits in a pointer-typed word) is also
   impossible.** If float bits are put in an `unsafe.Pointer` field, the GC
   reads them as a pointer. If they point into an unallocated part of a
   heap arena, the runtime dies with `found bad pointer in Go heap`
   (`invalidptr=1` is the default); otherwise it keeps an unrelated object
   alive. Hence **pointers and numbers must live in separate words, and the
   lower bound for a GC-safe representation is two words (16B)**.
6. **A handle table would require our own GC.** A variant that stores an
   index into a per-runtime `[]any` is GC-safe, but knowing when an entry
   may be freed requires a custom tracing GC, which defeats the purpose.
7. **Portability.** The 48-bit virtual-address assumption breaks with x86-64
   5-level paging (57 bits) and some arm64 configurations. Go also leaves
   room to make the GC a moving one in the future (the existing
   `(*Object).hash` uses `uintptr(unsafe.Pointer(o))` and already assumes a
   non-moving GC; `value.go:810`).

Conclusion: pure NaN-boxing violates the constraint and is rejected. A
two-word layout that places "numbers in a number word and pointers in a
pointer-typed word" satisfies it.

## 3. Candidate comparison

The baseline is the current interface at 16B (type word + data word; the GC
sees both as pointers).

- **Option 1: pure NaN-boxing (8B)** — rejected (§2).
- **Option 2: tagged struct values visible to the GC** (layouts 2-A to 2-E)
  - 2-A: enumerate typed fields (104B). 6.5x the copy cost and memory of the
    current form; out of the question.
  - 2-B: tag + number + `any` (32B). No unsafe. The int/float/bool
    allocations disappear, but strings still hit `convTstring` /
    `convTslice` when stored in `ref`, so that boxing remains. Twice the
    size, so NSieve, Sorting, ArrayOps, and BinaryTrees are at high risk of
    regressing.
  - 2-C: sentinel `any` + number word (24B). No unsafe. For numeric kinds,
    `ref` holds a kind sentinel (a global of type `*kindMarker`; no
    allocation) and the payload is inline in `bits`. Heap kinds store
    `*Object` etc. directly. String boxing is the same as today (no
    regression). 1.5x the size.
  - 2-D: `unsafe.Pointer` + number word + tag (24B). Boxing disappears for
    every primitive, and kind checks are a single byte. 1.5x the size.
  - 2-E: `unsafe.Pointer` + number word (16B). **Recommended** (§4).
- **Option 3: keep the current interface and improve it partially**
  1. Extend the numeric slots of #21 (`let/const` slots, compound
     assignments such as `%=`, three-address forms)
  2. Element-kind-specific arrays (number-only arrays as `[]float64`).
     Stores no longer allocate, but each read needs a boxed `Value`, which
     allocates
  3. Slab allocation of boxes. Allocation count drops to 1/N, but one live
     value retains a whole chunk, and `==` becomes pointer comparison,
     breaking the semantics of e.g. `== _negativeZero`
  4. Reordering hot-path type switches. Does not reduce allocations

  Boxing of floats/ints/strings in arguments, return values, property
  stores, and the general stack cannot be removed structurally (same
  conclusion as `docs/speedup.md`). The effect is concentrated in a few
  benchmarks and the ceiling is low. It is not exclusive with Option 2, but
  most of items 1–3 become unnecessary once Option 2 is done.

### 3.1 Layout comparison

| Option | Size | unsafe | int/float allocation | String allocation | Kind check | Copy/memory (vs. current) |
|---|---:|---|---|---|---|---|
| Current interface | 16B | – | yes (outside the cache range) | yes (16B / 24B) | itab compare + data indirection | 1.0× |
| 2-A typed fields | 104B | no | no | no | tag | 6.5× |
| 2-B tag+bits+any | 32B | no | no | **yes** | tag | 2.0× |
| 2-C sentinel any+bits | 24B | no | no | yes (unchanged) | 2-word compare / type assertion for heap kinds | 1.5× |
| 2-D ptr+bits+tag | 24B | yes (localized) | no | no | tag | 1.5× |
| **2-E ptr+bits** | **16B** | yes (localized) | **no** | **no** | range compare + one byte | **1.0×** |

### 3.2 Effect, risk, and effort per option

| | Expected effect | Risk | Estimated effort |
|---|---|---|---|
| Option 1 NaN-boxing | Largest (8B) | Breaks memory safety (violates the constraint) | – |
| Option 2-B (32B) | Numeric allocations disappear | Twice the size; arrays and objects likely regress. String allocations remain | Large (same as 2-E) |
| Option 2-C (24B) | Numeric allocations disappear. No unsafe | 1.5x the size. String allocations remain | Large (same as 2-E) |
| **Option 2-E (16B)** | Numeric and string allocations disappear. Size unchanged. GC scanning and barriers halved | Needs a discipline to localize unsafe. Public API break | Large: 11–15 PRs (total of §5) |
| Option 3 | Only reduces the range covered by numeric slots | Low | Small to medium: 1–2 PRs per item |

- With 2-E, `convT64` (int/float), `convTstring`, and `convTslice` all
  disappear. Most of BinaryTrees' allocations are `*Object` bodies and do
  not change. Mandelbrot is already down to 2,634 allocs, so there is little
  room left. N-Body, SpectralNorm, PartialSums, StringConcat, StringOps,
  JSON, Sorting, and ArrayOps are expected to allocate less (numbers will be
  measured in stage 6).
- The 174 type switches and 309 concrete type assertions are replaced by an
  integer switch on `kind()` and inline accessors.

## 4. Recommended option: 2-E

A two-word, 16B layout of `unsafe.Pointer` + `uint64`.

```go
// value_repr.go (unsafe is confined to this file)
type Value struct {
    _    [0]func()      // zero size. Makes the struct incomparable so == is a compile error
    p    unsafe.Pointer // nil / address of a kind sentinel / a real Go pointer (the GC scans this word)
    bits uint64         // numeric payload, or (len<<8 | tag)
} // = 16B (same as the current interface)

var kindAnchor [8]byte // kind sentinels for numeric kinds. p = &kindAnchor[k]

const (
    kEmpty valueKind = iota // p=nil, bits=0. Corresponds to today's nil Value. The zero value
    kUndefined              // p=&kindAnchor[1]
    kNull                   // p=&kindAnchor[2]
    kBool                   // p=&kindAnchor[3], bits=0/1
    kInt                    // p=&kindAnchor[4], bits=uint64(int64)  … holds the full int64 range
    kFloat                  // p=&kindAnchor[5], bits=Float64bits(f) … preserves -0 and NaN bit-for-bit
    _; _
    kObject                 // p=*Object,         bits=kObject
    kSymbol                 // p=*Symbol,         bits=kSymbol
    kBigInt                 // p=*big.Int,        bits=kBigInt
    kASCII                  // p=StringData(s) (nil if len==0), bits=len<<8|kASCII
    kUnicode                // p=SliceData(u),    bits=len<<8|kUnicode (length including the BOM)
    kConcat                 // p=*concatString,   bits=kConcat
    kImported               // p=*importedString, bits=kImported
    kProperty               // p=*valueProperty,  bits=kProperty (internal only)
    kUnresolved             // p=*valueUnresolved, bits=kUnresolved (internal only; member variant distinguished by a flag)
)

func (v Value) kind() valueKind {
    // pointer→uintptr is legal because it is only used for comparison (never converted back)
    if d := uintptr(v.p) - uintptr(unsafe.Pointer(&kindAnchor)); d < uintptr(len(kindAnchor)) {
        return valueKind(d)
    }
    return valueKind(v.bits & 0xff) // p==nil && bits==0 → kEmpty
}

func (v Value) isFloat() bool { return v.p == unsafe.Pointer(&kindAnchor[kFloat]) } // a single compare
func (v Value) asFloat() float64 { return math.Float64frombits(v.bits) }
func (v Value) asASCII() asciiString { return asciiString(unsafe.String((*byte)(v.p), int(v.bits>>8))) }
func (v Value) asObject() *Object { return (*Object)(v.p) } // call only after checking the kind (within this file)
```

### 4.1 GC safety

Pointers always live in the `unsafe.Pointer`-typed word (scanned by the GC),
and numbers always live in the `uint64` word (ignored by the GC). The Go GC
finds an object's start and type bitmap from the metadata of the span being
pointed into, not from the pointer's static type. An `unsafe.Pointer` is
therefore marked correctly whether it points at an `*Object` or into the
middle of string data, and pointing at a global sentinel is also legal.
**None of the problems in §2 apply.**

### 4.2 Reasons for the recommendation

1. It satisfies the constraint: pointers are always in a word the GC scans,
   and numbers are in a scalar word (the same two-word structure as the
   lower bound shown in §2, item 5).
2. At 16B, the same as today, memory and copy volume of the stack, arrays,
   slots, and Map do not get worse. For the condition "no regression on all
   16 benchmarks", the options that grow the size (2-B/2-C/2-D) are
   themselves a risk.
3. It is the only option that removes the remaining main boxing (numbers and
   strings) together.
4. An interface has two pointer words, whereas 2-E has only one, which
   reduces the GC scan volume of `[]Value` and the cost of write barriers.

Why kind checks get faster:

- Today's `v.(valueFloat)` compares the itab pointer and then reads 8B from
  the heap box that the data word points to (one more dependent load). With
  2-E, comparing `p` with a constant is enough, and the payload `bits` is
  already in a register.
- A type switch that includes interface cases is resolved through
  `runtime.interfaceSwitch` and a per-call-site cache, which is heavier than
  concrete-type comparison. With 2-E it is one `kind()` call followed by an
  integer `switch` (which can become a jump table).
- Interface method calls go through the itab and cannot be inlined. With
  2-E, small methods become candidates for inlining.
- The boxing allocation (about 10–20ns per `mallocgc`, plus GC load)
  disappears. This is the largest effect.

### 4.3 Risks and mitigations

`unicodeString` is restored with `unsafe.Slice(p, len)`, dropping the cap.
Since cap == len, an `append` to the restored slice does not write into the
original array.

The biggest risk is **type confusion**. Reading or writing through
`(*Object)(v.p)` as a different type without checking the kind can write a
pointer that is invisible to the GC (e.g. writing a pointer into a word the
target's type bitmap marks as scalar). This is worse than a crash.
Mitigations:

1. Use `unsafe` only in the constructors and accessors of `value_repr.go`
   (about 20 of them). A checking test forbids `unsafe.Pointer` in other
   files
2. Never assign to `p` outside the constructors. Never do arithmetic on `p`.
   Never build a pointer from `bits`. Use `p=nil` when the length is 0
   (never create a past-the-end pointer)
3. Under the build tag `jswani_reprcheck`, accessors verify the kind and
   panic
4. The existing `go test -race` (including `tc39_race_test.go`) enables
   `-d=checkptr` automatically, so bounds violations in `unsafe.String` /
   `unsafe.Slice` are detected

### 4.4 Alternative: 2-C

If unsafe is not allowed, use 2-C (24B). Stages 1–5 of §5 do not depend on
the layout (they only rewrite call sites to go through an abstract API), so
the decision can also be made inside the stage-6 flip PR by swapping
`value_repr.go` and comparing 2-E and 2-C on the same benchmarks.

## 5. Stages

The approach is "abstract first, then swap". While the representation is
still an interface, every call site is rewritten to go through a small
abstract API (kind checks, constructors, accessors, identity checks). Each
PR is a behavior-preserving refactoring, so it can be merged on its own with
all tests and Test262 green. One final PR swaps the representation itself.

| Stage | Content | PRs |
|---|---|---|
| 0 | Safety net (tests and measurement). Add tests for -0 / NaN / integers around 2^53±1 and 2^63, `Object.is`, `===`, `SameValueZero`, the Go types returned by `Export()`, array holes vs. missing properties, unresolved references, string identity, a race test sharing a `Program`, and a baseline of allocs/op. Do a "shadow compile" on an unmerged branch: change to `type Value struct{...}`, build, and tabulate the compile errors by file, which becomes the work list for stages 2–4. No engine changes | 1 |
| 1 | Introduce the abstract API (new `jswani/value_kind.go`): `valueKind` and `kind()`, constructors (`valInt`, `valFloat`, `valBool`, `valStr`, `valObj`, `valSym`, `valProp`, ...), predicates (`isEmpty`, `isUndef`, `isNull`, `isNullish`, `isNegZero`), accessors (`asObject`, `asFloat`, `asInt`, `asString`, `asProp`, ...), and `identical(a, b Value) bool`. Mostly identity conversions while the representation is an interface, so the cost is the same as today. Additions only | 1 |
| 2 | Replace `==` and nil sentinels. Replace `v == nil`, `== _undefined`, `== _null`, `== _negativeZero`, `== valueTrue/False`, etc. in non-test code with predicates (about 150 sites plus nil comparisons). Add a ratchet test `repr_guard_test.go` that checks the count of forbidden patterns never increases. The predicates are implemented as today's `==`, so behavior is identical | 1–2 |
| 3 | Replace type switches and type assertions, layer by layer. 3a: `builtin_*.go` (24 files; may be split into 2 PRs), 3b: value handling in `object*.go`, `array*.go`, `proxy.go`, `func.go`, `map.go`, `typedarrays.go`, and non-`string*.go` files, 3c: `compiler*.go`, `destruct.go`, `modules*.go`, `runtime.go`, `date*.go`, `regexp.go`. `switch o := v.(type)` → `switch kindOf(v)` plus accessors; `v.(*Object)` → `asObject(v)`. The hot paths (`vm.go` / `vm_numeric.go`) are not touched here. Run the benchmarks on each PR and confirm they stay within noise | 3 |
| 4 | Make implicit conversions explicit, layer by layer. Replace implicit concrete-type → `Value` conversions with constructors, and `Value` → `String` conversions with `asString`. To prepare for removing the `Value` embedding from the `String` interface, change every place that uses a `String` as a `Value` to `valStr(s)`. Constructors are identity functions while the representation is an interface, so the generated code is nearly the same | 2–3 |
| 5 | VM hot paths. Rewrite the type switches in the numeric instructions of `vm.go`, `vm_numeric.go`, and `compiler_expr.go` into chains of `if asFloat / asInt`. Benchmarks are judged strictly from this stage on | 1 |
| 6 | Flip the representation. `value_repr.go` (new; 2-E and unsafe are localized here), `value.go` (demote the 13 types to per-`kind` payload types), `string*.go` (make `String` a struct with the same underlying type as `Value`), `value_kind.go` (swap the implementation), and the public API changes (§8). Delete `intCache`. `_ [0]func()` makes `Value` incomparable, so any `==` missed earlier is caught as a compile error. Call sites barely change. If (D2) is rejected, swap `value_repr.go` for the 2-C version | 1 |
| 7 | Cleanup. Measure and decide whether `fusedTmpVal{f, v, isFloat}` (32B) can be simplified to `Value` (16B) and whether to keep or shrink the numeric slots of #21. Revisit the role of `floatToValue` normalization and the shared sentinels (the normalization itself stays, to make `Export` types and `SameValue` fast to decide). Update `docs/value-representation*.md`, `docs/speedup*.md`, and `docs/benchmarks*.md`, and write a migration guide for asagao-browser | 1–2 |

Total: 11–15 PRs.

## 6. Verification

Common to all stages:

- `go test ./...`, Test262 (PASS 39,243 / FAIL 0), and the Test262 subset
  under `go test -race`

Additional per stage:

- Stage 2 onward: the `repr_guard_test.go` ratchet (the count of forbidden
  patterns only decreases)
- Stage 5 onward: compare ns/op, B/op, and allocs/op on the 16 `just bench`
  benchmarks. **allocs/op is the primary metric** (it is deterministic;
  timing on a shared VM is noisy, so judge from multiple runs)
- Stage 6: the full test suite with `-tags jswani_reprcheck`, and checkptr
  (`-race`)

## 7. Semantic pitfalls

1. **Preserving -0**: with 2-E, `kFloat` keeps the bits as they are, so -0
   is preserved. The current logic in `floatToValue` that excludes -0 from
   integer conversion is kept. `hash` treats ±0 as the same value
   (`value.go:699`). In stage 2, audit that `== _negativeZero` is today an
   IEEE comparison that is also true for an unnormalized `valueFloat(+0.0)`,
   and before making `isNegZero` a bit comparison, confirm with the stage-0
   tests that no path lets an unnormalized +0.0 flow in.
2. **Preserving NaN**: NaN can be preserved bit-for-bit, but the behavior of
   `floatToValue` normalizing to `_NaN` stays (Map/Set keys and hashes rely
   on it). A bit comparison in `identical(a, b)` makes two NaNs equal,
   whereas today's `==` makes them unequal. The stage-2 audit must confirm
   that nothing depends on `==` being false for NaN.
3. **Integers beyond 2^53**: `kInt` holds the full int64 range. Direct
   construction of `valueInt` is also representable as is. The int64/float64
   boundary of `Export()` is determined by the kind alone, so it is the same
   as today.
4. **String identity**: with 2-E a string is (pointer, length), so **`==`
   does not compare content**. `_ [0]func()` makes `Value` incomparable to
   prohibit `==`, and comparisons must go through `StrictEquals` /
   `SameAs` / `identical`. For strings, `identical` is true if pointer and
   length match, and otherwise falls back to a content comparison.
5. **Distinguishing nil from typed nil**: today's "nil Value" maps to
   `kEmpty` (the zero value). **A typed-nil `*Object` is represented as
   `kObject` with `p=nil` and is distinguished from `kEmpty`** (preserving
   today's "non-nil interface holding a nil pointer"; `ToValue` converts a
   nil `*Object` to `_null`, `runtime.go:1923`). Array holes and missing
   properties are represented by `kEmpty`.
6. **`valueProperty`**: an internal-only value stored in slots or array
   elements as `kProperty`. `StrictEquals` etc. returning false, and
   `SameAs` being pointer identity, are kept as is (`value.go:545`). It must
   not leak into the public API.
7. **`valueUnresolved` and `memberUnresolved`**: change from a 32B value
   type to the pointer kind `*valueUnresolved`. They are on cold paths, so
   the allocation count is the same as today. `memberUnresolved` is
   distinguished by a flag inside the struct.
8. **`Export()` and Go interop**: the return type per kind stays the same
   (int64 / float64 / string / bool / nil / Object-dependent). The
   replacement rules when converting `unicodeString` to UTF-8 do not change.
   `ToValue(Value)` (the `case Value:` at `runtime.go:1933`) can still be
   handled by a type switch even though `Value` becomes a struct. Putting it
   into an `any` allocates 16B, which is acceptable since it happens at the
   boundary.
9. **Safety of sharing a `Program` (within the existing contract)**:
   constants (`loadVal.v`) are created at compile time and read-only, and
   with 2-E they are copied by value. The `p` of a string constant points to
   immutable Go string data, so it is safe. `*Symbol` can be shared across
   runtimes (existing contract). `concatString` flattening is protected by
   `mu`, and with 2-E no internal state of `concatString` is cached on the
   `Value` side. `importedString.scan()` already lazily initializes without
   synchronization today (an existing issue, out of scope; this change does
   not make it worse). Reading and writing a two-word value without
   synchronization can tear, as with an interface, so no new hazard is
   introduced.
10. **Hashing**: `(*Object).hash` uses the address and assumes a non-moving
    GC (same as today). The hash of a 2-E string is computed from its
    content and does not use `p`.
11. **unsafe discipline**: `p` holds only nil, a sentinel, or a real Go
    pointer. Never put a number in `p`. Never build a pointer from `bits`.
    Never convert a pointer to a type before checking the kind.

## 8. Public API impact (stage 6)

Changing `Value` from an interface to a struct is an **incompatible change
to the public API**.

| Current form | After migration |
|---|---|
| `v == nil` (e.g. the return value of `Object.Get`) | `v.IsZero()` (the zero value `Value{}` means "does not exist") |
| `v.(*jswani.Object)` | `v.AsObject() (*Object, bool)` |
| Returning or passing a `*Object` directly as a `Value` | `obj.Val()` (provisional name) |
| `v.(jswani.String)` | `v.AsString()` |
| `jswani.String` (interface) | struct (constructors such as `StringFromUTF16` stay) |
| `FunctionCall.Arguments []Value` | same type name (the contents become a struct) |
| `IsUndefined / IsNull / IsNaN / Undefined() / Null()` | kept (only the implementation changes) |

The usage in `cmd/jswani/main.go` (`[]jswani.Value`, `jswani.Undefined()`)
is expected to work unchanged.

## 9. Open items and decisions needed

Decisions needed from the maintainers (both taken on 2026-12-12):

- **(D1)** Whether to accept the public API incompatibility (§8).
  asagao-browser will need to follow. **Decided: accept.**
- **(D2)** Whether `unsafe` may be used, localized to `value_repr.go`. If
  not, use 2-C (24B). **Decided: 2-E, `unsafe` localized.**

Stages 1–5 do not depend on the layout (they only rewrite call sites to go
through an abstract API).

Unmeasured or undecided at design time (all resolved since):

- The number of implicit conversions (fixed by the stage-0 shadow
  compile: 1,427 in the final audit definition)
- How much each benchmark's allocations will drop (measured in stage 6:
  total allocations -73.2%)
- Names of the new public API methods (fixed as `IsZero`, `AsObject`,
  `AsString`, `Val`)
- Whether to simplify `fusedTmpVal` in stage 7 (done: §11)

## 10. Stage 6 result: the flip (implemented)

Implemented in one atomic PR, as recorded on issue #37: the flip
cannot be split into independently green steps, because every
intermediate state would need both representations at once. Stages
0–5 had already moved all call sites behind the abstract API, so
the flip itself is the swap of the definitions behind that API
plus the mechanical translation of the sites that still mentioned
the old interface directly (tests included).

What changed:

- `Value` is now the 2-E struct of §3: `{unsafe.Pointer, uint64}`
  (16 bytes, incomparable). `value_repr.go` holds the struct, the
  kind encoding of §3 (scalar kinds point into `kindAnchor`;
  strings pack `len<<8 | kind`; the mapped/member variants are
  flag bits above the kind byte) and is the only file that uses
  `unsafe` for the representation. The `jswani_reprcheck` build
  tag and checkptr (via `-race`) both pass.
- `String` is a struct embedding `Value`; the string payloads are
  reached through the dispatch layer (`value_dispatch.go`,
  `string_dispatch.go`), which switches on `kind()`.
- Public API per §8: `Value.IsZero()`, `Value.AsObject()`,
  `Value.AsString()` and `(*Object).Val()` were added. Decisions
  D1 (accept the incompatibility) and D2 (2-E) were taken by the
  maintainer on 2026-12-12.
- Compatibility shims where the old interface behaviour was
  observable from Go: `Runtime.ToValue` maps a zero `Value` to
  `null` (the old nil-interface behaviour) and accepts `String`
  and `*Symbol` directly (both used to satisfy the `Value`
  interface); a `Value`/`String` stored inside a Go container is
  returned as-is by the reflect export path instead of being
  wrapped as a Go object, and a typed-nil `*Object` inside one
  becomes `null`; `Value.String()` of the zero value returns
  `"<nil>"`, matching the old `fmt` output of a nil interface;
  `exceptionFromValue` again takes the captured stack from an
  error object carried by a `Value` (module evaluation rebuilds
  exceptions from promise results on an idle vm), and accepts a
  thrown `*Symbol` (the tc39 harness marker).

Results (details in docs/benchmarks.md): total wall time
2761.35 -> 2374.33 ms/op (-14.0%), total allocations
14,360,601 -> 3,844,207 ops (-73.2%); no benchmark regressed.
Test262 stays at PASS 39,243 / FAIL 0; the full test suite,
`-race` (checkptr) and `-tags jswani_reprcheck` runs pass.
Mutation testing: 8 mutants in the representation layer
(string length packing, identical(), the undefined anchor,
int payload, kind() anchor decoding, zero-value String(),
the mapped-property flag, the yield-marker anchor exclusion)
were all killed by the existing tests.

Remaining at the time: stage 7 (cleanups, e.g. `fusedTmpVal` simplification
and this document's migration notes) and the asagao-browser
follow-up to the D1 API changes (measured at 62 files and
several hundred call sites). Stage 7 is recorded in §11; the
asagao-browser follow-up remains, outside this issue's engine work.

## 11. Stage 7 result: cleanup (implemented)

- **`fusedTmpVal` simplification: done.** The 32-byte
  `{float64, Value, bool}` tag that the numeric fused instructions
  (issues #21/#52) kept in `vm.fusedTmp` duplicated what the 2-E
  `Value` already expresses: an unboxed float is a float-kind
  `Value`. The slots (and the numeric local slots that share the
  array) now hold plain `Value`s; numeric values stay in raw float
  form via `valFloatRaw` / `numericTmp`, and `tmpValue` normalizes
  exactly where the old `fusedTmpVal.value()` was applied. Slot
  size halves (32 -> 16 bytes). Measured effect (details in
  docs/benchmarks.md): total allocations unchanged
  (3,844,207 -> 3,844,215), total time within shared-VM noise
  (goja ratio x1.42 -> x1.49 in the same pair of runs), and the
  numeric benchmarks flat to better in a targeted back-to-back
  run. One subtlety, verified against the code and in review:
  a float-kind result stored by the generic `_mulToTmp` path can
  now take the `tmpAddSub` float fast path, where the old tag
  forced the generic path. `numericFloat` is a pure kind check
  (no coercion, no side effects) and the generic operators agree
  on every operand class, including the BigInt-mix panic, so the
  behaviour is unchanged.
- **Migration guide**: docs/value-migration.md (and the Japanese
  counterpart) collects the consumer-facing conversions
  (`IsZero`, `AsObject`, `AsString`, `Val`, zero-value semantics,
  the `ToValue` specifics of §10).
- **Residual inventory** (items recorded as "re-examine later"
  during stages 2-6):
  - Resolved at stage 6: the builtin_json stringify final switch
    (now a kind switch; the stage-3 allocs regression came from
    returning a `String` interface across a function boundary and
    no longer applies), the `asString` sites in `addValues` /
    `cmp` (stage 5a had rolled them back because the old
    `asString` flattened concat strings; the stage-6 one does
    not), the `toCallee` unresolved distinction (kind +
    `isMemberUnresolved`), the stage-5b "no constructor" items
    (now the explicit raw constructors `valIntRaw` /
    `valFloatRaw`), and the `intCache` (deleted).
  - Kept, reasons re-confirmed: the `object_gomap_reflect.go`
    pass-through now spells `valIntRaw` explicitly — normalizing
    constructors would still round Go map keys above 2^53 and
    change which entry is hit (pinned by
    `TestStage4GoMapReflectHugeValueIntKey`); the two
    `yieldEmpty` pointer comparisons pinned in the guard — a
    yieldMarker is a null-kind `Value` carrying a pointer, so
    kind-based `identical()` would equate every null with it;
    the `valueFloat.SameAs` sign check that stage-0 mutation
    testing found unreachable (+0 is normalized to int-kind
    before `SameAs` can see a float/float pair) stays as a
    defensive leaf implementation behind the dispatch layer.
- **Guard final form** (`jswani/repr_guard_test.go`): the
  sentinel- and marker-comparison pins stay as permanent guards.
  `maxValueAssertions` was tightened from 144 to the actual
  count, 79 (most remaining spellings are compiler type switches
  over AST / instruction types that never operated on `Value`).
  The stage-2 nil-comparison cap was removed: since the flip,
  `Value` is an incomparable struct, so a `value == nil`
  comparison is a compile error — strictly stronger than the
  cap — and the cap was counting 1,334 ordinary Go nil checks
  unrelated to `Value`.
- Verification: full suite passes, Test262 PASS 39,243 /
  FAIL 0 (counted), `-race` (checkptr) and
  `-tags jswani_reprcheck` pass. Mutation testing: 5 mutants,
  all killed; one survivor (the `_mulToTmp` float product) led
  to a new safety-net test (`jswani/tests/stage7_safety_test.go`)
  that now kills it. Codex Sol review: no correctness issues.
