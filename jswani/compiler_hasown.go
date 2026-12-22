package jswani

// stackHasOwnCall fuses a call to Object.prototype.hasOwnProperty
// with a single argument (Issue #210):
//
//	loadRecv; getPropCallee("hasOwnProperty"); argLoad; call(1)   (or callNum)
//
// When the receiver is an object, the callee resolves without running
// user code to the genuine builtin hasOwnProperty function, and the
// argument is a primitive property key, the result is computed by
// (*Object).hasOwnProperty directly, skipping the callee push, the
// call instruction, the context push/pop and the FunctionCall
// plumbing. Every other case executes the original first instruction
// and continues with the untouched sequence, so the fusion is
// invisible unless it fires. As with the other stack fusions, only
// the first instruction is replaced; the originals stay in place, so
// a jump into the middle of the sequence runs them unchanged.
//
// The callee is resolved through the site's own inline cache first.
// That cache only follows prototype links that are plain shape-mode
// objects, and Object.prototype is a templatedObject, so the usual
// `plainObject.hasOwnProperty` read never hits it. resolveProtoMethod
// therefore serves that case: it walks plain baseObject links that do
// not have the name as an own property up to Object.prototype and
// reads its already materialised own data property. Every step is a
// pure read; accessors, exotic objects and unmaterialised template
// properties decline.
//
// The absorbed load instructions are restricted to the same side-effect
// free loads as stackStrCall. A lexical load that hits the temporal
// dead zone starts the throw exactly like the original load would; the
// fused instruction then returns without touching the stack or the
// program counter.

import (
	"reflect"
	"sync/atomic"
)

var enableStackHasOwnCall = true

const hasOwnMethodName = "hasOwnProperty"

// hasOwnMaxProtoDepth bounds the plain prototype links walked before
// Object.prototype, matching the inline cache's depth limit.
const hasOwnMaxProtoDepth = icMaxProtoDepth

type stackHasOwnCall struct {
	orig instruction // the replaced first instruction (the receiver load)
	recv strCallArg  // receiver reader mirroring the head load
	get  *getPropCallee
	arg  strCallArg
	// numTmp is the fused tmp of an absorbed callNum, or -1 for a
	// plain call.
	numTmp int32
	// span is the number of code slots from the head instruction
	// through the call instruction, inclusive.
	span int
	// proto memoises the Object.prototype own property read by
	// resolveProtoMethod, keyed on the object's identity and propGen
	// exactly like the inline cache's tmplEntry.
	proto atomic.Pointer[tmplEntry]
	// genuine memoises the last callee object that passed the identity
	// check, so the steady state is a pointer comparison. A Program may
	// be shared between Runtimes and goroutines, so it is only accessed
	// atomically.
	genuine atomic.Pointer[Object]
}

// resolveProtoMethod resolves the method name for a plain object
// receiver whose prototype chain reaches Object.prototype through at
// most hasOwnMaxProtoDepth plain baseObject links, none of which has
// the name as an own property. ok is false whenever the lookup would
// need anything beyond pure reads.
func (s *stackHasOwnCall) resolveProtoMethod(r *Runtime, obj *Object) (Value, bool) {
	name := s.get.name
	objProto := r.global.ObjectPrototype
	o := obj
	for d := 0; d <= hasOwnMaxProtoDepth; d++ {
		b, ok := o.self.(*baseObject)
		if !ok || !isEmptyValue(b.ownProp(name)) {
			return Value{}, false
		}
		p := b.prototype
		if p == nil {
			return Value{}, false
		}
		if p != objProto {
			o = p
			continue
		}
		t, ok := p.self.(*templatedObject)
		if !ok {
			return Value{}, false
		}
		if e := s.proto.Load(); e != nil && e.obj == t && e.gen == t.propGen {
			return tmplDataValue(e.prop)
		}
		prop, exists := t.ownGet(name)
		if !exists {
			return Value{}, false
		}
		v, ok := tmplDataValue(prop)
		if ok {
			s.proto.Store(&tmplEntry{obj: t, gen: t.propGen, prop: prop})
		}
		return v, ok
	}
	return Value{}, false
}

