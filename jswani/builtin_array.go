package jswani

import (
	"math"
	"slices"
	"sort"
	"sync"
)

// plainArray is allocated by Runtime.newArray so that the Object and its
// arrayObject share one allocation (mirroring plainObject for base objects).
type plainArray struct {
	obj Object
	arr arrayObject
}

func (r *Runtime) newArray(prototype *Object) (a *arrayObject) {
	p := new(plainArray)
	v := &p.obj
	v.runtime = r

	a = &p.arr
	a.class = classArray
	a.val = v
	a.extensible = true
	v.self = a
	a.prototype = prototype
	a.init()
	return
}

func (r *Runtime) newArrayObject() *arrayObject {
	return r.newArray(r.getArrayPrototype())
}

func setArrayValues(a *arrayObject, values []Value) *arrayObject {
	a.values = values
	a.length = uint32(len(values))
	a.objCount = len(values)
	return a
}

func setArrayLength(a *arrayObject, l int64) *arrayObject {
	a.setOwnStr("length", intToValue(l), true)
	return a
}

// enableArrayPrealloc and arrayPreallocMax: `new Array(n)` for a moderate
// n reserves backing capacity, so filling it does not grow the slice
// by repeated doubling and copying (Issue #90 round 25). Keep the slice
// length zero: enumerating keys must not scan unwritten holes, and the
// regular growth path must still be able to migrate sparse writes.
// The limit is V8's kInitialMaxFastElementArray.
var enableArrayPrealloc = true

const arrayPreallocMax = 100000

// newArrayOfLength is setArrayLength for a fresh, empty array.
func newArrayOfLength(a *arrayObject, l int64) *arrayObject {
	if enableArrayPrealloc && l > 0 && l <= arrayPreallocMax && len(a.values) == 0 {
		a.values = make([]Value, 0, l)
	}
	return setArrayLength(a, l)
}

func arraySpeciesCreate(obj *Object, size int64) *Object {
	if isArray(obj) {
		v := obj.self.getStr("constructor", Value{})
		if constructObj, ok := asObject(v); ok {
			v = constructObj.self.getSym(SymSpecies, Value{})
			if isNullValue(v) {
				v = Value{}
			}
		}

		if !isEmptyValue(v) && !isUndefinedValue(v) {
			constructObj, _ := asObject(v)
			if constructObj != nil {
				if constructor := constructObj.self.assertConstructor(); constructor != nil {
					return constructor([]Value{intToValue(size)}, constructObj)
				}
			}
			panic(obj.runtime.NewTypeError("Species is not a constructor"))
		}
	}
	return obj.runtime.newArrayLength(size)
}

func relToIdx(rel, l int64) int64 {
	if rel >= 0 {
		return min(rel, l)
	}
	return max(l+rel, 0)
}

func (r *Runtime) newArrayValues(values []Value) *Object {
	return setArrayValues(r.newArrayObject(), values).val
}

// newEntryPairArrays builds the [key, value] pair arrays of
// Object.entries in bulk from a flat [name, value, name, value, ...]
// slice: the pair objects share one []plainArray chunk and their
// element storage is the flat slice itself, instead of two allocations
// per pair. Each pair's storage is a full slice expression
// (cap == len == 2 into the flat backing), so appending to a pair
// reallocates exactly as with an individually built array, and no pair
// can observe another pair's elements. The pairs are fully constructed
// only after every name and value has been collected; they are not
// reachable from JS while the caller's getters run, so this is
// indistinguishable from building each pair during the enumeration.
// The array prototype cannot change during the call (getArrayPrototype
// returns a Runtime-internal object), so resolving it once is
// equivalent to resolving it per pair.
func (r *Runtime) newEntryPairArrays(flat []Value) []Value {
	n := len(flat) / 2
	pairs := make([]Value, n)
	if n == 0 {
		return pairs
	}
	chunk := make([]plainArray, n)
	proto := r.getArrayPrototype()
	for i := 0; i < n; i++ {
		p := &chunk[i]
		v := &p.obj
		v.runtime = r
		a := &p.arr
		a.class = classArray
		a.val = v
		a.extensible = true
		v.self = a
		a.prototype = proto
		a.init()
		setArrayValues(a, flat[2*i:2*i+2:2*i+2])
		pairs[i] = valObj(v)
	}
	return pairs
}

func (r *Runtime) newArrayLength(l int64) *Object {
	return setArrayLength(r.newArrayObject(), l).val
}

func (r *Runtime) builtin_newArray(args []Value, proto *Object) *Object {
	l := len(args)
	if l == 1 {
		if al, ok := asInt(args[0]); ok {
			return newArrayOfLength(r.newArray(proto), al).val
		} else if f, ok := asFloat(args[0]); ok {
			al := int64(f)
			if float64(al) == f {
				return r.newArrayLength(al)
			} else {
				panic(r.newError(r.getRangeError(), "Invalid array length"))
			}
		}
		return setArrayValues(r.newArray(proto), []Value{args[0]}).val
	} else {
		argsCopy := make([]Value, l)
		copy(argsCopy, args)
		return setArrayValues(r.newArray(proto), argsCopy).val
	}
}

func (r *Runtime) generic_push(obj *Object, call FunctionCall) Value {
	l := toLength(obj.self.getStr("length", Value{}))
	nl := l + int64(len(call.Arguments))
	if nl >= maxInt {
		r.typeErrorResult(true, "Invalid array length")
		panic("unreachable")
	}
	for i, arg := range call.Arguments {
		obj.self.setOwnIdx(valueInt(l+int64(i)), arg, true)
	}
	n := valueInt(nl)
	obj.self.setOwnStr("length", valInt(int64(n)), true)
	return valInt(int64(n))
}

func (r *Runtime) arrayproto_push(call FunctionCall) Value {
	obj := call.This.ToObject(r)
	// Fast path for real arrays: avoids the string-keyed "length" get/set round-trip
	// (and the boxing it does). Element writes still go through obj.self.setOwnIdx, so
	// prototype setters, frozen/non-extensible checks and sparse conversion behave as in
	// generic_push.
	if a, ok := obj.self.(*arrayObject); ok && a.lengthProp.writable {
		l := int64(a.length)
		nl := l + int64(len(call.Arguments))
		if nl >= maxInt {
			r.typeErrorResult(true, "Invalid array length")
			panic("unreachable")
		}
		if nl < math.MaxUint32 {
			// Direct-append fast path: when the prototype chain carries
			// no indexed properties, an append at idx == length can
			// never be intercepted by a prototype setter, so the slots
			// can be written directly. The loop bails back to setOwnIdx
			// for any index whose slot is occupied or whose write would
			// make the array sparse (expand's density rule), preserving
			// the generic semantics for the remaining arguments. No user
			// code runs while appending plain values, so the guard
			// cannot go stale mid-loop.
			appended := 0
			if a.extensible && r.protoChainNoIdxProps(a) {
				for ; appended < len(call.Arguments); appended++ {
					idx := uint32(l) + uint32(appended)
					if idx < uint32(len(a.values)) {
						if !isEmptyValue(a.values[idx]) {
							break
						}
						a.values[idx] = call.Arguments[appended]
					} else {
						if idx > 4096 && (a.objCount == 0 || idx/uint32(a.objCount) > 10) {
							break
						}
						if uint32(cap(a.values)) <= idx {
							// Grow with the array's own policy (expand
							// amortises better than append's growslice
							// for large dense arrays); it cannot convert
							// to sparse storage here because the density
							// check above is expand's own rule.
							if !a.expand(idx) {
								break
							}
						} else {
							a.values = a.values[:idx+1]
						}
						a.values[idx] = call.Arguments[appended]
					}
					a.length++
					a.objCount++
				}
			}
			for i := appended; i < len(call.Arguments); i++ {
				// obj.self may change (array -> sparse array) during the loop.
				obj.self.setOwnIdx(valueInt(l+int64(i)), call.Arguments[i], true)
			}
			if cur, ok := obj.self.(*arrayObject); ok && cur == a {
				a.setLengthInt(uint32(nl), true)
			} else {
				obj.self.setOwnStr("length", valInt(int64(valueInt(nl))), true)
			}
			return valInt(int64(valueInt(nl)))
		}
	}
	return r.generic_push(obj, call)
}

func (r *Runtime) arrayproto_pop_generic(obj *Object) Value {
	l := toLength(obj.self.getStr("length", Value{}))
	if l == 0 {
		obj.self.setOwnStr("length", intToValue(0), true)
		return _undefined
	}
	idx := valueInt(l - 1)
	val := obj.self.getIdx(idx, Value{})
	obj.self.deleteIdx(idx, true)
	obj.self.setOwnStr("length", valInt(int64(idx)), true)
	return val
}

func (r *Runtime) arrayproto_pop(call FunctionCall) Value {
	obj := call.This.ToObject(r)
	if a, ok := obj.self.(*arrayObject); ok {
		l := a.length
		var val Value
		if l > 0 {
			l--
			if l < uint32(len(a.values)) {
				val = a.values[l]
			}
			if isEmptyValue(val) {
				// optimisation bail-out
				return r.arrayproto_pop_generic(obj)
			}
			if _, ok := asProp(val); ok {
				// optimisation bail-out
				return r.arrayproto_pop_generic(obj)
			}
			//a._setLengthInt(l, false)
			a.values[l] = Value{}
			a.values = a.values[:l]
		} else {
			val = _undefined
		}
		if a.lengthProp.writable {
			a.length = l
		} else {
			a.setLength(0, true) // will throw
		}
		return val
	} else {
		return r.arrayproto_pop_generic(obj)
	}
}

// pushToStringStack checks for circular references and pushes an object onto the toString stack.
// Returns true if the object is already in the stack (circular reference detected), false otherwise.
// If false is returned, the caller must ensure the object is popped from the stack when done.
func (r *Runtime) pushToStringStack(o *Object) bool {
	// Check for circular reference in the toString stack
	for _, obj := range r.toStringStack {
		if o == obj {
			// Circular reference detected
			return true
		}
	}

	// Push this object onto the stack
	r.toStringStack = append(r.toStringStack, o)
	return false
}

// popFromStringStack removes an object from the toString stack.
func (r *Runtime) popFromStringStack() {
	// Set the last element to nil to allow GC to collect it
	r.toStringStack[len(r.toStringStack)-1] = nil
	r.toStringStack = r.toStringStack[:len(r.toStringStack)-1]
}

// maxJoinPreallocLen caps the exact-size grow of the join
// preallocation pass (Issue #173). The cap fits in an int on both
// 32-bit and 64-bit platforms, and the pass accumulates towards it
// with per-step checks, so the total it hands to the builder can
// never overflow or wrap.
const maxJoinPreallocLen = 1 << 30

