package jswani

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kujirahand/jswani-go/unistring"
)

const (
	maxInt = 1 << 53

	// maxBigIntBits is the largest BigInt size in bits, as in node. Only bigIntShift checks it.
	maxBigIntBits = 1 << 30

	tryPanicMarker = -2

	// tryGenMarker marks the bottom try frame of a generator (and
	// therefore async function) activation. It behaves like
	// tryPanicMarker for uncatchable exceptions, but a catchable
	// (soft) interrupt returns its exception to the generator
	// machinery there instead of panicking, so an async function
	// rejects its promise and a generator throws into its caller,
	// exactly as for an ordinary exception.
	tryGenMarker = -3
)

type valueStack []Value

type stash struct {
	values    []Value
	extraArgs []Value
	names     map[unistring.String]uint32
	obj       *Object

	outer *stash
	vm    *vm

	// fwd tracks deferred stash materialisation (Issue #216, see newPendingStash):
	//   - nil: an ordinary heap stash whose outer chain has not been checked for pending stashes;
	//   - stashClean: an ordinary heap stash whose outer chain is known to hold no pending stash;
	//   - the stash itself: a pending stash (a vm.pendHdrs slot) that has not been materialised;
	//   - any other stash: the heap copy of a materialised pending stash. The pending stash's
	//     values then alias the copy's values, so both observe the same bindings.
	fwd *stash

	// If this is a top-level function stash, sets the type of the function. If set, dynamic var declarations
	// created by direct eval go here.
	funcType funcType

	// slot is the vm.pendHdrs index of a pending stash.
	slot int32
}

// stashClean is the fwd marker of ordinary stashes whose outer chain holds no pending stash.
var stashClean = &stash{}

// isPending reports whether s lives in vm.pendHdrs (materialised or not).
func (s *stash) isPending() bool {
	f := s.fwd
	return f != nil && f != stashClean
}

// fusedTmp slots hold plain Values. The product computed by _mulToTmp is kept
// until the matching _tmpAdd/_tmpSub/_tmpAddMul/_tmpSubMul consumes it, and
// numeric values are kept in raw float form (valFloatRaw, not normalized to
// int-kind) until tmpValue is applied.

type context struct {
	prg       *Program
	stash     *stash
	privEnv   *privateEnv
	newTarget Value
	result    Value
	pc, sb    int
	args      int
	fusedTmp  []Value
	slotGen   []uint32
	slotEpoch uint32
	// slim marks a frame pushed by pushCtxSlim (Issue #35): the
	// activation never swapped fusedTmp/slotGen, so popCtx can skip
	// the spare/pool handling for it.
	slim bool
	// micro marks a frame pushed by pushCtxMicro (Issue #147 S5): the
	// fusedTmp/slotGen fields of the frame were never written and must
	// never be read; popCtx restores only the micro-saved fields.
	micro bool
	// numCapture is a pending numeric capture (Issue #5 candidate 2):
	// 0 = none, otherwise the fusedTmp index + 1 that the return value
	// of a callNum call must be captured into by _ret.
	numCapture int32
	// pendMark is vm.pendH + 1 when the frame was pushed (set by
	// newCtx); popCtx releases the pending stashes above it. 0 means
	// unknown (a frame appended as a literal) and releases nothing.
	pendMark int32
}

type tryFrame struct {
	// holds an uncaught exception for the 'finally' block
	exception *Exception

	callStackLen, iterLen, refLen uint32

	// pendMark is vm.pendH + 1 when the frame was pushed; handleThrow
	// releases the pending stashes above it. 0 releases nothing.
	pendMark uint32

	sp      int32
	stash   *stash
	privEnv *privateEnv

	catchPos, finallyPos, finallyRet int32
}

type execCtx struct {
	context
	stack     []Value
	tryStack  []tryFrame
	iterStack []iterStackItem
	refStack  []ref
}

func (vm *vm) suspend(ectx *execCtx, tryStackLen, iterStackLen, refStackLen uint32) {
	vm.saveCtx(&ectx.context)
	if len(ectx.fusedTmp) > 0 {
		// The suspended activation must own a private copy: the vm's
		// slice may be recycled as fusedSpare while it is suspended.
		ectx.fusedTmp = append([]Value(nil), ectx.fusedTmp...)
	}
	if len(ectx.slotGen) > 0 {
		ectx.slotGen = append([]uint32(nil), ectx.slotGen...)
	}
	ectx.stack = append(ectx.stack[:0], vm.stack[vm.sb-1:vm.sp]...)
	if len(vm.tryStack) > int(tryStackLen) {
		ectx.tryStack = append(ectx.tryStack[:0], vm.tryStack[tryStackLen:]...)
		vm.tryStack = vm.tryStack[:tryStackLen]
		sp := int32(vm.sb - 1)
		for i := range ectx.tryStack {
			tf := &ectx.tryStack[i]
			tf.iterLen -= iterStackLen
			tf.refLen -= refStackLen
			tf.sp -= sp
		}
	} else {
		// The buffers are retained across suspend/resume cycles, so a
		// cycle with fewer frames must not leave stale entries behind.
		ectx.tryStack = ectx.tryStack[:0]
	}
	if len(vm.iterStack) > int(iterStackLen) {
		ectx.iterStack = append(ectx.iterStack[:0], vm.iterStack[iterStackLen:]...)
		vm.iterStack = vm.iterStack[:iterStackLen]
	} else {
		ectx.iterStack = ectx.iterStack[:0]
	}
	if len(vm.refStack) > int(refStackLen) {
		ectx.refStack = append(ectx.refStack[:0], vm.refStack[refStackLen:]...)
		vm.refStack = vm.refStack[:refStackLen]
	} else {
		ectx.refStack = ectx.refStack[:0]
	}
	if vm.pendH > 0 {
		// The suspended activation outlives its pending stashes (they are
		// released when the generator's frame is popped): everything it
		// keeps must refer to heap stashes.
		ectx.stash = vm.heapStash(ectx.stash, nil)
		for i := range ectx.tryStack {
			tf := &ectx.tryStack[i]
			tf.stash = vm.heapStash(tf.stash, nil)
		}
		for _, r := range ectx.refStack {
			vm.pendFixRef(r)
		}
	}
}

func (vm *vm) resume(ctx *execCtx) {
	vm.restoreCtx(&ctx.context)
	sp := vm.sp
	vm.sb = sp + 1
	vm.stack.expand(sp + len(ctx.stack))
	copy(vm.stack[sp:], ctx.stack)
	vm.sp += len(ctx.stack)
	for i := range ctx.tryStack {
		tf := &ctx.tryStack[i]
		tf.callStackLen = uint32(len(vm.callStack))
		// The resumed activation owns no pending stash yet (suspend
		// materialised them), so its frames must not release below the
		// current top: the marks saved at suspend time may be stale.
		tf.pendMark = uint32(vm.pendH) + 1
		tf.iterLen += uint32(len(vm.iterStack))
		tf.refLen += uint32(len(vm.refStack))
		tf.sp += int32(sp)
	}
	vm.tryStack = append(vm.tryStack, ctx.tryStack...)
	vm.iterStack = append(vm.iterStack, ctx.iterStack...)
	vm.refStack = append(vm.refStack, ctx.refStack...)
}

type iterStackItem struct {
	val  Value
	f    iterNextFunc
	iter *iteratorRecord
	// async iterators are closed by the compiled code, never by restoreStacks()
	aiter *iteratorRecord
}

type ref interface {
	get() Value
	set(Value)
	init(Value)
	refname() unistring.String
}

type stashRef struct {
	n   unistring.String
	v   *[]Value
	idx int
}

func (r *stashRef) get() Value {
	return nilSafe((*r.v)[r.idx])
}

func (r *stashRef) set(v Value) {
	(*r.v)[r.idx] = v
}

func (r *stashRef) init(v Value) {
	r.set(v)
}

func (r *stashRef) refname() unistring.String {
	return r.n
}

type thisRef struct {
	v   *[]Value
	idx int
}

func (r *thisRef) get() Value {
	v := (*r.v)[r.idx]
	if isEmptyValue(v) {
		panic(referenceError("Must call super constructor in derived class before accessing 'this'"))
	}

	return v
}

func (r *thisRef) set(v Value) {
	ptr := &(*r.v)[r.idx]
	if !isEmptyValue(*ptr) {
		panic(referenceError("Super constructor may only be called once"))
	}
	*ptr = v
}

func (r *thisRef) init(v Value) {
	r.set(v)
}

func (r *thisRef) refname() unistring.String {
	return thisBindingName
}

type stashRefLex struct {
	stashRef
}

func (r *stashRefLex) get() Value {
	v := (*r.v)[r.idx]
	if isEmptyValue(v) {
		panic(errAccessBeforeInit)
	}
	return v
}

func (r *stashRefLex) set(v Value) {
	p := &(*r.v)[r.idx]
	if isEmptyValue(*p) {
		panic(errAccessBeforeInit)
	}
	*p = v
}

func (r *stashRefLex) init(v Value) {
	(*r.v)[r.idx] = v
}

type stashRefConst struct {
	stashRefLex
	strictConst bool
}

func (r *stashRefConst) set(v Value) {
	if r.strictConst {
		panic(errAssignToConst)
	}
}

type objRef struct {
	base   *Object
	name   Value
	this   Value
	strict bool

	nameConverted bool
}

func (r *objRef) getKey() Value {
	if !r.nameConverted {
		r.name = toPropertyKey(r.name)
		r.nameConverted = true
	}
	return r.name
}

func (r *objRef) get() Value {
	return r.base.get(r.getKey(), r.this)
}

func (r *objRef) set(v Value) {
	key := r.getKey()
	if !isEmptyValue(r.this) {
		r.base.set(key, v, r.this, r.strict)
	} else {
		r.base.setOwn(key, v, r.strict)
	}
}

func (r *objRef) init(v Value) {
	if !isEmptyValue(r.this) {
		r.base.set(r.getKey(), v, r.this, r.strict)
	} else {
		r.base.setOwn(r.getKey(), v, r.strict)
	}
}

func (r *objRef) refname() unistring.String {
	return r.getKey().string()
}

type objStrRef struct {
	base    *Object
	name    unistring.String
	this    Value
	strict  bool
	binding bool
}

func (r *objStrRef) get() Value {
	if r.binding {
		// Global Environment Record GetBindingValue: HasProperty first, then Get, fused into a
		// single lookup where unobservable. The property may be absent (e.g. a Proxy 'has' trap
		// reporting false), in which case this is an unresolvable reference.
		v, exists := r.base.self.hasAndGetStr(r.name, r.this)
		if !exists {
			panic(r.base.runtime.newReferenceError(r.name))
		}
		return v
	}
	if v := r.base.self.getStr(r.name, r.this); !isEmptyValue(v) {
		return v
	}
	return _undefined
}

func (r *objStrRef) set(v Value) {
	if r.strict && r.binding && !r.base.self.hasOwnPropertyStr(r.name) {
		panic(r.base.runtime.newReferenceError(r.name))
	}
	if !isEmptyValue(r.this) {
		r.base.setStr(r.name, v, r.this, r.strict)
	} else {
		r.base.self.setOwnStr(r.name, v, r.strict)
	}
}

func (r *objStrRef) init(v Value) {
	if !isEmptyValue(r.this) {
		r.base.setStr(r.name, v, r.this, r.strict)
	} else {
		r.base.self.setOwnStr(r.name, v, r.strict)
	}
}

func (r *objStrRef) refname() unistring.String {
	return r.name
}

// objEnvRef is a reference to a binding of an object Environment Record (i.e. the object of a 'with' statement).
// The binding may disappear after it has been resolved (for example, it can be deleted by a Symbol.unscopables
// getter), so GetBindingValue and SetMutableBinding check that it still exists.
type objEnvRef struct {
	base   *Object
	name   unistring.String
	strict bool
}

func (r *objEnvRef) get() Value {
	// GetBindingValue(N, S): HasProperty first, then Get, fused into a single lookup where
	// unobservable. The binding could have been deleted by a Symbol.unscopables getter.
	v, exists := r.base.self.hasAndGetStr(r.name, Value{})
	if !exists {
		if r.strict {
			panic(r.base.runtime.newReferenceError(r.name))
		}
		return _undefined
	}
	return v
}

func (r *objEnvRef) set(v Value) {
	if !r.base.self.hasPropertyStr(r.name) && r.strict {
		panic(r.base.runtime.newReferenceError(r.name))
	}
	r.base.self.setOwnStr(r.name, v, r.strict)
}

func (r *objEnvRef) init(v Value) {
	r.base.self.setOwnStr(r.name, v, r.strict)
}

func (r *objEnvRef) refname() unistring.String {
	return r.name
}

type privateRefRes struct {
	base *Object
	name *resolvedPrivateName
}

func (p *privateRefRes) get() Value {
	return (*getPrivatePropRes)(p.name)._get(valObj(p.base), p.base.runtime.vm)
}

func (p *privateRefRes) set(value Value) {
	(*setPrivatePropRes)(p.name)._set(valObj(p.base), value, p.base.runtime.vm)
}

func (p *privateRefRes) init(value Value) {
	panic("not supported")
}

func (p *privateRefRes) refname() unistring.String {
	return p.name.string()
}

type privateRefId struct {
	base *Object
	id   *privateId
}

func (p *privateRefId) get() Value {
	return p.base.runtime.vm.getPrivateProp(valObj(p.base), p.id.name, p.id.typ, p.id.idx, p.id.isMethod)
}

func (p *privateRefId) set(value Value) {
	p.base.runtime.vm.setPrivateProp(valObj(p.base), p.id.name, p.id.typ, p.id.idx, p.id.isMethod, value)
}

func (p *privateRefId) init(value Value) {
	panic("not supported")
}

func (p *privateRefId) refname() unistring.String {
	return p.id.string()
}

type unresolvedRef struct {
	runtime *Runtime
	name    unistring.String
}

func (r *unresolvedRef) get() Value {
	r.runtime.throwReferenceError(r.name)
	panic("Unreachable")
}

func (r *unresolvedRef) set(Value) {
	r.get()
}

func (r *unresolvedRef) init(Value) {
	r.get()
}

func (r *unresolvedRef) refname() unistring.String {
	return r.name
}

type vm struct {
	r            *Runtime
	prg          *Program
	pc           int
	stack        valueStack
	sp, sb, args int

	stash     *stash
	privEnv   *privateEnv
	callStack []context
	// numCapture mirrors context.numCapture for the current activation.
	numCapture int32
	iterStack  []iterStackItem
	refStack   []ref
	tryStack   []tryFrame
	newTarget  Value
	result     Value

	// fusedTmp holds the in-flight products of fused (a*b)+/-X instructions of the
	// current activation. It is saved/restored with the context and reset on
	// every pushCtx, so each activation owns its slice. fusedSpare recycles the
	// slice of a finished activation for the next one (contents are stale by
	// design: _mulToTmp always writes a slot before its combine reads it).
	fusedTmp   []Value
	fusedSpare []Value
	// numericRegs is scratch space for a bounded pure expression. Blocks do
	// not call JS after their guards pass, so this window needs no context swap.
	numericRegs [numericBlockRegisters]float64
	// slotGen runs parallel to fusedTmp and records, per index, the
	// activation epoch that last wrote a numeric local slot there
	// (Issue #21 PR-2). Entries from other epochs read as undefined,
	// which is how slots are initialised without an entry instruction.
	slotGen   []uint32
	slotSpare []uint32
	// fusedPool and genPool recycle the tmp slices of finished
	// activations as a stack, so deep recursion does not allocate a
	// fresh slice per call level (a single spare only covers
	// sibling calls). Contents are stale by design, as with
	// fusedSpare.
	fusedPool [][]Value
	genPool   [][]uint32
	slotEpoch uint32
	// slotEpochNext is a monotonic allocator for activation epochs.
	// It is deliberately NOT saved or restored with contexts: epochs
	// restored per activation would repeat across sibling calls,
	// whose slot slices are recycled through slotSpare.
	slotEpochNext uint32

	maxCallStackSize int

	stashAllocs int

	// Pending stashes (Issue #216): a stash created by enterFunc or
	// enterBlock first lives in pendHdrs/pendVals (no allocation) and is
	// copied to the heap only when something that can outlive its
	// activation stores it (see heapStash). Slots are used as a stack:
	// pendH/pendV are the tops, pendStart[i] is the pendVals offset of
	// slot i. The buffers are allocated once and never move, so pointers
	// to a slot stay valid until the slot is released.
	pendHdrs  []stash
	pendVals  []Value
	pendStart []int32
	pendH     int32
	pendV     int32
	// stashPending counts stashes created pending; stashCoAllocs counts
	// materialisations that shared the allocation of a function object.
	stashPending  int
	stashCoAllocs int

	interrupted   uint32
	interruptVal  interface{}
	interruptLock sync.Mutex

	// interruptUnwind is the InterruptedError currently unwinding
	// through 'finally' blocks, or nil. While it is set, the interrupt
	// flag is cleared so the finally blocks can execute; a second
	// Interrupt during the unwinding abandons the finally blocks and
	// panics immediately, so a finally block cannot keep a job alive
	// forever against a persistent host watchdog.
	interruptUnwind *InterruptedError

	// interruptSoft is the soft (catchable) interrupt currently in flight.
	interruptSoft *InterruptedError
	// interruptCatchableUsed is set once a soft interrupt has been
	// delivered since the last stage reset.
	interruptCatchableUsed bool
	// interruptRequest is the pending request kind recorded by the
	// Interrupt* entry points: 0 none, 1 catchable, 2 hard. Guarded by
	// interruptLock.
	interruptRequest int
	// interruptCatchableCount is the number of InterruptCatchable calls
	// since the last stage reset, including ones not yet delivered (a
	// job stuck in a native call can accumulate several stage requests
	// before the next safepoint; they must not collapse into a single
	// soft delivery). Guarded by interruptLock.
	interruptCatchableCount int

	curAsyncRunner *asyncRunner

	profTracker *profTracker
}

type instruction interface {
	exec(*vm)
}

func intToValue(i int64) Value {
	if i >= -maxInt && i <= maxInt {
		return valIntRaw(i)
	}
	return valFloatRaw(float64(i))
}

func floatToInt(f float64) (result int64, ok bool) {
	// NaN fails every comparison and +/-Inf fall outside the range.
	if f >= -maxInt && f <= maxInt {
		if f == 0 {
			if math.Signbit(f) {
				return 0, false
			}
			return 0, true
		}
		if i := int64(f); float64(i) == f {
			return i, true
		}
	}
	return 0, false
}

func floatToValue(f float64) (result Value) {
	if i, ok := floatToInt(f); ok {
		return intToValue(i)
	}
	switch {
	case f == 0:
		return _negativeZero
	case math.IsNaN(f):
		return _NaN
	case math.IsInf(f, 1):
		return _positiveInf
	case math.IsInf(f, -1):
		return _negativeInf
	}
	return valFloatRaw(f)
}

func toNumeric(value Value) Value {
	switch kindOf(value) {
	case kindInt, kindBigInt:
		return value
	case kindFloat:
		f, _ := asFloat(value)
		return floatToValue(f)
	case kindObject:
		o, _ := asObject(value)
		primValue := o.toPrimitiveNumber()
		if bigint, ok := asBigInt(primValue); ok {
			return valBig(bigint)
		}
		return primValue.ToNumber()
	}
	return value.ToNumber()
}

func (s *valueStack) expand(idx int) {
	if idx < len(*s) {
		return
	}
	idx++
	if idx < cap(*s) {
		*s = (*s)[:idx]
	} else {
		var newCap int
		if idx < 1024 {
			newCap = idx * 2
		} else {
			newCap = (idx + 1025) &^ 1023
		}
		n := make([]Value, idx, newCap)
		copy(n, *s)
		*s = n
	}
}

func stashObjHas(obj *Object, name unistring.String) bool {
	if obj.self.hasPropertyStr(name) {
		if unscopables, ok := asObject(obj.self.getSym(SymUnscopables, Value{})); ok {
			if b := unscopables.self.getStr(name, Value{}); !isEmptyValue(b) {
				return !b.ToBoolean()
			}
		}
		return true
	}
	return false
}

func (s *stash) isVariable() bool {
	return s.funcType != funcNone
}

func (s *stash) initByIdx(idx uint32, v Value) {
	if s.obj != nil {
		panic("Attempt to init by idx into an object scope")
	}
	s.values[idx] = v
}

func (s *stash) initByName(name unistring.String, v Value) {
	if idx, exists := s.names[name]; exists {
		s.values[idx&^maskTyp] = v
	} else {
		panic(referenceError(fmt.Sprintf("%s is not defined", name)))
	}
}

func (s *stash) getByIdx(idx uint32) Value {
	return s.values[idx]
}

// getByName resolves a binding by name. For object stashes (i.e. the object of a 'with' statement)
// it implements the Object Environment Record's GetBindingValue(N, S) semantics: the binding could
// have been deleted by a Symbol.unscopables getter, in which case if strict is true a
// ReferenceError is thrown, otherwise undefined is returned.
func (s *stash) getByName(name unistring.String, strict bool) (v Value, exists bool) {
	if s.obj != nil {
		if stashObjHas(s.obj, name) {
			// GetBindingValue(N, S): the binding could have been deleted by a Symbol.unscopables getter
			if v, exists := s.obj.self.hasAndGetStr(name, Value{}); exists {
				return v, true
			}
			if strict {
				panic(s.obj.runtime.newReferenceError(name))
			}
			return _undefined, true
		}
		return Value{}, false
	}
	if idx, exists := s.names[name]; exists {
		v := s.values[idx&^maskTyp]
		if isEmptyValue(v) {
			if idx&maskVar == 0 {
				panic(errAccessBeforeInit)
			} else {
				v = _undefined
			}
		} else if idx&maskIndirect != 0 {
			var f func(*vm) Value
			_ = s.vm.r.ExportTo(v, &f)
			v = f(s.vm)
		}
		return v, true
	}
	return Value{}, false
}

func (s *stash) getRefByName(name unistring.String, strict bool) ref {
	if obj := s.obj; obj != nil {
		if stashObjHas(obj, name) {
			return &objEnvRef{
				base:   obj,
				name:   name,
				strict: strict,
			}
		}
	} else {
		if idx, exists := s.names[name]; exists {
			if idx&maskVar == 0 {
				if idx&maskConst == 0 {
					return &stashRefLex{
						stashRef: stashRef{
							n:   name,
							v:   &s.values,
							idx: int(idx &^ maskTyp),
						},
					}
				} else {
					return &stashRefConst{
						stashRefLex: stashRefLex{
							stashRef: stashRef{
								n:   name,
								v:   &s.values,
								idx: int(idx &^ maskTyp),
							},
						},
						strictConst: strict || (idx&maskStrict != 0),
					}
				}
			} else {
				return &stashRef{
					n:   name,
					v:   &s.values,
					idx: int(idx &^ maskTyp),
				}
			}
		}
	}
	return nil
}

func (s *stash) createBinding(name unistring.String, deletable bool) {
	if s.names == nil {
		s.names = make(map[unistring.String]uint32)
	}
	if _, exists := s.names[name]; !exists {
		idx := uint32(len(s.names)) | maskVar
		if deletable {
			idx |= maskDeletable
		}
		s.names[name] = idx
		s.values = append(s.values, _undefined)
		s.syncFwd()
	}
}

// syncFwd propagates a grown binding set of a materialised pending stash to its heap copy. Pending
// stashes are only created for scopes without names, so this is purely defensive.
func (s *stash) syncFwd() {
	if f := s.fwd; f != nil && f != s && f != stashClean {
		f.values, f.names = s.values, s.names
	}
}

func (s *stash) createLexBinding(name unistring.String, isConst bool) {
	if s.names == nil {
		s.names = make(map[unistring.String]uint32)
	}
	if _, exists := s.names[name]; !exists {
		idx := uint32(len(s.names))
		if isConst {
			idx |= maskConst | maskStrict
		}
		s.names[name] = idx
		s.values = append(s.values, Value{})
		s.syncFwd()
	}
}

func (s *stash) deleteBinding(name unistring.String) {
	delete(s.names, name)
}

func (vm *vm) newStash() {
	vm.stash = &stash{
		outer: vm.stash,
		vm:    vm, // NOTE(@mstoykov): it will be nice if we do not have cyclic dependency
	}
	vm.stashAllocs++
}

// newStashValues is newStash followed by stash.values = make([]Value, n), with the stash and a small values
// array in one allocation.
func (vm *vm) newStashValues(n uint32) {
	s := allocStash(n)
	s.outer = vm.stash
	s.vm = vm
	vm.stash = s
	vm.stashAllocs++
}

const (
	pendMaxHdrs = 128
	pendMaxVals = 1024
)

// newPendingStash is newStashValues for a scope without names (Issue #216): the stash is created in the
// next vm.pendHdrs slot with its values in vm.pendVals, without allocating. It behaves like an ordinary
// stash while its activation runs. Whatever may outlive the activation (function objects, suspended
// generators, mapped arguments) must store heapStash(s) instead of s; the slot is released by leaveBlock,
// by popCtx (context.pendMark) or by handleThrow (tryFrame.pendMark). It reports false, creating nothing,
// when the buffers are exhausted or the code belongs to a module (whose export getters keep the
// module scope).
func (vm *vm) newPendingStash(n uint32) bool {
	h, v := vm.pendH, vm.pendV
	if h >= pendMaxHdrs || int(v)+int(n) > pendMaxVals {
		return false
	}
	if _, isModule := vm.prg.scriptOrModule.(*SourceTextModuleRecord); isModule {
		return false
	}
	if vm.pendHdrs == nil {
		vm.pendHdrs = make([]stash, pendMaxHdrs)
		vm.pendVals = make([]Value, pendMaxVals)
		vm.pendStart = make([]int32, pendMaxHdrs)
	}
	end := v + int32(n)
	vals := vm.pendVals[v:end:end]
	for i := range vals {
		vals[i] = Value{}
	}
	s := &vm.pendHdrs[h]
	*s = stash{
		values: vals,
		outer:  vm.stash,
		vm:     vm,
		slot:   h,
	}
	s.fwd = s
	vm.pendStart[h] = v
	vm.pendH, vm.pendV = h+1, end
	vm.stash = s
	vm.stashPending++
	return true
}

// pendRelease releases the pending stash slots from h up. All stashes in them must be dead.
func (vm *vm) pendRelease(h int32) {
	if h < vm.pendH {
		vm.pendV = vm.pendStart[h]
		vm.pendH = h
	}
}

// captureStash returns vm.stash in a form that may be stored in an object outliving the activation.
func (vm *vm) captureStash() *stash {
	if vm.pendH == 0 {
		return vm.stash
	}
	return vm.heapStash(vm.stash, nil)
}

// heapStash returns a stash equivalent to s that neither is nor reaches (through outer) a pending stash,
// materialising pending stashes on the way. A pending stash is copied into into (which must have
// len(s.values) values) or into a new allocation; from then on the pending stash's values alias the
// copy's, so the running activation, which keeps using the pending stash, and the holders of the copy
// share every binding. A materialised pending stash always returns the same copy.
func (vm *vm) heapStash(s, into *stash) *stash {
	if s == nil {
		return nil
	}
	switch f := s.fwd; f {
	case stashClean:
		return s
	case nil:
		if o := s.outer; o != nil {
			if no := vm.heapStash(o, nil); no != o {
				s.outer = no
			}
		}
		s.fwd = stashClean
		return s
	case s:
		n := into
		if n == nil {
			n = allocStash(uint32(len(s.values)))
			vm.stashAllocs++
		} else {
			vm.stashCoAllocs++
		}
		copy(n.values, s.values)
		n.extraArgs, n.names, n.obj, n.funcType, n.vm = s.extraArgs, s.names, s.obj, s.funcType, s.vm
		n.outer = vm.heapStash(s.outer, nil)
		n.fwd = stashClean
		s.values = n.values
		s.fwd = n
		return n
	default:
		return f
	}
}

// pendFixRef re-points a reference to the values of a pending stash at the materialised copy.
func (vm *vm) pendFixRef(r ref) {
	var p **[]Value
	switch r := r.(type) {
	case *stashRef:
		p = &r.v
	case *stashRefLex:
		p = &r.v
	case *stashRefConst:
		p = &r.v
	case *thisRef:
		p = &r.v
	default:
		return
	}
	for i := int32(0); i < vm.pendH; i++ {
		h := &vm.pendHdrs[i]
		if *p == &h.values {
			*p = &vm.heapStash(h, nil).values
			return
		}
	}
}

// stashInlN holds a stash together with the storage for its values. The values slice is capped at its
// length, so growing it (see stash.createBinding) moves it to its own array as before.
type stashInl1 struct {
	s stash
	v [1]Value
}

type stashInl2 struct {
	s stash
	v [2]Value
}

type stashInl3 struct {
	s stash
	v [3]Value
}

type stashInl4 struct {
	s stash
	v [4]Value
}

type stashInl6 struct {
	s stash
	v [6]Value
}

type stashInl8 struct {
	s stash
	v [8]Value
}