// isGenuineHasOwn reports whether callee is the builtin
// Object.prototype.hasOwnProperty native function.
func (s *stackHasOwnCall) isGenuineHasOwn(r *Runtime, callee Value) bool {
	cobj, ok := asObject(callee)
	if !ok {
		return false
	}
	if s.genuine.Load() == cobj {
		return true
	}
	nf, ok := cobj.self.(*nativeFuncObject)
	if !ok || nf.f == nil {
		return false
	}
	if reflect.ValueOf(nf.f).Pointer() != reflect.ValueOf(r.objectproto_hasOwnProperty).Pointer() {
		return false
	}
	s.genuine.Store(cobj)
	return true
}

// hasOwnPureKey reports whether ToPropertyKey of v runs no user code
// and (*Object).hasOwnProperty interprets v as the builtin would.
func hasOwnPureKey(v Value) bool {
	switch kindOf(v) {
	case kindInt, kindFloat, kindBool, kindUndefined, kindSymbol,
		kindASCII, kindUnicode, kindConcat, kindImported:
		return true
	case kindNull:
		// kindNull also matches *yieldMarker; only a genuine null fuses.
		return isNullValue(v)
	}
	return false
}

func (s *stackHasOwnCall) exec(vm *vm) {
	recv, st := s.recv.read(vm)
	if st == strReadThrew {
		return
	}
	if st != strReadOK {
		s.orig.exec(vm)
		return
	}

	obj, ok := asObject(recv)
	if !ok {
		s.orig.exec(vm)
		return
	}

	callee, ok := s.get.loadFast(recv)
	if !ok {
		callee, ok = s.resolveProtoMethod(vm.r, obj)
	}
	if !ok || !s.isGenuineHasOwn(vm.r, callee) {
		s.orig.exec(vm)
		return
	}

	arg, st := s.arg.read(vm)
	if st == strReadThrew {
		return
	}
	if st != strReadOK || !hasOwnPureKey(arg) {
		s.orig.exec(vm)
		return
	}

	countHasOwnCall()
	vm.push(valBool(obj.hasOwnProperty(arg)))
	vm.pc += s.span
	if s.numTmp >= 0 {
		vm.numCapture = 0
	}
}

func fuseHasOwnCallAt(code []instruction, i int) int {
	var head instruction
	var recv strCallArg
	var j int
	// stackCallee is the fused `loadStack; getPropCallee` head that
	// fuseStackConsumers forms for a plain local receiver; the original
	// getPropCallee stays in the next slot.
	if h, ok := code[i].(stackCallee); ok {
		head = h
		recv = strCallArg{kind: strArgStack, idx: int32(h.recv)}
		j = i + 1
	} else {
		r, slots, ok := absorbStrCallArg(code[i])
		if !ok || len(r) != 1 {
			return 0
		}
		head, recv, j = code[i], r[0], i+slots
	}
	if j+1 >= len(code) {
		return 0
	}
	get, ok := code[j].(*getPropCallee)
	if !ok || get.name != hasOwnMethodName {
		return 0
	}
	if sc, ok := head.(stackCallee); ok && sc.get != get {
		return 0
	}

	a, argSlots, ok := absorbStrCallArg(code[j+1])
	if !ok || len(a) != 1 {
		return 0
	}
	k := j + 1 + argSlots
	if k >= len(code) {
		return 0
	}

	numTmp := int32(-1)
	// Type assertions rather than a type switch: repr_guard_test
	// caps the type-switch spelling.
	if c, ok := code[k].(call); ok {
		if c != 1 {
			return 0
		}
	} else if c, ok := code[k].(callNum); ok {
		if c.numargs != 1 {
			return 0
		}
		numTmp = int32(c.tmp)
	} else {
		return 0
	}

	span := k - i + 1
	code[i] = &stackHasOwnCall{
		orig:   head,
		recv:   recv,
		get:    get,
		arg:    a[0],
		numTmp: numTmp,
		span:   span,
	}
	return span
}

func (p *Program) fuseHasOwnCalls() {
	if !enableStackHasOwnCall {
		return
	}
	code := p.code
	for i := 0; i+1 < len(code); i++ {
		if n := fuseHasOwnCallAt(code, i); n > 0 {
			i += n - 1
		}
	}
}