func (r *Runtime) arrayproto_join(call FunctionCall) Value {
	o := call.This.ToObject(r)

	if r.pushToStringStack(o) {
		// Circular reference detected, return empty string to avoid infinite recursion
		// This matches the behavior of mainstream JavaScript engines (V8, SpiderMonkey)
		return valStr(stringEmpty)
	}
	defer r.popFromStringStack()

	l := int(toLength(o.self.getStr("length", Value{})))
	var sep String
	if s := call.Argument(0); !isUndefinedValue(s) {
		sep = s.toString()
	} else {
		sep = strASCII(asciiString(","))
	}
	if l == 0 {
		return valStr(stringEmpty)
	}

	var buf StringBuilder

	// Fast path: a dense standard array whose prototype chain has no
	// indexed properties. Its slots are exactly what [[Get]] would
	// return (dense means no holes; no wrappers means no getters), so
	// they can be read directly. An element's toString can run user
	// code and mutate the array, so every iteration re-validates that
	// the receiver is still the same dense array and the slot is still
	// a plain, present value, and falls back to [[Get]] otherwise.
	if arr := r.checkStdArrayObj(o); arr != nil && r.protoChainNoIdxProps(arr) {
		// Preallocation pass: when every slot the write loop below will
		// read directly is a plain string (or null/undefined/empty, which
		// contribute nothing), the exact result length is known up front,
		// so the builder can be grown once instead of doubling through
		// the writes. The pass runs no user code and only sizes the
		// builder: the write loop still revalidates every slot, and any
		// slot that does not qualify (a property wrapper, a non-string,
		// or an index past the stored values) skips preallocation.
		//
		// The accumulation is overflow-safe. A rope's recorded length is
		// not trustworthy: repeated doubling wraps it (it can even go
		// negative) without allocating the bytes, so an element or
		// separator length that is negative, or that would push the
		// total past maxJoinPreallocLen, skips preallocation instead of
		// letting the sum wrap into the accepted range and growing the
		// builder by gigabytes for a join that is about to fail.
		preallocLen := 0
		canPrealloc := true
		unicodeHint := false
		for i := 0; i < l; i++ {
			if i >= len(arr.values) {
				canPrealloc = false
				break
			}
			element := arr.values[i]
			if _, isProp := asProp(element); isProp {
				canPrealloc = false
				break
			}
			if isEmptyValue(element) || isUndefinedValue(element) || isNullValue(element) {
				continue
			}
			s, ok := asString(element)
			if !ok {
				canPrealloc = false
				break
			}
			n := s.Length()
			if n < 0 || n > maxJoinPreallocLen-preallocLen {
				canPrealloc = false
				break
			}
			preallocLen += n
			if element.kind() == kindUnicode {
				unicodeHint = true
			}
		}
		if canPrealloc {
			total := preallocLen
			if l > 1 {
				sepLen := sep.Length()
				if sepLen < 0 || sepLen > (maxJoinPreallocLen-preallocLen)/(l-1) {
					canPrealloc = false
				} else {
					total += sepLen * (l - 1)
					if sep.kind() == kindUnicode {
						unicodeHint = true
					}
				}
			}
			if canPrealloc {
				// A unicode element or separator switches the builder
				// to its unicode side on the first write, discarding
				// anything grown on the ASCII side, so grow the side
				// the writes will actually use.
				if unicodeHint {
					buf.LikelyUnicode(total)
				} else {
					buf.Grow(total)
				}
				countJoinPrealloc()
			}
		}
		for i := 0; i < l; i++ {
			if i > 0 {
				buf.WriteString(sep)
			}
			var element Value
			if cur, ok := o.self.(*arrayObject); ok && cur == arr && i < len(arr.values) {
				element = arr.values[i]
				if isEmptyValue(element) {
					// A hole can appear mid-join when an earlier
					// element's toString deletes a later slot;
					// [[Get]] would consult the prototype chain
					// for it, so re-read through the generic path.
					element = o.self.getIdx(valueInt(int64(i)), Value{})
				} else if _, isProp := asProp(element); isProp {
					element = o.self.getIdx(valueInt(int64(i)), Value{})
				}
			} else {
				element = o.self.getIdx(valueInt(int64(i)), Value{})
			}
			if !isEmptyValue(element) && !isUndefinedValue(element) && !isNullValue(element) {
				buf.WriteString(element.toString())
			}
		}
		return valStr(buf.String())
	}

	element0 := o.self.getIdx(valueInt(0), Value{})
	if !isEmptyValue(element0) && !isUndefinedValue(element0) && !isNullValue(element0) {
		buf.WriteString(element0.toString())
	}

	for i := 1; i < l; i++ {
		buf.WriteString(sep)
		element := o.self.getIdx(valueInt(int64(i)), Value{})
		if !isEmptyValue(element) && !isUndefinedValue(element) && !isNullValue(element) {
			buf.WriteString(element.toString())
		}
	}

	return valStr(buf.String())
}

func (r *Runtime) arrayproto_toString(call FunctionCall) Value {
	array := call.This.ToObject(r)
	var toString func() Value
	switch a := array.self.(type) {
	case *objectGoSliceReflect:
		toString = a.toString
	case *objectGoArrayReflect:
		toString = a.toString
	}
	if toString != nil {
		return toString()
	}
	f := array.self.getStr("join", Value{})
	if fObj, ok := asObject(f); ok {
		if fcall, ok := fObj.self.assertCallable(); ok {
			return fcall(FunctionCall{
				This: valObj(array),
			})
		}
	}
	return r.objectproto_toString(FunctionCall{
		This: valObj(array),
	})
}

func (r *Runtime) writeItemLocaleString(item Value, buf *StringBuilder) {
	if !isEmptyValue(item) && !isUndefinedValue(item) && !isNullValue(item) {
		if f, ok := asObject(r.getVStr(item, "toLocaleString")); ok {
			if c, ok := f.self.assertCallable(); ok {
				strVal := c(FunctionCall{
					This: item,
				})
				buf.WriteString(strVal.toString())
				return
			}
		}
		r.typeErrorResult(true, "Property 'toLocaleString' of object %s is not a function", item)
	}
}

func (r *Runtime) arrayproto_toLocaleString(call FunctionCall) Value {
	array := call.This.ToObject(r)

	if r.pushToStringStack(array) {
		// Circular reference detected, return empty string to avoid infinite recursion
		return valStr(stringEmpty)
	}
	defer r.popFromStringStack()

	var buf StringBuilder
	if a := r.checkStdArrayObj(array); a != nil {
		for i, item := range a.values {
			if i > 0 {
				buf.WriteRune(',')
			}
			r.writeItemLocaleString(item, &buf)
		}
	} else {
		length := toLength(array.self.getStr("length", Value{}))
		for i := int64(0); i < length; i++ {
			if i > 0 {
				buf.WriteRune(',')
			}
			item := array.self.getIdx(valueInt(i), Value{})
			r.writeItemLocaleString(item, &buf)
		}
	}

	return valStr(buf.String())
}

func isConcatSpreadable(obj *Object) bool {
	spreadable := obj.self.getSym(SymIsConcatSpreadable, Value{})
	if !isEmptyValue(spreadable) && !isUndefinedValue(spreadable) {
		return spreadable.ToBoolean()
	}
	return isArray(obj)
}

func (r *Runtime) arrayproto_concat_append(a *Object, item Value) {
	aLength := toLength(a.self.getStr("length", Value{}))
	var itemObj *Object
	spreadable := false
	if obj, ok := asObject(item); ok {
		itemObj = obj
		// Note: this lookup may run user code (a @@isConcatSpreadable
		// getter) that mutates a or item, so the fast-path checks below
		// run after it and verify nothing about a changed.
		spreadable = isConcatSpreadable(obj)
	}
	// Fast path: a dense standard destination array whose length is
	// unchanged since entry. Appending slots directly is equivalent to
	// the CreateDataProperty calls below: the destination has no
	// property wrappers, is extensible, its length is writable, and a
	// dense source's slots are exactly what [[Get]] would return (no
	// holes, no accessors, and define semantics never consult the
	// destination's prototype).
	if dst := r.checkStdArrayObj(a); dst != nil && dst.extensible && dst.lengthProp.writable && int64(dst.length) == aLength {
		if spreadable {
			if src := r.checkStdArrayObj(itemObj); src != nil && aLength+int64(len(src.values)) < maxInt {
				dst.values = append(dst.values, src.values...)
				dst.length += uint32(len(src.values))
				dst.objCount += len(src.values)
				return
			}
		} else {
			dst.values = append(dst.values, item)
			dst.length++
			dst.objCount++
			return
		}
	}
	if spreadable {
		length := toLength(itemObj.self.getStr("length", Value{}))
		if aLength+length >= maxInt {
			panic(r.NewTypeError("Invalid array length"))
		}
		for i := int64(0); i < length; i++ {
			v := itemObj.self.getIdx(valueInt(i), Value{})
			if !isEmptyValue(v) {
				createDataPropertyOrThrow(a, intToValue(aLength), v)
			}
			aLength++
		}
	} else {
		createDataPropertyOrThrow(a, intToValue(aLength), item)
		aLength++
	}
	a.self.setOwnStr("length", intToValue(aLength), true)
}

func (r *Runtime) arrayproto_concat(call FunctionCall) Value {
	obj := call.This.ToObject(r)
	a := arraySpeciesCreate(obj, 0)
	r.arrayproto_concat_append(a, valObj(call.This.ToObject(r)))
	for _, item := range call.Arguments {
		r.arrayproto_concat_append(a, nilSafe(item))
	}
	return valObj(a)
}

func (r *Runtime) arrayproto_slice(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	start := relToIdx(call.Argument(0).ToInteger(), length)
	var end int64
	if endArg := call.Argument(1); !isUndefinedValue(endArg) {
		end = endArg.ToInteger()
	} else {
		end = length
	}
	end = relToIdx(end, length)

	count := end - start
	if count < 0 {
		count = 0
	}

	a := arraySpeciesCreate(o, count)
	// The species constructor may have shrunk the source (start/count
	// were computed before it ran), so the direct copy is only valid
	// when the source storage still covers [start, start+count).
	if src := r.checkStdArrayObj(o); src != nil && start+count <= int64(len(src.values)) {
		if dst := r.checkArrayDstObj(a, count); dst != nil {
			values := dstValues(dst, count)
			copy(values, src.values[start:start+count])
			setArrayValues(dst, values)
			return valObj(a)
		}
	}

	n := int64(0)
	for start < end {
		p := o.self.getIdx(valueInt(start), Value{})
		if !isEmptyValue(p) {
			createDataPropertyOrThrow(a, valInt(int64(valueInt(n))), p)
		}
		start++
		n++
	}
	return valObj(a)
}

func (r *Runtime) arrayproto_sort(call FunctionCall) Value {
	o := call.This.ToObject(r)

	var compareFn func(FunctionCall) Value
	arg := call.Argument(0)
	if !isUndefinedValue(arg) {
		if arg, ok := asObject(call.Argument(0)); ok {
			compareFn, _ = arg.self.assertCallable()
		}
		if compareFn == nil {
			panic(r.NewTypeError("The comparison function must be either a function or undefined"))
		}
	}

	if arr := r.checkStdArrayObj(o); arr != nil {
		// Snapshot fast path (Issue #171): a standard array is fully
		// dense, so its elements can be copied to a snapshot, sorted
		// there and written back. This follows the spec's
		// SortIndexedProperties semantics: the comparator works on the
		// snapshot values only, so mutations it makes to the array do
		// not affect the sort, and if it throws, the array is left
		// completely unmodified. (The previous in-place sort.Stable
		// path could also crash the process when the comparator shrank
		// the array.) Sorting the snapshot with slices.SortStableFunc
		// avoids the interface dispatch and per-element sortGet/swap
		// calls of sort.Stable.
		items, pooled := r.takeSortSnapshotBuf(len(arr.values))
		r.sortSnapshotDepth++
		defer func() { r.sortSnapshotDepth-- }()
		defer r.putSortSnapshotBuf(items, pooled)
		copy(items, arr.values)
		countSortSnapshot()

		ctx := arraySortCtx{
			compare: compareFn,
		}
		r.sortValuesStable(items, &ctx)

		if r.checkStdArrayObj(o) == arr && len(arr.values) == len(items) {
			// The array was not structurally modified during the
			// sort: write the result straight back.
			copy(arr.values, items)
		} else {
			// The comparator changed the array (or its shape): write
			// back through the generic path. The item count equals
			// the original length, so no deletions are needed.
			for i, item := range items {
				o.self.setOwnIdx(valueInt(i), item, true)
			}
		}
	} else if _, ok := o.self.(reflectValueWrapper); ok {
		ctx := arraySortCtx{
			obj:     o.self,
			compare: compareFn,
		}

		sort.Stable(&ctx)
	} else {
		length := toLength(o.self.getStr("length", Value{}))
		a := make([]Value, 0, length)
		for i := int64(0); i < length; i++ {
			idx := valueInt(i)
			if o.self.hasPropertyIdx(idx) {
				a = append(a, nilSafe(o.self.getIdx(idx, Value{})))
			}
		}
		ar := r.newArrayValues(a)
		ctx := arraySortCtx{
			obj:     ar.self,
			compare: compareFn,
		}

		sort.Stable(&ctx)
		for i := 0; i < len(a); i++ {
			o.self.setOwnIdx(valueInt(i), a[i], true)
		}
		for i := int64(len(a)); i < length; i++ {
			o.self.deleteIdx(valueInt(i), true)
		}
	}
	return valObj(o)
}