// allocStash returns a new stash with n zeroed values. Up to 8 values share the stash's allocation.
func allocStash(n uint32) *stash {
	switch {
	case n == 0:
		return &stash{values: make([]Value, 0)}
	case n == 1:
		p := new(stashInl1)
		p.s.values = p.v[:n:n]
		return &p.s
	case n == 2:
		p := new(stashInl2)
		p.s.values = p.v[:n:n]
		return &p.s
	case n == 3:
		p := new(stashInl3)
		p.s.values = p.v[:n:n]
		return &p.s
	case n == 4:
		p := new(stashInl4)
		p.s.values = p.v[:n:n]
		return &p.s
	case n <= 6:
		p := new(stashInl6)
		p.s.values = p.v[:n:n]
		return &p.s
	case n <= 8:
		p := new(stashInl8)
		p.s.values = p.v[:n:n]
		return &p.s
	}
	return &stash{values: make([]Value, n)}
}

func (vm *vm) init() {
	vm.sb = -1
	vm.stash = &vm.r.global.stash
	vm.maxCallStackSize = math.MaxInt32
}

func (vm *vm) halted() bool {
	if vm.prg == nil {
		// A nil program means there is no JS program to execute. This is used
		// during native calls, after a generator has returned, and after the
		// top-level program has finished.
		return true
	}
	pc := vm.pc
	return pc < 0 || pc >= len(vm.prg.code)
}

func (vm *vm) run() {
	if vm.profTracker != nil && !vm.runWithProfiler() {
		return
	}
	count := 0
	interrupted := false
	for {
		if count == 0 {
			if atomic.LoadInt32(&globalProfiler.enabled) == 1 && !vm.runWithProfiler() {
				return
			}
			count = 100
		} else {
			count--
		}
		if interrupted = atomic.LoadUint32(&vm.interrupted) != 0; interrupted {
			break
		}
		pc := vm.pc
		if pc < 0 || pc >= len(vm.prg.code) {
			break
		}
		if opcountEnabled {
			countOp(vm.prg.code[pc])
		}
		vm.prg.code[pc].exec(vm)
	}

	if interrupted {
		panic(vm.makeInterruptError())
	}
}

// makeInterruptError builds the InterruptedError for a detected
// interrupt and selects its stage:
//   - fatal: an interrupt is detected while a hard interrupt is already
//     unwinding; the state is cleared and the panic abandons the
//     finally blocks still running.
//   - soft: the first InterruptCatchable of a job; the error carries a
//     catchable JS Error in jsValue and is tracked in vm.interruptSoft.
//   - hard: anything else; the error is recorded in vm.interruptUnwind
//     so handleThrow propagates it through 'finally' blocks only.
//
// A catchable request is only delivered soft when it is the job's
// first: if several InterruptCatchable calls accumulated before this
// safepoint (a job stuck in a native call while the host's staged
// timers kept firing), the delivery is hard directly, so accumulated
// stages are not lost. The interrupt flag is cleared while holding
// interruptLock so a concurrent Interrupt* call cannot have its flag
// wiped by this delivery.
func (vm *vm) makeInterruptError() *InterruptedError {
	vm.interruptLock.Lock()
	req := vm.interruptRequest
	vm.interruptRequest = 0
	count := vm.interruptCatchableCount
	vm.interruptCatchableCount = 0
	val := vm.interruptVal
	v := &InterruptedError{
		iface: val,
	}
	v.stack = vm.captureStack(nil, 0)
	if vm.interruptUnwind == nil {
		// Fatal deliveries keep the flag set so the abort continues
		// to be detected if a Go boundary recovers it and an outer
		// segment resumes; leaveAbrupt/ClearInterrupt clear it.
		atomic.StoreUint32(&vm.interrupted, 0)
	}
	vm.interruptLock.Unlock()
	if vm.interruptUnwind != nil {
		vm.interruptUnwind = nil
		vm.interruptSoft = nil
		return v
	}
	if req == 1 && !vm.interruptCatchableUsed && count <= 1 {
		vm.interruptCatchableUsed = true
		vm.interruptSoft = v
		v.jsValue = vm.r.newError(vm.r.getError(), fmt.Sprint(val))
		if o, ok := asObject(v.jsValue); ok {
			if eo, ok := o.self.(*errorObject); ok {
				// Define the name as an own data property directly:
				// [[Set]] could run a page-installed setter while the
				// interrupt is being constructed.
				eo._putProp("name", vm.r.ToValue("InterruptError"), true, false, true)
			}
		}
		return v
	}
	vm.interruptSoft = nil
	vm.interruptUnwind = v
	return v
}

func (vm *vm) runWithProfiler() bool {
	pt := vm.profTracker
	if pt == nil {
		pt = globalProfiler.p.registerVm()
		vm.profTracker = pt
		defer func() {
			atomic.StoreInt32(&vm.profTracker.finished, 1)
			vm.profTracker = nil
		}()
	}
	interrupted := false
	for {
		if interrupted = atomic.LoadUint32(&vm.interrupted) != 0; interrupted {
			return true
		}
		pc := vm.pc
		if pc < 0 || pc >= len(vm.prg.code) {
			break
		}
		if opcountEnabled {
			countOp(vm.prg.code[pc])
		}
		vm.prg.code[pc].exec(vm)
		req := atomic.LoadInt32(&pt.req)
		if req == profReqStop {
			return true
		}
		if req == profReqDoSample {
			pt.stop = time.Now()

			pt.numFrames = len(vm.r.CaptureCallStack(len(pt.frames), pt.frames[:0]))
			pt.frames[0].pc = pc
			atomic.StoreInt32(&pt.req, profReqSampleReady)
		}
	}

	return false
}

func (vm *vm) Interrupt(v interface{}) {
	vm.interruptLock.Lock()
	vm.interruptVal = v
	vm.interruptRequest = 2
	atomic.StoreUint32(&vm.interrupted, 1)
	vm.interruptLock.Unlock()
}

func (vm *vm) InterruptCatchable(v interface{}) {
	vm.interruptLock.Lock()
	vm.interruptCatchableCount++
	if vm.interruptRequest != 2 {
		vm.interruptVal = v
		vm.interruptRequest = 1
	}
	atomic.StoreUint32(&vm.interrupted, 1)
	vm.interruptLock.Unlock()
}

func (vm *vm) ClearInterrupt() {
	vm.interruptLock.Lock()
	atomic.StoreUint32(&vm.interrupted, 0)
	vm.resetInterruptStagesLocked()
	vm.interruptLock.Unlock()
}

// resetInterruptStages clears the staged-escalation state (not the
// interrupt flag). If an interrupt request is still pending (the flag
// is set), it belongs to the next run and keeps its kind and count, so
// the reset is skipped.
func (vm *vm) resetInterruptStages() {
	if atomic.LoadUint32(&vm.interrupted) != 0 {
		return
	}
	vm.interruptLock.Lock()
	vm.resetInterruptStagesLocked()
	vm.interruptLock.Unlock()
}

// resetInterruptStagesLocked clears the staged-escalation state; the
// caller must hold interruptLock.
func (vm *vm) resetInterruptStagesLocked() {
	vm.interruptRequest = 0
	vm.interruptCatchableCount = 0
	vm.interruptSoft = nil
	vm.interruptUnwind = nil
	vm.interruptCatchableUsed = false
}

func getFuncName(stack []Value, sb int) unistring.String {
	if sb > 0 {
		if f, ok := asObject(stack[sb-1]); ok {
			if _, isProxy := f.self.(*proxyObject); isProxy {
				return "proxy"
			}
			return nilSafe(f.self.getStr("name", Value{})).string()
		}
	}
	return ""
}

func (vm *vm) captureStack(stack []StackFrame, ctxOffset int) []StackFrame {
	// Unroll the context stack
	if vm.prg != nil || vm.sb > 0 {
		var funcName unistring.String
		if vm.prg != nil {
			funcName = vm.prg.funcName
		} else {
			funcName = getFuncName(vm.stack, vm.sb)
		}
		stack = append(stack, StackFrame{prg: vm.prg, pc: vm.pc, funcName: funcName})
	}
	for i := len(vm.callStack) - 1; i > ctxOffset-1; i-- {
		frame := &vm.callStack[i]
		if frame.prg != nil || frame.sb > 0 {
			var funcName unistring.String
			if prg := frame.prg; prg != nil {
				funcName = prg.funcName
			} else {
				funcName = getFuncName(vm.stack, frame.sb)
			}
			stack = append(stack, StackFrame{prg: vm.callStack[i].prg, pc: frame.pc, funcName: funcName})
		}
	}
	if ctxOffset == 0 && vm.curAsyncRunner != nil {
		stack = vm.captureAsyncStack(stack, vm.curAsyncRunner)
	}
	return stack
}

func (vm *vm) captureAsyncStack(stack []StackFrame, runner *asyncRunner) []StackFrame {
	if promise, _ := runner.promiseCap.promise.self.(*Promise); promise != nil {
		if len(promise.fulfillReactions) == 1 {
			if r := promise.fulfillReactions[0].asyncRunner; r != nil {
				ctx := &r.gen.ctx
				if ctx.prg != nil || ctx.sb > 0 {
					var funcName unistring.String
					if prg := ctx.prg; prg != nil {
						funcName = prg.funcName
					} else {
						funcName = getFuncName(ctx.stack, 1)
					}
					stack = append(stack, StackFrame{prg: ctx.prg, pc: ctx.pc, funcName: funcName})
				}
				stack = vm.captureAsyncStack(stack, r)
			}
		}
	}

	return stack
}

func (vm *vm) pushTryFrame(catchPos, finallyPos int32) {
	vm.tryStack = append(vm.tryStack, tryFrame{
		callStackLen: uint32(len(vm.callStack)),
		iterLen:      uint32(len(vm.iterStack)),
		refLen:       uint32(len(vm.refStack)),
		pendMark:     uint32(vm.pendH) + 1,
		sp:           int32(vm.sp),
		stash:        vm.stash,
		privEnv:      vm.privEnv,
		catchPos:     catchPos,
		finallyPos:   finallyPos,
		finallyRet:   -1,
	})
}

func (vm *vm) popTryFrame() {
	vm.tryStack = vm.tryStack[:len(vm.tryStack)-1]
}

func (vm *vm) restoreStacks(iterLen, refLen uint32) (ex *Exception) {
	// Restore other stacks
	iterTail := vm.iterStack[iterLen:]
	for i := len(iterTail) - 1; i >= 0; i-- {
		if iter := iterTail[i].iter; iter != nil {
			ex1 := vm.try(func() {
				iter.returnIter()
			})
			if ex1 != nil && ex == nil {
				ex = ex1
			}
		}
		iterTail[i] = iterStackItem{}
	}
	vm.iterStack = vm.iterStack[:iterLen]
	refTail := vm.refStack[refLen:]
	for i := range refTail {
		refTail[i] = nil
	}
	vm.refStack = vm.refStack[:refLen]
	return
}

func (vm *vm) handleThrow(arg interface{}) *Exception {
	ex := vm.exceptionFromValue(arg)
	// An interrupt panic (fatal stage) also arrives here with
	// ex == nil; it must not be mistaken for an exception thrown
	// from a 'finally' block by the supersede checks below.
	_, incomingIsInterrupt := arg.(*InterruptedError)
	for len(vm.tryStack) > 0 {
		tf := &vm.tryStack[len(vm.tryStack)-1]
		if tf.exception != nil && tf.exception.interrupt != nil && !incomingIsInterrupt && (ex == nil || ex != tf.exception) {
			// A new exception (or another uncatchable error) thrown
			// from inside a 'finally' block must not cancel a hard
			// interrupt: a host abort is not a JS exception, so the
			// new exception is discarded and the interrupt keeps
			// unwinding. (For ordinary exceptions, and for soft
			// interrupts, a finally-thrown exception supersedes as
			// usual.) interruptUnwind stays set.
			ex = tf.exception
			tf.exception = nil
		}
		if tf.exception != nil && tf.exception.soft != nil && (ex == nil || ex.soft != tf.exception.soft) {
			// The soft unwinding is over (superseded); the
			// "already delivered" fact stays in interruptCatchableUsed.
			vm.interruptSoft = nil
		}
		if tf.catchPos == -1 && tf.finallyPos == -1 || ex == nil && tf.catchPos != tryPanicMarker && tf.catchPos != tryGenMarker {
			tf.exception = nil
			vm.popTryFrame()
			continue
		}
		if ex != nil && ex.interrupt != nil && tf.catchPos != tryPanicMarker && tf.catchPos != tryGenMarker && tf.finallyPos < 0 {
			// A catch-only frame: an interrupt is never caught, so
			// skip the frame without entering the catch block.
			tf.exception = nil
			vm.popTryFrame()
			continue
		}
		if int(tf.callStackLen) < len(vm.callStack) {
			ctx := &vm.callStack[tf.callStackLen]
			vm.prg, vm.newTarget, vm.result, vm.pc, vm.sb, vm.args = ctx.prg, ctx.newTarget, ctx.result, ctx.pc, ctx.sb, ctx.args
			vm.fusedTmp = ctx.fusedTmp
			vm.slotGen, vm.slotEpoch = ctx.slotGen, ctx.slotEpoch
			// A saved context's numCapture was armed by the very call
			// this exception aborted, so it must not survive.
			vm.numCapture = 0
			vm.callStack = vm.callStack[:tf.callStackLen]
		}
		vm.sp = int(tf.sp)
		vm.stash = tf.stash
		if m := tf.pendMark; m != 0 {
			vm.pendRelease(int32(m - 1))
		}
		vm.privEnv = tf.privEnv
		_ = vm.restoreStacks(tf.iterLen, tf.refLen)

		if tf.catchPos == tryPanicMarker || tf.catchPos == tryGenMarker {
			if ex != nil && ex.soft != nil && tf.catchPos == tryGenMarker {
				// A generator/async activation boundary: return the
				// exception to the generator machinery instead of
				// panicking, so it is converted like an ordinary
				// exception (an async function rejects its promise; a
				// generator throws into its caller, whose own
				// handleThrow continues the unwinding from there).
				// The soft interrupt is no longer in flight on this
				// side of the boundary; escalation stays armed via
				// interruptCatchableUsed. Return (not break) so the
				// post-loop tail, which surfaces a soft exception
				// that ran out of frames as an InterruptedError,
				// does not fire for this boundary.
				vm.interruptSoft = nil
				return ex
			}
			if ex != nil && ex.interrupt != nil {
				// The unwinding reached a Go boundary. Re-raise the
				// InterruptedError itself so it crosses the boundary
				// as a panic, exactly like an uncatchable exception
				// did before; an outer JS segment's handleThrow will
				// resume the finally unwinding from there. At the
				// bottom marker there is no outer segment, so the
				// unwinding state is cleared.
				if len(vm.tryStack) <= 1 {
					vm.interruptUnwind = nil
				}
				panic(ex.interrupt)
			}
			if ex != nil && ex.soft != nil {
				if len(vm.tryStack) <= 1 {
					vm.interruptSoft = nil
				}
				panic(ex.soft)
			}
			break
		}

		if tf.catchPos >= 0 && ex.interrupt == nil {
			if ex.soft != nil {
				// Delivered to a catch block: the soft interrupt is no
				// longer in flight (grace period tracked by
				// interruptCatchableUsed).
				vm.interruptSoft = nil
			}
			// exception is caught
			// The numeric expression that armed any pending capture
			// was aborted by this exception; drop it.
			vm.numCapture = 0
			vm.push(ex.val)
			vm.pc = int(tf.catchPos)
			tf.catchPos = -1
			return nil
		}
		if tf.finallyPos >= 0 {
			// no 'catch' block, but there is a 'finally' block
			vm.numCapture = 0
			tf.exception = ex
			// For an interrupt entering the finally of a
			// catch+finally statement, the catch block must not
			// become reachable again for exceptions thrown from
			// inside the finally block itself.
			tf.catchPos = -1
			vm.pc = int(tf.finallyPos)
			tf.finallyPos = -1
			tf.finallyRet = -1
			return nil
		}
	}
	if ex != nil && ex.interrupt != nil {
		// The unwinding ran out of try frames: the interrupt
		// surfaces to the Go caller as the InterruptedError itself.
		vm.interruptUnwind = nil
		panic(ex.interrupt)
	}
	if ex != nil && ex.soft != nil {
		vm.interruptSoft = nil
		panic(ex.soft)
	}
	if ex == nil {
		panic(arg)
	}
	return ex
}

// Calls to this method must be made from the run() loop and must be the last statement before 'return'.
// In all other cases exceptions must be thrown using panic().
func (vm *vm) throw(v interface{}) {
	if ex := vm.handleThrow(v); ex != nil {
		panic(ex)
	}
}

func (vm *vm) try(f func()) (ex *Exception) {
	vm.pushTryFrame(tryPanicMarker, -1)
	defer vm.popTryFrame()

	defer func() {
		if x := recover(); x != nil {
			ex = vm.handleThrow(x)
		}
	}()

	f()
	return
}

// tryCall is try() specialised for calling a job callback with a single
// argument, so the caller does not have to allocate a closure for the
// call. It is used on the promise job path, which runs once per reaction.
func (vm *vm) tryCall(cb *jobCallback, arg Value) (result Value, ex *Exception) {
	vm.pushTryFrame(tryPanicMarker, -1)
	defer vm.popTryFrame()

	defer func() {
		if x := recover(); x != nil {
			ex = vm.handleThrow(x)
		}
	}()

	if cb.obj != nil {
		call, _ := cb.obj.self.assertCallable()
		result = call(FunctionCall{This: _undefined, Arguments: []Value{arg}})
	} else {
		result = cb.callback(FunctionCall{This: _undefined, Arguments: []Value{arg}})
	}
	return
}

func (vm *vm) runTry() (ex *Exception) {
	vm.pushTryFrame(tryPanicMarker, -1)
	defer vm.popTryFrame()

	for {
		ex = vm.runTryInner()
		if ex != nil || vm.halted() {
			return
		}
	}
}

func (vm *vm) runTryInner() (ex *Exception) {
	defer func() {
		if x := recover(); x != nil {
			ex = vm.handleThrow(x)
		}
	}()

	vm.run()
	return
}

func (vm *vm) push(v Value) {
	vm.stack.expand(vm.sp)
	vm.stack[vm.sp] = v
	vm.sp++
}

func (vm *vm) pop() Value {
	vm.sp--
	return vm.stack[vm.sp]
}

func (vm *vm) peek() Value {
	return vm.stack[vm.sp-1]
}

func (vm *vm) saveCtx(ctx *context) {
	ctx.prg, ctx.stash, ctx.privEnv, ctx.newTarget, ctx.result, ctx.pc, ctx.sb, ctx.args = vm.prg, vm.stash, vm.privEnv, vm.newTarget, vm.result, vm.pc, vm.sb, vm.args
	ctx.fusedTmp = vm.fusedTmp
	ctx.slotGen, ctx.slotEpoch = vm.slotGen, vm.slotEpoch
	ctx.numCapture, vm.numCapture = vm.numCapture, 0
}

func (vm *vm) pushCtx() {
	if len(vm.callStack) > vm.maxCallStackSize {
		ex := &StackOverflowError{}
		ex.stack = vm.captureStack(nil, 0)
		panic(ex)
	}
	ctx := vm.newCtx()
	vm.saveCtx(ctx)
	ctx.slim = false
	ctx.micro = false
	vm.fusedTmp, vm.fusedSpare = vm.fusedSpare, nil
	if vm.fusedTmp == nil && len(vm.fusedPool) > 0 {
		vm.fusedTmp = vm.fusedPool[len(vm.fusedPool)-1]
		vm.fusedPool = vm.fusedPool[:len(vm.fusedPool)-1]
	}
	vm.slotGen, vm.slotSpare = vm.slotSpare, nil
	if vm.slotGen == nil && len(vm.genPool) > 0 {
		vm.slotGen = vm.genPool[len(vm.genPool)-1]
		vm.genPool = vm.genPool[:len(vm.genPool)-1]
	}
	vm.slotEpochNext++
	if vm.slotEpochNext == 0 {
		// Wrapped around: no live generation tag may survive, or a
		// recycled epoch could alias a stale slot.
		vm.slotEpochNext = 1
		for i := range vm.slotGen {
			vm.slotGen[i] = 0
		}
		for i := range vm.slotSpare {
			vm.slotSpare[i] = 0
		}
		for _, g := range vm.genPool {
			for i := range g {
				g[i] = 0
			}
		}
	}
	vm.slotEpoch = vm.slotEpochNext
}

// pushCtxSlim is pushCtx for callees whose Program provably never
// touches fusedTmp/slotGen (Program.noNumSlots): it performs the same
// call-stack overflow check and saveCtx, but skips the fusedTmp/slotGen
// swap, the spare/pool handling and the slot epoch allocation, none of
// which the callee can observe. saveCtx/restoreCtx are unchanged, so
// popCtx's pool logic (which only pools slices that differ from the
// restored context's) and handleThrow's context restoration behave
// exactly as with a full pushCtx. A nested callee that does use slots
// performs its own full pushCtx swap on top of the caller's slices.
func (vm *vm) pushCtxSlim() {
	if len(vm.callStack) > vm.maxCallStackSize {
		ex := &StackOverflowError{}
		ex.stack = vm.captureStack(nil, 0)
		panic(ex)
	}
	ctx := vm.newCtx()
	vm.saveCtx(ctx)
	ctx.slim = true
	ctx.micro = false
}

// pushCtxMicro is pushCtxSlim further reduced, for direct calls to
// noNumSlots callees when no try frame of the caller can restore state
// from the new frame: the caller has no live try frame of its own (the
// top try frame, if any, belongs to an outer activation), and
// handleThrow only restores from the frame a try frame's callStackLen
// points at, so the fusedTmp/slotGen/slotEpoch fields of this frame are
// never read and are left unwritten. The fused state itself needs no
// saving either: a noNumSlots activation never swaps it (the slim
// invariant), so the caller's slices are still current on return.
// newTarget, result and the pending numeric capture are still saved:
// the callee may read the inherited newTarget, may clobber the
// statement-completion result, and _ret consumes the capture the
// caller armed for this call.
func (vm *vm) pushCtxMicro() {
	if len(vm.callStack) > vm.maxCallStackSize {
		ex := &StackOverflowError{}
		ex.stack = vm.captureStack(nil, 0)
		panic(ex)
	}
	ctx := vm.newCtx()
	ctx.prg, ctx.stash, ctx.privEnv, ctx.newTarget, ctx.result, ctx.pc, ctx.sb, ctx.args = vm.prg, vm.stash, vm.privEnv, vm.newTarget, vm.result, vm.pc, vm.sb, vm.args
	ctx.numCapture, vm.numCapture = vm.numCapture, 0
	ctx.slim = false
	ctx.micro = true
}

// canPushCtxMicro reports whether a direct call made now may use a
// micro context: no try frame of the current activation is live. Try
// frames are pushed with the call stack length of their activation, so
// if any live try frame pointed at the frame about to be pushed, the
// top one does too.
func (vm *vm) canPushCtxMicro() bool {
	n := len(vm.tryStack)
	return n == 0 || vm.tryStack[n-1].callStackLen != uint32(len(vm.callStack))
}

// newCtx appends a frame to the call stack and returns it. Its fields are
// stale: the caller must fill every one (saveCtx and slim), which avoids
// zeroing the frame first only to overwrite it (Issue #90 round 24).
func (vm *vm) newCtx() *context {
	n := len(vm.callStack)
	if n < cap(vm.callStack) {
		vm.callStack = vm.callStack[:n+1]
	} else {
		vm.callStack = append(vm.callStack, context{})
	}
	ctx := &vm.callStack[n]
	ctx.pendMark = vm.pendH + 1
	return ctx
}

func (vm *vm) restoreCtx(ctx *context) {
	vm.prg, vm.stash, vm.privEnv, vm.newTarget, vm.result, vm.pc, vm.sb, vm.args = ctx.prg, ctx.stash, ctx.privEnv, ctx.newTarget, ctx.result, ctx.pc, ctx.sb, ctx.args
	vm.fusedTmp = ctx.fusedTmp
	vm.slotGen, vm.slotEpoch = ctx.slotGen, ctx.slotEpoch
	vm.numCapture, ctx.numCapture = ctx.numCapture, 0
}

func (vm *vm) popCtx() {
	l := len(vm.callStack) - 1
	ctx := &vm.callStack[l]
	if m := ctx.pendMark; m != 0 {
		// The finished activation's pending stashes are dead (anything
		// that kept one received its heap copy).
		vm.pendRelease(m - 1)
	}
	if ctx.micro {
		// Micro frame (pushCtxMicro): restore only the saved fields.
		// The fused state was never swapped, and numCapture returns the
		// capture armed by the caller, for _ret to consume.
		vm.prg, vm.stash, vm.privEnv, vm.newTarget, vm.result, vm.pc, vm.sb, vm.args = ctx.prg, ctx.stash, ctx.privEnv, ctx.newTarget, ctx.result, ctx.pc, ctx.sb, ctx.args
		vm.numCapture = ctx.numCapture
		// Clear the frame so the finished activation's references are
		// not retained in the call stack's spare capacity (the slim
		// and full paths below clear theirs the same way).
		if ctx.prg != nil {
			*ctx = context{}
		}
		vm.callStack = vm.callStack[:l]
		return
	}
	if ctx.slim {
		// Slim frame (pushCtxSlim): the finished activation never
		// swapped fusedTmp/slotGen, so the current slices are the
		// caller's own and there is nothing to pool. restoreCtx still
		// runs so all other context fields are restored as usual.
		vm.restoreCtx(ctx)
		if ctx.prg != nil {
			*ctx = context{}
		}
		vm.callStack = vm.callStack[:l]
		return
	}
	spare := vm.fusedTmp
	spareGen := vm.slotGen
	vm.restoreCtx(ctx)
	// The finished activation's slices go back to the pool (bounded
	// to keep worst-case memory in check), unless the restored
	// context references the same slice.
	if spare != nil && (len(vm.fusedTmp) == 0 || len(spare) == 0 || &spare[0] != &vm.fusedTmp[0]) {
		if len(vm.fusedPool) < 1024 {
			vm.fusedPool = append(vm.fusedPool, spare)
		} else {
			vm.fusedSpare = spare
		}
	}
	if spareGen != nil && (len(vm.slotGen) == 0 || len(spareGen) == 0 || &spareGen[0] != &vm.slotGen[0]) {
		if len(vm.genPool) < 1024 {
			vm.genPool = append(vm.genPool, spareGen)
		} else {
			vm.slotSpare = spareGen
		}
	}

	if ctx.prg != nil {
		*ctx = context{}
	}

	vm.callStack = vm.callStack[:l]
}

func (vm *vm) toCallee(v Value) *Object {
	if obj, ok := asObject(v); ok {
		return obj
	}
	if v.kind() == kindUnresolved {
		if isMemberUnresolved(v) {
			panic(vm.r.NewTypeError("Object has no member '%s'", asUnresolvedPtr(v).ref))
		}
		asUnresolvedPtr(v).throw()
		panic("Unreachable")
	}
	panic(vm.r.NewTypeError("Value is not an object: %s", v.toString()))
}

type loadVal struct {
	v Value
}

func (l loadVal) exec(vm *vm) {
	vm.push(l.v)
	vm.pc++
}

type _loadUndef struct{}

var loadUndef _loadUndef

func (_loadUndef) exec(vm *vm) {
	vm.push(_undefined)
	vm.pc++
}

type _loadNil struct{}

var loadNil _loadNil

func (_loadNil) exec(vm *vm) {
	vm.push(Value{})
	vm.pc++
}

type _saveResult struct{}

var saveResult _saveResult

func (_saveResult) exec(vm *vm) {
	vm.sp--
	vm.result = vm.stack[vm.sp]
	vm.pc++
}

type _loadResult struct{}

var loadResult _loadResult

func (_loadResult) exec(vm *vm) {
	vm.push(vm.result)
	vm.pc++
}

type _clearResult struct{}

var clearResult _clearResult

func (_clearResult) exec(vm *vm) {
	vm.result = _undefined
	vm.pc++
}

type _loadGlobalObject struct{}

var loadGlobalObject _loadGlobalObject

func (_loadGlobalObject) exec(vm *vm) {
	vm.push(valObj(vm.r.globalObject))
	vm.pc++
}

type loadStack int

func (l loadStack) exec(vm *vm) {
	// l > 0 -- var<l-1>
	// l == 0 -- this

	if l > 0 {
		vm.push(nilSafe(vm.stack[vm.sb+vm.args+int(l)]))
	} else {
		vm.push(vm.stack[vm.sb])
	}
	vm.pc++
}

type loadStack1 int

func (l loadStack1) exec(vm *vm) {
	// args are in stash
	// l > 0 -- var<l-1>
	// l == 0 -- this

	if l > 0 {
		vm.push(nilSafe(vm.stack[vm.sb+int(l)]))
	} else {
		vm.push(vm.stack[vm.sb])
	}
	vm.pc++
}

type loadStackLex int

func (l loadStackLex) exec(vm *vm) {
	// l < 0 -- arg<-l-1>
	// l > 0 -- var<l-1>
	// l == 0 -- this
	var p *Value
	if l <= 0 {
		arg := int(-l)
		if arg > vm.args {
			vm.push(_undefined)
			vm.pc++
			return
		} else {
			p = &vm.stack[vm.sb+arg]
		}
	} else {
		p = &vm.stack[vm.sb+vm.args+int(l)]
	}
	if isEmptyValue(*p) {
		vm.throw(errAccessBeforeInit)
		return
	}
	vm.push(*p)
	vm.pc++
}

type loadStack1Lex int

func (l loadStack1Lex) exec(vm *vm) {
	p := &vm.stack[vm.sb+int(l)]
	if isEmptyValue(*p) {
		vm.throw(errAccessBeforeInit)
		return
	}
	vm.push(*p)
	vm.pc++
}

type _loadCallee struct{}

var loadCallee _loadCallee

func (_loadCallee) exec(vm *vm) {
	vm.push(vm.stack[vm.sb-1])
	vm.pc++
}

func (vm *vm) storeStack(s int) {
	// l > 0 -- var<l-1>

	if s > 0 {
		vm.stack[vm.sb+vm.args+s] = vm.stack[vm.sp-1]
	} else {
		panic("Illegal stack var index")
	}
	vm.pc++
}

func (vm *vm) storeStack1(s int) {
	// args are in stash
	// l > 0 -- var<l-1>

	if s > 0 {
		vm.stack[vm.sb+s] = vm.stack[vm.sp-1]
	} else {
		panic("Illegal stack var index")
	}
	vm.pc++
}

func (vm *vm) storeStackLex(s int) {
	// l < 0 -- arg<-l-1>
	// l > 0 -- var<l-1>
	var p *Value
	if s < 0 {
		p = &vm.stack[vm.sb-s]
	} else {
		p = &vm.stack[vm.sb+vm.args+s]
	}

	if !isEmptyValue(*p) {
		*p = vm.stack[vm.sp-1]
	} else {
		panic(errAccessBeforeInit)
	}
	vm.pc++
}

func (vm *vm) storeStack1Lex(s int) {
	// args are in stash
	// s > 0 -- var<l-1>
	if s <= 0 {
		panic("Illegal stack var index")
	}
	p := &vm.stack[vm.sb+s]
	if !isEmptyValue(*p) {
		*p = vm.stack[vm.sp-1]
	} else {
		panic(errAccessBeforeInit)
	}
	vm.pc++
}

func (vm *vm) initStackValue(s int, v Value) {
	if s <= 0 {
		vm.stack[vm.sb-s] = v
	} else {
		vm.stack[vm.sb+vm.args+s] = v
	}
}

func (vm *vm) initStack(s int) {
	vm.initStackValue(s, vm.stack[vm.sp-1])
	vm.pc++
}

func (vm *vm) initStack1(s int) {
	if s <= 0 {
		panic("Illegal stack var index")
	}
	vm.stack[vm.sb+s] = vm.stack[vm.sp-1]
	vm.pc++
}

type storeStack int

func (s storeStack) exec(vm *vm) {
	vm.storeStack(int(s))
}

type storeStack1 int

func (s storeStack1) exec(vm *vm) {
	vm.storeStack1(int(s))
}

type storeStackLex int

func (s storeStackLex) exec(vm *vm) {
	vm.storeStackLex(int(s))
}

type storeStack1Lex int

func (s storeStack1Lex) exec(vm *vm) {
	vm.storeStack1Lex(int(s))
}

type initStack int

func (s initStack) exec(vm *vm) {
	vm.initStack(int(s))
}

type initStackP int

func (s initStackP) exec(vm *vm) {
	vm.initStack(int(s))
	vm.sp--
}

type initStack1 int

func (s initStack1) exec(vm *vm) {
	vm.initStack1(int(s))
}

type initStack1P int

func (s initStack1P) exec(vm *vm) {
	vm.initStack1(int(s))
	vm.sp--
}

type importNamespace struct {
	module ModuleRecord
}

func (i importNamespace) exec(vm *vm) {
	vm.push(valObj(vm.r.NamespaceObjectFor(i.module)))
	vm.pc++
}

type export struct {
	idx      uint32
	callback func(*vm, func() Value)
}

func (e export) exec(vm *vm) {
	// from loadStash
	level := int(e.idx >> 24)
	idx := uint32(e.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	e.callback(vm, func() Value {
		return stash.getByIdx(idx)
	})
	vm.pc++
}

type exportLex struct {
	idx      uint32
	callback func(*vm, func() Value)
}

func (e exportLex) exec(vm *vm) {
	// from loadStashLex
	level := int(e.idx >> 24)
	idx := uint32(e.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	e.callback(vm, func() Value {
		v := stash.getByIdx(idx)
		if isEmptyValue(v) {
			panic(errAccessBeforeInit)
		}
		return v
	})
	vm.pc++
}

type exportIndirect struct {
	callback func(*vm)
}

func (e exportIndirect) exec(vm *vm) {
	e.callback(vm)
	vm.pc++
}

type storeStackP int

func (s storeStackP) exec(vm *vm) {
	vm.storeStack(int(s))
	vm.sp--
}

type storeStack1P int

func (s storeStack1P) exec(vm *vm) {
	vm.storeStack1(int(s))
	vm.sp--
}

type storeStackLexP int

func (s storeStackLexP) exec(vm *vm) {
	vm.storeStackLex(int(s))
	vm.sp--
}

type storeStack1LexP int

func (s storeStack1LexP) exec(vm *vm) {
	vm.storeStack1Lex(int(s))
	vm.sp--
}

type _toNumber struct{}

var toNumber _toNumber

func (_toNumber) exec(vm *vm) {
	vm.stack[vm.sp-1] = toNumeric(vm.stack[vm.sp-1])
	vm.pc++
}

type _add struct{}

var add _add

func (_add) exec(vm *vm) {
	right := vm.stack[vm.sp-1]
	left := vm.stack[vm.sp-2]

	if lf, ok := asFloat(left); ok {
		if rf, ok := asFloat(right); ok {
			vm.stack[vm.sp-2] = floatToValue(lf + rf)
			vm.sp--
			vm.pc++
			return
		}
		if ri, ok := asInt(right); ok {
			vm.stack[vm.sp-2] = floatToValue(lf + float64(ri))
			vm.sp--
			vm.pc++
			return
		}
	} else if li, ok := asInt(left); ok {
		if rf, ok := asFloat(right); ok {
			vm.stack[vm.sp-2] = floatToValue(float64(li) + float64(rf))
			vm.sp--
			vm.pc++
			return
		}
	}

	vm.stack[vm.sp-2] = addValues(left, right)
	vm.sp--
	vm.pc++
}

func addValues(left, right Value) Value {
	if o, ok := asObject(left); ok {
		left = o.toPrimitive()
	}

	if o, ok := asObject(right); ok {
		right = o.toPrimitive()
	}

	var ret Value

	// asString is a kind check plus a wrap in the stage-6 representation:
	// it does not flatten *concatString, so the lazy-concat representation
	// is preserved (the pre-flip raw assertion existed because the old
	// asString flattened; measured StringConcat +111k allocs/op in stage 5a).
	leftString, isLeftString := asString(left)
	rightString, isRightString := asString(right)

	if isLeftString || isRightString {
		if !isLeftString {
			leftString = left.toString()
		}
		if !isRightString {
			rightString = right.toString()
		}
		ret = valStr(leftString.Concat(rightString))
	} else {
		if li, ok := asInt(left); ok {
			if ri, ok := asInt(right); ok {
				ret = intToValue(li + ri)
			} else if _, ok := asBigInt(right); ok {
				panic(errMixBigIntType)
			} else {
				ret = floatToValue(float64(li) + right.ToFloat())
			}
		} else if lb, ok := asBigInt(left); ok {
			if rb, ok := asBigInt(right); ok {
				ret = valBig((*valueBigInt)(new(big.Int).Add((*big.Int)(lb), (*big.Int)(rb))))
			} else {
				panic(errMixBigIntType)
			}
		} else {
			if _, ok := asBigInt(right); ok {
				panic(errMixBigIntType)
			}
			ret = floatToValue(left.ToFloat() + right.ToFloat())
		}
	}

	return ret
}

type _sub struct{}

var sub _sub

func (_sub) exec(vm *vm) {
	right := vm.stack[vm.sp-1]
	left := vm.stack[vm.sp-2]

	if l, ok := asInt(left); ok {
		if r, ok := asInt(right); ok {
			vm.sp--
			vm.stack[vm.sp-1] = intToValue(int64(l) - int64(r))
			vm.pc++
			return
		}
	}
	if lf, ok := numericFloat(left); ok {
		if rf, ok := numericFloat(right); ok {
			vm.sp--
			vm.stack[vm.sp-1] = floatToValue(lf - rf)
			vm.pc++
			return
		}
	}

	vm.sp--
	vm.stack[vm.sp-1] = subValues(left, right)
	vm.pc++
}

// numericFloat returns the float64 value of a valueInt or valueFloat.
func numericFloat(v Value) (float64, bool) {
	if i, ok := asInt(v); ok {
		return float64(i), true
	}
	if f, ok := asFloat(v); ok {
		return f, true
	}
	return 0, false
}

func subValues(left, right Value) Value {
	left = toNumeric(left)
	right = toNumeric(right)

	if li, ok := asInt(left); ok {
		if ri, ok := asInt(right); ok {
			return intToValue(li - ri)
		}
		if _, ok := asBigInt(right); ok {
			panic(errMixBigIntType)
		}
	} else if _, ok := asFloat(left); ok {
		if _, ok := asBigInt(right); ok {
			panic(errMixBigIntType)
		}
	} else if lb, ok := asBigInt(left); ok {
		if rb, ok := asBigInt(right); ok {
			return valBig((*valueBigInt)(new(big.Int).Sub((*big.Int)(lb), (*big.Int)(rb))))
		}
		panic(errMixBigIntType)
	}

	return floatToValue(left.ToFloat() - right.ToFloat())
}

type _mul struct{}

var mul _mul

func (_mul) exec(vm *vm) {
	left := vm.stack[vm.sp-2]
	right := vm.stack[vm.sp-1]

	if l, ok := asInt(left); ok {
		if r, ok := asInt(right); ok {
			vm.sp--
			vm.stack[vm.sp-1] = mulInts(valueInt(l), valueInt(r))
			vm.pc++
			return
		}
	}
	if lf, ok := numericFloat(left); ok {
		if rf, ok := numericFloat(right); ok {
			vm.sp--
			vm.stack[vm.sp-1] = floatToValue(lf * rf)
			vm.pc++
			return
		}
	}

	vm.sp--
	vm.stack[vm.sp-1] = mulValues(left, right)
	vm.pc++
}

// mulInts multiplies two valueInts with the same semantics as the generic path.
func mulInts(left, right valueInt) Value {
	if left == 0 || right == 0 {
		if (left < 0) != (right < 0) {
			return _negativeZero
		}
		return intToValue(0)
	}
	res := left * right
	// check for overflow
	if res/left == right {
		return intToValue(int64(res))
	}
	return floatToValue(float64(left) * float64(right))
}

func mulValues(left, right Value) Value {
	left = toNumeric(left)
	right = toNumeric(right)

	if li, ok := asInt(left); ok {
		if ri, ok := asInt(right); ok {
			return mulInts(valueInt(li), valueInt(ri))
		}
		if _, ok := asBigInt(right); ok {
			panic(errMixBigIntType)
		}
	} else if _, ok := asFloat(left); ok {
		if _, ok := asBigInt(right); ok {
			panic(errMixBigIntType)
		}
	} else if lb, ok := asBigInt(left); ok {
		if rb, ok := asBigInt(right); ok {
			return valBig((*valueBigInt)(new(big.Int).Mul((*big.Int)(lb), (*big.Int)(rb))))
		}
		panic(errMixBigIntType)
	}

	return floatToValue(left.ToFloat() * right.ToFloat())
}

func isIntOrFloat(v Value) bool {
	k := kindOf(v)
	return k == kindInt || k == kindFloat
}

// Fused (a*b) +/- X superinstructions. _mulToTmp multiplies the two operands on the
// stack and parks the product in vm.fusedTmp[idx]; the trailing operand(s) are then
// evaluated by ordinary code, and one of _tmpAdd/_tmpSub/_tmpAddMul/_tmpSubMul
// combines them. This keeps the generic evaluation/conversion order: a and b are
// converted before X is evaluated. Every combine step copies the tmp slot into a
// local before converting anything, because conversions can run user code.

type _mulToTmp struct {
	idx uint32
}

func (t _mulToTmp) exec(vm *vm) {
	a, b := vm.stack[vm.sp-2], vm.stack[vm.sp-1]
	vm.sp -= 2
	var res Value
	if ai, ok := asInt(a); ok {
		if bi, ok := asInt(b); ok {
			r := mulInts(valueInt(ai), valueInt(bi))
			if ri, ok := asInt(r); ok {
				res = valFloatRaw(float64(ri))
			} else {
				res = r
			}
			vm.setFusedTmp(t.idx, res)
			return
		}
	}
	if af, ok := numericFloat(a); ok {
		if bf, ok := numericFloat(b); ok {
			vm.setFusedTmp(t.idx, valFloatRaw(af*bf))
			return
		}
	}
	vm.setFusedTmp(t.idx, mulValues(a, b))
}

func (vm *vm) setFusedTmp(idx uint32, v Value) {
	if int(idx) >= len(vm.fusedTmp) {
		// Grow geometrically: an exact-size allocation per index
		// made every fresh activation pay several allocations,
		// which dominated call-heavy numeric code (BinaryTrees).
		newLen := 2 * len(vm.fusedTmp)
		if newLen < 8 {
			newLen = 8
		}
		for newLen <= int(idx) {
			newLen *= 2
		}
		n := make([]Value, newLen)
		copy(n, vm.fusedTmp)
		vm.fusedTmp = n
		g := make([]uint32, newLen)
		copy(g, vm.slotGen)
		vm.slotGen = g
	}
	vm.fusedTmp[idx] = v
	vm.pc++
}

// numSlot reads a numeric local slot (Issue #21 PR-2). A slot that the
// current activation has not written yet reads as undefined, so slots
// need no explicit initialisation even when the underlying slice is
// recycled from an earlier activation.
func (vm *vm) numSlot(abs uint32) Value {
	if int(abs) < len(vm.slotGen) && vm.slotGen[abs] == vm.slotEpoch {
		return vm.fusedTmp[abs]
	}
	return _undefined
}

func (vm *vm) setNumSlot(abs uint32, v Value) {
	vm.setFusedTmp(abs, v)
	vm.slotGen[abs] = vm.slotEpoch
}

func (vm *vm) tmpAddSub(idx uint32, sub bool) {
	t := vm.fusedTmp[idx]
	c := vm.stack[vm.sp-1]
	var res Value
	if tf, ok := asFloat(t); ok {
		if cf, ok := numericFloat(c); ok {
			if sub {
				res = floatToValue(tf - cf)
			} else {
				res = floatToValue(tf + cf)
			}
			vm.stack[vm.sp-1] = res
			vm.pc++
			return
		}
	}
	if sub {
		res = subValues(tmpValue(t), c)
	} else {
		res = addValues(tmpValue(t), c)
	}
	vm.stack[vm.sp-1] = res
	vm.pc++
}

type _tmpAdd struct {
	idx uint32
}

func (t _tmpAdd) exec(vm *vm) {
	vm.tmpAddSub(t.idx, false)
}

type _tmpSub struct {
	idx uint32
}

func (t _tmpSub) exec(vm *vm) {
	vm.tmpAddSub(t.idx, true)
}

func (vm *vm) tmpAddSubMul(idx uint32, sub bool) {
	t := vm.fusedTmp[idx]
	c, d := vm.stack[vm.sp-2], vm.stack[vm.sp-1]
	vm.sp--
	var (
		pf        float64
		pv        Value
		floatForm bool
	)
	if ci, ok := asInt(c); ok {
		if di, ok := asInt(d); ok {
			r := mulInts(valueInt(ci), valueInt(di))
			if ri, ok := asInt(r); ok {
				pf, floatForm = float64(ri), true
			} else {
				pv = r
			}
			goto combine
		}
	}
	if cf, ok := numericFloat(c); ok {
		if df, ok := numericFloat(d); ok {
			pf, floatForm = cf*df, true
			goto combine
		}
	}
	pv = mulValues(c, d)
combine:
	var res Value
	if floatForm {
		if tf, ok := asFloat(t); ok {
			if sub {
				res = floatToValue(tf - pf)
			} else {
				res = floatToValue(tf + pf)
			}
			vm.stack[vm.sp-1] = res
			vm.pc++
			return
		}
		pv = floatToValue(pf)
	}
	if sub {
		res = subValues(tmpValue(t), pv)
	} else {
		res = addValues(tmpValue(t), pv)
	}
	vm.stack[vm.sp-1] = res
	vm.pc++
}

type _tmpAddMul struct {
	idx uint32
}

func (t _tmpAddMul) exec(vm *vm) {
	vm.tmpAddSubMul(t.idx, false)
}

type _tmpSubMul struct {
	idx uint32
}

func (t _tmpSubMul) exec(vm *vm) {
	vm.tmpAddSubMul(t.idx, true)
}

type _exp struct{}

var exp _exp

func (_exp) exec(vm *vm) {
	vm.sp--
	x := vm.stack[vm.sp-1]
	y := vm.stack[vm.sp]

	x = toNumeric(x)
	y = toNumeric(y)

	var result Value
	if x, ok := asBigInt(x); ok {
		if y, ok := asBigInt(y); ok {
			if (*big.Int)(y).Cmp(big0) < 0 {
				panic(vm.r.newError(vm.r.getRangeError(), "exponent must be positive"))
			}
			result = valBig((*valueBigInt)(new(big.Int).Exp((*big.Int)(x), (*big.Int)(y), nil)))
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(y); ok {
		panic(errMixBigIntType)
	}

	result = pow(x, y)
end:
	vm.stack[vm.sp-1] = result
	vm.pc++
}

type _div struct{}

var div _div

func (_div) exec(vm *vm) {
	leftValue := vm.stack[vm.sp-2]
	rightValue := vm.stack[vm.sp-1]
	if !isIntOrFloat(leftValue) || !isIntOrFloat(rightValue) {
		leftValue = toNumeric(leftValue)
		rightValue = toNumeric(rightValue)
	}

	var (
		result      Value
		left, right float64
	)

	if left, ok := asBigInt(leftValue); ok {
		if right, ok := asBigInt(rightValue); ok {
			if (*big.Int)(right).Cmp(big0) == 0 {
				panic(vm.r.newError(vm.r.getRangeError(), "Division by zero"))
			}
			if (*big.Int)(left).CmpAbs((*big.Int)(right)) < 0 {
				result = valBig((*valueBigInt)(big0))
			} else {
				i, _ := new(big.Int).QuoRem((*big.Int)(left), (*big.Int)(right), &big.Int{})
				result = valBig((*valueBigInt)(i))
			}
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(rightValue); ok {
		panic(errMixBigIntType)
	}
	left, right = leftValue.ToFloat(), rightValue.ToFloat()

	if math.IsNaN(left) || math.IsNaN(right) {
		result = _NaN
		goto end
	}
	if math.IsInf(left, 0) && math.IsInf(right, 0) {
		result = _NaN
		goto end
	}
	if left == 0 && right == 0 {
		result = _NaN
		goto end
	}

	if math.IsInf(left, 0) {
		if math.Signbit(left) == math.Signbit(right) {
			result = _positiveInf
			goto end
		} else {
			result = _negativeInf
			goto end
		}
	}
	if math.IsInf(right, 0) {
		if math.Signbit(left) == math.Signbit(right) {
			result = _positiveZero
			goto end
		} else {
			result = _negativeZero
			goto end
		}
	}
	if right == 0 {
		if math.Signbit(left) == math.Signbit(right) {
			result = _positiveInf
			goto end
		} else {
			result = _negativeInf
			goto end
		}
	}

	result = floatToValue(left / right)

end:
	vm.sp--
	vm.stack[vm.sp-1] = result
	vm.pc++
}

type _mod struct{}

var mod _mod

func (_mod) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])

	var result Value

	if li, ok := asInt(left); ok {
		if ri, ok := asInt(right); ok {
			if ri == 0 {
				result = _NaN
				goto end
			}
			r := li % ri
			if r == 0 && li < 0 {
				result = _negativeZero
			} else {
				result = intToValue(li % ri)
			}
			goto end
		}
		if _, ok := asBigInt(right); ok {
			panic(errMixBigIntType)
		}
	} else if _, ok := asFloat(left); ok {
		if _, ok := asBigInt(right); ok {
			panic(errMixBigIntType)
		}
	} else if lb, ok := asBigInt(left); ok {
		if rb, ok := asBigInt(right); ok {
			switch {
			case (*big.Int)(rb).Cmp(big0) == 0:
				panic(vm.r.newError(vm.r.getRangeError(), "Division by zero"))
			case (*big.Int)(lb).Cmp(big0) < 0:
				abs := new(big.Int).Abs((*big.Int)(lb))
				v := new(big.Int).Mod(abs, (*big.Int)(rb))
				result = valBig((*valueBigInt)(v.Neg(v)))
			default:
				result = valBig((*valueBigInt)(new(big.Int).Mod((*big.Int)(lb), (*big.Int)(rb))))
			}
			goto end
		}
		panic(errMixBigIntType)
	}

	result = floatToValue(math.Mod(left.ToFloat(), right.ToFloat()))
end:
	vm.sp--
	vm.stack[vm.sp-1] = result
	vm.pc++
}

type _neg struct{}

var neg _neg

func (_neg) exec(vm *vm) {
	operand := vm.stack[vm.sp-1]

	var result Value

	num := toNumeric(operand)
	if n, ok := asBigInt(num); ok {
		result = valBig((*valueBigInt)(new(big.Int).Neg((*big.Int)(n))))
	} else if n, ok := asInt(num); ok {
		if n == 0 {
			result = _negativeZero
		} else {
			result = valIntRaw(-n)
		}
	} else {
		f := operand.ToFloat()
		if !math.IsNaN(f) {
			f = -f
		}
		result = valFloatRaw(f)
	}

	vm.stack[vm.sp-1] = result
	vm.pc++
}

type _plus struct{}

var plus _plus

func (_plus) exec(vm *vm) {
	vm.stack[vm.sp-1] = vm.stack[vm.sp-1].ToNumber()
	vm.pc++
}

type _inc struct{}

var inc _inc

func (_inc) exec(vm *vm) {
	v := vm.stack[vm.sp-1]

	if n, ok := asBigInt(v); ok {
		v = valBig((*valueBigInt)(new(big.Int).Add((*big.Int)(n), big1)))
	} else if n, ok := asInt(v); ok {
		v = intToValue(n + 1)
	} else {
		v = valFloatRaw(v.ToFloat() + 1)
	}

	vm.stack[vm.sp-1] = v
	vm.pc++
}

type _dec struct{}

var dec _dec

func (_dec) exec(vm *vm) {
	v := vm.stack[vm.sp-1]

	if n, ok := asBigInt(v); ok {
		v = valBig((*valueBigInt)(new(big.Int).Sub((*big.Int)(n), big1)))
	} else if n, ok := asInt(v); ok {
		v = intToValue(n - 1)
	} else {
		v = valFloatRaw(v.ToFloat() - 1)
	}

	vm.stack[vm.sp-1] = v
	vm.pc++
}

type _and struct{}

var and _and

func (_and) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])
	var result Value

	if left, ok := asBigInt(left); ok {
		if right, ok := asBigInt(right); ok {
			result = valBig((*valueBigInt)(new(big.Int).And((*big.Int)(left), (*big.Int)(right))))
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(right); ok {
		panic(errMixBigIntType)
	}

	result = intToValue(int64(toInt32(left) & toInt32(right)))
end:
	vm.stack[vm.sp-2] = result
	vm.sp--
	vm.pc++
}

type _or struct{}

var or _or

func (_or) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])
	var result Value

	if left, ok := asBigInt(left); ok {
		if right, ok := asBigInt(right); ok {
			result = valBig((*valueBigInt)(new(big.Int).Or((*big.Int)(left), (*big.Int)(right))))
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(right); ok {
		panic(errMixBigIntType)
	}

	result = intToValue(int64(toInt32(left) | toInt32(right)))
end:
	vm.stack[vm.sp-2] = result
	vm.sp--
	vm.pc++
}

type _xor struct{}

var xor _xor

func (_xor) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])
	var result Value

	if left, ok := asBigInt(left); ok {
		if right, ok := asBigInt(right); ok {
			result = valBig((*valueBigInt)(new(big.Int).Xor((*big.Int)(left), (*big.Int)(right))))
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(right); ok {
		panic(errMixBigIntType)
	}

	result = intToValue(int64(toInt32(left) ^ toInt32(right)))
end:
	vm.stack[vm.sp-2] = result
	vm.sp--
	vm.pc++
}

type _bnot struct{}

var bnot _bnot

func (_bnot) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	num := toNumeric(v)
	if n, ok := asBigInt(num); ok {
		v = valBig((*valueBigInt)(new(big.Int).Not((*big.Int)(n))))
	} else {
		v = intToValue(int64(^toInt32(num)))
	}
	vm.stack[vm.sp-1] = v
	vm.pc++
}

// bigIntShift returns x << n, or x >> -n if n is negative. It panics with a
// RangeError if the result of a left shift has more than maxBigIntBits bits.
func bigIntShift(x, n *big.Int) *big.Int {
	k := new(big.Int).Abs(n)
	// x << n has x.BitLen()+n bits.
	if n.Sign() > 0 && x.Sign() != 0 && (!k.IsInt64() || k.Int64() > maxBigIntBits-int64(x.BitLen())) {
		panic(rangeError("Maximum BigInt size exceeded"))
	}
	if k.BitLen() > bits.UintSize {
		return new(big.Int).Rsh(x, math.MaxUint)
	}
	if n.Sign() < 0 {
		return new(big.Int).Rsh(x, uint(k.Uint64()))
	}
	return new(big.Int).Lsh(x, uint(k.Uint64()))
}

type _sal struct{}

var sal _sal

func (_sal) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])
	var result Value

	if left, ok := asBigInt(left); ok {
		if right, ok := asBigInt(right); ok {
			result = valBig((*valueBigInt)(bigIntShift((*big.Int)(left), (*big.Int)(right))))
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(right); ok {
		panic(errMixBigIntType)
	}

	result = intToValue(int64(toInt32(left) << (toUint32(right) & 0x1F)))
end:
	vm.stack[vm.sp-2] = result
	vm.sp--
	vm.pc++
}

type _sar struct{}

var sar _sar

func (_sar) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])
	var result Value

	if left, ok := asBigInt(left); ok {
		if right, ok := asBigInt(right); ok {
			result = valBig((*valueBigInt)(bigIntShift((*big.Int)(left), new(big.Int).Neg((*big.Int)(right)))))
			goto end
		}
		panic(errMixBigIntType)
	} else if _, ok := asBigInt(right); ok {
		panic(errMixBigIntType)
	}

	result = intToValue(int64(toInt32(left) >> (toUint32(right) & 0x1F)))
end:
	vm.stack[vm.sp-2] = result
	vm.sp--
	vm.pc++
}

type _shr struct{}

var shr _shr

func (_shr) exec(vm *vm) {
	left := toNumeric(vm.stack[vm.sp-2])
	right := toNumeric(vm.stack[vm.sp-1])

	if _, ok := asBigInt(left); ok {
		_ = toNumeric(right)
		panic(vm.r.NewTypeError("BigInts have no unsigned right shift, use >> instead"))
	} else if _, ok := asBigInt(right); ok {
		panic(vm.r.NewTypeError("BigInts have no unsigned right shift, use >> instead"))
	}

	vm.stack[vm.sp-2] = intToValue(int64(toUint32(left) >> (toUint32(right) & 0x1F)))
	vm.sp--
	vm.pc++
}

type jump int32

func (j jump) exec(vm *vm) {
	vm.pc += int(j)
}

type _toPropertyKey struct{}

func (_toPropertyKey) exec(vm *vm) {
	p := vm.sp - 1
	vm.stack[p] = toPropertyKey(vm.stack[p])
	vm.pc++
}

type _toString struct{}

func (_toString) exec(vm *vm) {
	p := vm.sp - 1
	vm.stack[p] = valStr(vm.stack[p].toString())
	vm.pc++
}

type _getElemRef struct{}

var getElemRef _getElemRef

func (_getElemRef) exec(vm *vm) {
	obj := vm.stack[vm.sp-2].ToObject(vm.r)
	propName := vm.stack[vm.sp-1]
	vm.refStack = append(vm.refStack, &objRef{
		base: obj,
		name: propName,
	})
	vm.sp -= 2
	vm.pc++
}

type _getElemRefRecv struct{}

var getElemRefRecv _getElemRefRecv

func (_getElemRefRecv) exec(vm *vm) {
	obj := vm.stack[vm.sp-1].ToObject(vm.r)
	propName := vm.stack[vm.sp-2]
	vm.refStack = append(vm.refStack, &objRef{
		base: obj,
		name: propName,
		this: vm.stack[vm.sp-3],
	})
	vm.sp -= 3
	vm.pc++
}

type _getElemRefStrict struct{}

var getElemRefStrict _getElemRefStrict

func (_getElemRefStrict) exec(vm *vm) {
	obj := vm.stack[vm.sp-2].ToObject(vm.r)
	propName := vm.stack[vm.sp-1]
	vm.refStack = append(vm.refStack, &objRef{
		base:   obj,
		name:   propName,
		strict: true,
	})
	vm.sp -= 2
	vm.pc++
}