func (r *Runtime) arrayproto_splice(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	actualStart := relToIdx(call.Argument(0).ToInteger(), length)
	var actualDeleteCount int64
	switch len(call.Arguments) {
	case 0:
	case 1:
		actualDeleteCount = length - actualStart
	default:
		actualDeleteCount = min(max(call.Argument(1).ToInteger(), 0), length-actualStart)
	}
	itemCount := max(int64(len(call.Arguments)-2), 0)
	newLength := length - actualDeleteCount + itemCount
	if newLength >= maxInt {
		panic(r.NewTypeError("Invalid array length"))
	}
	a := arraySpeciesCreate(o, actualDeleteCount)
	// The species constructor may have shrunk the source (length and
	// actualDeleteCount were computed before it ran); the direct
	// manipulation below indexes the source storage up to the original
	// length, so it requires the storage to still cover it.
	if src := r.checkStdArrayObj(o); src != nil && int64(len(src.values)) >= length {
		if dst := r.checkArrayDstObj(a, actualDeleteCount); dst != nil {
			values := dstValues(dst, actualDeleteCount)
			copy(values, src.values[actualStart:actualStart+actualDeleteCount])
			setArrayValues(dst, values)
		} else {
			for k := int64(0); k < actualDeleteCount; k++ {
				createDataPropertyOrThrow(a, intToValue(k), src.values[k+actualStart])
			}
			a.self.setOwnStr("length", intToValue(actualDeleteCount), true)
		}
		var values []Value
		if itemCount < actualDeleteCount {
			values = src.values
			copy(values[actualStart+itemCount:], values[actualStart+actualDeleteCount:])
			tail := values[newLength:]
			for k := range tail {
				tail[k] = Value{}
			}
			values = values[:newLength]
		} else if itemCount > actualDeleteCount {
			if int64(cap(src.values)) >= newLength {
				values = src.values[:newLength]
				copy(values[actualStart+itemCount:], values[actualStart+actualDeleteCount:length])
			} else {
				values = make([]Value, newLength)
				copy(values, src.values[:actualStart])
				copy(values[actualStart+itemCount:], src.values[actualStart+actualDeleteCount:])
			}
		} else {
			values = src.values
		}
		if itemCount > 0 {
			copy(values[actualStart:], call.Arguments[2:])
		}
		src.values = values
		src.objCount = len(values)
	} else {
		for k := int64(0); k < actualDeleteCount; k++ {
			from := valueInt(k + actualStart)
			if o.self.hasPropertyIdx(from) {
				createDataPropertyOrThrow(a, valInt(int64(valueInt(k))), nilSafe(o.self.getIdx(from, Value{})))
			}
		}

		if itemCount < actualDeleteCount {
			for k := actualStart; k < length-actualDeleteCount; k++ {
				from := valueInt(k + actualDeleteCount)
				to := valueInt(k + itemCount)
				if o.self.hasPropertyIdx(from) {
					o.self.setOwnIdx(to, nilSafe(o.self.getIdx(from, Value{})), true)
				} else {
					o.self.deleteIdx(to, true)
				}
			}

			for k := length; k > length-actualDeleteCount+itemCount; k-- {
				o.self.deleteIdx(valueInt(k-1), true)
			}
		} else if itemCount > actualDeleteCount {
			for k := length - actualDeleteCount; k > actualStart; k-- {
				from := valueInt(k + actualDeleteCount - 1)
				to := valueInt(k + itemCount - 1)
				if o.self.hasPropertyIdx(from) {
					o.self.setOwnIdx(to, nilSafe(o.self.getIdx(from, Value{})), true)
				} else {
					o.self.deleteIdx(to, true)
				}
			}
		}

		if itemCount > 0 {
			for i, item := range call.Arguments[2:] {
				o.self.setOwnIdx(valueInt(actualStart+int64(i)), item, true)
			}
		}
	}

	o.self.setOwnStr("length", intToValue(newLength), true)

	return valObj(a)
}

func (r *Runtime) arrayproto_unshift(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	argCount := int64(len(call.Arguments))
	newLen := intToValue(length + argCount)
	if argCount > 0 {
		newSize := length + argCount
		if newSize >= maxInt {
			panic(r.NewTypeError("Invalid array length"))
		}
		if arr := r.checkStdArrayObjWithProto(o); arr != nil && newSize < math.MaxUint32 {
			if int64(cap(arr.values)) >= newSize {
				arr.values = arr.values[:newSize]
				copy(arr.values[argCount:], arr.values[:length])
			} else {
				values := make([]Value, newSize)
				copy(values[argCount:], arr.values)
				arr.values = values
			}
			copy(arr.values, call.Arguments)
			arr.objCount = int(arr.length)
		} else {
			for k := length - 1; k >= 0; k-- {
				from := valueInt(k)
				to := valueInt(k + argCount)
				if o.self.hasPropertyIdx(from) {
					o.self.setOwnIdx(to, nilSafe(o.self.getIdx(from, Value{})), true)
				} else {
					o.self.deleteIdx(to, true)
				}
			}

			for k, arg := range call.Arguments {
				o.self.setOwnIdx(valueInt(int64(k)), arg, true)
			}
		}
	}

	o.self.setOwnStr("length", newLen, true)
	return newLen
}

func (r *Runtime) arrayproto_at(call FunctionCall) Value {
	o := call.This.ToObject(r)
	idx := call.Argument(0).ToInteger()
	length := toLength(o.self.getStr("length", Value{}))
	if idx < 0 {
		idx = length + idx
	}
	if idx >= length || idx < 0 {
		return _undefined
	}
	i := valueInt(idx)
	if o.self.hasPropertyIdx(i) {
		return o.self.getIdx(i, Value{})
	}
	return _undefined
}

func (r *Runtime) arrayproto_indexOf(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	if length == 0 {
		return intToValue(-1)
	}

	n := call.Argument(1).ToInteger()
	if n >= length {
		return intToValue(-1)
	}

	if n < 0 {
		n = max(length+n, 0)
	}

	searchElement := call.Argument(0)

	if arr := r.checkStdArrayObj(o); arr != nil {
		vals := arr.values[n:]
		// Numeric search elements dominate dense-array scans; compare
		// the raw representations directly, handling the int/float
		// cross-kind equality that StrictEquals requires (1 === 1.0,
		// -0 === 0, NaN matches nothing).
		switch searchElement.kind() {
		case kindInt:
			si := asIntRaw(searchElement)
			for i, val := range vals {
				switch val.kind() {
				case kindInt:
					if asIntRaw(val) == si {
						return intToValue(n + int64(i))
					}
				case kindFloat:
					if asFloatRaw(val) == float64(si) {
						return intToValue(n + int64(i))
					}
				}
			}
			return intToValue(-1)
		case kindFloat:
			sf := asFloatRaw(searchElement)
			if sf == sf { // NaN is never strictly equal
				for i, val := range vals {
					switch val.kind() {
					case kindFloat:
						if asFloatRaw(val) == sf {
							return intToValue(n + int64(i))
						}
					case kindInt:
						if float64(asIntRaw(val)) == sf {
							return intToValue(n + int64(i))
						}
					}
				}
			}
			return intToValue(-1)
		}
		for i, val := range vals {
			if searchElement.StrictEquals(val) {
				return intToValue(n + int64(i))
			}
		}
		return intToValue(-1)
	}

	for ; n < length; n++ {
		idx := valueInt(n)
		if o.self.hasPropertyIdx(idx) {
			if val := o.self.getIdx(idx, Value{}); !isEmptyValue(val) {
				if searchElement.StrictEquals(val) {
					return valInt(int64(idx))
				}
			}
		}
	}

	return intToValue(-1)
}

func (r *Runtime) arrayproto_includes(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	if length == 0 {
		return valueFalse
	}

	n := call.Argument(1).ToInteger()
	if n >= length {
		return valueFalse
	}

	if n < 0 {
		n = max(length+n, 0)
	}

	searchElement := call.Argument(0)
	if isFloatZeroValue(searchElement) {
		searchElement = _positiveZero
	}

	zero := identical(searchElement, _positiveZero)

	if arr := r.checkStdArrayObj(o); arr != nil {
		vals := arr.values[n:]
		// Numeric fast loop with SameValueZero semantics: NaN matches
		// NaN, +0 and -0 are equal, and int/float representations of
		// the same number match.
		switch searchElement.kind() {
		case kindInt:
			si := asIntRaw(searchElement)
			for _, val := range vals {
				switch val.kind() {
				case kindInt:
					if asIntRaw(val) == si {
						return valueTrue
					}
				case kindFloat:
					if asFloatRaw(val) == float64(si) {
						return valueTrue
					}
				}
			}
			return valueFalse
		case kindFloat:
			sf := asFloatRaw(searchElement)
			if sf != sf { // NaN matches NaN under SameValueZero
				for _, val := range vals {
					if val.kind() == kindFloat && asFloatRaw(val) != asFloatRaw(val) {
						return valueTrue
					}
				}
				return valueFalse
			}
			for _, val := range vals {
				switch val.kind() {
				case kindFloat:
					if asFloatRaw(val) == sf {
						return valueTrue
					}
				case kindInt:
					if float64(asIntRaw(val)) == sf {
						return valueTrue
					}
				}
			}
			return valueFalse
		}
		if zero {
			for _, val := range vals {
				if searchElement.StrictEquals(val) {
					return valueTrue
				}
			}
			return valueFalse
		}
		for _, val := range vals {
			if searchElement.SameAs(val) {
				return valueTrue
			}
		}
		return valueFalse
	}

	for ; n < length; n++ {
		idx := valueInt(n)
		val := nilSafe(o.self.getIdx(idx, Value{}))
		if searchElement.SameAs(val) || zero && searchElement.StrictEquals(val) {
			return valueTrue
		}
	}

	return valueFalse
}

func (r *Runtime) arrayproto_lastIndexOf(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	if length == 0 {
		return intToValue(-1)
	}

	var fromIndex int64

	if len(call.Arguments) < 2 {
		fromIndex = length - 1
	} else {
		fromIndex = call.Argument(1).ToInteger()
		if fromIndex >= 0 {
			fromIndex = min(fromIndex, length-1)
		} else {
			fromIndex += length
		}
	}

	searchElement := call.Argument(0)

	if arr := r.checkStdArrayObj(o); arr != nil {
		vals := arr.values
		for k := fromIndex; k >= 0; k-- {
			if v := vals[k]; !isEmptyValue(v) && searchElement.StrictEquals(v) {
				return intToValue(k)
			}
		}
		return intToValue(-1)
	}

	for k := fromIndex; k >= 0; k-- {
		idx := valueInt(k)
		if o.self.hasPropertyIdx(idx) {
			if val := o.self.getIdx(idx, Value{}); !isEmptyValue(val) {
				if searchElement.StrictEquals(val) {
					return valInt(int64(idx))
				}
			}
		}
	}

	return intToValue(-1)
}