type _getElemRefRecvStrict struct{}

var getElemRefRecvStrict _getElemRefRecvStrict

func (_getElemRefRecvStrict) exec(vm *vm) {
	obj := vm.stack[vm.sp-1].ToObject(vm.r)
	propName := vm.stack[vm.sp-2]
	vm.refStack = append(vm.refStack, &objRef{
		base:   obj,
		name:   propName,
		this:   vm.stack[vm.sp-3],
		strict: true,
	})
	vm.sp -= 3
	vm.pc++
}

type _setElem struct{}

var setElem _setElem

func (_setElem) exec(vm *vm) {
	if setElemFast(vm) {
		vm.sp -= 2
		vm.stack[vm.sp-1] = vm.stack[vm.sp+1]
		vm.pc++
		return
	}
	obj := vm.stack[vm.sp-3].ToObject(vm.r)
	propName := toPropertyKey(vm.stack[vm.sp-2])
	val := vm.stack[vm.sp-1]

	// Dense-array fast path: an existing plain data element is written
	// directly (the final write of arrayObject._setOwnIdx). ToObject and
	// toPropertyKey above have already run, so evaluation order and
	// exception behaviour are unchanged.
	if arr, i, ok := plainArrayElem(vm.stack[vm.sp-3], propName); ok {
		arr.values[i] = val
	} else {
		obj.setOwn(propName, val, false)
	}

	vm.sp -= 2
	vm.stack[vm.sp-1] = val
	vm.pc++
}

type _setElem1 struct{}

var setElem1 _setElem1

func (_setElem1) exec(vm *vm) {
	obj := vm.stack[vm.sp-3].ToObject(vm.r)
	propName := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]

	obj.setOwn(propName, val, true)

	vm.sp -= 2
	vm.pc++
}

type _setElem1Named struct{}

var setElem1Named _setElem1Named

func (_setElem1Named) exec(vm *vm) {
	receiver := vm.stack[vm.sp-3]
	base := receiver.ToObject(vm.r)
	propName := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	vm.r.toObject(val).self.defineOwnPropertyStr("name", PropertyDescriptor{
		Value:        valStr(funcName("", propName)),
		Configurable: FLAG_TRUE,
	}, true)
	base.set(propName, val, receiver, true)

	vm.sp -= 2
	vm.pc++
}

type defineMethod struct {
	enumerable bool
}

func (d *defineMethod) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-3])
	propName := vm.stack[vm.sp-2]
	method := vm.r.toObject(vm.stack[vm.sp-1])
	method.self.defineOwnPropertyStr("name", PropertyDescriptor{
		Value:        valStr(funcName("", propName)),
		Configurable: FLAG_TRUE,
	}, true)
	obj.defineOwnProperty(propName, PropertyDescriptor{
		Value:        valObj(method),
		Writable:     FLAG_TRUE,
		Configurable: FLAG_TRUE,
		Enumerable:   ToFlag(d.enumerable),
	}, true)

	vm.sp -= 2
	vm.pc++
}

type _setElemP struct{}

var setElemP _setElemP

func (_setElemP) exec(vm *vm) {
	if setElemFast(vm) {
		vm.sp -= 3
		vm.pc++
		return
	}
	obj := vm.stack[vm.sp-3].ToObject(vm.r)
	propName := toPropertyKey(vm.stack[vm.sp-2])
	val := vm.stack[vm.sp-1]

	if arr, i, ok := plainArrayElem(vm.stack[vm.sp-3], propName); ok {
		arr.values[i] = val
	} else {
		obj.setOwn(propName, val, false)
	}

	vm.sp -= 3
	vm.pc++
}

type _setElemStrict struct{}

var setElemStrict _setElemStrict

func (_setElemStrict) exec(vm *vm) {
	if setElemFast(vm) {
		vm.sp -= 2
		vm.stack[vm.sp-1] = vm.stack[vm.sp+1]
		vm.pc++
		return
	}
	propName := toPropertyKey(vm.stack[vm.sp-2])
	receiver := vm.stack[vm.sp-3]
	val := vm.stack[vm.sp-1]
	if receiverObj, ok := asObject(receiver); ok {
		if arr, i, ok := plainArrayElem(receiver, propName); ok {
			arr.values[i] = val
		} else {
			receiverObj.setOwn(propName, val, true)
		}
	} else {
		base := receiver.ToObject(vm.r)
		base.set(propName, val, receiver, true)
	}

	vm.sp -= 2
	vm.stack[vm.sp-1] = val
	vm.pc++
}

type _setElemRecv struct{}

var setElemRecv _setElemRecv

func (_setElemRecv) exec(vm *vm) {
	receiver := vm.stack[vm.sp-4]
	propName := toPropertyKey(vm.stack[vm.sp-3])
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if obj, ok := asObject(o); ok {
		obj.set(propName, val, receiver, false)
	} else {
		base := o.ToObject(vm.r)
		base.set(propName, val, receiver, false)
	}

	vm.sp -= 3
	vm.stack[vm.sp-1] = val
	vm.pc++
}

type _setElemRecvStrict struct{}

var setElemRecvStrict _setElemRecvStrict

func (_setElemRecvStrict) exec(vm *vm) {
	receiver := vm.stack[vm.sp-4]
	propName := toPropertyKey(vm.stack[vm.sp-3])
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if obj, ok := asObject(o); ok {
		obj.set(propName, val, receiver, true)
	} else {
		base := o.ToObject(vm.r)
		base.set(propName, val, receiver, true)
	}

	vm.sp -= 3
	vm.stack[vm.sp-1] = val
	vm.pc++
}

type _setElemStrictP struct{}

var setElemStrictP _setElemStrictP

func (_setElemStrictP) exec(vm *vm) {
	if setElemFast(vm) {
		vm.sp -= 3
		vm.pc++
		return
	}
	propName := toPropertyKey(vm.stack[vm.sp-2])
	receiver := vm.stack[vm.sp-3]
	val := vm.stack[vm.sp-1]
	if receiverObj, ok := asObject(receiver); ok {
		if arr, i, ok := plainArrayElem(receiver, propName); ok {
			arr.values[i] = val
		} else {
			receiverObj.setOwn(propName, val, true)
		}
	} else {
		base := receiver.ToObject(vm.r)
		base.set(propName, val, receiver, true)
	}

	vm.sp -= 3
	vm.pc++
}

type _setElemRecvP struct{}

var setElemRecvP _setElemRecvP

func (_setElemRecvP) exec(vm *vm) {
	receiver := vm.stack[vm.sp-4]
	propName := toPropertyKey(vm.stack[vm.sp-3])
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if obj, ok := asObject(o); ok {
		obj.set(propName, val, receiver, false)
	} else {
		base := o.ToObject(vm.r)
		base.set(propName, val, receiver, false)
	}

	vm.sp -= 4
	vm.pc++
}

type _setElemRecvStrictP struct{}

var setElemRecvStrictP _setElemRecvStrictP

func (_setElemRecvStrictP) exec(vm *vm) {
	receiver := vm.stack[vm.sp-4]
	propName := toPropertyKey(vm.stack[vm.sp-3])
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if obj, ok := asObject(o); ok {
		obj.set(propName, val, receiver, true)
	} else {
		base := o.ToObject(vm.r)
		base.set(propName, val, receiver, true)
	}

	vm.sp -= 4
	vm.pc++
}

type _deleteElem struct{}

var deleteElem _deleteElem

func (_deleteElem) exec(vm *vm) {
	obj := vm.stack[vm.sp-2].ToObject(vm.r)
	propName := toPropertyKey(vm.stack[vm.sp-1])
	if obj.delete(propName, false) {
		vm.stack[vm.sp-2] = valueTrue
	} else {
		vm.stack[vm.sp-2] = valueFalse
	}
	vm.sp--
	vm.pc++
}

type _deleteElemStrict struct{}

var deleteElemStrict _deleteElemStrict

func (_deleteElemStrict) exec(vm *vm) {
	obj := vm.stack[vm.sp-2].ToObject(vm.r)
	propName := toPropertyKey(vm.stack[vm.sp-1])
	obj.delete(propName, true)
	vm.stack[vm.sp-2] = valueTrue
	vm.sp--
	vm.pc++
}

type deleteProp unistring.String

func (d deleteProp) exec(vm *vm) {
	obj := vm.stack[vm.sp-1].ToObject(vm.r)
	if obj.self.deleteStr(unistring.String(d), false) {
		vm.stack[vm.sp-1] = valueTrue
	} else {
		vm.stack[vm.sp-1] = valueFalse
	}
	vm.pc++
}

type deletePropStrict unistring.String

func (d deletePropStrict) exec(vm *vm) {
	obj := vm.stack[vm.sp-1].ToObject(vm.r)
	obj.self.deleteStr(unistring.String(d), true)
	vm.stack[vm.sp-1] = valueTrue
	vm.pc++
}

type getPropRef unistring.String

func (p getPropRef) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &objStrRef{
		base: vm.stack[vm.sp-1].ToObject(vm.r),
		name: unistring.String(p),
	})
	vm.sp--
	vm.pc++
}

type getPropRefRecv unistring.String

func (p getPropRefRecv) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &objStrRef{
		this: vm.stack[vm.sp-2],
		base: vm.stack[vm.sp-1].ToObject(vm.r),
		name: unistring.String(p),
	})
	vm.sp -= 2
	vm.pc++
}

type getPropRefStrict unistring.String

func (p getPropRefStrict) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &objStrRef{
		base:   vm.stack[vm.sp-1].ToObject(vm.r),
		name:   unistring.String(p),
		strict: true,
	})
	vm.sp--
	vm.pc++
}

type getPropRefRecvStrict unistring.String

func (p getPropRefRecvStrict) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &objStrRef{
		this:   vm.stack[vm.sp-2],
		base:   vm.stack[vm.sp-1].ToObject(vm.r),
		name:   unistring.String(p),
		strict: true,
	})
	vm.sp -= 2
	vm.pc++
}

// setIC is the inline cache of a named property write instruction. It reuses propIC's storage but registers
// only slots that hold a plain Value (default attributes data property), see store and recordStore.
type setIC struct {
	propIC
	addCache atomic.Pointer[addICEntry]
}

// store writes val to the cached slot of v if v is a plain shape mode object whose shape matches and whose slot
// holds a plain Value. This is exactly what baseObject.setOwnStr does for such a property (ownSet). ok is false if
// the slow path has to be taken.
func (ic *setIC) store(v, val Value) (ok bool) {
	e := ic.cache.Load()
	if e == nil || isEmptyValue(val) {
		return false
	}
	o, isObj := asObject(v)
	if !isObj {
		return false
	}
	b, isBase := o.self.(*baseObject)
	if !isBase || b.dictionary {
		return false
	}
	if b.shape != e.shape {
		return ic.addStore(b, val)
	}
	slot := b.shapeSlot(e.slot)
	if isEmptyValue(*slot) {
		return false
	} else if _, ok := asProp(*slot); ok {
		return false
	}
	*slot = val
	return true
}

// recordStore registers the shape of v after a slow path write, if v is a plain shape mode object that has name as
// an own property stored as a plain Value.
func (ic *setIC) recordStore(v Value) {
	o, isObj := asObject(v)
	if !isObj {
		return
	}
	b, isBase := o.self.(*baseObject)
	if !isBase || b.dictionary || b.shape == nil {
		return
	}
	if ic.misses.Load() >= icMaxMisses {
		return
	}
	ic.misses.Add(1)
	i := b.shape.lookup(ic.name)
	if i < 0 {
		return
	}
	if slotVal := *b.shapeSlot(i); isEmptyValue(slotVal) {
		return
	} else if _, ok := asProp(slotVal); ok {
		return
	}
	// Only depth 0 entries are ever created here; store uses just e.shape and e.slot and must never see a
	// prototype side entry (depth >= 1), whose slot lives in another object.
	ic.cache.Store(&icEntry{shape: b.shape, slot: i})
}

// sameObject reports whether receiver and o are the same *Object. For such a write Object.setStr is
// equivalent to setOwnStr on o.
func sameObject(receiver, o Value) bool {
	r, ok := asObject(receiver)
	if !ok {
		return false
	}
	obj, ok := asObject(o)
	return ok && r == obj
}

// setPropSlow is the write of the non-Recv instructions.
func (ic *setIC) setPropSlow(vm *vm, receiver, val Value, throw bool) {
	propName := ic.name
	if receiverObj, ok := asObject(receiver); ok {
		var before *shape
		b, plain := receiverObj.self.(*baseObject)
		if enablePropertyAdds && plain {
			before = b.shape
		}
		receiverObj.self.setOwnStr(propName, val, throw)
		ic.recordStore(receiver)
		if enablePropertyAdds && plain {
			ic.recordAdd(b, before)
		}
	} else {
		base := receiver.ToObject(vm.r)
		base.setStr(propName, val, receiver, throw)
	}
}

// setPropRecvSlow is the write of the Recv instructions.
func (ic *setIC) setPropRecvSlow(vm *vm, receiver, o, val Value, throw bool) {
	propName := ic.name
	if obj, ok := asObject(o); ok {
		obj.setStr(propName, val, receiver, throw)
		if sameObject(receiver, o) {
			ic.recordStore(o)
		}
	} else {
		base := o.ToObject(vm.r)
		base.setStr(propName, val, receiver, throw)
	}
}

type setProp struct {
	setIC
}

func newSetProp(name unistring.String) *setProp {
	s := &setProp{}
	s.name = name
	return s
}

func (p *setProp) exec(vm *vm) {
	val := vm.stack[vm.sp-1]
	if !p.store(vm.stack[vm.sp-2], val) {
		// non-strict: primitives are converted with ToObject and written through setOwnStr, as before
		if _, ok := asObject(vm.stack[vm.sp-2]); ok {
			p.setPropSlow(vm, vm.stack[vm.sp-2], val, false)
		} else {
			vm.stack[vm.sp-2].ToObject(vm.r).self.setOwnStr(p.name, val, false)
		}
	}
	vm.stack[vm.sp-2] = val
	vm.sp--
	vm.pc++
}

type setPropP struct {
	setIC
}

func newSetPropP(name unistring.String) *setPropP {
	s := &setPropP{}
	s.name = name
	return s
}

func (p *setPropP) exec(vm *vm) {
	val := vm.stack[vm.sp-1]
	if !p.store(vm.stack[vm.sp-2], val) {
		if _, ok := asObject(vm.stack[vm.sp-2]); ok {
			p.setPropSlow(vm, vm.stack[vm.sp-2], val, false)
		} else {
			vm.stack[vm.sp-2].ToObject(vm.r).self.setOwnStr(p.name, val, false)
		}
	}
	vm.sp -= 2
	vm.pc++
}

type setPropStrict struct {
	setIC
}

func newSetPropStrict(name unistring.String) *setPropStrict {
	s := &setPropStrict{}
	s.name = name
	return s
}

func (p *setPropStrict) exec(vm *vm) {
	receiver := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if !p.store(receiver, val) {
		p.setPropSlow(vm, receiver, val, true)
	}

	vm.stack[vm.sp-2] = val
	vm.sp--
	vm.pc++
}

type setPropRecv struct {
	setIC
}

func newSetPropRecv(name unistring.String) *setPropRecv {
	s := &setPropRecv{}
	s.name = name
	return s
}

func (p *setPropRecv) exec(vm *vm) {
	receiver := vm.stack[vm.sp-3]
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if !(sameObject(receiver, o) && p.store(o, val)) {
		p.setPropRecvSlow(vm, receiver, o, val, false)
	}

	vm.stack[vm.sp-3] = val
	vm.sp -= 2
	vm.pc++
}

type setPropRecvStrict struct {
	setIC
}

func newSetPropRecvStrict(name unistring.String) *setPropRecvStrict {
	s := &setPropRecvStrict{}
	s.name = name
	return s
}

func (p *setPropRecvStrict) exec(vm *vm) {
	receiver := vm.stack[vm.sp-3]
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if !(sameObject(receiver, o) && p.store(o, val)) {
		p.setPropRecvSlow(vm, receiver, o, val, true)
	}

	vm.stack[vm.sp-3] = val
	vm.sp -= 2
	vm.pc++
}

type setPropRecvP struct {
	setIC
}

func newSetPropRecvP(name unistring.String) *setPropRecvP {
	s := &setPropRecvP{}
	s.name = name
	return s
}

func (p *setPropRecvP) exec(vm *vm) {
	receiver := vm.stack[vm.sp-3]
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if !(sameObject(receiver, o) && p.store(o, val)) {
		p.setPropRecvSlow(vm, receiver, o, val, false)
	}

	vm.sp -= 3
	vm.pc++
}

type setPropRecvStrictP struct {
	setIC
}

func newSetPropRecvStrictP(name unistring.String) *setPropRecvStrictP {
	s := &setPropRecvStrictP{}
	s.name = name
	return s
}

func (p *setPropRecvStrictP) exec(vm *vm) {
	receiver := vm.stack[vm.sp-3]
	o := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if !(sameObject(receiver, o) && p.store(o, val)) {
		p.setPropRecvSlow(vm, receiver, o, val, true)
	}

	vm.sp -= 3
	vm.pc++
}

type setPropStrictP struct {
	setIC
}

func newSetPropStrictP(name unistring.String) *setPropStrictP {
	s := &setPropStrictP{}
	s.name = name
	return s
}

func (p *setPropStrictP) exec(vm *vm) {
	receiver := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	if !p.store(receiver, val) {
		p.setPropSlow(vm, receiver, val, true)
	}

	vm.sp -= 2
	vm.pc++
}

type putProp unistring.String

func (p putProp) exec(vm *vm) {
	vm.r.toObject(vm.stack[vm.sp-2]).self._putProp(unistring.String(p), vm.stack[vm.sp-1], true, true, true)

	vm.sp--
	vm.pc++
}

// used in class declarations instead of putProp because DefineProperty must be observable by Proxy
type definePropKeyed unistring.String

func (p definePropKeyed) exec(vm *vm) {
	vm.r.toObject(vm.stack[vm.sp-2]).self.defineOwnPropertyStr(unistring.String(p), PropertyDescriptor{
		Value:        vm.stack[vm.sp-1],
		Writable:     FLAG_TRUE,
		Configurable: FLAG_TRUE,
		Enumerable:   FLAG_TRUE,
	}, true)

	vm.sp--
	vm.pc++
}

type defineProp struct{}

func (defineProp) exec(vm *vm) {
	vm.r.toObject(vm.stack[vm.sp-3]).defineOwnProperty(vm.stack[vm.sp-2], PropertyDescriptor{
		Value:        vm.stack[vm.sp-1],
		Writable:     FLAG_TRUE,
		Configurable: FLAG_TRUE,
		Enumerable:   FLAG_TRUE,
	}, true)

	vm.sp -= 2
	vm.pc++
}

type defineMethodKeyed struct {
	key        unistring.String
	enumerable bool
}

func (d *defineMethodKeyed) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-2])
	method := vm.r.toObject(vm.stack[vm.sp-1])

	obj.self.defineOwnPropertyStr(d.key, PropertyDescriptor{
		Value:        valObj(method),
		Writable:     FLAG_TRUE,
		Configurable: FLAG_TRUE,
		Enumerable:   ToFlag(d.enumerable),
	}, true)

	vm.sp--
	vm.pc++
}

type _setProto struct{}

var setProto _setProto

func (_setProto) exec(vm *vm) {
	vm.r.setObjectProto(vm.stack[vm.sp-2], vm.stack[vm.sp-1])

	vm.sp--
	vm.pc++
}

type defineGetterKeyed struct {
	key        unistring.String
	enumerable bool
}

func (s *defineGetterKeyed) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-2])
	val := vm.stack[vm.sp-1]
	method := vm.r.toObject(val)
	method.self.defineOwnPropertyStr("name", PropertyDescriptor{
		Value:        valStr(asciiString("get ").Concat(stringValueFromRaw(s.key))),
		Configurable: FLAG_TRUE,
	}, true)
	descr := PropertyDescriptor{
		Getter:       val,
		Configurable: FLAG_TRUE,
		Enumerable:   ToFlag(s.enumerable),
	}

	obj.self.defineOwnPropertyStr(s.key, descr, true)

	vm.sp--
	vm.pc++
}

type defineSetterKeyed struct {
	key        unistring.String
	enumerable bool
}

func (s *defineSetterKeyed) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-2])
	val := vm.stack[vm.sp-1]
	method := vm.r.toObject(val)
	method.self.defineOwnPropertyStr("name", PropertyDescriptor{
		Value:        valStr(asciiString("set ").Concat(stringValueFromRaw(s.key))),
		Configurable: FLAG_TRUE,
	}, true)

	descr := PropertyDescriptor{
		Setter:       val,
		Configurable: FLAG_TRUE,
		Enumerable:   ToFlag(s.enumerable),
	}

	obj.self.defineOwnPropertyStr(s.key, descr, true)

	vm.sp--
	vm.pc++
}

type defineGetter struct {
	enumerable bool
}

func (s *defineGetter) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-3])
	propName := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	method := vm.r.toObject(val)
	method.self.defineOwnPropertyStr("name", PropertyDescriptor{
		Value:        valStr(funcName("get ", propName)),
		Configurable: FLAG_TRUE,
	}, true)

	descr := PropertyDescriptor{
		Getter:       val,
		Configurable: FLAG_TRUE,
		Enumerable:   ToFlag(s.enumerable),
	}

	obj.defineOwnProperty(propName, descr, true)

	vm.sp -= 2
	vm.pc++
}

type defineSetter struct {
	enumerable bool
}

func (s *defineSetter) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-3])
	propName := vm.stack[vm.sp-2]
	val := vm.stack[vm.sp-1]
	method := vm.r.toObject(val)

	method.self.defineOwnPropertyStr("name", PropertyDescriptor{
		Value:        valStr(funcName("set ", propName)),
		Configurable: FLAG_TRUE,
	}, true)

	descr := PropertyDescriptor{
		Setter:       val,
		Configurable: FLAG_TRUE,
		Enumerable:   FLAG_TRUE,
	}

	obj.defineOwnProperty(propName, descr, true)

	vm.sp -= 2
	vm.pc++
}

// icMaxMisses is the number of cache registrations a property read site makes before it stops (megamorphic site).
const icMaxMisses = 8

// icMaxProtoDepth is the longest prototype chain walk a read site caches.
const icMaxProtoDepth = 4

// icEntry is an immutable inline cache entry: objects in shape mode with exactly this shape keep the
// property in the given slot (depth 0), or, for depth >= 1, the property is found in the slot of the holder
// reached by following the prototype pointer depth times. The entry holds no object identity, only the shape
// of the receiver and of every link of the chain up to and including the holder (protos[i] is the shape of the
// object reached after i+1 steps, so the holder is protos[depth-1]). Each link must be in shape mode and have
// exactly the recorded shape, which also proves that the name is absent from every link before the holder.
type icEntry struct {
	shape  *shape
	slot   int
	depth  int
	protos [icMaxProtoDepth]*shape
}

// propIC is the inline cache of a named property read instruction. A Program may be shared between Runtimes and
// goroutines, so the cache is only accessed atomically and an icEntry is never modified after publication.
// A shape of another Runtime never matches (shapes are per Runtime), it just causes a miss.
type propIC struct {
	name   unistring.String
	cache  atomic.Pointer[icEntry]
	misses atomic.Int32
	// isLength is set by newGetProp for `length`, which loadFast also
	// serves for arrays and strings (Issue #90 rounds 26 and 27).
	isLength bool
	// tcache caches an own property of a built-in (templated) object,
	// which is always in dictionary mode (Issue #90 round 27).
	tcache atomic.Pointer[tmplEntry]
	// scache caches a data property resolved for a primitive string
	// receiver on String.prototype or Object.prototype (Issue #141).
	scache atomic.Pointer[strPrimEntry]
}

// icDataValue reads a valid shape slot. Its caller has matched the cached shape
// or looked up the slot on that shape. Empty slots and accessors fall back.
func icDataValue(b *baseObject, slot int) (Value, bool) {
	p := *b.shapeSlot(slot)
	if isEmptyValue(p) {
		return Value{}, false
	}
	if prop, ok := asProp(p); ok {
		if prop.accessor || prop.getterFunc != nil || isEmptyValue(prop.value) {
			return Value{}, false
		}
		return prop.value, true
	}
	return p, true
}

// ownDataProp serves a dynamic-key read of an own data property of a
// plain baseObject directly from its slot, in shape mode or dictionary
// mode. ok is false when the receiver is not a plain baseObject, the
// property is absent, or it is an accessor; the generic [[Get]] must
// then run (it walks the prototype chain and invokes getters). The
// caller must already have performed every observable step of the
// generic path that precedes the lookup (in particular ToPropertyKey,
// which may run user code and mutate the receiver): ownProp reads the
// live state, so such mutations are honoured. The slot interpretation
// duplicates icDataValue's instead of sharing a helper so the propIC
// hot path keeps its original call structure.
func ownDataProp(recv Value, name unistring.String) (Value, bool) {
	obj, ok := asObject(recv)
	if !ok {
		return Value{}, false
	}
	b, ok := obj.self.(*baseObject)
	if !ok {
		return Value{}, false
	}
	p := b.ownProp(name)
	if isEmptyValue(p) {
		return Value{}, false
	}
	if prop, ok := asProp(p); ok {
		if prop.accessor || prop.getterFunc != nil || isEmptyValue(prop.value) {
			return Value{}, false
		}
		return prop.value, true
	}
	return p, true
}

// dynKeyName extracts the property name of an already-computed string
// property key for ownDataProp. Integer keys are excluded on purpose:
// compiled integer-index reads are served by getElemNum, so they do not
// reach the instructions that consult dynKeyName in practice.
func dynKeyName(key Value) (unistring.String, bool) {
	switch kindOf(key) {
	case kindASCII, kindUnicode, kindConcat, kindImported:
		return key.string(), true
	}
	return "", false
}

// load returns the cached data property of v, own or found on the prototype chain. ok is false if the slow path
// has to be taken.
func (ic *propIC) load(v Value) (res Value, ok bool) {
	e := ic.cache.Load()
	if e == nil {
		return Value{}, false
	}
	o, isObj := asObject(v)
	if !isObj {
		return Value{}, false
	}
	b, isBase := o.self.(*baseObject)
	if !isBase || b.dictionary || b.shape != e.shape {
		return Value{}, false
	}
	for i := 0; i < e.depth; i++ {
		p := b.prototype
		if p == nil {
			return Value{}, false
		}
		// A link in dictionary mode has shape == nil and dict() true, so the dict check is essential;
		// a nil shape with values == nil is the legitimate empty shape.
		b, isBase = p.self.(*baseObject)
		if !isBase || b.dictionary || b.shape != e.protos[i] {
			return Value{}, false
		}
	}
	return icDataValue(b, e.slot)
}

// record registers the shape of v after a miss, if v is a plain shape mode object that has name as an own data
// property, or inherits it as a data property from a shape mode chain of at most icMaxProtoDepth prototypes.
func (ic *propIC) record(v Value) {
	o, isObj := asObject(v)
	if !isObj {
		return
	}
	b, isBase := o.self.(*baseObject)
	if !isBase {
		ic.recordTmpl(o)
		return
	}
	if b.dictionary {
		return
	}
	if ic.misses.Load() >= icMaxMisses {
		return
	}
	ic.misses.Add(1)
	if i := b.shape.lookup(ic.name); i >= 0 {
		if _, ok := icDataValue(b, i); !ok {
			return
		}
		ic.cache.Store(&icEntry{shape: b.shape, slot: i})
		return
	}
	e := &icEntry{shape: b.shape}
	for d := 0; d < icMaxProtoDepth; d++ {
		p := b.prototype
		if p == nil {
			return
		}
		b, isBase = p.self.(*baseObject)
		if !isBase || b.dictionary {
			return
		}
		e.protos[d] = b.shape
		if i := b.shape.lookup(ic.name); i >= 0 {
			if _, ok := icDataValue(b, i); !ok {
				return
			}
			e.slot = i
			e.depth = d + 1
			ic.cache.Store(e)
			return
		}
	}
}

type getProp struct {
	propIC
}

func newGetProp(name unistring.String) *getProp {
	g := &getProp{}
	g.name = name
	g.isLength = name == "length"
	return g
}

func (g *getProp) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	if res, ok := g.loadFast(v); ok {
		vm.stack[vm.sp-1] = res
		vm.pc++
		return
	}
	if res, ok := g.loadStrPrim(v, vm.r); ok {
		vm.stack[vm.sp-1] = res
		vm.pc++
		return
	}
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", g.name))
		return
	}
	vm.stack[vm.sp-1] = nilSafe(obj.self.getStr(g.name, v))
	g.record(v)
	g.recordStrPrim(v, vm.r)

	vm.pc++
}

type getPropRecv struct {
	propIC
}

func newGetPropRecv(name unistring.String) *getPropRecv {
	g := &getPropRecv{}
	g.name = name
	return g
}