func (r *Runtime) arrayproto_every(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(0); k < length; k++ {
		idx := valueInt(k)
		if val := o.self.getIdx(idx, Value{}); !isEmptyValue(val) {
			fc.Arguments[0] = val
			fc.Arguments[1] = valInt(int64(idx))
			if !callbackFn(fc).ToBoolean() {
				return valueFalse
			}
		}
	}
	return valueTrue
}

func (r *Runtime) arrayproto_some(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(0); k < length; k++ {
		idx := valueInt(k)
		if val := o.self.getIdx(idx, Value{}); !isEmptyValue(val) {
			fc.Arguments[0] = val
			fc.Arguments[1] = valInt(int64(idx))
			if callbackFn(fc).ToBoolean() {
				return valueTrue
			}
		}
	}
	return valueFalse
}

// Callback code may resize the array, install accessors or switch to
// sparse storage. Recheck the receiver and slot on every iteration.
func iterationValue(o *Object, idx valueInt) Value {
	if arr, ok := o.self.(*arrayObject); ok && uint64(idx) < uint64(len(arr.values)) {
		v := arr.values[idx]
		if _, prop := asProp(v); !prop && !isEmptyValue(v) {
			return v
		}
	}
	return o.self.getIdx(idx, Value{})
}

func (r *Runtime) arrayproto_forEach(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(0); k < length; k++ {
		idx := valueInt(k)
		if val := iterationValue(o, idx); !isEmptyValue(val) {
			fc.Arguments[0] = val
			fc.Arguments[1] = valInt(int64(idx))
			callbackFn(fc)
		}
	}
	return _undefined
}

func (r *Runtime) arrayproto_map(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	a := arraySpeciesCreate(o, length)
	if _, stdSrc := o.self.(*arrayObject); stdSrc {
		if arr, ok := a.self.(*arrayObject); ok {
			values := make([]Value, length)
			for k := int64(0); k < length; k++ {
				idx := valueInt(k)
				if val := iterationValue(o, idx); !isEmptyValue(val) {
					fc.Arguments[0] = val
					fc.Arguments[1] = valInt(int64(idx))
					values[k] = callbackFn(fc)
				}
			}
			setArrayValues(arr, values)
			return valObj(a)
		}
	}
	for k := int64(0); k < length; k++ {
		idx := valueInt(k)
		if val := iterationValue(o, idx); !isEmptyValue(val) {
			fc.Arguments[0] = val
			fc.Arguments[1] = valInt(int64(idx))
			createDataPropertyOrThrow(a, valInt(int64(idx)), callbackFn(fc))
		}
	}
	return valObj(a)
}

func (r *Runtime) arrayproto_filter(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := call.Argument(0).ToObject(r)
	if callbackFn, ok := callbackFn.self.assertCallable(); ok {
		a := arraySpeciesCreate(o, 0)
		fc := FunctionCall{
			This:      call.Argument(1),
			Arguments: []Value{Value{}, Value{}, valObj(o)},
		}
		if _, stdSrc := o.self.(*arrayObject); stdSrc {
			if arr := r.checkStdArrayObj(a); arr != nil {
				// The kept count is bounded by the source length; reserve
				// for it up front (capped, so a huge sparse source does
				// not force a huge reservation) instead of growing by
				// repeated doubling and copying.
				reserve := length
				if reserve > 1<<20 {
					reserve = 1 << 20
				}
				values := make([]Value, 0, reserve)
				for k := int64(0); k < length; k++ {
					idx := valueInt(k)
					if val := iterationValue(o, idx); !isEmptyValue(val) {
						fc.Arguments[0] = val
						fc.Arguments[1] = valInt(int64(idx))
						if callbackFn(fc).ToBoolean() {
							values = append(values, val)
						}
					}
				}
				setArrayValues(arr, values)
				return valObj(a)
			}
		}

		to := int64(0)
		for k := int64(0); k < length; k++ {
			idx := valueInt(k)
			if val := iterationValue(o, idx); !isEmptyValue(val) {
				fc.Arguments[0] = val
				fc.Arguments[1] = valInt(int64(idx))
				if callbackFn(fc).ToBoolean() {
					createDataPropertyOrThrow(a, intToValue(to), val)
					to++
				}
			}
		}
		return valObj(a)
	} else {
		r.typeErrorResult(true, "%s is not a function", call.Argument(0))
	}
	panic("unreachable")
}

func (r *Runtime) arrayproto_reduce(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := call.Argument(0).ToObject(r)
	if callbackFn, ok := callbackFn.self.assertCallable(); ok {
		fc := FunctionCall{
			This:      _undefined,
			Arguments: []Value{Value{}, Value{}, Value{}, valObj(o)},
		}

		var k int64

		if len(call.Arguments) >= 2 {
			fc.Arguments[0] = call.Argument(1)
		} else {
			for ; k < length; k++ {
				idx := valueInt(k)
				if val := iterationValue(o, idx); !isEmptyValue(val) {
					fc.Arguments[0] = val
					break
				}
			}
			if isEmptyValue(fc.Arguments[0]) {
				r.typeErrorResult(true, "No initial value")
				panic("unreachable")
			}
			k++
		}

		for ; k < length; k++ {
			idx := valueInt(k)
			if val := iterationValue(o, idx); !isEmptyValue(val) {
				fc.Arguments[1] = val
				fc.Arguments[2] = valInt(int64(idx))
				fc.Arguments[0] = callbackFn(fc)
			}
		}
		return fc.Arguments[0]
	} else {
		r.typeErrorResult(true, "%s is not a function", call.Argument(0))
	}
	panic("unreachable")
}

func (r *Runtime) arrayproto_reduceRight(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	callbackFn := call.Argument(0).ToObject(r)
	if callbackFn, ok := callbackFn.self.assertCallable(); ok {
		fc := FunctionCall{
			This:      _undefined,
			Arguments: []Value{Value{}, Value{}, Value{}, valObj(o)},
		}

		k := length - 1

		if len(call.Arguments) >= 2 {
			fc.Arguments[0] = call.Argument(1)
		} else {
			for ; k >= 0; k-- {
				idx := valueInt(k)
				if val := o.self.getIdx(idx, Value{}); !isEmptyValue(val) {
					fc.Arguments[0] = val
					break
				}
			}
			if isEmptyValue(fc.Arguments[0]) {
				r.typeErrorResult(true, "No initial value")
				panic("unreachable")
			}
			k--
		}

		for ; k >= 0; k-- {
			idx := valueInt(k)
			if val := o.self.getIdx(idx, Value{}); !isEmptyValue(val) {
				fc.Arguments[1] = val
				fc.Arguments[2] = valInt(int64(idx))
				fc.Arguments[0] = callbackFn(fc)
			}
		}
		return fc.Arguments[0]
	} else {
		r.typeErrorResult(true, "%s is not a function", call.Argument(0))
	}
	panic("unreachable")
}

func arrayproto_reverse_generic_step(o *Object, lower, upper int64) {
	lowerP := valueInt(lower)
	upperP := valueInt(upper)
	var lowerValue, upperValue Value
	lowerExists := o.self.hasPropertyIdx(lowerP)
	if lowerExists {
		lowerValue = nilSafe(o.self.getIdx(lowerP, Value{}))
	}
	upperExists := o.self.hasPropertyIdx(upperP)
	if upperExists {
		upperValue = nilSafe(o.self.getIdx(upperP, Value{}))
	}
	if lowerExists && upperExists {
		o.self.setOwnIdx(lowerP, upperValue, true)
		o.self.setOwnIdx(upperP, lowerValue, true)
	} else if !lowerExists && upperExists {
		o.self.setOwnIdx(lowerP, upperValue, true)
		o.self.deleteIdx(upperP, true)
	} else if lowerExists {
		o.self.deleteIdx(lowerP, true)
		o.self.setOwnIdx(upperP, lowerValue, true)
	}
}

func (r *Runtime) arrayproto_reverse_generic(o *Object, start int64) {
	l := toLength(o.self.getStr("length", Value{}))
	middle := l / 2
	for lower := start; lower != middle; lower++ {
		arrayproto_reverse_generic_step(o, lower, l-lower-1)
	}
}

func (r *Runtime) arrayproto_reverse(call FunctionCall) Value {
	o := call.This.ToObject(r)
	if a := r.checkStdArrayObj(o); a != nil {
		l := len(a.values)
		middle := l / 2
		for lower := 0; lower != middle; lower++ {
			upper := l - lower - 1
			a.values[lower], a.values[upper] = a.values[upper], a.values[lower]
		}
		//TODO: go arrays
	} else {
		r.arrayproto_reverse_generic(o, 0)
	}
	return valObj(o)
}

func (r *Runtime) arrayproto_shift(call FunctionCall) Value {
	o := call.This.ToObject(r)
	if a := r.checkStdArrayObjWithProto(o); a != nil {
		if len(a.values) == 0 {
			if !a.lengthProp.writable {
				a.setLength(0, true) // will throw
			}
			return _undefined
		}
		first := a.values[0]
		copy(a.values, a.values[1:])
		a.values[len(a.values)-1] = Value{}
		a.values = a.values[:len(a.values)-1]
		a.length--
		return first
	}
	length := toLength(o.self.getStr("length", Value{}))
	if length == 0 {
		o.self.setOwnStr("length", intToValue(0), true)
		return _undefined
	}
	first := o.self.getIdx(valueInt(0), Value{})
	for i := int64(1); i < length; i++ {
		idxFrom := valueInt(i)
		idxTo := valueInt(i - 1)
		if o.self.hasPropertyIdx(idxFrom) {
			o.self.setOwnIdx(idxTo, nilSafe(o.self.getIdx(idxFrom, Value{})), true)
		} else {
			o.self.deleteIdx(idxTo, true)
		}
	}

	lv := valueInt(length - 1)
	o.self.deleteIdx(lv, true)
	o.self.setOwnStr("length", valInt(int64(lv)), true)

	return first
}

func (r *Runtime) arrayproto_values(call FunctionCall) Value {
	return r.createArrayIterator(call.This.ToObject(r), iterationKindValue)
}

func (r *Runtime) arrayproto_keys(call FunctionCall) Value {
	return r.createArrayIterator(call.This.ToObject(r), iterationKindKey)
}

func (r *Runtime) arrayproto_copyWithin(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	var relEnd, dir int64
	to := relToIdx(call.Argument(0).ToInteger(), l)
	from := relToIdx(call.Argument(1).ToInteger(), l)
	if end := call.Argument(2); !isUndefinedValue(end) {
		relEnd = end.ToInteger()
	} else {
		relEnd = l
	}
	final := relToIdx(relEnd, l)
	count := min(final-from, l-to)
	if arr := r.checkStdArrayObj(o); arr != nil {
		if count > 0 {
			copy(arr.values[to:to+count], arr.values[from:from+count])
		}
		return valObj(o)
	}
	if from < to && to < from+count {
		dir = -1
		from = from + count - 1
		to = to + count - 1
	} else {
		dir = 1
	}
	for count > 0 {
		if o.self.hasPropertyIdx(valueInt(from)) {
			o.self.setOwnIdx(valueInt(to), nilSafe(o.self.getIdx(valueInt(from), Value{})), true)
		} else {
			o.self.deleteIdx(valueInt(to), true)
		}
		from += dir
		to += dir
		count--
	}

	return valObj(o)
}

func (r *Runtime) arrayproto_entries(call FunctionCall) Value {
	return r.createArrayIterator(call.This.ToObject(r), iterationKindKeyValue)
}