func (g *getPropRecv) exec(vm *vm) {
	recv := vm.stack[vm.sp-2]
	v := vm.stack[vm.sp-1]
	if res, ok := g.load(v); ok {
		vm.stack[vm.sp-2] = res
		vm.sp--
		vm.pc++
		return
	}
	if res, ok := g.loadStrPrim(v, vm.r); ok {
		vm.stack[vm.sp-2] = res
		vm.sp--
		vm.pc++
		return
	}
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", g.name))
		return
	}
	vm.stack[vm.sp-2] = nilSafe(obj.self.getStr(g.name, recv))
	g.record(v)
	g.recordStrPrim(v, vm.r)
	vm.sp--
	vm.pc++
}

type getPropRecvCallee struct {
	propIC
}

func newGetPropRecvCallee(name unistring.String) *getPropRecvCallee {
	g := &getPropRecvCallee{}
	g.name = name
	return g
}

func (g *getPropRecvCallee) exec(vm *vm) {
	recv := vm.stack[vm.sp-2]
	v := vm.stack[vm.sp-1]
	if res, ok := g.load(v); ok {
		vm.stack[vm.sp-1] = res
		vm.pc++
		return
	}
	if res, ok := g.loadStrPrim(v, vm.r); ok {
		vm.stack[vm.sp-1] = res
		vm.pc++
		return
	}
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", g.name))
		return
	}

	n := g.name
	prop := obj.self.getStr(n, recv)
	if isEmptyValue(prop) {
		prop = mkMemberUnresolvedValue(memberUnresolved{valueUnresolved{r: vm.r, ref: n}})
	}
	g.record(v)
	g.recordStrPrim(v, vm.r)

	vm.stack[vm.sp-1] = prop
	vm.pc++
}

type getPropCallee struct {
	propIC
}

func newGetPropCallee(name unistring.String) *getPropCallee {
	g := &getPropCallee{}
	g.name = name
	return g
}

func (g *getPropCallee) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	if res, ok := g.loadFast(v); ok {
		vm.push(res)
		vm.pc++
		return
	}
	if res, ok := g.loadStrPrim(v, vm.r); ok {
		vm.push(res)
		vm.pc++
		return
	}
	obj := v.baseObject(vm.r)
	n := g.name
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined or null", n))
		return
	}
	prop := obj.self.getStr(n, v)
	if isEmptyValue(prop) {
		prop = mkMemberUnresolvedValue(memberUnresolved{valueUnresolved{r: vm.r, ref: n}})
	}
	g.record(v)
	g.recordStrPrim(v, vm.r)
	vm.push(prop)

	vm.pc++
}

// localSlotKind selects which load instruction a localSlotRef mirrors.
type localSlotKind uint8

const (
	localStack     localSlotKind = iota // loadStack
	localStackLex                       // loadStackLex
	localStack1                         // loadStack1 (arguments in stash)
	localStack1Lex                      // loadStack1Lex
	localStash                          // loadStash
	localStashLex                       // loadStashLex
)

// localSlotRef is the operand of a fused local-variable access: the idx
// and kind that the corresponding load instruction would have been
// rewritten to by finaliseVarAlloc.
type localSlotRef struct {
	idx  int32
	kind localSlotKind
}

// loadLocalSlot reads a local variable exactly as the load instruction
// named by ref.kind would, without touching the stack. On a TDZ violation
// it throws and returns ok=false; the caller must then return from exec
// without advancing vm.pc (as loadStackLex does).
func loadLocalSlot(vm *vm, ref localSlotRef) (Value, bool) {
	l := int(ref.idx)
	switch ref.kind {
	case localStack:
		if l > 0 {
			return nilSafe(vm.stack[vm.sb+vm.args+l]), true
		}
		return vm.stack[vm.sb], true
	case localStackLex:
		var p *Value
		if l <= 0 {
			arg := -l
			if arg > vm.args {
				return _undefined, true
			}
			p = &vm.stack[vm.sb+arg]
		} else {
			p = &vm.stack[vm.sb+vm.args+l]
		}
		if isEmptyValue(*p) {
			vm.throw(errAccessBeforeInit)
			return Value{}, false
		}
		return *p, true
	case localStack1:
		if l > 0 {
			return nilSafe(vm.stack[vm.sb+l]), true
		}
		return vm.stack[vm.sb], true
	case localStack1Lex:
		p := &vm.stack[vm.sb+l]
		if isEmptyValue(*p) {
			vm.throw(errAccessBeforeInit)
			return Value{}, false
		}
		return *p, true
	default: // localStash, localStashLex
		g := uint32(ref.idx)
		level := int(g >> 24)
		stash := vm.stash
		for i := 0; i < level; i++ {
			stash = stash.outer
		}
		v := stash.getByIdx(g & 0x00FFFFFF)
		if ref.kind == localStash {
			return nilSafe(v), true
		}
		if isEmptyValue(v) {
			vm.throw(errAccessBeforeInit)
			return Value{}, false
		}
		return v, true
	}
}

// plainArrayElem returns the dense array backing recv and the index when
// recv is an array object and idx an in-range integer whose slot holds a
// plain data value (not a hole and not an accessor / non-writable
// property, which are stored as valueProperty). Such an own element
// shadows the prototype chain and needs no receiver handling.
// enableSetElemFast lets the element stores try the dense-array path before
// ToObject and toPropertyKey (Issue #90 round 25).
var enableSetElemFast = true

// setElemFast stores `obj[i] = v` (stack: obj, i, v) when obj is a plain
// array and i an int index of an existing data element. For an object
// receiver and an int key, ToObject and toPropertyKey return their
// operand unchanged and have no side effects, so skipping them changes
// nothing observable. The caller pops the operands.
func setElemFast(vm *vm) bool {
	if !enableSetElemFast {
		return false
	}
	arr, i, ok := plainArrayElem(vm.stack[vm.sp-3], vm.stack[vm.sp-2])
	if !ok {
		return false
	}
	arr.values[i] = vm.stack[vm.sp-1]
	return true
}

func plainArrayElem(recv, idx Value) (*arrayObject, int, bool) {
	obj, ok := asObject(recv)
	if !ok {
		return nil, 0, false
	}
	arr, ok := obj.self.(*arrayObject)
	if !ok {
		return nil, 0, false
	}
	i, ok := asInt(idx)
	if !ok || i < 0 || i >= int64(len(arr.values)) {
		return nil, 0, false
	}
	e := arr.values[i]
	if isEmptyValue(e) {
		return nil, 0, false
	}
	if _, isProp := asProp(e); isProp {
		return nil, 0, false
	}
	return arr, int(i), true
}

// getElemLocal is a fused `a[i]` read where both a and i are plain local
// variable references (loadStack/loadStackLex + loadStack/loadStackLex +
// getElem). Both operands are access points of their bindings and are
// rewritten by finaliseVarAlloc.
type getElemLocal struct {
	recv, idx               localSlotRef
	recvBinding, idxBinding *binding
}

func (g *getElemLocal) read(vm *vm) (Value, bool) {
	v, ok := loadLocalSlot(vm, g.recv)
	if !ok {
		return Value{}, false
	}
	key, ok := loadLocalSlot(vm, g.idx)
	if !ok {
		return Value{}, false
	}
	if arr, i, ok := plainArrayElem(v, key); ok {
		return arr.values[i], true
	}
	// Generic path, identical to _getElem.
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", key))
		return Value{}, false
	}
	propName := toPropertyKey(key)
	if name, ok := dynKeyName(propName); ok {
		if res, ok := ownDataProp(v, name); ok {
			return res, true
		}
	}
	return nilSafe(obj.get(propName, v)), true
}

func (g *getElemLocal) exec(vm *vm) {
	if v, ok := g.read(vm); ok {
		vm.push(v)
		vm.pc++
	}
}

// setElemLocal is a fused `a[i] = v` write where both a and i are plain
// local variable references. The value is already on the stack top;
// receiver and index are read directly from their slots. With pop the
// value is consumed, otherwise it stays as the expression result.
type setElemLocal struct {
	recv, idx               localSlotRef
	recvBinding, idxBinding *binding
	strict, pop             bool
}

func (s *setElemLocal) exec(vm *vm) {
	recv, ok := loadLocalSlot(vm, s.recv)
	if !ok {
		return
	}
	key, ok := loadLocalSlot(vm, s.idx)
	if !ok {
		return
	}
	val := vm.stack[vm.sp-1]
	if arr, i, ok := plainArrayElem(recv, key); ok {
		// Overwrite of an existing plain data element: the final write of
		// arrayObject._setOwnIdx (strict and sloppy alike).
		arr.values[i] = val
		if s.pop {
			vm.sp--
		}
		vm.pc++
		return
	}
	s.storeSlow(vm, recv, key, val)
}

func (s *setElemLocal) storeSlow(vm *vm, recv, key, val Value) {
	if s.strict {
		// Identical to _setElemStrict(P).
		propName := toPropertyKey(key)
		if receiverObj, ok := asObject(recv); ok {
			receiverObj.setOwn(propName, val, true)
		} else {
			base := recv.ToObject(vm.r)
			base.set(propName, val, recv, true)
		}
	} else {
		// Identical to _setElem(P).
		obj := recv.ToObject(vm.r)
		propName := toPropertyKey(key)
		obj.setOwn(propName, val, false)
	}
	if s.pop {
		vm.sp--
	}
	vm.pc++
}

type _getElem struct{}

var getElem _getElem

func (_getElem) exec(vm *vm) {
	v := vm.stack[vm.sp-2]
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", vm.stack[vm.sp-1]))
		return
	}
	propName := toPropertyKey(vm.stack[vm.sp-1])

	if name, ok := dynKeyName(propName); ok {
		if res, ok := ownDataProp(v, name); ok {
			vm.stack[vm.sp-2] = res
			vm.sp--
			vm.pc++
			return
		}
	}

	vm.stack[vm.sp-2] = nilSafe(obj.get(propName, v))

	vm.sp--
	vm.pc++
}

type _getElemRecv struct{}

var getElemRecv _getElemRecv

func (_getElemRecv) exec(vm *vm) {
	recv := vm.stack[vm.sp-3]
	v := vm.stack[vm.sp-1]
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", vm.stack[vm.sp-2]))
		return
	}
	propName := toPropertyKey(vm.stack[vm.sp-2])

	if name, ok := dynKeyName(propName); ok {
		if res, ok := ownDataProp(v, name); ok {
			vm.stack[vm.sp-3] = res
			vm.sp -= 2
			vm.pc++
			return
		}
	}

	vm.stack[vm.sp-3] = nilSafe(obj.get(propName, recv))

	vm.sp -= 2
	vm.pc++
}

type _getKey struct{}

var getKey _getKey

func (_getKey) exec(vm *vm) {
	v := vm.stack[vm.sp-2]
	obj := v.baseObject(vm.r)
	propName := vm.stack[vm.sp-1]
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", propName.String()))
		return
	}

	if name, ok := dynKeyName(propName); ok {
		if res, ok := ownDataProp(v, name); ok {
			vm.stack[vm.sp-2] = res
			vm.sp--
			vm.pc++
			return
		}
	}

	vm.stack[vm.sp-2] = nilSafe(obj.get(propName, v))

	vm.sp--
	vm.pc++
}

type _getElemCallee struct{}

var getElemCallee _getElemCallee

func (_getElemCallee) exec(vm *vm) {
	v := vm.stack[vm.sp-2]
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", vm.stack[vm.sp-1]))
		return
	}

	propName := toPropertyKey(vm.stack[vm.sp-1])
	prop := obj.get(propName, v)
	if isEmptyValue(prop) {
		prop = mkMemberUnresolvedValue(memberUnresolved{valueUnresolved{r: vm.r, ref: propName.string()}})
	}
	vm.stack[vm.sp-1] = prop

	vm.pc++
}

type _getElemRecvCallee struct{}

var getElemRecvCallee _getElemRecvCallee

func (_getElemRecvCallee) exec(vm *vm) {
	recv := vm.stack[vm.sp-3]
	v := vm.stack[vm.sp-2]
	obj := v.baseObject(vm.r)
	if obj == nil {
		vm.throw(vm.r.NewTypeError("Cannot read property '%s' of undefined", vm.stack[vm.sp-1]))
		return
	}

	propName := toPropertyKey(vm.stack[vm.sp-1])
	prop := obj.get(propName, recv)
	if isEmptyValue(prop) {
		prop = mkMemberUnresolvedValue(memberUnresolved{valueUnresolved{r: vm.r, ref: propName.string()}})
	}
	vm.stack[vm.sp-2] = prop
	vm.sp--

	vm.pc++
}

type _dup struct{}

var dup _dup

func (_dup) exec(vm *vm) {
	vm.push(vm.stack[vm.sp-1])
	vm.pc++
}

type dupN uint32

func (d dupN) exec(vm *vm) {
	vm.push(vm.stack[vm.sp-1-int(d)])
	vm.pc++
}

type rdupN uint32

func (d rdupN) exec(vm *vm) {
	vm.stack[vm.sp-1-int(d)] = vm.stack[vm.sp-1]
	vm.pc++
}

type dupLast uint32

func (d dupLast) exec(vm *vm) {
	e := vm.sp + int(d)
	vm.stack.expand(e)
	copy(vm.stack[vm.sp:e], vm.stack[vm.sp-int(d):])
	vm.sp = e
	vm.pc++
}

type _newObject struct{}

var newObject _newObject

func (_newObject) exec(vm *vm) {
	vm.push(valObj(vm.r.NewObject()))
	vm.pc++
}

type newArray uint32

func (l newArray) exec(vm *vm) {
	values := make([]Value, 0, l)
	vm.push(valObj(vm.r.newArrayValues(values)))
	vm.pc++
}

type _pushArrayItem struct{}

var pushArrayItem _pushArrayItem

func (_pushArrayItem) exec(vm *vm) {
	arr := mustObject(vm.stack[vm.sp-2]).self.(*arrayObject) // panicking check kept: the slot is compiler-guaranteed to hold the array being built, and the panic is the invariant check (stage 5a)
	if arr.length < math.MaxUint32 {
		arr.length++
	} else {
		vm.throw(vm.r.newError(vm.r.getRangeError(), "Invalid array length"))
		return
	}
	val := vm.stack[vm.sp-1]
	arr.values = append(arr.values, val)
	if !isEmptyValue(val) {
		arr.objCount++
	}
	vm.sp--
	vm.pc++
}

type _pushArraySpread struct{}

var pushArraySpread _pushArraySpread

func (_pushArraySpread) exec(vm *vm) {
	arr := mustObject(vm.stack[vm.sp-2]).self.(*arrayObject) // panicking check kept: the slot is compiler-guaranteed to hold the array being built, and the panic is the invariant check (stage 5a)
	vm.r.getIterator(vm.stack[vm.sp-1], nil).iterate(func(val Value) {
		if arr.length < math.MaxUint32 {
			arr.length++
		} else {
			vm.throw(vm.r.newError(vm.r.getRangeError(), "Invalid array length"))
			return
		}
		arr.values = append(arr.values, val)
		arr.objCount++
	})
	vm.sp--
	vm.pc++
}

type _pushSpread struct{}

var pushSpread _pushSpread

func (_pushSpread) exec(vm *vm) {
	vm.sp--
	obj := vm.stack[vm.sp]
	vm.r.getIterator(obj, nil).iterate(func(val Value) {
		vm.push(val)
	})
	vm.pc++
}

type _newArrayFromIter struct{}

var newArrayFromIter _newArrayFromIter

func (_newArrayFromIter) exec(vm *vm) {
	var values []Value
	l := len(vm.iterStack) - 1
	iter := vm.iterStack[l].iter
	vm.iterStack[l] = iterStackItem{}
	vm.iterStack = vm.iterStack[:l]
	if iter.iterator != nil {
		iter.iterate(func(val Value) {
			values = append(values, val)
		})
	}
	vm.push(valObj(vm.r.newArrayValues(values)))
	vm.pc++
}

type newRegexp struct {
	pattern *regexpPattern
	src     String
}

func (n *newRegexp) exec(vm *vm) {
	vm.push(valObj(vm.r.newRegExpp(n.pattern.clone(), n.src, vm.r.getRegExpPrototype()).val))
	vm.pc++
}

func (vm *vm) setLocalLex(s int) {
	v := vm.stack[vm.sp-1]
	level := s >> 24
	idx := uint32(s & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	p := &stash.values[idx]
	if isEmptyValue(*p) {
		panic(errAccessBeforeInit)
	}
	*p = v
	vm.pc++
}

func (vm *vm) initLocal(s int) {
	v := vm.stack[vm.sp-1]
	level := s >> 24
	idx := uint32(s & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	stash.initByIdx(idx, v)
	vm.pc++
}

type storeStash uint32

func (s storeStash) exec(vm *vm) {
	vm.initLocal(int(s))
}

type storeStashP uint32

func (s storeStashP) exec(vm *vm) {
	vm.initLocal(int(s))
	vm.sp--
}

type storeStashLex uint32

func (s storeStashLex) exec(vm *vm) {
	vm.setLocalLex(int(s))
}

type storeStashLexP uint32

func (s storeStashLexP) exec(vm *vm) {
	vm.setLocalLex(int(s))
	vm.sp--
}

type initStash uint32

func (s initStash) exec(vm *vm) {
	vm.initLocal(int(s))
}

type initIndirect struct {
	idx    uint32
	getter func(vm *vm) Value
}

func (s initIndirect) exec(vm *vm) {
	level := int(s.idx) >> 24
	idx := uint32(s.idx & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	stash.initByIdx(idx, vm.r.ToValue(s.getter))
	vm.pc++
}

type initStashP uint32

func (s initStashP) exec(vm *vm) {
	vm.initLocal(int(s))
	vm.sp--
}

type initGlobalP unistring.String

func (s initGlobalP) exec(vm *vm) {
	vm.sp--
	vm.r.global.stash.initByName(unistring.String(s), vm.stack[vm.sp])
	vm.pc++
}

type initGlobal unistring.String

func (s initGlobal) exec(vm *vm) {
	vm.r.global.stash.initByName(unistring.String(s), vm.stack[vm.sp])
	vm.pc++
}

type resolveVar1 unistring.String

func (s resolveVar1) exec(vm *vm) {
	name := unistring.String(s)
	var ref ref
	for stash := vm.stash; stash != nil; stash = stash.outer {
		ref = stash.getRefByName(name, false)
		if ref != nil {
			goto end
		}
	}

	ref = &objStrRef{
		base:    vm.r.globalObject,
		name:    name,
		binding: true,
	}

end:
	vm.refStack = append(vm.refStack, ref)
	vm.pc++
}

// deleteVar deletes an unqualified name (the 'delete' operator in non-strict code).
// It walks the environment (stash) chain innermost out. If level != 0, a statically
// known binding exists in an enclosing non-dynamic scope this number of levels up (a var/let/const or a function
// declaration): such a binding is not deletable, so if the walk finds nothing (the binding is
// stack-resident or a non-configurable global property) the result is false. If level is 0 the
// name is not statically bound, so the walk falls through to the global object: deleting a
// non-existent global yields true, a non-configurable one false.
type deleteVar struct {
	name  unistring.String
	level uint8
}

func (d *deleteVar) exec(vm *vm) {
	name := d.name
	// Nothing found in the environment chain: a statically known binding is not deletable
	// (false), an unresolvable reference is deletable (true).
	ret := false
	k := int(d.level)
	if k == 0 {
		k = math.MaxInt
	}
	for stash := vm.stash; stash != nil && k > 0; stash = stash.outer {
		if stash.obj != nil {
			if stashObjHas(stash.obj, name) {
				ret = stash.obj.self.deleteStr(name, false)
				goto end
			}
		} else {
			if idx, exists := stash.names[name]; exists {
				if idx&(maskVar|maskDeletable) == maskVar|maskDeletable {
					stash.deleteBinding(name)
					ret = true
				}
				goto end
			}
		}
		k--
	}

	if k > 0 {
		if vm.r.globalObject.self.hasPropertyStr(name) {
			ret = vm.r.globalObject.self.deleteStr(name, false)
		} else {
			ret = true
		}
	}

end:
	if ret {
		vm.push(valueTrue)
	} else {
		vm.push(valueFalse)
	}
	vm.pc++
}

type resolveVar1Strict unistring.String

func (s resolveVar1Strict) exec(vm *vm) {
	name := unistring.String(s)
	var ref ref
	for stash := vm.stash; stash != nil; stash = stash.outer {
		ref = stash.getRefByName(name, true)
		if ref != nil {
			goto end
		}
	}

	if vm.r.globalObject.self.hasPropertyStr(name) {
		ref = &objStrRef{
			base:    vm.r.globalObject,
			name:    name,
			binding: true,
			strict:  true,
		}
		goto end
	}

	ref = &unresolvedRef{
		runtime: vm.r,
		name:    name,
	}

end:
	vm.refStack = append(vm.refStack, ref)
	vm.pc++
}

type setGlobal unistring.String

func (s setGlobal) exec(vm *vm) {
	vm.r.setGlobal(unistring.String(s), vm.peek(), false)
	vm.pc++
}

type setGlobalStrict unistring.String

func (s setGlobalStrict) exec(vm *vm) {
	vm.r.setGlobal(unistring.String(s), vm.peek(), true)
	vm.pc++
}

// Load a var indirectly from another module
type loadIndirect func(vm *vm) Value

func (g loadIndirect) exec(vm *vm) {
	v := nilSafe(g(vm))
	vm.push(v)
	vm.pc++
}

// Load a var from stash
type loadStash uint32

func (g loadStash) exec(vm *vm) {
	level := int(g >> 24)
	idx := uint32(g & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}

	vm.push(nilSafe(stash.getByIdx(idx)))
	vm.pc++
}

// Load a lexical binding from stash
type loadStashLex uint32

func (g loadStashLex) exec(vm *vm) {
	level := int(g >> 24)
	idx := uint32(g & 0x00FFFFFF)
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}

	v := stash.getByIdx(idx)
	if isEmptyValue(v) {
		vm.throw(errAccessBeforeInit)
		return
	}
	vm.push(v)
	vm.pc++
}

// scan dynamic stashes up to the given level (encoded as 8 most significant bits of idx), if not found
// return the indexed var binding value from stash
type loadMixed struct {
	name   unistring.String
	idx    uint32
	callee bool
	strict bool
}

func (g *loadMixed) exec(vm *vm) {
	level := int(g.idx >> 24)
	idx := g.idx & 0x00FFFFFF
	stash := vm.stash
	name := g.name
	for i := 0; i < level; i++ {
		if v, found := stash.getByName(name, g.strict); found {
			if g.callee {
				if stash.obj != nil {
					vm.push(valObj(stash.obj))
				} else {
					vm.push(_undefined)
				}
			}
			vm.push(v)
			goto end
		}
		stash = stash.outer
	}
	if g.callee {
		vm.push(_undefined)
	}
	if stash != nil {
		vm.push(nilSafe(stash.getByIdx(idx)))
	}
end:
	vm.pc++
}

// scan dynamic stashes up to the given level (encoded as 8 most significant bits of idx), if not found
// return the indexed lexical binding value from stash
type loadMixedLex loadMixed

func (g *loadMixedLex) exec(vm *vm) {
	level := int(g.idx >> 24)
	idx := g.idx & 0x00FFFFFF
	stash := vm.stash
	name := g.name
	for i := 0; i < level; i++ {
		if v, found := stash.getByName(name, g.strict); found {
			if g.callee {
				if stash.obj != nil {
					vm.push(valObj(stash.obj))
				} else {
					vm.push(_undefined)
				}
			}
			vm.push(v)
			goto end
		}
		stash = stash.outer
	}
	if g.callee {
		vm.push(_undefined)
	}
	if stash != nil {
		v := stash.getByIdx(idx)
		if isEmptyValue(v) {
			vm.throw(errAccessBeforeInit)
			return
		}
		vm.push(v)
	}
end:
	vm.pc++
}

// scan dynamic stashes up to the given level (encoded as 8 most significant bits of idx), if not found
// return the indexed var binding value from stack
type loadMixedStack struct {
	name   unistring.String
	idx    int
	level  uint8
	callee bool
	strict bool
}

// same as loadMixedStack, but the args have been moved to stash (therefore stack layout is different)
type loadMixedStack1 loadMixedStack

func (g *loadMixedStack) exec(vm *vm) {
	stash := vm.stash
	name := g.name
	level := int(g.level)
	for i := 0; i < level; i++ {
		if v, found := stash.getByName(name, g.strict); found {
			if g.callee {
				if stash.obj != nil {
					vm.push(valObj(stash.obj))
				} else {
					vm.push(_undefined)
				}
			}
			vm.push(v)
			goto end
		}
		stash = stash.outer
	}
	if g.callee {
		vm.push(_undefined)
	}
	loadStack(g.idx).exec(vm)
	return
end:
	vm.pc++
}

func (g *loadMixedStack1) exec(vm *vm) {
	stash := vm.stash
	name := g.name
	level := int(g.level)
	for i := 0; i < level; i++ {
		if v, found := stash.getByName(name, g.strict); found {
			if g.callee {
				if stash.obj != nil {
					vm.push(valObj(stash.obj))
				} else {
					vm.push(_undefined)
				}
			}
			vm.push(v)
			goto end
		}
		stash = stash.outer
	}
	if g.callee {
		vm.push(_undefined)
	}
	loadStack1(g.idx).exec(vm)
	return
end:
	vm.pc++
}

type loadMixedStackLex loadMixedStack

// same as loadMixedStackLex but when the arguments have been moved into stash
type loadMixedStack1Lex loadMixedStack

func (g *loadMixedStackLex) exec(vm *vm) {
	stash := vm.stash
	name := g.name
	level := int(g.level)
	for i := 0; i < level; i++ {
		if v, found := stash.getByName(name, g.strict); found {
			if g.callee {
				if stash.obj != nil {
					vm.push(valObj(stash.obj))
				} else {
					vm.push(_undefined)
				}
			}
			vm.push(v)
			goto end
		}
		stash = stash.outer
	}
	if g.callee {
		vm.push(_undefined)
	}
	loadStackLex(g.idx).exec(vm)
	return
end:
	vm.pc++
}

func (g *loadMixedStack1Lex) exec(vm *vm) {
	stash := vm.stash
	name := g.name
	level := int(g.level)
	for i := 0; i < level; i++ {
		if v, found := stash.getByName(name, g.strict); found {
			if g.callee {
				if stash.obj != nil {
					vm.push(valObj(stash.obj))
				} else {
					vm.push(_undefined)
				}
			}
			vm.push(v)
			goto end
		}
		stash = stash.outer
	}
	if g.callee {
		vm.push(_undefined)
	}
	loadStack1Lex(g.idx).exec(vm)
	return
end:
	vm.pc++
}

type resolveMixed struct {
	name   unistring.String
	idx    uint32
	typ    varType
	strict bool
}

func newStashRef(typ varType, name unistring.String, v *[]Value, idx int) ref {
	switch typ {
	case varTypeVar:
		return &stashRef{
			n:   name,
			v:   v,
			idx: idx,
		}
	case varTypeLet:
		return &stashRefLex{
			stashRef: stashRef{
				n:   name,
				v:   v,
				idx: idx,
			},
		}
	case varTypeConst, varTypeStrictConst:
		return &stashRefConst{
			stashRefLex: stashRefLex{
				stashRef: stashRef{
					n:   name,
					v:   v,
					idx: idx,
				},
			},
			strictConst: typ == varTypeStrictConst,
		}
	}
	panic("unsupported var type")
}

func (r *resolveMixed) exec(vm *vm) {
	level := int(r.idx >> 24)
	idx := r.idx & 0x00FFFFFF
	stash := vm.stash
	var ref ref
	for i := 0; i < level; i++ {
		ref = stash.getRefByName(r.name, r.strict)
		if ref != nil {
			goto end
		}
		stash = stash.outer
	}

	if stash != nil {
		ref = newStashRef(r.typ, r.name, &stash.values, int(idx))
		goto end
	}

	ref = &unresolvedRef{
		runtime: vm.r,
		name:    r.name,
	}

end:
	vm.refStack = append(vm.refStack, ref)
	vm.pc++
}

type resolveMixedStack struct {
	name   unistring.String
	idx    int
	typ    varType
	level  uint8
	strict bool
}

type resolveMixedStack1 resolveMixedStack

func (r *resolveMixedStack) exec(vm *vm) {
	level := int(r.level)
	stash := vm.stash
	var ref ref
	var idx int
	for i := 0; i < level; i++ {
		ref = stash.getRefByName(r.name, r.strict)
		if ref != nil {
			goto end
		}
		stash = stash.outer
	}

	if r.idx > 0 {
		idx = vm.sb + vm.args + r.idx
	} else {
		idx = vm.sb - r.idx
	}

	ref = newStashRef(r.typ, r.name, (*[]Value)(&vm.stack), idx)

end:
	vm.refStack = append(vm.refStack, ref)
	vm.pc++
}

func (r *resolveMixedStack1) exec(vm *vm) {
	level := int(r.level)
	stash := vm.stash
	var ref ref
	for i := 0; i < level; i++ {
		ref = stash.getRefByName(r.name, r.strict)
		if ref != nil {
			goto end
		}
		stash = stash.outer
	}

	ref = newStashRef(r.typ, r.name, (*[]Value)(&vm.stack), vm.sb+r.idx)

end:
	vm.refStack = append(vm.refStack, ref)
	vm.pc++
}

type _getValue struct{}

var getValue _getValue

func (_getValue) exec(vm *vm) {
	ref := vm.refStack[len(vm.refStack)-1]
	vm.push(nilSafe(ref.get()))
	vm.pc++
}

type _putValue struct{}

var putValue _putValue

func (_putValue) exec(vm *vm) {
	l := len(vm.refStack) - 1
	ref := vm.refStack[l]
	vm.refStack[l] = nil
	vm.refStack = vm.refStack[:l]
	ref.set(vm.stack[vm.sp-1])
	vm.pc++
}

type _popRef struct{}

var popRef _popRef

func (_popRef) exec(vm *vm) {
	l := len(vm.refStack) - 1
	vm.refStack[l] = nil
	vm.refStack = vm.refStack[:l]
	vm.pc++
}

type _putValueP struct{}

var putValueP _putValueP

func (_putValueP) exec(vm *vm) {
	l := len(vm.refStack) - 1
	ref := vm.refStack[l]
	vm.refStack[l] = nil
	vm.refStack = vm.refStack[:l]
	ref.set(vm.stack[vm.sp-1])
	vm.sp--
	vm.pc++
}

type _initValueP struct{}

var initValueP _initValueP

func (_initValueP) exec(vm *vm) {
	l := len(vm.refStack) - 1
	ref := vm.refStack[l]
	vm.refStack[l] = nil
	vm.refStack = vm.refStack[:l]
	ref.init(vm.stack[vm.sp-1])
	vm.sp--
	vm.pc++
}

// getGlobalBinding resolves a binding in the global object environment record per the Global
// Environment Record's GetBindingValue(N, S) semantics: HasProperty(bindingObject, N) first (so the
// Proxy 'has' trap is correctly consulted when the global object is a Proxy), then Get.
// Returns nil if the binding does not exist.
func (vm *vm) getGlobalBinding(name unistring.String) Value {
	if v, exists := vm.r.globalObject.self.hasAndGetStr(name, Value{}); exists {
		return v
	}
	return Value{}
}

// loadDynamic loads a dynamically resolved variable. Its stash scan implements the strict
// GetBindingValue(N, S) semantics of object stashes (i.e. the objects of 'with' statements): if the
// binding has been deleted — which can happen via a Symbol.unscopables getter — a ReferenceError is
// thrown in strict mode. The global fallback follows the Global Environment Record's
// GetBindingValue(N, S) semantics (see getGlobalBinding).
type loadDynamic struct {
	name   unistring.String
	strict bool
}

func (n loadDynamic) exec(vm *vm) {
	name := n.name
	var val Value
	for stash := vm.stash; stash != nil; stash = stash.outer {
		if v, exists := stash.getByName(name, n.strict); exists {
			val = v
			break
		}
	}
	if isEmptyValue(val) {
		val = vm.getGlobalBinding(name)
		if isEmptyValue(val) {
			vm.throw(vm.r.newReferenceError(name))
			return
		}
	}
	vm.push(val)
	vm.pc++
}

type loadDynamicRef loadDynamic

func (n loadDynamicRef) exec(vm *vm) {
	name := n.name
	var val Value
	for stash := vm.stash; stash != nil; stash = stash.outer {
		if v, exists := stash.getByName(name, n.strict); exists {
			val = v
			break
		}
	}
	if isEmptyValue(val) {
		val = vm.getGlobalBinding(name)
		if isEmptyValue(val) {
			val = mkUnresolvedValue(valueUnresolved{r: vm.r, ref: name})
		}
	}
	vm.push(val)
	vm.pc++
}

type loadDynamicCallee loadDynamic

func (n loadDynamicCallee) exec(vm *vm) {
	name := n.name
	var val Value
	var callee *Object
	for stash := vm.stash; stash != nil; stash = stash.outer {
		if v, exists := stash.getByName(name, n.strict); exists {
			callee = stash.obj
			val = v
			break
		}
	}
	if isEmptyValue(val) {
		val = vm.getGlobalBinding(name)
		if isEmptyValue(val) {
			val = mkUnresolvedValue(valueUnresolved{r: vm.r, ref: name})
		}
	}
	if callee != nil {
		vm.push(valObj(callee))
	} else {
		vm.push(_undefined)
	}
	vm.push(val)
	vm.pc++
}

type _pop struct{}

var pop _pop

func (_pop) exec(vm *vm) {
	vm.sp--
	vm.pc++
}

func (vm *vm) callEval(n int, strict bool) {
	if vm.r.toObject(vm.stack[vm.sp-n-1]) == vm.r.global.Eval {
		if n > 0 {
			srcVal := vm.stack[vm.sp-n]
			if src, ok := asString(srcVal); ok { // asString does not flatten concat strings in the stage-6 representation
				ret := vm.r.eval(src, true, strict)
				vm.stack[vm.sp-n-2] = ret
			} else {
				vm.stack[vm.sp-n-2] = srcVal
			}
		} else {
			vm.stack[vm.sp-n-2] = _undefined
		}

		vm.sp -= n + 1
		vm.pc++
	} else {
		call(n).exec(vm)
	}
}

type callEval uint32

func (numargs callEval) exec(vm *vm) {
	vm.callEval(int(numargs), false)
}

type callEvalStrict uint32

func (numargs callEvalStrict) exec(vm *vm) {
	vm.callEval(int(numargs), true)
}

type _callEvalVariadic struct{}

var callEvalVariadic _callEvalVariadic

func (_callEvalVariadic) exec(vm *vm) {
	vm.callEval(vm.countVariadicArgs()-2, false)
}

type _callEvalVariadicStrict struct{}

var callEvalVariadicStrict _callEvalVariadicStrict

func (_callEvalVariadicStrict) exec(vm *vm) {
	vm.callEval(vm.countVariadicArgs()-2, true)
}

type _boxThis struct{}

var boxThis _boxThis

func (_boxThis) exec(vm *vm) {
	v := vm.stack[vm.sb]
	if isUndefinedValue(v) || isNullValue(v) {
		vm.stack[vm.sb] = valObj(vm.r.globalObject)
	} else {
		vm.stack[vm.sb] = valObj(v.ToObject(vm.r))
	}
	vm.pc++
}

var variadicMarker Value = valSym(newSymbol(strASCII(asciiString("[variadic marker]"))))

type _startVariadic struct{}

var startVariadic _startVariadic

func (_startVariadic) exec(vm *vm) {
	vm.push(variadicMarker)
	vm.pc++
}

type _callVariadic struct{}

var callVariadic _callVariadic

func (vm *vm) countVariadicArgs() int {
	count := 0
	for i := vm.sp - 1; i >= 0; i-- {
		if identical(vm.stack[i], variadicMarker) {
			return count
		}
		count++
	}
	panic("Variadic marker was not found. Compiler bug.")
}

func (_callVariadic) exec(vm *vm) {
	call(vm.countVariadicArgs() - 2).exec(vm)
}

type _endVariadic struct{}

var endVariadic _endVariadic

func (_endVariadic) exec(vm *vm) {
	vm.sp--
	vm.stack[vm.sp-1] = vm.stack[vm.sp]
	vm.pc++
}

type call uint32

func (numargs call) exec(vm *vm) {
	// this
	// callee
	// arg0
	// ...
	// arg<numargs-1>
	n := int(numargs)
	v := vm.stack[vm.sp-n-1] // callee
	if obj, ok := asObject(v); ok && vm.callDirect(obj, n) {
		return
	}
	obj := vm.toCallee(v)

	obj.self.vmCall(vm, n)
}

var enableDirectCall = true

// callDirect is the Issue #78 PR1 fast path shared by call and callNum:
// for a plain function whose first instruction is enterFuncStashless (or,
// since Issue #147, enterFunc), it performs funcObject.vmCall and the
// enter in one step and resumes the callee at pc 1. Returns false to
// request the generic vmCall path.
func (vm *vm) callDirect(obj *Object, n int) bool {
	if !enableDirectCall {
		return false
	}
	f, ok := obj.self.(*funcObject)
	if !ok {
		return false
	}
	enter := vm.enterFuncObject
	if f.prg.noNumSlots && vm.canPushCtxMicro() {
		enter = vm.enterFuncObjectMicro
	}
	if de := f.prg.directEnter; de != nil {
		enter(f, n)
		de.enter(vm)
	} else if de := f.prg.directEnterFunc; de != nil {
		enter(f, n)
		de.enter(vm)
	} else {
		return false
	}
	vm.pc = 1
	countCallDirect()
	return true
}

func (vm *vm) clearStack() {
	sp := vm.sp
	if sp > len(vm.stack) {
		time.Sleep(time.Second)
	}
	stackTail := vm.stack[sp:]
	for i := range stackTail {
		stackTail[i] = Value{}
	}
	vm.stack = vm.stack[:sp]
}

type enterBlock struct {
	names     map[unistring.String]uint32
	stashSize uint32
	stackSize uint32
}

func (e *enterBlock) exec(vm *vm) {
	if e.stashSize > 0 {
		if len(e.names) > 0 {
			vm.newStashValues(e.stashSize)
			vm.stash.names = e.names
		} else if !vm.newPendingStash(e.stashSize) {
			vm.newStashValues(e.stashSize)
		}
	}
	ss := int(e.stackSize)
	vm.stack.expand(vm.sp + ss - 1)
	vv := vm.stack[vm.sp : vm.sp+ss]
	for i := range vv {
		vv[i] = Value{}
	}
	vm.sp += ss
	vm.pc++
}

type enterCatchBlock struct {
	names     map[unistring.String]uint32
	stashSize uint32
	stackSize uint32
}

func (e *enterCatchBlock) exec(vm *vm) {
	vm.newStashValues(e.stashSize)
	if len(e.names) > 0 {
		vm.stash.names = e.names
	}
	vm.sp--
	vm.stash.values[0] = vm.stack[vm.sp]
	ss := int(e.stackSize)
	vm.stack.expand(vm.sp + ss - 1)
	vv := vm.stack[vm.sp : vm.sp+ss]
	for i := range vv {
		vv[i] = Value{}
	}
	vm.sp += ss
	vm.pc++
}

type leaveBlock struct {
	stackSize uint32
	popStash  bool
}

func (l *leaveBlock) exec(vm *vm) {
	if l.popStash {
		s := vm.stash
		vm.stash = s.outer
		if s.isPending() {
			vm.pendRelease(s.slot)
		}
	}
	if ss := l.stackSize; ss > 0 {
		vm.sp -= int(ss)
	}
	vm.pc++
}

type enterFunc struct {
	names       map[unistring.String]uint32
	stashSize   uint32
	stackSize   uint32
	numArgs     uint32
	funcType    funcType
	argsToStash bool
	extensible  bool
}

func (e *enterFunc) exec(vm *vm) {
	e.enter(vm)
	vm.pc++
}

// enter performs exec without advancing pc, so that callDirect and
// _newCall can run it inline and resume the callee at pc 1 (the
// stashing counterpart of enterFuncStashless.enter).
//
// Input stack:
//
// callee
// this
// arg0
// ...
// argN
// <- sp
//
// Output stack:
//
// this <- sb
// <local stack vars...>
// <- sp
func (e *enterFunc) enter(vm *vm) {
	sp := vm.sp
	vm.sb = sp - vm.args - 1
	// Scopes that may be looked up or extended by name, and activations
	// with extra arguments kept in the stash, keep the immediate
	// allocation (Issue #216).
	if len(e.names) > 0 || e.extensible || e.argsToStash && vm.args > int(e.numArgs) || !vm.newPendingStash(e.stashSize) {
		vm.newStashValues(e.stashSize)
	}
	stash := vm.stash
	stash.funcType = e.funcType
	if len(e.names) > 0 {
		if e.extensible {
			m := make(map[unistring.String]uint32, len(e.names))
			for name, idx := range e.names {
				m[name] = idx
			}
			stash.names = m
		} else {
			stash.names = e.names
		}
	}

	ss := int(e.stackSize)
	ea := 0
	if e.argsToStash {
		offset := vm.args - int(e.numArgs)
		copy(stash.values, vm.stack[sp-vm.args:sp])
		if offset > 0 {
			vm.stash.extraArgs = make([]Value, offset)
			copy(stash.extraArgs, vm.stack[sp-offset:])
		} else {
			vv := stash.values[vm.args:e.numArgs]
			for i := range vv {
				vv[i] = _undefined
			}
		}
		sp -= vm.args
	} else {
		d := int(e.numArgs) - vm.args
		if d > 0 {
			ss += d
			ea = d
			vm.args = int(e.numArgs)
		}
	}
	vm.stack.expand(sp + ss - 1)
	if ea > 0 {
		vv := vm.stack[sp : vm.sp+ea]
		for i := range vv {
			vv[i] = _undefined
		}
	}
	vv := vm.stack[sp+ea : sp+ss]
	for i := range vv {
		vv[i] = Value{}
	}
	vm.sp = sp + ss
}

// Similar to enterFunc, but for when arguments may be accessed before they are initialised,
// e.g. by an eval() code or from a closure, or from an earlier initialiser code.
// In this case the arguments remain on stack, first argsToCopy of them are copied to the stash.
type enterFunc1 struct {
	names      map[unistring.String]uint32
	stashSize  uint32
	numArgs    uint32
	argsToCopy uint32
	funcType   funcType
	extensible bool
}

func (e *enterFunc1) exec(vm *vm) {
	sp := vm.sp
	vm.sb = sp - vm.args - 1
	vm.newStashValues(e.stashSize)
	stash := vm.stash
	stash.funcType = e.funcType
	if len(e.names) > 0 {
		if e.extensible {
			m := make(map[unistring.String]uint32, len(e.names))
			for name, idx := range e.names {
				m[name] = idx
			}
			stash.names = m
		} else {
			stash.names = e.names
		}
	}
	offset := vm.args - int(e.argsToCopy)
	if offset > 0 {
		copy(stash.values, vm.stack[sp-vm.args:sp-offset])
		if offset := vm.args - int(e.numArgs); offset > 0 {
			vm.stash.extraArgs = make([]Value, offset)
			copy(stash.extraArgs, vm.stack[sp-offset:])
		}
	} else {
		copy(stash.values, vm.stack[sp-vm.args:sp])
		if int(e.argsToCopy) > vm.args {
			vv := stash.values[vm.args:e.argsToCopy]
			for i := range vv {
				vv[i] = _undefined
			}
		}
	}

	vm.pc++
}

// Finalises the initialisers section and starts the function body which has its own
// scope. When used in conjunction with enterFunc1 adjustStack is set to true which
// causes the arguments to be removed from the stack.
type enterFuncBody struct {
	enterBlock
	funcType    funcType
	extensible  bool
	adjustStack bool
}

func (e *enterFuncBody) exec(vm *vm) {
	if e.stashSize > 0 || e.extensible {
		vm.newStashValues(e.stashSize)
		stash := vm.stash
		stash.funcType = e.funcType
		if len(e.names) > 0 {
			if e.extensible {
				m := make(map[unistring.String]uint32, len(e.names))
				for name, idx := range e.names {
					m[name] = idx
				}
				stash.names = m
			} else {
				stash.names = e.names
			}
		}
	}
	sp := vm.sp
	if e.adjustStack {
		sp -= vm.args
	}
	nsp := sp + int(e.stackSize)
	if e.stackSize > 0 {
		vm.stack.expand(nsp - 1)
		vv := vm.stack[sp:nsp]
		for i := range vv {
			vv[i] = Value{}
		}
	}
	vm.sp = nsp
	vm.pc++
}

type _ret struct{}

var ret _ret

func (_ret) exec(vm *vm) {
	if vm.interruptUnwind != nil {
		// A return must not discard a hard interrupt that is
		// unwinding through a 'finally' block of this function
		// (ordinary JS would let the return swallow the pending
		// exception, but a host abort is not a JS exception):
		// rethrow the interrupt instead of returning. Only frames
		// owned by this activation (callStackLen equal to the
		// current call stack length) can hold it; a helper called
		// from inside a finally block owns no such frame and
		// returns normally.
		for i := len(vm.tryStack) - 1; i >= 0; i-- {
			tf := &vm.tryStack[i]
			if int(tf.callStackLen) != len(vm.callStack) {
				continue
			}
			if tf.exception != nil && tf.exception.interrupt != nil {
				ex := tf.exception
				tf.exception = nil
				vm.throw(ex)
				return
			}
		}
	}
	// callee -3
	// this -2 <- sb
	// retval -1

	vm.stack[vm.sb-1] = vm.stack[vm.sp-1]
	vm.sp = vm.sb
	vm.popCtx()
	vm.pc++
	// Numeric capture (Issue #5 candidate 2): a callNum in the caller
	// armed vm.numCapture; the instruction at the return target must
	// be exactly the _toNum it absorbed, otherwise the flag is stale
	// (e.g. armed by a call that completed through another path) and
	// is simply dropped.
	if vm.numCapture != 0 {
		tmp := uint32(vm.numCapture - 1)
		vm.numCapture = 0
		if vm.pc >= 0 && vm.pc < len(vm.prg.code) {
			if tn, ok := vm.prg.code[vm.pc].(_toNum); ok && tn.idx == tmp {
				v := vm.stack[vm.sp-1]
				vm.sp--
				vm.setFusedTmp(tmp, numericTmp(v)) // advances pc past the _toNum
			}
		}
	}
}

type cret uint32

func (c cret) exec(vm *vm) {
	vm.stack[vm.sb] = *vm.getStashPtr(uint32(c))
	ret.exec(vm)
}

type enterFuncStashless struct {
	stackSize uint32
	args      uint32
}

func (e *enterFuncStashless) exec(vm *vm) {
	e.enter(vm)
	vm.pc++
}

// enter performs exec without advancing pc, so that callDirect and
// _newCall can run it inline and resume the callee at pc 1 (Issue #78).
func (e *enterFuncStashless) enter(vm *vm) {
	sp := vm.sp
	vm.sb = sp - vm.args - 1
	d := int(e.args) - vm.args
	if d > 0 {
		ss := sp + int(e.stackSize) + d
		vm.stack.expand(ss)
		vv := vm.stack[sp : sp+d]
		for i := range vv {
			vv[i] = _undefined
		}
		vv = vm.stack[sp+d : ss]
		for i := range vv {
			vv[i] = Value{}
		}
		vm.args = int(e.args)
		vm.sp = ss
	} else {
		if e.stackSize > 0 {
			ss := sp + int(e.stackSize)
			vm.stack.expand(ss)
			vv := vm.stack[sp:ss]
			for i := range vv {
				vv[i] = Value{}
			}
			vm.sp = ss
		}
	}
}

type newFuncInstruction interface {
	getPrg() *Program
}

type newFunc struct {
	prg    *Program
	name   unistring.String
	source string

	length int
	strict bool
}

func (n *newFunc) exec(vm *vm) {
	var obj *funcObject
	if s := vm.stash; s != nil && s.fwd == s && len(s.values) > 0 && len(s.values) <= funcStashMaxValues {
		// First capture of a pending stash (Issue #216): materialise it
		// in the function object's own allocation.
		var into *stash
		obj, into = vm.r.newFuncStash(n.name, n.length, n.strict, len(s.values))
		obj.stash = vm.heapStash(s, into)
	} else {
		obj = vm.r.newFunc(n.name, n.length, n.strict)
		obj.stash = vm.captureStash()
	}
	obj.prg = n.prg
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(valObj(obj.val))
	vm.pc++
}

func (n *newFunc) getPrg() *Program {
	return n.prg
}

type newAsyncFunc struct {
	newFunc
}

func (n *newAsyncFunc) exec(vm *vm) {
	obj := vm.r.newAsyncFunc(n.name, n.length, n.strict)
	obj.prg = n.prg
	obj.stash = vm.captureStash()
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(valObj(obj.val))
	vm.pc++
}

type loadModulePromise struct {
	moduleCore ModuleRecord
}

func (n *loadModulePromise) exec(vm *vm) {
	mi := vm.r.modules[n.moduleCore].(*SourceTextModuleInstance)
	vm.push(valObj(mi.pcap.promise))
	vm.pc++
}

type newModule struct {
	newAsyncFunc
	moduleCore ModuleRecord
}

func (n *newModule) exec(vm *vm) {
	obj := vm.r.newAsyncFunc(n.name, n.length, n.strict)
	obj.prg = n.prg
	obj.stash = vm.captureStash()
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(valObj(obj.val))
	vm.pc++
}

type setModulePromise struct {
	moduleCore ModuleRecord
}

func (n *setModulePromise) exec(vm *vm) {
	mi := vm.r.modules[n.moduleCore].(*SourceTextModuleInstance)
	mi.asyncPromise = vm.pop().Export().(*Promise)
	vm.pc++
}

type newGeneratorFunc struct {
	newFunc
}

func (n *newGeneratorFunc) exec(vm *vm) {
	obj := vm.r.newGeneratorFunc(n.name, n.length, n.strict)
	obj.prg = n.prg
	obj.stash = vm.captureStash()
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(valObj(obj.val))
	vm.pc++
}

type newAsyncGeneratorFunc struct {
	newFunc
}

func (n *newAsyncGeneratorFunc) exec(vm *vm) {
	obj := vm.r.newAsyncGeneratorFunc(n.name, n.length, n.strict)
	obj.prg = n.prg
	obj.stash = vm.captureStash()
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(valObj(obj.val))
	vm.pc++
}

type newMethod struct {
	newFunc
	homeObjOffset uint32
}

func (n *newMethod) _exec(vm *vm, obj *methodFuncObject) {
	obj.prg = n.prg
	obj.stash = vm.captureStash()
	obj.privEnv = vm.privEnv
	obj.src = n.source
	if n.homeObjOffset > 0 {
		obj.homeObject = vm.r.toObject(vm.stack[vm.sp-int(n.homeObjOffset)])
	}
	vm.push(valObj(obj.val))
	vm.pc++
}

func (n *newMethod) exec(vm *vm) {
	n._exec(vm, vm.r.newMethod(n.name, n.length, n.strict))
}

type newAsyncMethod struct {
	newMethod
}

func (n *newAsyncMethod) exec(vm *vm) {
	obj := vm.r.newAsyncMethod(n.name, n.length, n.strict)
	n._exec(vm, &obj.methodFuncObject)
}

type newGeneratorMethod struct {
	newMethod
}

func (n *newGeneratorMethod) exec(vm *vm) {
	obj := vm.r.newGeneratorMethod(n.name, n.length, n.strict)
	n._exec(vm, &obj.methodFuncObject)
}

type newAsyncGeneratorMethod struct {
	newMethod
}

func (n *newAsyncGeneratorMethod) exec(vm *vm) {
	obj := vm.r.newAsyncGeneratorMethod(n.name, n.length, n.strict)
	n._exec(vm, &obj.methodFuncObject)
}

type newArrowFunc struct {
	newFunc
}

type newAsyncArrowFunc struct {
	newArrowFunc
}

func getFuncObject(v Value) *Object {
	if o, ok := asObject(v); ok {
		if fn, ok := o.self.(*arrowFuncObject); ok {
			return fn.funcObj
		}
		return o
	}
	if isUndefinedValue(v) || isNullValue(v) {
		return nil
	}
	panic(typeError("Value is not an Object"))
}

func getHomeObject(v Value) *Object {
	if o, ok := asObject(v); ok {
		switch fn := o.self.(type) {
		case *methodFuncObject:
			return fn.homeObject
		case *generatorMethodFuncObject:
			return fn.homeObject
		case *asyncMethodFuncObject:
			return fn.homeObject
		case *asyncGeneratorMethodFuncObject:
			return fn.homeObject
		case *classFuncObject:
			return o.runtime.toObject(fn.getStr("prototype", Value{}))
		case *arrowFuncObject:
			return getHomeObject(valObj(fn.funcObj))
		case *asyncArrowFuncObject:
			return getHomeObject(valObj(fn.funcObj))
		}
	}
	panic(newTypeError("Compiler bug: getHomeObject() on the wrong value: %T", v))
}

func (n *newArrowFunc) _exec(vm *vm, obj *arrowFuncObject) {
	obj.prg = n.prg
	obj.stash = vm.captureStash()
	obj.privEnv = vm.privEnv
	obj.src = n.source
	if vm.sb > 0 {
		obj.funcObj = getFuncObject(vm.stack[vm.sb-1])
	}
	vm.push(valObj(obj.val))
	vm.pc++
}

type runtimeSyntaxError string

func (a runtimeSyntaxError) exec(vm *vm) {
	panic(vm.r.newError(vm.r.getSyntaxError(), (string)(a)))
}

func (n *newArrowFunc) exec(vm *vm) {
	n._exec(vm, vm.r.newArrowFunc(n.name, n.length, n.strict))
}

func (n *newAsyncArrowFunc) exec(vm *vm) {
	obj := vm.r.newAsyncArrowFunc(n.name, n.length, n.strict)
	n._exec(vm, &obj.arrowFuncObject)
}

func (vm *vm) alreadyDeclared(name unistring.String) Value {
	return vm.r.newErrorf(vm.r.getSyntaxError(), "Identifier '%s' has already been declared", name)
}

func (vm *vm) checkBindVarsGlobal(names []unistring.String) {
	o := vm.r.globalObject.self
	sn := vm.r.global.stash.names
	if bo, ok := o.(*baseObject); ok {
		// shortcut
		if bo.extensible {
			for _, name := range names {
				if _, exists := sn[name]; exists {
					panic(vm.alreadyDeclared(name))
				}
			}
		} else {
			for _, name := range names {
				if !bo.hasOwnPropertyStr(name) {
					panic(vm.r.NewTypeError("Cannot define global variable '%s', global object is not extensible", name))
				}
				if _, exists := sn[name]; exists {
					panic(vm.alreadyDeclared(name))
				}
			}
		}
	} else {
		for _, name := range names {
			if !o.hasOwnPropertyStr(name) && !o.isExtensible() {
				panic(vm.r.NewTypeError("Cannot define global variable '%s', global object is not extensible", name))
			}
			if _, exists := sn[name]; exists {
				panic(vm.alreadyDeclared(name))
			}
		}
	}
}

func (vm *vm) createGlobalVarBindings(names []unistring.String, d bool) {
	o := vm.r.globalObject.self
	if bo, ok := o.(*templatedObject); ok {
		for _, name := range names {
			if !bo.hasOwnPropertyStr(name) && bo.extensible {
				bo._putProp(name, _undefined, true, true, d)
			}
		}
	} else {
		var cf Flag
		if d {
			cf = FLAG_TRUE
		} else {
			cf = FLAG_FALSE
		}
		for _, name := range names {
			if !o.hasOwnPropertyStr(name) && o.isExtensible() {
				o.defineOwnPropertyStr(name, PropertyDescriptor{
					Value:        _undefined,
					Writable:     FLAG_TRUE,
					Enumerable:   FLAG_TRUE,
					Configurable: cf,
				}, true)
				o.setOwnStr(name, _undefined, false)
			}
		}
	}
}

func (vm *vm) createGlobalFuncBindings(names []unistring.String, d bool) {
	o := vm.r.globalObject.self
	b := vm.sp - len(names)
	var shortcutObj *templatedObject
	if o, ok := o.(*templatedObject); ok {
		shortcutObj = o
	}
	for i, name := range names {
		var desc PropertyDescriptor
		prop := o.getOwnPropStr(name)
		desc.Value = vm.stack[b+i]
		if shortcutObj != nil && isEmptyValue(prop) && shortcutObj.extensible {
			shortcutObj._putProp(name, desc.Value, true, true, d)
		} else {
			if prop, ok := asProp(prop); ok && !prop.configurable {
				// no-op
			} else {
				desc.Writable = FLAG_TRUE
				desc.Enumerable = FLAG_TRUE
				if d {
					desc.Configurable = FLAG_TRUE
				} else {
					desc.Configurable = FLAG_FALSE
				}
			}
			if shortcutObj != nil {
				shortcutObj.defineOwnPropertyStr(name, desc, true)
			} else {
				o.defineOwnPropertyStr(name, desc, true)
				o.setOwnStr(name, desc.Value, false) // not a bug, see https://262.ecma-international.org/#sec-createglobalfunctionbinding
			}
		}
	}
	vm.sp = b
}

func (vm *vm) checkBindFuncsGlobal(names []unistring.String) {
	o := vm.r.globalObject.self
	sn := vm.r.global.stash.names
	for _, name := range names {
		if _, exists := sn[name]; exists {
			panic(vm.alreadyDeclared(name))
		}
		prop := o.getOwnPropStr(name)
		allowed := true
		if isEmptyValue(prop) {
			allowed = o.isExtensible()
		} else if p, ok := asProp(prop); ok {
			allowed = p.configurable || p.getterFunc == nil && p.setterFunc == nil && p.writable && p.enumerable
		}
		if !allowed {
			panic(vm.r.NewTypeError("Cannot redefine global function '%s'", name))
		}
	}
}

func (vm *vm) checkBindLexGlobal(names []unistring.String) {
	o := vm.r.globalObject.self
	s := &vm.r.global.stash
	for _, name := range names {
		if _, exists := s.names[name]; exists {
			goto fail
		}
		if prop, ok := asProp(o.getOwnPropStr(name)); ok && !prop.configurable {
			goto fail
		}
		continue
	fail:
		panic(vm.alreadyDeclared(name))
	}
}

type bindVars struct {
	names     []unistring.String
	deletable bool
}

func (d *bindVars) exec(vm *vm) {
	var target *stash
	for _, name := range d.names {
		for s := vm.stash; s != nil; s = s.outer {
			if idx, exists := s.names[name]; exists && idx&maskVar == 0 {
				vm.throw(vm.alreadyDeclared(name))
				return
			}
			if s.isVariable() {
				target = s
				break
			}
		}
	}
	if target == nil {
		target = vm.stash
	}
	deletable := d.deletable
	for _, name := range d.names {
		target.createBinding(name, deletable)
	}
	vm.pc++
}

type bindGlobal struct {
	vars, funcs, lets, consts []unistring.String

	deletable bool
}

func (b *bindGlobal) exec(vm *vm) {
	vm.checkBindFuncsGlobal(b.funcs)
	vm.checkBindLexGlobal(b.lets)
	vm.checkBindLexGlobal(b.consts)
	vm.checkBindVarsGlobal(b.vars)

	s := &vm.r.global.stash
	for _, name := range b.lets {
		s.createLexBinding(name, false)
		if c := vm.r.globalLoads; c != nil {
			c.invalidate(name)
		}
	}
	for _, name := range b.consts {
		s.createLexBinding(name, true)
		if c := vm.r.globalLoads; c != nil {
			c.invalidate(name)
		}
	}
	vm.createGlobalFuncBindings(b.funcs, b.deletable)
	vm.createGlobalVarBindings(b.vars, b.deletable)
	vm.pc++
}

type jneP int32

func (j jneP) exec(vm *vm) {
	vm.sp--
	if !vm.stack[vm.sp].ToBoolean() {
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type jeqP int32

func (j jeqP) exec(vm *vm) {
	vm.sp--
	if vm.stack[vm.sp].ToBoolean() {
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type jeq int32

func (j jeq) exec(vm *vm) {
	if vm.stack[vm.sp-1].ToBoolean() {
		vm.pc += int(j)
	} else {
		vm.sp--
		vm.pc++
	}
}

type jne int32

func (j jne) exec(vm *vm) {
	if !vm.stack[vm.sp-1].ToBoolean() {
		vm.pc += int(j)
	} else {
		vm.sp--
		vm.pc++
	}
}

type jdef int32

func (j jdef) exec(vm *vm) {
	if !isUndefinedValue(vm.stack[vm.sp-1]) {
		vm.pc += int(j)
	} else {
		vm.sp--
		vm.pc++
	}
}

type jdefP int32

func (j jdefP) exec(vm *vm) {
	if !isUndefinedValue(vm.stack[vm.sp-1]) {
		vm.pc += int(j)
	} else {
		vm.pc++
	}
	vm.sp--
}

type jopt int32

func (j jopt) exec(vm *vm) {
	switch v := vm.stack[vm.sp-1]; {
	case isNullValue(v):
		vm.stack[vm.sp-1] = _undefined
		fallthrough
	case isUndefinedValue(v):
		vm.pc += int(j)
	default:
		vm.pc++
	}
}

type joptc int32

func (j joptc) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	isMember := isMemberUnresolved(v)
	if isNullishValue(v) || isMember {
		vm.sp--
		vm.stack[vm.sp-1] = _undefined
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type joptdel int32

func (j joptdel) exec(vm *vm) {
	if isNullishValue(vm.stack[vm.sp-1]) {
		vm.stack[vm.sp-1] = valueTrue
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type joptdelc int32

func (j joptdelc) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	isMember := isMemberUnresolved(v)
	if isNullishValue(v) || isMember {
		vm.sp--
		vm.stack[vm.sp-1] = valueTrue
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type joptdelP int32

func (j joptdelP) exec(vm *vm) {
	if isNullishValue(vm.stack[vm.sp-1]) {
		vm.sp--
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type joptdelcP int32

func (j joptdelcP) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	isMember := isMemberUnresolved(v)
	if isNullishValue(v) || isMember {
		vm.sp -= 2
		vm.pc += int(j)
	} else {
		vm.pc++
	}
}

type jcoalesc int32

func (j jcoalesc) exec(vm *vm) {
	if isNullishValue(vm.stack[vm.sp-1]) {
		vm.sp--
		vm.pc++
	} else {
		vm.pc += int(j)
	}
}

type jcoalescP int32

func (j jcoalescP) exec(vm *vm) {
	vm.sp--
	if isNullishValue(vm.stack[vm.sp]) {
		vm.pc++
	} else {
		vm.pc += int(j)
	}
}

type _not struct{}

var not _not

func (_not) exec(vm *vm) {
	if vm.stack[vm.sp-1].ToBoolean() {
		vm.stack[vm.sp-1] = valueFalse
	} else {
		vm.stack[vm.sp-1] = valueTrue
	}
	vm.pc++
}

func toPrimitiveNumber(v Value) Value {
	if o, ok := asObject(v); ok {
		return o.toPrimitiveNumber()
	}
	return v
}

func toPrimitive(v Value) Value {
	if o, ok := asObject(v); ok {
		return o.toPrimitive()
	}
	return v
}

func cmp(px, py Value) Value {
	var ret bool
	xs, isPxString := asString(px) // asString does not flatten concat strings in the stage-6 representation
	ys, isPyString := asString(py)

	if isPxString && isPyString {
		ret = xs.CompareTo(ys) < 0
		goto end
	} else {
		if px, ok := asBigInt(px); ok && isPyString {
			ny, err := stringToBigInt(ys.toTrimmedUTF8())
			if err != nil {
				return _undefined
			}
			ret = (*big.Int)(px).Cmp(ny) < 0
			goto end
		}
		if py, ok := asBigInt(py); ok && isPxString {
			nx, err := stringToBigInt(xs.toTrimmedUTF8())
			if err != nil {
				return _undefined
			}
			ret = nx.Cmp((*big.Int)(py)) < 0
			goto end
		}
	}

	px = toNumeric(px)
	py = toNumeric(py)

	if nx, ok := asInt(px); ok {
		if ny, ok := asInt(py); ok {
			ret = nx < ny
			goto end
		}
		if ny, ok := asBigInt(py); ok {
			ret = big.NewInt(nx).Cmp((*big.Int)(ny)) < 0
			goto end
		}
	} else if nx, ok := asFloat(px); ok {
		if ny, ok := asBigInt(py); ok {
			switch {
			case math.IsNaN(nx):
				return _undefined
			case identical(px, _negativeInf): // px is the valueFloat itself; identical(nx) on the unboxed float would re-box it
				ret = true
				goto end
			}
			if bf := big.NewFloat(nx); bf.IsInt() {
				bi, _ := bf.Int(nil)
				ret = bi.Cmp((*big.Int)(ny)) < 0
			} else {
				ret = bf.Cmp(new(big.Float).SetInt((*big.Int)(ny))) < 0
			}
			goto end
		}
	} else if nx, ok := asBigInt(px); ok {
		if ny, ok := asInt(py); ok {
			ret = (*big.Int)(nx).Cmp(big.NewInt(ny)) < 0
			goto end
		}
		if ny, ok := asFloat(py); ok {
			switch {
			case math.IsNaN(ny):
				return _undefined
			case identical(py, _positiveInf): // py is the valueFloat itself; see above
				ret = true
				goto end
			}
			if bf := big.NewFloat(ny); bf.IsInt() {
				bi, _ := bf.Int(nil)
				ret = (*big.Int)(nx).Cmp(bi) < 0
			} else {
				ret = new(big.Float).SetInt((*big.Int)(nx)).Cmp(bf) < 0
			}
			goto end
		}
		if ny, ok := asBigInt(py); ok {
			ret = (*big.Int)(nx).Cmp((*big.Int)(ny)) < 0
			goto end
		}
	}

	if nx, ny := px.ToFloat(), py.ToFloat(); math.IsNaN(nx) || math.IsNaN(ny) {
		return _undefined
	} else {
		ret = nx < ny
	}

end:
	if ret {
		return valueTrue
	}
	return valueFalse
}

type _op_lt struct{}

var op_lt _op_lt

func (_op_lt) exec(vm *vm) {
	left := toPrimitiveNumber(vm.stack[vm.sp-2])
	right := toPrimitiveNumber(vm.stack[vm.sp-1])

	r := cmp(left, right)
	if isUndefinedValue(r) {
		vm.stack[vm.sp-2] = valueFalse
	} else {
		vm.stack[vm.sp-2] = r
	}
	vm.sp--
	vm.pc++
}

type _op_lte struct{}

var op_lte _op_lte

func (_op_lte) exec(vm *vm) {
	left := toPrimitiveNumber(vm.stack[vm.sp-2])
	right := toPrimitiveNumber(vm.stack[vm.sp-1])

	r := cmp(right, left)
	if isUndefinedValue(r) || identical(r, valueTrue) {
		vm.stack[vm.sp-2] = valueFalse
	} else {
		vm.stack[vm.sp-2] = valueTrue
	}

	vm.sp--
	vm.pc++
}

type _op_gt struct{}

var op_gt _op_gt

func (_op_gt) exec(vm *vm) {
	left := toPrimitiveNumber(vm.stack[vm.sp-2])
	right := toPrimitiveNumber(vm.stack[vm.sp-1])

	r := cmp(right, left)
	if isUndefinedValue(r) {
		vm.stack[vm.sp-2] = valueFalse
	} else {
		vm.stack[vm.sp-2] = r
	}
	vm.sp--
	vm.pc++
}

type _op_gte struct{}

var op_gte _op_gte

func (_op_gte) exec(vm *vm) {
	left := toPrimitiveNumber(vm.stack[vm.sp-2])
	right := toPrimitiveNumber(vm.stack[vm.sp-1])

	r := cmp(left, right)
	if isUndefinedValue(r) || identical(r, valueTrue) {
		vm.stack[vm.sp-2] = valueFalse
	} else {
		vm.stack[vm.sp-2] = valueTrue
	}

	vm.sp--
	vm.pc++
}

type _op_eq struct{}

var op_eq _op_eq

func (_op_eq) exec(vm *vm) {
	if vm.stack[vm.sp-2].Equals(vm.stack[vm.sp-1]) {
		vm.stack[vm.sp-2] = valueTrue
	} else {
		vm.stack[vm.sp-2] = valueFalse
	}
	vm.sp--
	vm.pc++
}

type _op_neq struct{}

var op_neq _op_neq

func (_op_neq) exec(vm *vm) {
	if vm.stack[vm.sp-2].Equals(vm.stack[vm.sp-1]) {
		vm.stack[vm.sp-2] = valueFalse
	} else {
		vm.stack[vm.sp-2] = valueTrue
	}
	vm.sp--
	vm.pc++
}

type _op_strict_eq struct{}

var op_strict_eq _op_strict_eq

func (_op_strict_eq) exec(vm *vm) {
	if vm.stack[vm.sp-2].StrictEquals(vm.stack[vm.sp-1]) {
		vm.stack[vm.sp-2] = valueTrue
	} else {
		vm.stack[vm.sp-2] = valueFalse
	}
	vm.sp--
	vm.pc++
}

type _op_strict_neq struct{}

var op_strict_neq _op_strict_neq

func (_op_strict_neq) exec(vm *vm) {
	if vm.stack[vm.sp-2].StrictEquals(vm.stack[vm.sp-1]) {
		vm.stack[vm.sp-2] = valueFalse
	} else {
		vm.stack[vm.sp-2] = valueTrue
	}
	vm.sp--
	vm.pc++
}

type _op_instanceof struct{}

var op_instanceof _op_instanceof

func (_op_instanceof) exec(vm *vm) {
	left := vm.stack[vm.sp-2]
	right := vm.r.toObject(vm.stack[vm.sp-1])

	if instanceOfOperator(left, right) {
		vm.stack[vm.sp-2] = valueTrue
	} else {
		vm.stack[vm.sp-2] = valueFalse
	}

	vm.sp--
	vm.pc++
}

type _op_in struct{}

var op_in _op_in

func (_op_in) exec(vm *vm) {
	left := vm.stack[vm.sp-2]
	right := vm.r.toObject(vm.stack[vm.sp-1])

	if right.hasProperty(left) {
		vm.stack[vm.sp-2] = valueTrue
	} else {
		vm.stack[vm.sp-2] = valueFalse
	}

	vm.sp--
	vm.pc++
}

type try struct {
	catchOffset   int32
	finallyOffset int32
}

func (t try) exec(vm *vm) {
	var catchPos, finallyPos int32
	if t.catchOffset > 0 {
		catchPos = int32(vm.pc) + t.catchOffset
	} else {
		catchPos = -1
	}
	if t.finallyOffset > 0 {
		finallyPos = int32(vm.pc) + t.finallyOffset
	} else {
		finallyPos = -1
	}
	vm.pushTryFrame(catchPos, finallyPos)
	vm.pc++
}

type leaveTry struct{}

func (leaveTry) exec(vm *vm) {
	tf := &vm.tryStack[len(vm.tryStack)-1]
	if tf.finallyPos >= 0 {
		tf.finallyRet = int32(vm.pc + 1)
		vm.pc = int(tf.finallyPos)
		tf.finallyPos = -1
		tf.catchPos = -1
		vm.sp, vm.stash = int(tf.sp), tf.stash
	} else {
		ex := tf.exception
		vm.popTryFrame()
		if ex != nil && ex.interrupt != nil {
			// Leaving the try from inside its 'finally' block (break
			// or continue) must not discard a hard interrupt that is
			// unwinding through it: rethrow it instead.
			vm.throw(ex)
			return
		}
		vm.pc++
	}
}

type enterFinally struct{}

func (enterFinally) exec(vm *vm) {
	tf := &vm.tryStack[len(vm.tryStack)-1]
	tf.finallyPos = -1
	tf.catchPos = -1
	vm.pc++
}

type leaveFinally struct{}

func (leaveFinally) exec(vm *vm) {
	tf := &vm.tryStack[len(vm.tryStack)-1]
	ex, ret := tf.exception, tf.finallyRet
	tf.exception = nil
	vm.popTryFrame()
	if ex != nil {
		vm.throw(ex)
		return
	} else {
		if ret != -1 {
			vm.pc = int(ret)
		} else {
			vm.pc++
		}
	}
}

type _throw struct{}

var throw _throw

func (_throw) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	ex := &Exception{
		val: v,
	}

	if o, ok := asObject(v); ok {
		if e, ok := o.self.(*errorObject); ok {
			if len(e.stack) > 0 {
				ex.stack = e.stack
			}
		}
	}

	if ex.stack == nil {
		ex.stack = vm.captureStack(make([]StackFrame, 0, len(vm.callStack)+1), 0)
	}

	if ex = vm.handleThrow(ex); ex != nil {
		panic(ex)
	}
}

type _newVariadic struct{}

var newVariadic _newVariadic

func (_newVariadic) exec(vm *vm) {
	_new(vm.countVariadicArgs() - 1).exec(vm)
}

type _new uint32

func (n _new) exec(vm *vm) {
	sp := vm.sp - int(n)
	obj := vm.stack[sp-1]
	ctor := vm.r.toConstructor(obj)
	vm.stack[sp-1] = valObj(ctor(vm.stack[sp:vm.sp], nil))
	vm.sp = sp
	vm.pc++
}

// _newCall is the fast path of _new for plain JavaScript functions
// (*funcObject): instead of going through the Go-side Construct/__call
// (argument restacking, try frame, sentinel frame, nested runTryInner),
// it creates the instance and enters the constructor body directly in
// the current run loop, like vmCall does for ordinary calls. Any other
// callee kind (class, generator, async, method, native, bound, proxy,
// ...) delegates to _new, so its semantics are unchanged.
//
// Before: [..., ctor, arg0, ..., argN-1] with vm.sp just past the args.
// The instance is inserted between ctor and the args, producing
// [ctor, this, arg0, ...], which is exactly enterFunc's input layout,
// so no callee/this swap (as in vmCall) is needed here.
type _newCall uint32

func (n _newCall) exec(vm *vm) {
	sp := vm.sp - int(n)
	obj := vm.stack[sp-1]
	ctorObj, ok := asObject(obj)
	if !ok {
		_new(n).exec(vm)
		return
	}
	f, ok := ctorObj.self.(*funcObject)
	if !ok {
		_new(n).exec(vm)
		return
	}

	proto := vm.r.getPrototypeFromCtor(ctorObj, nil, vm.r.global.ObjectPrototype)
	inst := vm.r.newBaseObject(proto, classObject).val

	vm.stack.expand(vm.sp)
	copy(vm.stack[sp+1:vm.sp+1], vm.stack[sp:vm.sp])
	vm.stack[sp] = valObj(inst)
	vm.sp++

	countNewFast()

	if f.prg.noNumSlots {
		// A noNumSlots constructor may take the micro context under
		// the same conditions as a direct call (callDirect): the slim
		// invariant guarantees the callee never swaps the fused/slot
		// state, and canPushCtxMicro guarantees no live try frame of
		// this activation would restore from the new frame.
		if vm.canPushCtxMicro() {
			vm.pushCtxMicro()
			countNewMicro()
		} else {
			vm.pushCtxSlim()
			countCtxSlim()
		}
	} else {
		vm.pushCtx()
	}
	vm.args = int(n)
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.newTarget = valObj(ctorObj)
	if de := f.prg.directEnter; de != nil {
		// Issue #78 PR1b: run the enter inline (it does not touch
		// newTarget) and resume at pc 1. Still counted as countNewFast.
		// pc is set to 0 first so that a panic inside enter observes
		// the same state as the generic path (pc 0 in the callee).
		vm.pc = 0
		de.enter(vm)
		vm.pc = 1
	} else if de := f.prg.directEnterFunc; de != nil {
		// Issue #147: the stashing counterpart of the above.
		vm.pc = 0
		de.enter(vm)
		vm.pc = 1
	} else {
		vm.pc = 0
	}
}

// _newFixup applies the constructor return-value rule after _newCall:
// if the constructor returned an Object, that is the result of the new
// expression; otherwise the created instance is. It runs in the caller
// right after the constructor's _ret, at which point vm.sp is the
// callee's sb, stack[vm.sp-1] holds the return value and stack[vm.sp]
// still holds the instance (the `this` slot is never overwritten by the
// callee's locals). When _newCall delegated to _new, the result is
// always a *Object, so this instruction is a no-op in that case.
type _newFixup struct{}

var newFixup _newFixup

func (_newFixup) exec(vm *vm) {
	if _, ok := asObject(vm.stack[vm.sp-1]); !ok {
		vm.stack[vm.sp-1] = vm.stack[vm.sp]
	}
	vm.pc++
}

type superCall uint32

func (s superCall) exec(vm *vm) {
	l := len(vm.refStack) - 1
	thisRef := vm.refStack[l]
	vm.refStack[l] = nil
	vm.refStack = vm.refStack[:l]

	obj := vm.r.toObject(vm.stack[vm.sb-1])
	var cls *classFuncObject
	switch fn := obj.self.(type) {
	case *classFuncObject:
		cls = fn
	case *arrowFuncObject:
		cls, _ = fn.funcObj.self.(*classFuncObject)
	}
	if cls == nil {
		vm.throw(vm.r.NewTypeError("wrong callee type for super()"))
		return
	}
	sp := vm.sp - int(s)
	newTarget := vm.r.toObject(vm.newTarget)
	v := cls.createInstance(vm.stack[sp:vm.sp], newTarget)
	thisRef.set(valObj(v))
	vm.sp = sp
	cls._initFields(v)
	vm.push(valObj(v))
	vm.pc++
}

type _superCallVariadic struct{}

var superCallVariadic _superCallVariadic

func (_superCallVariadic) exec(vm *vm) {
	superCall(vm.countVariadicArgs()).exec(vm)
}

type _loadNewTarget struct{}

var loadNewTarget _loadNewTarget

func (_loadNewTarget) exec(vm *vm) {
	if t := vm.newTarget; !isEmptyValue(t) {
		vm.push(t)
	} else {
		vm.push(_undefined)
	}
	vm.pc++
}

type _loadImportMeta struct{}

var loadImportMeta _loadImportMeta

func (_loadImportMeta) exec(vm *vm) {
	// https://262.ecma-international.org/13.0/#sec-meta-properties-runtime-semantics-evaluation
	t := vm.r.GetActiveScriptOrModule()
	m := t.(ModuleRecord) // There should be now way for this to have compiled
	vm.push(valObj(vm.r.getImportMetaFor(m)))
	vm.pc++
}

type _loadDynamicImport struct{}

var dynamicImport _loadDynamicImport

func (_loadDynamicImport) exec(vm *vm) {
	// https://262.ecma-international.org/13.0/#sec-import-call-runtime-semantics-evaluation
	// NOTE(@mstoykov): it will be nice if we do not use vm.r.ToValue but write it directly
	vm.push(vm.r.ToValue(func(specifier Value) Value {
		t := vm.r.GetActiveScriptOrModule()

		pcap := vm.r.newPromiseCapability(vm.r.getPromise())
		var specifierStr String
		err := vm.r.try(func() {
			specifierStr = specifier.toString()
		})
		if err != nil {
			if ex, ok := err.(*Exception); ok {
				pcap.reject(vm.r.ToValue(ex.val))
			} else {
				pcap.reject(vm.r.ToValue(err))
			}
			return valObj(pcap.promise)
		}
		if vm.r.importModuleDynamically == nil {
			pcap.reject(valStr(strASCII(asciiString("dynamic modules not enabled in the host program"))))
		} else {
			pcapInput := vm.r.newPromiseCapability(vm.r.getPromise())
			onFullfill := vm.r.ToValue(func(call FunctionCall) Value {
				pcap.resolve(call.Argument(0))
				return Value{}
			})
			rejectionClosure := vm.r.ToValue(func(call FunctionCall) Value {
				v := call.Argument(0)
				if v.ExportType() == reflect.TypeOf(&Exception{}) {
					v = v.Export().(*Exception).Value()
				}

				pcap.reject(v)
				return Value{}
			})
			vm.r.performPromiseThen(pcapInput.promise.Export().(*Promise), onFullfill, rejectionClosure, nil)
			vm.r.importModuleDynamically(t, valStr(specifierStr), pcapInput)
		}
		return valObj(pcap.promise)
	}))
	vm.pc++
}

type _typeof struct{}

var typeof _typeof

func (_typeof) exec(vm *vm) {
	var r Value
	v := vm.stack[vm.sp-1]
	if isMemberUnresolved(v) {
		// memberUnresolved shares kindUnresolved with valueUnresolved but is
		// not a typeof operand; the original type switch fell to default.
		panic(newTypeError("Compiler bug: unknown type: %T", v))
	}
	switch kindOf(v) {
	case kindUndefined, kindUnresolved:
		r = valStr(stringUndefined)
	case kindNull:
		r = valStr(stringObjectC)
	case kindObject:
		o, _ := asObject(v)
		r = valStr(o.self.typeOf())
	case kindBool:
		r = valStr(stringBoolean)
	case kindASCII, kindUnicode, kindConcat, kindImported:
		r = valStr(stringString)
	case kindInt, kindFloat:
		r = valStr(stringNumber)
	case kindBigInt:
		r = valStr(stringBigInt)
	case kindSymbol:
		r = valStr(stringSymbol)
	default:
		panic(newTypeError("Compiler bug: unknown type: %T", v))
	}
	vm.stack[vm.sp-1] = r
	vm.pc++
}

type createArgsMapped uint32

func (formalArgs createArgsMapped) exec(vm *vm) {
	v := &Object{runtime: vm.r}
	args := &argumentsObject{}
	args.extensible = true
	args.prototype = vm.r.global.ObjectPrototype
	args.class = classArguments
	v.self = args
	args.val = v
	args.length = vm.args
	args.init()
	if vm.pendH > 0 {
		// The mapped properties keep pointers to the stash values, which
		// must not live in a pending slot (Issue #216).
		vm.heapStash(vm.stash, nil)
	}
	i := 0
	c := int(formalArgs)
	if vm.args < c {
		c = vm.args
	}
	for ; i < c; i++ {
		args._put(unistring.String(strconv.Itoa(i)), mkMappedProperty(&mappedProperty{
			valueProperty: valueProperty{
				writable:     true,
				configurable: true,
				enumerable:   true,
			},
			v: &vm.stash.values[i],
		}))
	}

	for _, v := range vm.stash.extraArgs {
		args._put(unistring.String(strconv.Itoa(i)), v)
		i++
	}

	args._putProp("callee", vm.stack[vm.sb-1], true, false, true)
	args._putSym(SymIterator, valueProp(valObj(vm.r.getArrayValues()), true, false, true))
	vm.push(valObj(v))
	vm.pc++
}

type createArgsUnmapped uint32

func (formalArgs createArgsUnmapped) exec(vm *vm) {
	args := vm.r.newBaseObject(vm.r.global.ObjectPrototype, classArguments)
	i := 0
	c := int(formalArgs)
	if vm.args < c {
		c = vm.args
	}
	for _, v := range vm.stash.values[:c] {
		args._put(unistring.String(strconv.Itoa(i)), v)
		i++
	}

	for _, v := range vm.stash.extraArgs {
		args._put(unistring.String(strconv.Itoa(i)), v)
		i++
	}

	args._putProp("length", intToValue(int64(vm.args)), true, false, true)
	args._put("callee", vm.r.newThrowerProperty(false))
	args._putSym(SymIterator, valueProp(valObj(vm.r.getArrayValues()), true, false, true))
	vm.push(valObj(args.val))
	vm.pc++
}

type _enterWith struct{}

var enterWith _enterWith

func (_enterWith) exec(vm *vm) {
	vm.newStash()
	vm.stash.obj = vm.stack[vm.sp-1].ToObject(vm.r)
	vm.sp--
	vm.pc++
}

type _leaveWith struct{}

var leaveWith _leaveWith

func (_leaveWith) exec(vm *vm) {
	vm.stash = vm.stash.outer
	vm.pc++
}

func emptyIter() (propIterItem, iterNextFunc) {
	return propIterItem{}, nil
}

type _enumerate struct{}

var enumerate _enumerate

func (_enumerate) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	if isUndefinedValue(v) || isNullValue(v) {
		vm.iterStack = append(vm.iterStack, iterStackItem{f: emptyIter})
	} else {
		vm.iterStack = append(vm.iterStack, iterStackItem{f: enumerateRecursive(v.ToObject(vm.r))})
	}
	vm.sp--
	vm.pc++
}

type enumNext int32

func (jmp enumNext) exec(vm *vm) {
	l := len(vm.iterStack) - 1
	item, n := vm.iterStack[l].f()
	if n != nil {
		vm.iterStack[l].val = item.name
		vm.iterStack[l].f = n
		vm.pc++
	} else {
		vm.pc += int(jmp)
	}
}

type _enumGet struct{}

var enumGet _enumGet

func (_enumGet) exec(vm *vm) {
	l := len(vm.iterStack) - 1
	vm.push(vm.iterStack[l].val)
	vm.pc++
}

type _enumPop struct{}

var enumPop _enumPop

func (_enumPop) exec(vm *vm) {
	l := len(vm.iterStack) - 1
	vm.iterStack[l] = iterStackItem{}
	vm.iterStack = vm.iterStack[:l]
	vm.pc++
}

type _enumPopClose struct{}

var enumPopClose _enumPopClose

func (_enumPopClose) exec(vm *vm) {
	l := len(vm.iterStack) - 1
	item := vm.iterStack[l]
	vm.iterStack[l] = iterStackItem{}
	vm.iterStack = vm.iterStack[:l]
	if iter := item.iter; iter != nil {
		iter.returnIter()
	}
	vm.pc++
}

type _iterateP struct{}

var iterateP _iterateP

func (_iterateP) exec(vm *vm) {
	iter := vm.r.getIterator(vm.stack[vm.sp-1], nil)
	vm.iterStack = append(vm.iterStack, iterStackItem{iter: iter})
	vm.sp--
	vm.pc++
}

type _iterateAsyncP struct{}

var iterateAsyncP _iterateAsyncP

func (_iterateAsyncP) exec(vm *vm) {
	iter := vm.r.getAsyncIterator(vm.stack[vm.sp-1])
	vm.iterStack = append(vm.iterStack, iterStackItem{aiter: iter})
	vm.sp--
	vm.pc++
}

type _asyncIterNext struct{}

var asyncIterNext _asyncIterNext

func (_asyncIterNext) exec(vm *vm) {
	iter := vm.iterStack[len(vm.iterStack)-1].aiter
	if iter.next == nil {
		panic(vm.r.NewTypeError("iterator.next is not a function"))
	}
	vm.stack.expand(vm.sp + 1)
	vm.stack[vm.sp] = iter.next(FunctionCall{This: valObj(iter.iterator)})
	vm.sp++
	// await
	vm.stack[vm.sp] = mkYield(await)
	vm.sp++
	vm.pc = -vm.pc
}

// asyncIterStep processes the awaited result of next(), jumps if the iterator is done.
type asyncIterStep int32

func (jmp asyncIterStep) exec(vm *vm) {
	res := vm.r.toObject(vm.pop())
	if iteratorComplete(res) {
		vm.pc += int(jmp)
		return
	}
	vm.iterStack[len(vm.iterStack)-1].val = iteratorValue(res)
	vm.pc++
}

// asyncIterClose calls return(), pushes the result to be awaited and triggers await, jumps if there is no return method.
// The iterator stays on iterStack.
type asyncIterClose int32

func (jmp asyncIterClose) exec(vm *vm) {
	iter := vm.iterStack[len(vm.iterStack)-1].aiter
	if ret := toMethod(iter.iterator.self.getStr("return", Value{})); ret != nil {
		vm.stack.expand(vm.sp + 1)
		vm.stack[vm.sp] = ret(FunctionCall{This: valObj(iter.iterator)})
		vm.sp++
		// await
		vm.stack[vm.sp] = mkYield(await)
		vm.sp++
		vm.pc = -vm.pc
	} else {
		vm.pc += int(jmp)
	}
}

type _checkObjectP struct{}

var checkObjectP _checkObjectP

func (_checkObjectP) exec(vm *vm) {
	vm.r.toObject(vm.pop())
	vm.pc++
}

type _iterate struct{}

var iterate _iterate

func (_iterate) exec(vm *vm) {
	iter := vm.r.getIterator(vm.stack[vm.sp-1], nil)
	vm.iterStack = append(vm.iterStack, iterStackItem{iter: iter})
	vm.pc++
}

type iterNext int32

func (jmp iterNext) exec(vm *vm) {
	l := len(vm.iterStack) - 1
	iter := vm.iterStack[l].iter
	value, ex := iter.step()
	if ex == nil {
		if isEmptyValue(value) {
			vm.pc += int(jmp)
		} else {
			vm.iterStack[l].val = value
			vm.pc++
		}
	} else {
		l := len(vm.iterStack) - 1
		vm.iterStack[l] = iterStackItem{}
		vm.iterStack = vm.iterStack[:l]
		vm.throw(ex.val)
		return
	}
}

type iterGetNextOrUndef struct{}

func (iterGetNextOrUndef) exec(vm *vm) {
	l := len(vm.iterStack) - 1
	iter := vm.iterStack[l].iter
	var value Value
	if iter.iterator != nil {
		var ex *Exception
		value, ex = iter.step()
		if ex != nil {
			l := len(vm.iterStack) - 1
			vm.iterStack[l] = iterStackItem{}
			vm.iterStack = vm.iterStack[:l]
			vm.throw(ex.val)
			return
		}
	}
	vm.push(nilSafe(value))
	vm.pc++
}

type copyStash struct{}

func (copyStash) exec(vm *vm) {
	oldStash := vm.stash
	var newStash *stash
	if len(oldStash.values) > 0 {
		newStash = allocStash(uint32(len(oldStash.values)))
		copy(newStash.values, oldStash.values)
	} else {
		newStash = &stash{}
	}
	newStash.outer = oldStash.outer
	vm.stashAllocs++
	newStash.names = oldStash.names
	vm.stash = newStash
	if oldStash.isPending() && oldStash.slot == vm.pendH-1 {
		// The per-iteration copy replaces the pending stash of the loop
		// scope, which nothing else refers to (closures hold its heap
		// copy), so its slot can be reused right away.
		vm.pendRelease(oldStash.slot)
	}
	vm.pc++
}

type _throwAssignToConst struct{}

var throwAssignToConst _throwAssignToConst

func (_throwAssignToConst) exec(vm *vm) {
	vm.throw(errAssignToConst)
}

func (r *Runtime) copyDataProperties(target, source Value) {
	targetObj := r.toObject(target)
	if isNullValue(source) || isUndefinedValue(source) {
		return
	}
	sourceObj := source.ToObject(r)
	for item, next := iterateEnumerableProperties(sourceObj)(); next != nil; item, next = next() {
		createDataPropertyOrThrow(targetObj, item.name, item.value)
	}
}

type _copySpread struct{}

var copySpread _copySpread

func (_copySpread) exec(vm *vm) {
	vm.r.copyDataProperties(vm.stack[vm.sp-2], vm.stack[vm.sp-1])
	vm.sp--
	vm.pc++
}

type _copyRest struct{}

var copyRest _copyRest

func (_copyRest) exec(vm *vm) {
	vm.push(valObj(vm.r.NewObject()))
	vm.r.copyDataProperties(vm.stack[vm.sp-1], vm.stack[vm.sp-2])
	vm.pc++
}

type _createDestructSrc struct{}

var createDestructSrc _createDestructSrc

func (_createDestructSrc) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	vm.r.checkObjectCoercible(v)
	vm.push(valObj(vm.r.newDestructKeyedSource(v)))
	vm.pc++
}

type _checkObjectCoercible struct{}

var checkObjectCoercible _checkObjectCoercible

func (_checkObjectCoercible) exec(vm *vm) {
	vm.r.checkObjectCoercible(vm.stack[vm.sp-1])
	vm.pc++
}

type createArgsRestStack int

func (n createArgsRestStack) exec(vm *vm) {
	var values []Value
	delta := vm.args - int(n)
	if delta > 0 {
		values = make([]Value, delta)
		copy(values, vm.stack[vm.sb+int(n)+1:])
	}
	vm.push(valObj(vm.r.newArrayValues(values)))
	vm.pc++
}

type _createArgsRestStash struct{}

var createArgsRestStash _createArgsRestStash

func (_createArgsRestStash) exec(vm *vm) {
	vm.push(valObj(vm.r.newArrayValues(vm.stash.extraArgs)))
	vm.stash.extraArgs = nil
	vm.pc++
}

type concatStrings int

func (n concatStrings) exec(vm *vm) {
	strs := vm.stack[vm.sp-int(n) : vm.sp]
	length := 0
	allAscii := true
	for i, s := range strs {
		switch s.kind() {
		case kindASCII:
			length += asASCIIPayload(s).Length()
		case kindUnicode:
			length += asUnicodePayload(s).Length()
			allAscii = false
		case kindImported:
			p := asImportedPtr(s)
			p.ensureScanned()
			if p.u != nil {
				strs[i] = valStr(strUnicode(p.u))
				length += p.u.Length()
				allAscii = false
			} else {
				strs[i] = valStr(strASCII(asciiString(p.s)))
				length += len(p.s)
			}
		case kindConcat:
			flat := asConcatPtr(s).flatten()
			strs[i] = valStr(flat)
			if flat.kind() == kindASCII {
				length += flat.Length()
			} else {
				length += flat.Length()
				allAscii = false
			}
		default:
			panic(unknownStringTypeErr(s))
		}
	}

	vm.sp -= int(n) - 1
	if allAscii {
		var buf strings.Builder
		buf.Grow(toStringLen(length))
		for _, s := range strs {
			buf.WriteString(string(asASCIIPayload(s)))
		}
		vm.stack[vm.sp-1] = valStr(strASCII(asciiString(buf.String())))
	} else {
		var buf unicodeStringBuilder
		buf.Grow(length)
		for _, s := range strs {
			buf.writeString(stringFromValue(s))
		}
		vm.stack[vm.sp-1] = valStr(buf.String())
	}
	vm.pc++
}

type getTaggedTmplObject struct {
	raw, cooked []Value
}

// As tagged template objects are not cached (because it's hard to ensure the cache is cleaned without using
// finalizers) this wrapper is needed to override the equality method so that two objects for the same template
// literal appeared to be equal from the code's point of view.
type taggedTemplateArray struct {
	*arrayObject
	idPtr *[]Value
}

func (a *taggedTemplateArray) equal(other objectImpl) bool {
	if o, ok := other.(*taggedTemplateArray); ok {
		return a.idPtr == o.idPtr
	}
	return false
}

func (c *getTaggedTmplObject) exec(vm *vm) {
	cooked := vm.r.newArrayObject()
	setArrayValues(cooked, c.cooked)
	raw := vm.r.newArrayObject()
	setArrayValues(raw, c.raw)

	cooked.propValueCount = len(c.cooked)
	cooked.lengthProp.writable = false

	raw.propValueCount = len(c.raw)
	raw.lengthProp.writable = false

	raw.preventExtensions(true)
	raw.val.self = &taggedTemplateArray{
		arrayObject: raw,
		idPtr:       &c.raw,
	}

	cooked._putProp("raw", valObj(raw.val), false, false, false)
	cooked.preventExtensions(true)
	cooked.val.self = &taggedTemplateArray{
		arrayObject: cooked,
		idPtr:       &c.cooked,
	}

	vm.push(valObj(cooked.val))
	vm.pc++
}

type _loadSuper struct{}

var loadSuper _loadSuper

func (_loadSuper) exec(vm *vm) {
	homeObject := getHomeObject(vm.stack[vm.sb-1])
	if proto := homeObject.Prototype(); proto != nil {
		vm.push(valObj(proto))
	} else {
		vm.push(_undefined)
	}
	vm.pc++
}

type newClass struct {
	ctor       *Program
	name       unistring.String
	source     string
	initFields *Program

	privateFields, privateMethods       []unistring.String // only set when dynamic resolution is needed
	numPrivateFields, numPrivateMethods uint32

	length        int
	hasPrivateEnv bool
}

type newDerivedClass struct {
	newClass
}

func (vm *vm) createPrivateType(f *classFuncObject, numFields, numMethods uint32) {
	typ := &privateEnvType{}
	typ.numFields = numFields
	typ.numMethods = numMethods
	f.privateEnvType = typ
	f.privateMethods = make([]Value, numMethods)
}

func (vm *vm) fillPrivateNamesMap(typ *privateEnvType, privateFields, privateMethods []unistring.String) {
	if len(privateFields) > 0 || len(privateMethods) > 0 {
		penv := vm.privEnv.names
		if penv == nil {
			penv = make(privateNames)
			vm.privEnv.names = penv
		}
		for idx, field := range privateFields {
			penv[field] = &privateId{
				typ: typ,
				idx: uint32(idx),
			}
		}
		for idx, method := range privateMethods {
			penv[method] = &privateId{
				typ:      typ,
				idx:      uint32(idx),
				isMethod: true,
			}
		}
	}
}

func (c *newClass) create(protoParent, ctorParent *Object, vm *vm, derived bool) (prototype, cls *Object) {
	proto := vm.r.newBaseObject(protoParent, classObject)
	f := vm.r.newClassFunc(c.name, c.length, ctorParent, derived)
	f._putProp("prototype", valObj(proto.val), false, false, false)
	proto._putProp("constructor", valObj(f.val), true, false, true)
	f.prg = c.ctor
	f.stash = vm.captureStash()
	f.src = c.source
	f.initFields = c.initFields
	if c.hasPrivateEnv {
		vm.privEnv = &privateEnv{
			outer: vm.privEnv,
		}
		vm.createPrivateType(f, c.numPrivateFields, c.numPrivateMethods)
		vm.fillPrivateNamesMap(f.privateEnvType, c.privateFields, c.privateMethods)
		vm.privEnv.instanceType = f.privateEnvType
	}
	f.privEnv = vm.privEnv
	return proto.val, f.val
}

func (c *newClass) exec(vm *vm) {
	proto, cls := c.create(vm.r.global.ObjectPrototype, vm.r.getFunctionPrototype(), vm, false)
	sp := vm.sp
	vm.stack.expand(sp + 1)
	vm.stack[sp] = valObj(proto)
	vm.stack[sp+1] = valObj(cls)
	vm.sp = sp + 2
	vm.pc++
}

func (c *newDerivedClass) exec(vm *vm) {
	var protoParent *Object
	var superClass *Object
	if o := vm.stack[vm.sp-1]; !isNullValue(o) {
		if sc, ok := asObject(o); !ok || sc.self.assertConstructor() == nil {
			vm.throw(vm.r.NewTypeError("Class extends value is not a constructor or null"))
			return
		} else {
			v := sc.self.getStr("prototype", Value{})
			if !isNullValue(v) {
				if o, ok := asObject(v); ok {
					protoParent = o
				} else {
					vm.throw(vm.r.NewTypeError("Class extends value does not have valid prototype property"))
					return
				}
			}
			superClass = sc
		}
	} else {
		superClass = vm.r.getFunctionPrototype()
	}

	proto, cls := c.create(protoParent, superClass, vm, true)
	vm.stack[vm.sp-1] = valObj(proto)
	vm.push(valObj(cls))
	vm.pc++
}

// Creates a special instance of *classFuncObject which is only used during evaluation of a class declaration
// to initialise static fields and instance private methods of another class.
type newStaticFieldInit struct {
	initFields                          *Program
	numPrivateFields, numPrivateMethods uint32
}

func (c *newStaticFieldInit) exec(vm *vm) {
	f := vm.r.newClassFunc("", 0, vm.r.getFunctionPrototype(), false)
	if c.numPrivateFields > 0 || c.numPrivateMethods > 0 {
		vm.createPrivateType(f, c.numPrivateFields, c.numPrivateMethods)
	}
	f.initFields = c.initFields
	f.stash = vm.captureStash()
	vm.push(valObj(f.val))
	vm.pc++
}

func (vm *vm) loadThis(v Value) {
	if !isEmptyValue(v) {
		vm.push(v)
	} else {
		vm.throw(vm.r.newError(vm.r.getReferenceError(), "Must call super constructor in derived class before accessing 'this'"))
		return
	}
	vm.pc++
}

type loadThisStash uint32

func (l loadThisStash) exec(vm *vm) {
	vm.loadThis(*vm.getStashPtr(uint32(l)))
}

type loadThisStack struct{}

func (loadThisStack) exec(vm *vm) {
	vm.loadThis(vm.stack[vm.sb])
}

func (vm *vm) getStashPtr(s uint32) *Value {
	level := int(s) >> 24
	idx := s & 0x00FFFFFF
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}

	return &stash.values[idx]
}

type getThisDynamic struct{}

func (getThisDynamic) exec(vm *vm) {
	for stash := vm.stash; stash != nil; stash = stash.outer {
		if stash.obj == nil {
			if v, exists := stash.getByName(thisBindingName, false); exists {
				vm.push(v)
				vm.pc++
				return
			}
		}
	}
	vm.push(valObj(vm.r.globalObject))
	vm.pc++
}

type throwConst struct {
	v interface{}
}

func (t throwConst) exec(vm *vm) {
	vm.throw(t.v)
}

type resolveThisStack struct{}

func (r resolveThisStack) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &thisRef{v: (*[]Value)(&vm.stack), idx: vm.sb})
	vm.pc++
}

type resolveThisStash uint32

func (r resolveThisStash) exec(vm *vm) {
	level := int(r) >> 24
	idx := r & 0x00FFFFFF
	stash := vm.stash
	for i := 0; i < level; i++ {
		stash = stash.outer
	}
	vm.refStack = append(vm.refStack, &thisRef{v: &stash.values, idx: int(idx)})
	vm.pc++
}

type resolveThisDynamic struct{}

func (resolveThisDynamic) exec(vm *vm) {
	for stash := vm.stash; stash != nil; stash = stash.outer {
		if stash.obj == nil {
			if idx, exists := stash.names[thisBindingName]; exists {
				vm.refStack = append(vm.refStack, &thisRef{v: &stash.values, idx: int(idx &^ maskTyp)})
				vm.pc++
				return
			}
		}
	}
	panic(vm.r.newError(vm.r.getReferenceError(), "Compiler bug: 'this' reference is not found in resolveThisDynamic"))
}

type defineComputedKey int

func (offset defineComputedKey) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-int(offset)])
	if h, ok := obj.self.(*classFuncObject); ok {
		key := toPropertyKey(vm.stack[vm.sp-1])
		h.computedKeys = append(h.computedKeys, key)
		vm.sp--
		vm.pc++
		return
	}
	panic(vm.r.NewTypeError("Compiler bug: unexpected target for defineComputedKey: %v", obj))
}

type loadComputedKey int

func (idx loadComputedKey) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sb-1])
	if h, ok := obj.self.(*classFuncObject); ok {
		vm.push(h.computedKeys[idx])
		vm.pc++
		return
	}
	panic(vm.r.NewTypeError("Compiler bug: unexpected target for loadComputedKey: %v", obj))
}