func (r *Runtime) arrayproto_fill(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	k := relToIdx(call.Argument(1).ToInteger(), l)
	var relEnd int64
	if endArg := call.Argument(2); !isUndefinedValue(endArg) {
		relEnd = endArg.ToInteger()
	} else {
		relEnd = l
	}
	final := relToIdx(relEnd, l)
	value := call.Argument(0)
	// The argument coercions above may have run user code (valueOf)
	// that shrank the array below final; the direct writes are only
	// valid while the array's current length still covers the range,
	// otherwise [[Set]] semantics (which re-extend the length) are
	// left to the generic path.
	if arr := r.checkStdArrayObj(o); arr != nil && final <= int64(arr.length) {
		for ; k < final; k++ {
			arr.values[k] = value
		}
	} else if arr := r.checkFillArrayObj(o); arr != nil && final <= int64(arr.length) {
		// Direct fill of a standard array whose storage does not cover
		// its whole length yet (e.g. a preallocated new Array(n)): grow
		// the storage once, then write the range, counting newly filled
		// holes as elements. checkFillArrayObj guarantees no slot in the
		// array holds a property wrapper and no indexed property exists
		// on the prototype chain, so no setter can intercept the writes.
		vals := arr.values
		if int64(len(vals)) < final {
			if int64(cap(vals)) < final {
				nv := make([]Value, final)
				copy(nv, vals)
				vals = nv
			} else {
				vals = vals[:final]
			}
		}
		added := 0
		for i := k; i < final; i++ {
			if isEmptyValue(vals[i]) {
				added++
			}
			vals[i] = value
		}
		arr.values = vals
		arr.objCount += added
	} else {
		for ; k < final; k++ {
			o.self.setOwnIdx(valueInt(k), value, true)
		}
	}
	return valObj(o)
}

// checkFillArrayObj returns the arrayObject for a standard array that
// fill may write to directly even though its storage does not cover its
// length (so checkStdArrayObj rejects it): no slot may hold a property
// wrapper, the array must be extensible (filling a hole creates a
// property), and the prototype chain must carry no indexed properties.
func (r *Runtime) checkFillArrayObj(o *Object) *arrayObject {
	if arr, ok := o.self.(*arrayObject); ok &&
		arr.propValueCount == 0 &&
		arr.extensible &&
		r.protoChainNoIdxProps(arr) {
		return arr
	}
	return nil
}

func (r *Runtime) arrayproto_find(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	predicate := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(0); k < l; k++ {
		idx := valueInt(k)
		kValue := o.self.getIdx(idx, Value{})
		fc.Arguments[0], fc.Arguments[1] = kValue, valInt(int64(idx))
		if predicate(fc).ToBoolean() {
			return kValue
		}
	}

	return _undefined
}

func (r *Runtime) arrayproto_findIndex(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	predicate := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(0); k < l; k++ {
		idx := valueInt(k)
		kValue := o.self.getIdx(idx, Value{})
		fc.Arguments[0], fc.Arguments[1] = kValue, valInt(int64(idx))
		if predicate(fc).ToBoolean() {
			return valInt(int64(idx))
		}
	}

	return intToValue(-1)
}

func (r *Runtime) arrayproto_findLast(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	predicate := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(l - 1); k >= 0; k-- {
		idx := valueInt(k)
		kValue := o.self.getIdx(idx, Value{})
		fc.Arguments[0], fc.Arguments[1] = kValue, valInt(int64(idx))
		if predicate(fc).ToBoolean() {
			return kValue
		}
	}

	return _undefined
}

func (r *Runtime) arrayproto_findLastIndex(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	predicate := r.toCallable(call.Argument(0))
	fc := FunctionCall{
		This:      call.Argument(1),
		Arguments: []Value{Value{}, Value{}, valObj(o)},
	}
	for k := int64(l - 1); k >= 0; k-- {
		idx := valueInt(k)
		kValue := o.self.getIdx(idx, Value{})
		fc.Arguments[0], fc.Arguments[1] = kValue, valInt(int64(idx))
		if predicate(fc).ToBoolean() {
			return valInt(int64(idx))
		}
	}

	return intToValue(-1)
}

func (r *Runtime) arrayproto_flat(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	depthNum := int64(1)
	if arg := call.Argument(0); !isUndefinedValue(arg) {
		depthNum = arg.ToInteger()
	}
	a := arraySpeciesCreate(o, 0)
	// Fast path: a dense standard source (and, recursively, element
	// arrays) flattened into a fresh, empty result array. No user code
	// can run during the traversal (dense standard arrays have no
	// getters and their prototype chain has no indexed properties), so
	// on bailout the target is still untouched and the generic
	// algorithm below reproduces the exact semantics. The target must
	// be empty and extensible (checkArrayDstObj): setArrayValues
	// replaces its contents wholesale, while the generic algorithm
	// overwrites indices one by one — leaving any tail of a non-empty
	// species result in place — and throws for a non-extensible one.
	if arr := r.checkArrayDstObj(a, 0); arr != nil {
		if src := r.checkStdArrayObj(o); src != nil && r.protoChainNoIdxProps(src) {
			if values, ok := r.flattenStdArrayInto(nil, src, depthNum); ok {
				setArrayValues(arr, values)
				return valObj(a)
			}
		}
	}
	r.flattenIntoArray(a, o, l, 0, depthNum, nil, Value{})
	return valObj(a)
}

// flattenStdArrayInto appends the flattened contents of a dense standard
// array into dst. It reports false when it meets an element array that
// is not itself a dense standard array with an index-free prototype
// chain; the caller then discards dst and uses the generic algorithm.
func (r *Runtime) flattenStdArrayInto(dst []Value, src *arrayObject, depth int64) ([]Value, bool) {
	for _, el := range src.values {
		if isEmptyValue(el) {
			continue
		}
		if depth > 0 {
			if obj, ok := asObject(el); ok && isArray(obj) {
				sub := r.checkStdArrayObj(obj)
				if sub == nil || !r.protoChainNoIdxProps(sub) {
					return nil, false
				}
				var ok bool
				dst, ok = r.flattenStdArrayInto(dst, sub, depth-1)
				if !ok {
					return nil, false
				}
				continue
			}
		}
		if int64(len(dst)) >= maxInt-1 {
			panic(r.NewTypeError("Invalid array length"))
		}
		dst = append(dst, el)
	}
	return dst, true
}

func (r *Runtime) flattenIntoArray(target, source *Object, sourceLen, start, depth int64, mapperFunction func(FunctionCall) Value, thisArg Value) int64 {
	targetIndex, sourceIndex := start, int64(0)
	for sourceIndex < sourceLen {
		p := intToValue(sourceIndex)
		if source.hasProperty(valStr(p.toString())) {
			element := nilSafe(source.get(p, valObj(source)))
			if mapperFunction != nil {
				element = mapperFunction(FunctionCall{
					This:      thisArg,
					Arguments: []Value{element, p, valObj(source)},
				})
			}
			var elementArray *Object
			if depth > 0 {
				if elementObj, ok := asObject(element); ok && isArray(elementObj) {
					elementArray = elementObj
				}
			}
			if elementArray != nil {
				elementLen := toLength(elementArray.self.getStr("length", Value{}))
				targetIndex = r.flattenIntoArray(target, elementArray, elementLen, targetIndex, depth-1, nil, Value{})
			} else {
				if targetIndex >= maxInt-1 {
					panic(r.NewTypeError("Invalid array length"))
				}
				createDataPropertyOrThrow(target, intToValue(targetIndex), element)
				targetIndex++
			}
		}
		sourceIndex++
	}
	return targetIndex
}

func (r *Runtime) arrayproto_flatMap(call FunctionCall) Value {
	o := call.This.ToObject(r)
	l := toLength(o.self.getStr("length", Value{}))
	callbackFn := r.toCallable(call.Argument(0))
	thisArg := Undefined()
	if len(call.Arguments) > 1 {
		thisArg = call.Argument(1)
	}
	a := arraySpeciesCreate(o, 0)
	r.flattenIntoArray(a, o, l, 0, 1, callbackFn, thisArg)
	return valObj(a)
}

func (r *Runtime) arrayproto_with(call FunctionCall) Value {
	o := call.This.ToObject(r)
	relativeIndex := call.Argument(0).ToInteger()
	value := call.Argument(1)
	length := toLength(o.self.getStr("length", Value{}))

	actualIndex := int64(0)
	if relativeIndex >= 0 {
		actualIndex = relativeIndex
	} else {
		actualIndex = length + relativeIndex
	}
	if actualIndex >= length || actualIndex < 0 {
		panic(r.newErrorf(r.getRangeError(), "Invalid index %s", call.Argument(0).String()))
	}

	if src := r.checkStdArrayObj(o); src != nil {
		a := make([]Value, 0, length)
		for k := int64(0); k < length; k++ {
			pk := valueInt(k)
			var fromValue Value
			if k == actualIndex {
				fromValue = value
			} else {
				fromValue = src.values[pk]
			}
			a = append(a, fromValue)
		}
		return valObj(r.newArrayValues(a))
	} else {
		a := r.newArrayLength(length)
		for k := int64(0); k < length; k++ {
			pk := valueInt(k)
			var fromValue Value
			if k == actualIndex {
				fromValue = value
			} else {
				fromValue = nilSafe(o.self.getIdx(pk, Value{}))
			}
			createDataPropertyOrThrow(a, valInt(int64(pk)), fromValue)
		}
		return valObj(a)
	}
}

func (r *Runtime) arrayproto_toReversed(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))

	if src := r.checkStdArrayObj(o); src != nil {
		a := make([]Value, 0, length)
		for k := int64(0); k < length; k++ {
			from := valueInt(length - k - 1)
			fromValue := src.values[from]
			a = append(a, fromValue)
		}
		return valObj(r.newArrayValues(a))
	} else {
		a := r.newArrayLength(length)
		for k := int64(0); k < length; k++ {
			pk := valueInt(k)
			from := valueInt(length - k - 1)
			fromValue := nilSafe(o.self.getIdx(from, Value{}))
			createDataPropertyOrThrow(a, valInt(int64(pk)), fromValue)
		}
		return valObj(a)
	}
}

func (r *Runtime) arrayproto_toSorted(call FunctionCall) Value {
	var compareFn func(FunctionCall) Value
	arg := call.Argument(0)
	if !isUndefinedValue(arg) {
		if arg, ok := asObject(arg); ok {
			compareFn, _ = arg.self.assertCallable()
		}
		if compareFn == nil {
			panic(r.NewTypeError("The comparison function must be either a function or undefined"))
		}
	}

	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	if length >= math.MaxUint32 {
		panic(r.newError(r.getRangeError(), "Invalid array length"))
	}
	var a []Value

	if src := r.checkStdArrayObj(o); src != nil {
		a = make([]Value, length)
		copy(a, src.values)
	} else {
		a = make([]Value, 0, length)
		for i := int64(0); i < length; i++ {
			idx := valueInt(i)
			a = append(a, nilSafe(o.self.getIdx(idx, Value{})))
		}
	}

	// The slice a is already a private snapshot of the source, so it
	// can be sorted directly (Issue #171).
	ctx := arraySortCtx{
		compare: compareFn,
	}
	r.sortValuesStable(a, &ctx)
	return valObj(r.newArrayValues(a))
}