type initStaticElements struct {
	privateFields, privateMethods []unistring.String
}

func (i *initStaticElements) exec(vm *vm) {
	cls := vm.stack[vm.sp-1]
	staticInit := vm.r.toObject(vm.stack[vm.sp-3])
	vm.sp -= 2
	if h, ok := staticInit.self.(*classFuncObject); ok {
		h._putProp("prototype", cls, true, true, true) // so that 'super' resolution work
		h.privEnv = vm.privEnv
		if h.privateEnvType != nil {
			vm.privEnv.staticType = h.privateEnvType
			vm.fillPrivateNamesMap(h.privateEnvType, i.privateFields, i.privateMethods)
		}
		h._initFields(vm.r.toObject(cls))
		vm.stack[vm.sp-1] = cls

		vm.pc++
		return
	}
	panic(vm.r.NewTypeError("Compiler bug: unexpected target for initStaticElements: %v", staticInit))
}

type definePrivateMethod struct {
	idx          int
	targetOffset int
}

func (d *definePrivateMethod) getPrivateMethods(vm *vm) []Value {
	obj := vm.r.toObject(vm.stack[vm.sp-d.targetOffset])
	if cls, ok := obj.self.(*classFuncObject); ok {
		return cls.privateMethods
	} else {
		panic(vm.r.NewTypeError("Compiler bug: wrong target type for definePrivateMethod: %T", obj.self))
	}
}