func (r *Runtime) arrayproto_toSpliced(call FunctionCall) Value {
	o := call.This.ToObject(r)
	length := toLength(o.self.getStr("length", Value{}))
	actualStart := relToIdx(call.Argument(0).ToInteger(), length)
	var actualSkipCount int64
	if len(call.Arguments) == 1 {
		actualSkipCount = length - actualStart
	} else if len(call.Arguments) > 1 {
		actualSkipCount = min(max(call.Argument(1).ToInteger(), 0), length-actualStart)
	}
	itemCount := max(int64(len(call.Arguments)-2), 0)
	newLength := length - actualSkipCount + itemCount
	if newLength >= maxInt {
		panic(r.NewTypeError("Invalid array length"))
	}

	if src := r.checkStdArrayObj(o); src != nil {
		var values []Value
		if itemCount == actualSkipCount {
			values = make([]Value, len(src.values))
			copy(values, src.values)
		} else {
			values = make([]Value, newLength)
			copy(values, src.values[:actualStart])
			copy(values[actualStart+itemCount:], src.values[actualStart+actualSkipCount:])
		}
		if itemCount > 0 {
			copy(values[actualStart:], call.Arguments[2:])
		}
		return valObj(r.newArrayValues(values))
	} else {
		a := r.newArrayLength(newLength)
		var i int64
		rl := actualStart + actualSkipCount

		for i < actualStart {
			pi := valueInt(i)
			iValue := nilSafe(o.self.getIdx(pi, Value{}))
			createDataPropertyOrThrow(a, valInt(int64(pi)), iValue)
			i++
		}

		if itemCount > 0 {
			for _, item := range call.Arguments[2:] {
				createDataPropertyOrThrow(a, valInt(int64(valueInt(i))), nilSafe(item))
				i++
			}
		}

		for i < newLength {
			pi := valueInt(i)
			from := valueInt(rl)
			fromValue := nilSafe(o.self.getIdx(from, Value{}))
			createDataPropertyOrThrow(a, valInt(int64(pi)), fromValue)
			i++
			rl++
		}

		return valObj(a)
	}
}

func (r *Runtime) checkStdArrayObj(obj *Object) *arrayObject {
	if arr, ok := obj.self.(*arrayObject); ok &&
		arr.propValueCount == 0 &&
		arr.length == uint32(len(arr.values)) &&
		uint32(arr.objCount) == arr.length {

		return arr
	}

	return nil
}

func (r *Runtime) checkStdArrayObjWithProto(obj *Object) *arrayObject {
	if arr := r.checkStdArrayObj(obj); arr != nil {
		if arr.prototype == nil {
			return arr
		}
		if p1, ok := arr.prototype.self.(*arrayObject); ok && p1.propValueCount == 0 {
			if p1.prototype == nil {
				return arr
			}
			if p2, ok := p1.prototype.self.(*baseObject); ok && p2.prototype == nil {
				p2.ensurePropOrder()
				if p2.idxProps() == 0 {
					return arr
				}
			}
		}
	}
	return nil
}

func (r *Runtime) checkStdArray(v Value) *arrayObject {
	if obj, ok := asObject(v); ok {
		return r.checkStdArrayObj(obj)
	}

	return nil
}

// objHasNoIdxProps reports whether an object has no own indexed
// properties, for each of the object representations that can appear on
// a prototype chain. Note the built-in prototypes are templated objects
// (Array.prototype is a *templatedArrayObject, Object.prototype a
// *templatedObject), not plain array/base objects.
func (r *Runtime) objHasNoIdxProps(o *Object) bool {
	if p, ok := o.self.(*arrayObject); ok {
		return p.propValueCount == 0 && p.objCount == 0 && len(p.values) == 0
	}
	if p, ok := o.self.(*templatedArrayObject); ok {
		return p.hasNoIdxProps()
	}
	if p, ok := o.self.(*templatedObject); ok {
		return p.hasNoIdxProps()
	}
	if p, ok := o.self.(*baseObject); ok {
		p.ensurePropOrder()
		return p.idxProps() == 0
	}
	return false
}

// protoChainNoIdxProps reports whether the array's whole prototype
// chain carries no indexed properties at all. This is stricter than
// checkStdArrayObjWithProto (which tolerates plain values on the
// prototype): with no indexed properties anywhere on the chain, an
// indexed [[Get]] on a hole finds nothing and an indexed [[Set]] is
// never intercepted, so direct slot access is equivalent to the generic
// path.
func (r *Runtime) protoChainNoIdxProps(a *arrayObject) bool {
	for proto := a.prototype; proto != nil; proto = proto.self.proto() {
		if !r.objHasNoIdxProps(proto) {
			return false
		}
	}
	return true
}

// checkArrayDstObj returns the arrayObject of a freshly created result
// array whose indexed storage is still empty and whose length already
// equals count — the outcome of the default species constructor (via
// newArrayOfLength) or of a constructor that preset the length. Filling
// slots [0, count) directly is then equivalent to repeated
// CreateDataProperty calls: there are no existing own properties to
// redefine, and CreateDataProperty never consults the prototype chain.
// The caller must fill every slot in [0, count) so no stale capacity
// contents can leak into the result.
func (r *Runtime) checkArrayDstObj(obj *Object, count int64) *arrayObject {
	if arr, ok := obj.self.(*arrayObject); ok &&
		arr.propValueCount == 0 &&
		arr.objCount == 0 &&
		len(arr.values) == 0 &&
		arr.length == uint32(count) &&
		arr.extensible {
		return arr
	}
	return nil
}

// dstValues returns storage of exactly count slots for a destination array
// accepted by checkArrayDstObj, reusing the capacity the constructor
// preallocated when possible.
func dstValues(arr *arrayObject, count int64) []Value {
	if int64(cap(arr.values)) >= count {
		return arr.values[:count]
	}
	return make([]Value, count)
}

func (r *Runtime) array_from(call FunctionCall) Value {
	var mapFn func(FunctionCall) Value
	if mapFnArg := call.Argument(1); !isUndefinedValue(mapFnArg) {
		if mapFnObj, ok := asObject(mapFnArg); ok {
			if fn, ok := mapFnObj.self.assertCallable(); ok {
				mapFn = fn
			}
		}
		if mapFn == nil {
			panic(r.NewTypeError("%s is not a function", mapFnArg))
		}
	}
	t := call.Argument(2)
	items := call.Argument(0)

	var ctor func(args []Value, newTarget *Object) *Object
	if !identical(call.This, valObj(r.global.Array)) {
		if o, ok := asObject(call.This); ok {
			if c := o.self.assertConstructor(); c != nil {
				ctor = c
			}
		}
	}
	var arr *Object
	if usingIterator := toMethod(r.getV(items, valSym(SymIterator))); usingIterator != nil {
		if ctor != nil {
			arr = ctor([]Value{}, nil)
		} else {
			arr = r.newArrayValues(nil)
		}
		iter := r.getIterator(items, usingIterator)
		if mapFn == nil {
			if a := r.checkStdArrayObjWithProto(arr); a != nil {
				var values []Value
				if src := r.checkStdArray(items); src != nil && iter.stdFastPath() {
					values = make([]Value, len(src.values))
					copy(values, src.values)
				} else {
					iter.iterate(func(val Value) {
						values = append(values, val)
					})
				}
				setArrayValues(a, values)
				return valObj(arr)
			}
		}
		k := int64(0)
		iter.iterate(func(val Value) {
			if mapFn != nil {
				val = mapFn(FunctionCall{This: t, Arguments: []Value{val, intToValue(k)}})
			}
			createDataPropertyOrThrow(arr, intToValue(k), val)
			k++
		})
		arr.self.setOwnStr("length", intToValue(k), true)
	} else {
		arrayLike := items.ToObject(r)
		l := toLength(arrayLike.self.getStr("length", Value{}))
		if ctor != nil {
			arr = ctor([]Value{intToValue(l)}, nil)
		} else {
			if l > math.MaxUint32 {
				panic(r.newError(r.getRangeError(), "Invalid array length"))
			}
			arr = r.newArrayValues(nil)
		}
		if mapFn == nil {
			if a := r.checkStdArrayObjWithProto(arr); a != nil {
				values := make([]Value, l)
				for k := int64(0); k < l; k++ {
					values[k] = nilSafe(arrayLike.self.getIdx(valueInt(k), Value{}))
				}
				setArrayValues(a, values)
				return valObj(arr)
			}
		}
		for k := int64(0); k < l; k++ {
			idx := valueInt(k)
			item := arrayLike.self.getIdx(idx, Value{})
			if mapFn != nil {
				item = mapFn(FunctionCall{This: t, Arguments: []Value{item, valInt(int64(idx))}})
			} else {
				item = nilSafe(item)
			}
			createDataPropertyOrThrow(arr, valInt(int64(idx)), item)
		}
		arr.self.setOwnStr("length", intToValue(l), true)
	}

	return valObj(arr)
}

// array_fromAsync implements Array.fromAsync (items [, mapfn [, thisArg ]]).
// It returns a Promise which is resolved with the resulting Array, or rejected
// if any step fails. As in the specification, every error after creating the
// promise capability rejects the promise instead of throwing synchronously,
// and the operation runs synchronously until the first await, so the first
// next() call (iterable path) or element read (array-like path) happens
// during the Array.fromAsync() call itself.
func (r *Runtime) array_fromAsync(call FunctionCall) Value {
	pcap := r.newPromiseCapability(r.getPromise())
	pcap.try(func() {
		r.arrayFromAsyncStart(call, pcap)
	})
	return valObj(pcap.promise)
}

// fromAsyncState drives one Array.fromAsync operation. The iterable path and
// the array-like path share the result array, the mapping function and the
// promise capability; exactly one of iter and arrayLike is set.
type fromAsyncState struct {
	r         *Runtime
	pcap      *promiseCapability
	arr       *Object
	iter      *iteratorRecord // nil for the array-like path
	arrayLike *Object         // nil for the iterable path
	length    int64
	k         int64
	mapFn     func(FunctionCall) Value
	thisArg   Value
}

func (r *Runtime) arrayFromAsyncStart(call FunctionCall, pcap *promiseCapability) {
	var mapFn func(FunctionCall) Value
	if mapFnArg := call.Argument(1); !isUndefinedValue(mapFnArg) {
		if mapFnObj, ok := asObject(mapFnArg); ok {
			if fn, ok := mapFnObj.self.assertCallable(); ok {
				mapFn = fn
			}
		}
		if mapFn == nil {
			panic(r.NewTypeError("%s is not a function", mapFnArg))
		}
	}
	t := call.Argument(2)
	items := call.Argument(0)

	s := &fromAsyncState{r: r, pcap: pcap, mapFn: mapFn, thisArg: t}

	var ctor func(args []Value, newTarget *Object) *Object
	if !identical(call.This, valObj(r.global.Array)) {
		if o, ok := asObject(call.This); ok {
			if c := o.self.assertConstructor(); c != nil {
				ctor = c
			}
		}
	}

	// GetMethod(items, @@asyncIterator), then GetMethod(items, @@iterator).
	// A sync iterator is wrapped with CreateAsyncFromSyncIterator.
	if asyncMethod := toMethod(r.getV(items, valSym(SymAsyncIterator))); asyncMethod != nil {
		s.iter = r.getIterator(items, asyncMethod)
	} else if syncMethod := toMethod(r.getV(items, valSym(SymIterator))); syncMethod != nil {
		s.iter = r.createAsyncFromSyncIterator(r.getIterator(items, syncMethod))
	}
	if s.iter != nil {
		if ctor != nil {
			s.arr = ctor([]Value{}, nil)
		} else {
			s.arr = r.newArrayValues(nil)
		}
		s.stepIter()
		return
	}

	arrayLike := items.ToObject(r)
	l := toLength(arrayLike.self.getStr("length", Value{}))
	if ctor != nil {
		s.arr = ctor([]Value{intToValue(l)}, nil)
	} else {
		if l > math.MaxUint32 {
			panic(r.newError(r.getRangeError(), "Invalid array length"))
		}
		s.arr = r.newArrayValues(nil)
	}
	s.arrayLike = arrayLike
	s.length = l
	s.stepArrayLike()
}

// await attaches continuations to the promise for v, like the Await operation.
// Errors thrown by a continuation reject the promise capability.
func (s *fromAsyncState) await(v Value, onFulfilled, onRejected func(Value)) {
	p, ex := s.r.tryPromiseResolve(v)
	if ex != nil {
		// Like the asynchronous rejection path below, errors thrown by the
		// continuation itself reject the promise capability.
		s.pcap.try(func() { onRejected(ex.val) })
		return
	}
	s.r.performPromiseThen(p.self.(*Promise),
		valObj(s.r.newNativeFunc(func(call FunctionCall) Value {
			s.pcap.try(func() { onFulfilled(call.Argument(0)) })
			return Value{}
		}, "", 1)),
		valObj(s.r.newNativeFunc(func(call FunctionCall) Value {
			s.pcap.try(func() { onRejected(call.Argument(0)) })
			return Value{}
		}, "", 1)),
		nil)
}

// stepIter performs one iteration step: call next() and await its result.
// The first call happens synchronously during the Array.fromAsync() call.
func (s *fromAsyncState) stepIter() {
	if s.k >= 1<<53-1 {
		s.closeAndReject(valObj(s.r.NewTypeError("Maximum allowed index exceeded")))
		return
	}
	if s.iter.next == nil {
		panic(s.r.NewTypeError("iterator.next is not a function"))
	}
	var nextResult Value
	ex := s.r.vm.try(func() {
		nextResult = s.iter.next(FunctionCall{This: valObj(s.iter.iterator)})
	})
	if ex != nil {
		// IteratorStep threw; the iterator is not closed.
		s.pcap.reject(ex.val)
		return
	}
	s.await(nextResult, s.onNextResult, s.pcap.reject)
}

// onNextResult processes the awaited result of a next() call.
func (s *fromAsyncState) onNextResult(res Value) {
	var obj *Object
	var done bool
	ex := s.r.vm.try(func() {
		obj = s.r.toObject(res) // throws a TypeError if next() returned a non-object
		done = iteratorComplete(obj)
	})
	if ex != nil {
		// AsyncIteratorStep / IteratorComplete failed: close the iterator.
		s.closeAndReject(ex.val)
		return
	}
	if done {
		s.arr.self.setOwnStr("length", intToValue(s.k), true)
		s.pcap.resolve(valObj(s.arr))
		return
	}
	var value Value
	ex = s.r.vm.try(func() {
		value = iteratorValue(obj)
	})
	if ex != nil {
		s.closeAndReject(ex.val)
		return
	}
	s.mapAndDefineIter(value)
}

// mapAndDefineIter applies mapFn (if any) to value, awaits its result and
// stores it in the result array.
func (s *fromAsyncState) mapAndDefineIter(value Value) {
	if s.mapFn == nil {
		s.defineIter(value)
		return
	}
	var mapped Value
	ex := s.r.vm.try(func() {
		mapped = s.mapFn(FunctionCall{This: s.thisArg, Arguments: []Value{value, intToValue(s.k)}})
	})
	if ex != nil {
		s.closeAndReject(ex.val)
		return
	}
	s.await(mapped, s.defineIter, s.closeAndReject)
}

// defineIter stores value at index k and continues with the next element.
// A failure to define the property closes the iterator.
func (s *fromAsyncState) defineIter(value Value) {
	ex := s.r.vm.try(func() {
		createDataPropertyOrThrow(s.arr, intToValue(s.k), value)
	})
	if ex != nil {
		s.closeAndReject(ex.val)
		return
	}
	s.k++
	s.stepIter()
}

// stepArrayLike processes element k of the array-like input, awaiting it
// (and the mapped value, if any) before storing it.
func (s *fromAsyncState) stepArrayLike() {
	if s.k >= 1<<53-1 {
		s.pcap.reject(valObj(s.r.NewTypeError("Maximum allowed index exceeded")))
		return
	}
	if s.k >= s.length {
		s.arr.self.setOwnStr("length", intToValue(s.length), true)
		s.pcap.resolve(valObj(s.arr))
		return
	}
	idx := valueInt(s.k)
	var elem Value
	ex := s.r.vm.try(func() {
		elem = s.arrayLike.self.getIdx(idx, Value{})
	})
	if ex != nil {
		s.pcap.reject(ex.val)
		return
	}
	s.await(elem, s.onArrayLikeElement, s.pcap.reject)
}

// onArrayLikeElement applies mapFn (if any) to the awaited element value.
func (s *fromAsyncState) onArrayLikeElement(v Value) {
	if s.mapFn == nil {
		s.defineArrayLike(v)
		return
	}
	var mapped Value
	ex := s.r.vm.try(func() {
		mapped = s.mapFn(FunctionCall{This: s.thisArg, Arguments: []Value{v, valInt(int64(valueInt(s.k)))}})
	})
	if ex != nil {
		s.pcap.reject(ex.val)
		return
	}
	s.await(mapped, s.defineArrayLike, s.pcap.reject)
}

// defineArrayLike stores value at index k and continues with the next element.
func (s *fromAsyncState) defineArrayLike(v Value) {
	ex := s.r.vm.try(func() {
		createDataPropertyOrThrow(s.arr, valInt(int64(valueInt(s.k))), v)
	})
	if ex != nil {
		s.pcap.reject(ex.val)
		return
	}
	s.k++
	s.stepArrayLike()
}

// closeAndReject closes the iterator as in AsyncIteratorClose with a throw
// completion, then rejects the promise with reason. If getting the "return"
// method itself throws, that error replaces reason; errors from calling
// return() or awaiting its result do not.
func (s *fromAsyncState) closeAndReject(reason Value) {
	iter := s.iter
	if iter == nil || iter.iterator == nil {
		s.pcap.reject(reason)
		return
	}
	var retMethod func(FunctionCall) Value
	ex := s.r.vm.try(func() {
		retMethod = toMethod(iter.iterator.self.getStr("return", Value{}))
	})
	if ex != nil {
		s.pcap.reject(ex.val)
		return
	}
	if retMethod == nil {
		s.pcap.reject(reason)
		return
	}
	var retResult Value
	ex = s.r.vm.try(func() {
		retResult = retMethod(FunctionCall{This: valObj(iter.iterator)})
	})
	if ex != nil {
		s.pcap.reject(reason)
		return
	}
	s.await(retResult,
		func(Value) { s.pcap.reject(reason) },
		func(Value) { s.pcap.reject(reason) })
}

func (r *Runtime) array_isArray(call FunctionCall) Value {
	if o, ok := asObject(call.Argument(0)); ok {
		if isArray(o) {
			return valueTrue
		}
	}
	return valueFalse
}

func (r *Runtime) array_of(call FunctionCall) Value {
	var ctor func(args []Value, newTarget *Object) *Object
	if !identical(call.This, valObj(r.global.Array)) {
		if o, ok := asObject(call.This); ok {
			if c := o.self.assertConstructor(); c != nil {
				ctor = c
			}
		}
	}
	if ctor == nil {
		values := make([]Value, len(call.Arguments))
		copy(values, call.Arguments)
		return valObj(r.newArrayValues(values))
	}
	l := intToValue(int64(len(call.Arguments)))
	arr := ctor([]Value{l}, nil)
	for i, val := range call.Arguments {
		createDataPropertyOrThrow(arr, intToValue(int64(i)), nilSafe(val))
	}
	arr.self.setOwnStr("length", l, true)
	return valObj(arr)
}

func (r *Runtime) arrayIterProto_next(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	if iter, ok := thisObj.self.(*arrayIterObject); ok {
		return iter.next()
	}
	panic(r.NewTypeError("Method Array Iterator.prototype.next called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: valObj(thisObj)})))
}

func createArrayProtoTemplate() *objectTemplate {
	t := newObjectTemplate()
	t.protoFactory = func(r *Runtime) *Object {
		return r.global.ObjectPrototype
	}

	t.putStr("length", func(r *Runtime) Value { return valueProp(_positiveZero, true, false, false) })

	t.putStr("constructor", func(r *Runtime) Value { return valueProp(valObj(r.getArray()), true, false, true) })

	t.putStr("at", func(r *Runtime) Value { return r.methodProp(r.arrayproto_at, "at", 1) })
	t.putStr("concat", func(r *Runtime) Value { return r.methodProp(r.arrayproto_concat, "concat", 1) })
	t.putStr("copyWithin", func(r *Runtime) Value { return r.methodProp(r.arrayproto_copyWithin, "copyWithin", 2) })
	t.putStr("entries", func(r *Runtime) Value { return r.methodProp(r.arrayproto_entries, "entries", 0) })
	t.putStr("every", func(r *Runtime) Value { return r.methodProp(r.arrayproto_every, "every", 1) })
	t.putStr("fill", func(r *Runtime) Value { return r.methodProp(r.arrayproto_fill, "fill", 1) })
	t.putStr("filter", func(r *Runtime) Value { return r.methodProp(r.arrayproto_filter, "filter", 1) })
	t.putStr("find", func(r *Runtime) Value { return r.methodProp(r.arrayproto_find, "find", 1) })
	t.putStr("findIndex", func(r *Runtime) Value { return r.methodProp(r.arrayproto_findIndex, "findIndex", 1) })
	t.putStr("findLast", func(r *Runtime) Value { return r.methodProp(r.arrayproto_findLast, "findLast", 1) })
	t.putStr("findLastIndex", func(r *Runtime) Value { return r.methodProp(r.arrayproto_findLastIndex, "findLastIndex", 1) })
	t.putStr("flat", func(r *Runtime) Value { return r.methodProp(r.arrayproto_flat, "flat", 0) })
	t.putStr("flatMap", func(r *Runtime) Value { return r.methodProp(r.arrayproto_flatMap, "flatMap", 1) })
	t.putStr("forEach", func(r *Runtime) Value { return r.methodProp(r.arrayproto_forEach, "forEach", 1) })
	t.putStr("includes", func(r *Runtime) Value { return r.methodProp(r.arrayproto_includes, "includes", 1) })
	t.putStr("indexOf", func(r *Runtime) Value { return r.methodProp(r.arrayproto_indexOf, "indexOf", 1) })
	t.putStr("join", func(r *Runtime) Value { return r.methodProp(r.arrayproto_join, "join", 1) })
	t.putStr("keys", func(r *Runtime) Value { return r.methodProp(r.arrayproto_keys, "keys", 0) })
	t.putStr("lastIndexOf", func(r *Runtime) Value { return r.methodProp(r.arrayproto_lastIndexOf, "lastIndexOf", 1) })
	t.putStr("map", func(r *Runtime) Value { return r.methodProp(r.arrayproto_map, "map", 1) })
	t.putStr("pop", func(r *Runtime) Value { return r.methodProp(r.arrayproto_pop, "pop", 0) })
	t.putStr("push", func(r *Runtime) Value { return r.methodProp(r.arrayproto_push, "push", 1) })
	t.putStr("reduce", func(r *Runtime) Value { return r.methodProp(r.arrayproto_reduce, "reduce", 1) })
	t.putStr("reduceRight", func(r *Runtime) Value { return r.methodProp(r.arrayproto_reduceRight, "reduceRight", 1) })
	t.putStr("reverse", func(r *Runtime) Value { return r.methodProp(r.arrayproto_reverse, "reverse", 0) })
	t.putStr("shift", func(r *Runtime) Value { return r.methodProp(r.arrayproto_shift, "shift", 0) })
	t.putStr("slice", func(r *Runtime) Value { return r.methodProp(r.arrayproto_slice, "slice", 2) })
	t.putStr("some", func(r *Runtime) Value { return r.methodProp(r.arrayproto_some, "some", 1) })
	t.putStr("sort", func(r *Runtime) Value { return r.methodProp(r.arrayproto_sort, "sort", 1) })
	t.putStr("splice", func(r *Runtime) Value { return r.methodProp(r.arrayproto_splice, "splice", 2) })
	t.putStr("toLocaleString", func(r *Runtime) Value { return r.methodProp(r.arrayproto_toLocaleString, "toLocaleString", 0) })
	t.putStr("toString", func(r *Runtime) Value { return valueProp(valObj(r.getArrayToString()), true, false, true) })
	t.putStr("unshift", func(r *Runtime) Value { return r.methodProp(r.arrayproto_unshift, "unshift", 1) })
	t.putStr("with", func(r *Runtime) Value { return r.methodProp(r.arrayproto_with, "with", 2) })
	t.putStr("toReversed", func(r *Runtime) Value { return r.methodProp(r.arrayproto_toReversed, "toReversed", 0) })
	t.putStr("toSorted", func(r *Runtime) Value { return r.methodProp(r.arrayproto_toSorted, "toSorted", 1) })
	t.putStr("toSpliced", func(r *Runtime) Value { return r.methodProp(r.arrayproto_toSpliced, "toSpliced", 2) })
	t.putStr("values", func(r *Runtime) Value { return valueProp(valObj(r.getArrayValues()), true, false, true) })

	t.putSym(SymIterator, func(r *Runtime) Value { return valueProp(valObj(r.getArrayValues()), true, false, true) })
	t.putSym(SymUnscopables, func(r *Runtime) Value {
		bl := r.newBaseObject(nil, classObject)
		bl.setOwnStr("copyWithin", valueTrue, true)
		bl.setOwnStr("entries", valueTrue, true)
		bl.setOwnStr("fill", valueTrue, true)
		bl.setOwnStr("find", valueTrue, true)
		bl.setOwnStr("findIndex", valueTrue, true)
		bl.setOwnStr("findLast", valueTrue, true)
		bl.setOwnStr("findLastIndex", valueTrue, true)
		bl.setOwnStr("flat", valueTrue, true)
		bl.setOwnStr("flatMap", valueTrue, true)
		bl.setOwnStr("includes", valueTrue, true)
		bl.setOwnStr("keys", valueTrue, true)
		bl.setOwnStr("values", valueTrue, true)
		bl.setOwnStr("groupBy", valueTrue, true)
		bl.setOwnStr("groupByToMap", valueTrue, true)
		bl.setOwnStr("toReversed", valueTrue, true)
		bl.setOwnStr("toSorted", valueTrue, true)
		bl.setOwnStr("toSpliced", valueTrue, true)

		return valueProp(valObj(bl.val), false, false, true)
	})

	return t
}

var arrayProtoTemplate *objectTemplate
var arrayProtoTemplateOnce sync.Once

func getArrayProtoTemplate() *objectTemplate {
	arrayProtoTemplateOnce.Do(func() {
		arrayProtoTemplate = createArrayProtoTemplate()
	})
	return arrayProtoTemplate
}

func (r *Runtime) getArrayPrototype() *Object {
	ret := r.global.ArrayPrototype
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.ArrayPrototype = ret
		r.newTemplatedArrayObject(getArrayProtoTemplate(), ret)
	}
	return ret
}

func (r *Runtime) getArray() *Object {
	ret := r.global.Array
	if ret == nil {
		ret = &Object{runtime: r}
		ret.self = r.createArray(ret)
		r.global.Array = ret
	}
	return ret
}

func (r *Runtime) createArray(val *Object) objectImpl {
	o := r.newNativeFuncConstructObj(val, r.builtin_newArray, "Array", r.getArrayPrototype(), 1)
	o._putProp("from", valObj(r.newNativeFunc(r.array_from, "from", 1)), true, false, true)
	o._putProp("fromAsync", valObj(r.newNativeFunc(r.array_fromAsync, "fromAsync", 1)), true, false, true)
	o._putProp("isArray", valObj(r.newNativeFunc(r.array_isArray, "isArray", 1)), true, false, true)
	o._putProp("of", valObj(r.newNativeFunc(r.array_of, "of", 0)), true, false, true)
	r.putSpeciesReturnThis(o)

	return o
}

func (r *Runtime) createArrayIterProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getIteratorPrototype(), classObject)

	nextFunc := r.newIteratorNextFunc(r.arrayIterProto_next, 0, func(iterator *Object) func(Value) (Value, bool) {
		if i, ok := iterator.self.(*arrayIterObject); ok {
			return i.nextResult
		}
		return nil
	})
	r.global.arrayIteratorNext = nextFunc
	o._putProp("next", valObj(nextFunc), true, false, true)
	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classArrayIterator.String()))), false, false, true))

	return o
}