func (d *definePrivateMethod) exec(vm *vm) {
	methods := d.getPrivateMethods(vm)
	methods[d.idx] = vm.stack[vm.sp-1]
	vm.sp--
	vm.pc++
}

type definePrivateGetter struct {
	definePrivateMethod
}

func (d *definePrivateGetter) exec(vm *vm) {
	methods := d.getPrivateMethods(vm)
	val := vm.stack[vm.sp-1]
	method := vm.r.toObject(val)
	p, _ := asProp(methods[d.idx])
	if p == nil {
		p = &valueProperty{
			accessor: true,
		}
		methods[d.idx] = valProp(p)
	}
	if p.getterFunc != nil {
		vm.throw(vm.r.NewTypeError("Private getter has already been declared"))
		return
	}
	p.getterFunc = method
	vm.sp--
	vm.pc++
}

type definePrivateSetter struct {
	definePrivateMethod
}

func (d *definePrivateSetter) exec(vm *vm) {
	methods := d.getPrivateMethods(vm)
	val := vm.stack[vm.sp-1]
	method := vm.r.toObject(val)
	p, _ := asProp(methods[d.idx])
	if p == nil {
		p = &valueProperty{
			accessor: true,
		}
		methods[d.idx] = valProp(p)
	}
	if p.setterFunc != nil {
		vm.throw(vm.r.NewTypeError("Private setter has already been declared"))
		return
	}
	p.setterFunc = method
	vm.sp--
	vm.pc++
}

type definePrivateProp struct {
	idx int
}

func (d *definePrivateProp) exec(vm *vm) {
	f := vm.r.toObject(vm.stack[vm.sb-1]).self.(*classFuncObject)
	obj := vm.r.toObject(vm.stack[vm.sp-2])
	if !obj.self.isExtensible() {
		vm.throw(vm.r.NewTypeError("Cannot add private field to non-extensible object"))
		return
	}
	penv := obj.self.getPrivateEnv(f.privateEnvType, false)
	penv.fields[d.idx] = vm.stack[vm.sp-1]
	vm.sp--
	vm.pc++
}

type getPrivatePropRes resolvedPrivateName

func (vm *vm) getPrivateType(level uint8, isStatic bool) *privateEnvType {
	e := vm.privEnv
	for i := uint8(0); i < level; i++ {
		e = e.outer
	}
	if isStatic {
		return e.staticType
	}
	return e.instanceType
}

func (g *getPrivatePropRes) _get(base Value, vm *vm) Value {
	return vm.getPrivateProp(base, g.name, vm.getPrivateType(g.level, g.isStatic), g.idx, g.isMethod)
}

func (g *getPrivatePropRes) exec(vm *vm) {
	vm.stack[vm.sp-1] = g._get(vm.stack[vm.sp-1], vm)
	vm.pc++
}

type getPrivatePropId privateId

func (g *getPrivatePropId) exec(vm *vm) {
	vm.stack[vm.sp-1] = vm.getPrivateProp(vm.stack[vm.sp-1], g.name, g.typ, g.idx, g.isMethod)
	vm.pc++
}

type getPrivatePropIdCallee privateId

func (g *getPrivatePropIdCallee) exec(vm *vm) {
	prop := vm.getPrivateProp(vm.stack[vm.sp-1], g.name, g.typ, g.idx, g.isMethod)
	if isEmptyValue(prop) {
		prop = mkMemberUnresolvedValue(memberUnresolved{valueUnresolved{r: vm.r, ref: (*privateId)(g).string()}})
	}
	vm.push(prop)

	vm.pc++
}

func (vm *vm) getPrivateProp(base Value, name unistring.String, typ *privateEnvType, idx uint32, isMethod bool) Value {
	obj := vm.r.toObject(base)
	penv := obj.self.getPrivateEnv(typ, false)
	var v Value
	if penv != nil {
		if isMethod {
			v = penv.methods[idx]
		} else {
			v = penv.fields[idx]
			if isEmptyValue(v) {
				panic(vm.r.NewTypeError("Private member #%s is accessed before it is initialized", name))
			}
		}
	} else {
		panic(vm.r.NewTypeError("Cannot read private member #%s from an object whose class did not declare it", name))
	}
	if prop, ok := asProp(v); ok {
		if prop.getterFunc == nil {
			panic(vm.r.NewTypeError("'#%s' was defined without a getter", name))
		}
		v = prop.get(valObj(obj))
	}
	return v
}

type getPrivatePropResCallee getPrivatePropRes

func (g *getPrivatePropResCallee) exec(vm *vm) {
	prop := (*getPrivatePropRes)(g)._get(vm.stack[vm.sp-1], vm)
	if isEmptyValue(prop) {
		prop = mkMemberUnresolvedValue(memberUnresolved{valueUnresolved{r: vm.r, ref: (*resolvedPrivateName)(g).string()}})
	}
	vm.push(prop)

	vm.pc++
}

func (vm *vm) setPrivateProp(base Value, name unistring.String, typ *privateEnvType, idx uint32, isMethod bool, val Value) {
	obj := vm.r.toObject(base)
	penv := obj.self.getPrivateEnv(typ, false)
	if penv != nil {
		if isMethod {
			v := penv.methods[idx]
			if prop, ok := asProp(v); ok {
				if prop.setterFunc != nil {
					prop.set(base, val)
				} else {
					panic(vm.r.NewTypeError("Cannot assign to read only property '#%s'", name))
				}
			} else {
				panic(vm.r.NewTypeError("Private method '#%s' is not writable", name))
			}
		} else {
			ptr := &penv.fields[idx]
			if isEmptyValue(*ptr) {
				panic(vm.r.NewTypeError("Private member #%s is accessed before it is initialized", name))
			}
			*ptr = val
		}
	} else {
		panic(vm.r.NewTypeError("Cannot write private member #%s from an object whose class did not declare it", name))
	}
}

func (vm *vm) exceptionFromValue(x interface{}) *Exception {
	var ex *Exception
	switch x1 := x.(type) {
	case *Object:
		ex = &Exception{
			val: valObj(x1),
		}
		if er, ok := x1.self.(*errorObject); ok {
			ex.stack = er.stack
		}
	case Value:
		ex = &Exception{
			val: x1,
		}
		// Mirror the *Object case above: a Value holding an error object
		// carries the stack captured when the error was created. (Before
		// the flip, error values reached the *Object case because Value
		// was an interface; module evaluation relies on this when it
		// reconstitutes an exception from a promise result on an idle vm,
		// where captureStack can no longer see the throwing frames.)
		if o, ok := asObject(x1); ok {
			if er, ok := o.self.(*errorObject); ok {
				ex.stack = er.stack
			}
		}
	case *Symbol:
		// *Symbol implemented the Value interface before the flip and was
		// caught by case Value (the tc39 harness throws its ignorable
		// marker symbol this way).
		ex = &Exception{
			val: valSym(x1),
		}
	case *InterruptedError:
		// While an interrupt is unwinding through 'finally' blocks,
		// present it to handleThrow as an exception carrying the
		// interrupt so it can enter finally blocks without ever being
		// caught. Outside an unwinding (no state armed, or a different
		// error) it stays uncatchable and finally-less, as before.
		if vm.interruptSoft == x1 {
			return &Exception{val: x1.jsValue, stack: x1.stack, soft: x1}
		} else if vm.interruptUnwind == x1 {
			ex = &Exception{
				val:       _undefined,
				stack:     x1.stack,
				interrupt: x1,
			}
		} else {
			return nil
		}
	case *Exception:
		ex = x1
	case typeError:
		ex = &Exception{
			val: valObj(vm.r.NewTypeError(string(x1))),
		}
	case referenceError:
		ex = &Exception{
			val: vm.r.newError(vm.r.getReferenceError(), string(x1)),
		}
	case rangeError:
		ex = &Exception{
			val: vm.r.newError(vm.r.getRangeError(), string(x1)),
		}
	case syntaxError:
		ex = &Exception{
			val: vm.r.newError(vm.r.getSyntaxError(), string(x1)),
		}
	case runtime.Error:
		msg := x1.Error()
		if strings.Contains(msg, "makeslice: ") {
			ex = &Exception{
				val: vm.r.newError(vm.r.getRangeError(), "Invalid array or string length"),
			}
		} else {
			return nil
		}
	default:
		/*
			if vm.prg != nil {
				vm.prg.dumpCode(log.Printf)
			}
			log.Print("Stack: ", string(debug.Stack()))
			panic(fmt.Errorf("Panic at %d: %v", vm.pc, x))
		*/
		return nil
	}
	if ex.stack == nil {
		ex.stack = vm.captureStack(make([]StackFrame, 0, len(vm.callStack)+1), 0)
	}
	return ex
}

type setPrivatePropRes resolvedPrivateName

func (p *setPrivatePropRes) _set(base Value, val Value, vm *vm) {
	vm.setPrivateProp(base, p.name, vm.getPrivateType(p.level, p.isStatic), p.idx, p.isMethod, val)
}

func (p *setPrivatePropRes) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	p._set(vm.stack[vm.sp-2], v, vm)
	vm.stack[vm.sp-2] = v
	vm.sp--
	vm.pc++
}

type setPrivatePropResP setPrivatePropRes

func (p *setPrivatePropResP) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	(*setPrivatePropRes)(p)._set(vm.stack[vm.sp-2], v, vm)
	vm.sp -= 2
	vm.pc++
}

type setPrivatePropId privateId

func (p *setPrivatePropId) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	vm.setPrivateProp(vm.stack[vm.sp-2], p.name, p.typ, p.idx, p.isMethod, v)
	vm.stack[vm.sp-2] = v
	vm.sp--
	vm.pc++
}

type setPrivatePropIdP privateId

func (p *setPrivatePropIdP) exec(vm *vm) {
	v := vm.stack[vm.sp-1]
	vm.setPrivateProp(vm.stack[vm.sp-2], p.name, p.typ, p.idx, p.isMethod, v)
	vm.sp -= 2
	vm.pc++
}

type popPrivateEnv struct{}

func (popPrivateEnv) exec(vm *vm) {
	vm.privEnv = vm.privEnv.outer
	vm.pc++
}

type privateInRes resolvedPrivateName

func (i *privateInRes) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-1])
	pe := obj.self.getPrivateEnv(vm.getPrivateType(i.level, i.isStatic), false)
	if pe != nil && (i.isMethod && !isEmptyValue(pe.methods[i.idx]) || !i.isMethod && !isEmptyValue(pe.fields[i.idx])) {
		vm.stack[vm.sp-1] = valueTrue
	} else {
		vm.stack[vm.sp-1] = valueFalse
	}
	vm.pc++
}

type privateInId privateId

func (i *privateInId) exec(vm *vm) {
	obj := vm.r.toObject(vm.stack[vm.sp-1])
	pe := obj.self.getPrivateEnv(i.typ, false)
	if pe != nil && (i.isMethod && !isEmptyValue(pe.methods[i.idx]) || !i.isMethod && !isEmptyValue(pe.fields[i.idx])) {
		vm.stack[vm.sp-1] = valueTrue
	} else {
		vm.stack[vm.sp-1] = valueFalse
	}
	vm.pc++
}

type getPrivateRefRes resolvedPrivateName

func (r *getPrivateRefRes) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &privateRefRes{
		base: vm.stack[vm.sp-1].ToObject(vm.r),
		name: (*resolvedPrivateName)(r),
	})
	vm.sp--
	vm.pc++
}

type getPrivateRefId privateId

func (r *getPrivateRefId) exec(vm *vm) {
	vm.refStack = append(vm.refStack, &privateRefId{
		base: vm.stack[vm.sp-1].ToObject(vm.r),
		id:   (*privateId)(r),
	})
	vm.sp--
	vm.pc++
}

func (y *yieldMarker) exec(vm *vm) {
	vm.pc = -vm.pc      // this will terminate the run loop
	vm.push(mkYield(y)) // marker so the caller knows it's a yield, not a return
}

func (y *yieldMarker) String() string {
	if y == yieldEmpty {
		return "empty"
	}
	switch y.resultType {
	case resultYield:
		return "yield"
	case resultYieldRes:
		return "yieldRes"
	case resultYieldDelegate:
		return "yield*"
	case resultYieldDelegateRes:
		return "yield*Res"
	case resultAwait:
		return "await"
	default:
		return "unknown"
	}
}