func (r *Runtime) getArrayValues() *Object {
	ret := r.global.arrayValues
	if ret == nil {
		ret = r.newNativeFunc(r.arrayproto_values, "values", 0)
		r.global.arrayValues = ret
	}
	return ret
}

func (r *Runtime) getArrayToString() *Object {
	ret := r.global.arrayToString
	if ret == nil {
		ret = r.newNativeFunc(r.arrayproto_toString, "toString", 0)
		r.global.arrayToString = ret
	}
	return ret
}

func (r *Runtime) getArrayIteratorPrototype() *Object {
	var o *Object
	if o = r.global.ArrayIteratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.ArrayIteratorPrototype = o
		o.self = r.createArrayIterProto(o)
	}
	return o

}

type sortable interface {
	sortLen() int
	sortGet(int) Value
	swap(int, int)
}

type arraySortCtx struct {
	obj     sortable
	compare func(FunctionCall) Value
	// args is reused for every call of compare, so that a comparison does not allocate. The callee copies
	// the arguments (a JS function copies them onto the VM stack), as with the callbacks of forEach and map.
	args [2]Value
}

func (a *arraySortCtx) sortCompare(x, y Value) int {
	if isEmptyValue(x) && isEmptyValue(y) {
		return 0
	}

	if isEmptyValue(x) {
		return 1
	}

	if isEmptyValue(y) {
		return -1
	}

	if isUndefinedValue(x) && isUndefinedValue(y) {
		return 0
	}

	if isUndefinedValue(x) {
		return 1
	}

	if isUndefinedValue(y) {
		return -1
	}

	if a.compare != nil {
		a.args[0], a.args[1] = x, y
		f := a.compare(FunctionCall{
			This:      _undefined,
			Arguments: a.args[:],
		}).ToFloat()
		a.args[0], a.args[1] = Value{}, Value{}
		if f > 0 {
			return 1
		}
		if f < 0 {
			return -1
		}
		if math.Signbit(f) {
			return -1
		}
		return 0
	}
	return x.toString().CompareTo(y.toString())
}

// sortEntry pairs a value with its precomputed default-comparison
// string key (Issue #171). hasKey is false only for undefined values,
// which the default comparison orders after all defined values without
// ever converting them.
type sortEntry struct {
	value  Value
	key    String
	hasKey bool
}

func (e sortEntry) compare(other sortEntry) int {
	if !e.hasKey {
		if !other.hasKey {
			return 0
		}
		return 1
	}
	if !other.hasKey {
		return -1
	}
	return e.key.CompareTo(other.key)
}

// sortSnapshotBufMaxCache bounds the capacity of the cached sort
// snapshot buffer (in elements); larger sorts do not pin their memory
// in the Runtime.
const sortSnapshotBufMaxCache = 1 << 20

// takeSortSnapshotBuf returns an element buffer of length n for a sort
// fast path. The outermost call (depth 0) gets the Runtime's cached
// buffer, or a fresh one that becomes the cache when returned; nested
// calls (a comparator sorting again) always get a fresh buffer.
func (r *Runtime) takeSortSnapshotBuf(n int) ([]Value, bool) {
	if r.sortSnapshotDepth != 0 {
		return make([]Value, n), false
	}
	if cap(r.sortSnapshotBuf) >= n {
		buf := r.sortSnapshotBuf
		r.sortSnapshotBuf = nil
		return buf[:n], true
	}
	return make([]Value, n), true
}

// putSortSnapshotBuf returns a buffer obtained from takeSortSnapshotBuf
// to the Runtime cache, provided it did not grow unboundedly. The
// buffer is cleared first so the cache does not keep values alive.
func (r *Runtime) putSortSnapshotBuf(buf []Value, pooled bool) {
	if !pooled {
		return
	}
	clear(buf)
	if cap(buf) <= sortSnapshotBufMaxCache {
		r.sortSnapshotBuf = buf[:0]
	}
}

// sortEntryBufMaxCache bounds the capacity of the cached decorated
// entry buffer (in elements).
const sortEntryBufMaxCache = 1 << 18

// takeSortEntries fills a decorated-entry buffer for the default
// comparison of values: undefined values need no key, and values whose
// string conversion is pure and deterministic (numbers, strings,
// booleans, null, bigints) get their key computed once. It reports
// false if any value's conversion could run user code or is otherwise
// not deterministic (objects, symbols, property cells, ...): such
// values must go through the generic per-comparison conversion in
// sortCompare instead. It also reports false when every defined value
// is a string: converting a string is free, so decoration would only
// add entry traffic. The buffer follows the same take/put discipline
// as takeSortSnapshotBuf; on a false return it has already been put
// back.
func (r *Runtime) takeSortEntries(values []Value) (buf []sortEntry, pooled bool, ok bool) {
	if r.sortEntryDepth != 0 {
		buf = make([]sortEntry, len(values))
	} else if cap(r.sortEntryBuf) >= len(values) {
		buf = r.sortEntryBuf[:len(values)]
		r.sortEntryBuf = nil
		pooled = true
	} else {
		buf = make([]sortEntry, len(values))
		pooled = true
	}

	needsKeys := false
	for i, value := range values {
		buf[i].value = value
		if isUndefinedValue(value) {
			continue
		}

		switch value.kind() {
		case kindInt, kindFloat, kindBool, kindNull, kindBigInt:
			needsKeys = true
			buf[i].key = value.toString()
			buf[i].hasKey = true
		case kindASCII, kindUnicode, kindConcat, kindImported:
			buf[i].key = value.toString()
			buf[i].hasKey = true
		default:
			r.putSortEntries(buf, pooled)
			return nil, false, false
		}
	}
	if !needsKeys {
		r.putSortEntries(buf, pooled)
		return nil, false, false
	}
	return buf, pooled, true
}

// putSortEntries returns a buffer obtained from takeSortEntries to the
// Runtime cache, provided it did not grow unboundedly. The buffer is
// cleared first so the cache does not keep values alive.
func (r *Runtime) putSortEntries(buf []sortEntry, pooled bool) {
	if !pooled {
		return
	}
	clear(buf)
	if cap(buf) <= sortEntryBufMaxCache {
		r.sortEntryBuf = buf[:0]
	}
}

// sortValuesStable sorts values in place with a stable sort, using
// ctx.sortCompare for the ordering. When no comparator is given and
// the elements benefit from it, the string keys are computed once up
// front (decorate-sort-undecorate) instead of on every comparison;
// see takeSortEntries for the exact conditions.
func (r *Runtime) sortValuesStable(values []Value, ctx *arraySortCtx) {
	if ctx.compare == nil {
		if entries, pooled, ok := r.takeSortEntries(values); ok {
			r.sortEntryDepth++
			defer func() { r.sortEntryDepth-- }()
			defer r.putSortEntries(entries, pooled)

			slices.SortStableFunc(entries, func(x, y sortEntry) int {
				return x.compare(y)
			})
			for i, entry := range entries {
				values[i] = entry.value
			}
			return
		}
	}

	slices.SortStableFunc(values, ctx.sortCompare)
}

// sort.Interface

func (a *arraySortCtx) Len() int {
	return a.obj.sortLen()
}

func (a *arraySortCtx) Less(j, k int) bool {
	return a.sortCompare(a.obj.sortGet(j), a.obj.sortGet(k)) < 0
}

func (a *arraySortCtx) Swap(j, k int) {
	a.obj.swap(j, k)
}
