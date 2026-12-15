package jswani

// Named property reads with a register receiver (Issue #90 round 26,
// stage D).
//
// fuseRegPropAt rewrites
//
//	R getProp n           -> regGetProp     (value pushed)
//	R _dup getProp n      -> regGetPropDup  (receiver and value pushed:
//	                                         the start of `o.n op= v`)
//	R getPropNum n t      -> regGetPropNum  (value captured into tmp t)
//
// where R loads a local, an argument or `this` (loadStack, loadStack1,
// loadStackLex, loadStack1Lex). As in the rest of compiler_regops.go the
// fused instruction replaces only R and jumps past the rest, and the
// fast path runs only when it cannot be observed: the receiver slot is
// initialised and the read is served by the inline cache of the
// original instruction (a data property of a shape-mode object) or is
// the length of an array. Otherwise R itself runs and the untouched
// originals follow, which then fill the shared inline cache.

// enableRegProp fuses property reads whose receiver is a register.
var enableRegProp = true

// enableArrayLengthFast lets named reads of `length` return the length
// of an array without going through getStr. An array's length is an own,
// non-configurable data property whose value is always a.length, so the
// result is the same.
var enableArrayLengthFast = true

// enableStringLengthFast does the same for a primitive string (Issue #90
// round 27): the String wrapper's own length is the string's length, and
// an own property shadows anything on String.prototype. It also saves
// allocating the wrapper.
var enableStringLengthFast = true

// loadFast is load extended with built-in objects and the length of
// arrays and strings.
func (ic *propIC) loadFast(v Value) (Value, bool) {
	if res, ok := ic.load(v); ok {
		return res, true
	}
	if o, ok := asObject(v); ok {
		if res, ok := ic.loadTmpl(o); ok {
			return res, true
		}
		if ic.isLength && enableArrayLengthFast {
			if a, ok := o.self.(*arrayObject); ok {
				return intToValue(int64(a.length)), true
			}
		}
	} else if ic.isLength && enableStringLengthFast {
		if s, ok := asString(v); ok {
			return intToValue(int64(s.Length())), true
		}
	}
	return Value{}, false
}

// Primitive string receivers (Issue #141).
//
// A named read on a primitive string resolves through a fresh wrapper
// object: its own data properties are only "length" (served by the
// isLength branch of loadFast, and excluded here) and the indexed
// characters (index-like names, which the prototypes have no own
// property for, so recording finds nothing). Every other name resolves
// on String.prototype, then on its prototype (Object.prototype). Both
// are templatedObjects, so, as with tmplEntry, an entry keyed on their
// identity and propGen stays valid until either gains, loses or
// replaces an own string-keyed property — propsChanged is called by
// every such mutation path (setOwnStr, defineOwnPropertyStr,
// deleteStr) — and a cached *valueProperty is re-read on every hit, so
// in-place writes to its value are seen as well. Accessors are never
// cached (tmplDataValue refuses them), so a getter installed on a
// prototype still runs, with the primitive as receiver, via the slow
// path. A prototype swap is caught by the identity check, because the
// current prototype is fetched on every load.

var enableStrPrimIC = true

type strPrimEntry struct {
	proto  *templatedObject // String.prototype
	gen    uint64           // proto.propGen when recorded
	proto2 *templatedObject // proto's prototype; depth 1 only
	gen2   uint64           // proto2.propGen when recorded
	depth  int              // 0: resolved on proto, 1: resolved on proto2
	prop   Value            // the raw own property of the resolving object
}

func (ic *propIC) loadStrPrim(v Value, r *Runtime) (Value, bool) {
	e := ic.scache.Load()
	if e == nil || !enableStrPrimIC {
		return Value{}, false
	}
	if _, ok := asString(v); !ok {
		return Value{}, false
	}
	t := templatedOf(r.getStringPrototype())
	if t == nil || t != e.proto || t.propGen != e.gen {
		return Value{}, false
	}
	if e.depth == 1 {
		p2 := t.proto()
		if p2 == nil {
			return Value{}, false
		}
		t2 := templatedOf(p2)
		if t2 == nil || t2 != e.proto2 || t2.propGen != e.gen2 {
			return Value{}, false
		}
	}
	return tmplDataValue(e.prop)
}

// recordStrPrim caches the resolution of ic.name for primitive string
// receivers after a slow-path read, which has materialised the
// template properties it visited. Only own data properties of
// String.prototype or of its prototype are cached.
func (ic *propIC) recordStrPrim(v Value, r *Runtime) {
	if !enableStrPrimIC || ic.isLength {
		return
	}
	if _, ok := asString(v); !ok {
		return
	}
	if ic.misses.Load() >= icMaxMisses {
		return
	}
	t := templatedOf(r.getStringPrototype())
	if t == nil {
		return
	}
	if p, exists := t.ownGet(ic.name); exists {
		if _, ok := tmplDataValue(p); !ok {
			return
		}
		ic.misses.Add(1)
		ic.scache.Store(&strPrimEntry{proto: t, gen: t.propGen, prop: p})
		return
	}
	p2 := t.proto()
	if p2 == nil {
		return
	}
	t2 := templatedOf(p2)
	if t2 == nil {
		return
	}
	if p, exists := t2.ownGet(ic.name); exists {
		if _, ok := tmplDataValue(p); !ok {
			return
		}
		ic.misses.Add(1)
		ic.scache.Store(&strPrimEntry{proto: t, gen: t.propGen, proto2: t2, gen2: t2.propGen, depth: 1, prop: p})
	}
}

// regRecvOf recognises a receiver load. Unlike regSrcOf it accepts
// `this` (loadStack 0 / loadStack1 0, both read stack[sb]) and rejects
// constants.
func regRecvOf(ins instruction) (regSrc, bool) {
	if v, ok := ins.(loadStack); ok && v == 0 {
		return regSrc{kind: rkLocal1}, true
	}
	if v, ok := ins.(loadStack1); ok && v == 0 {
		return regSrc{kind: rkLocal1}, true
	}
	s, ok := regSrcOf(ins)
	if !ok || s.kind == rkConst {
		return regSrc{}, false
	}
	return s, true
}

type regGetProp struct {
	recv regSrc
	ic   *propIC // the inline cache of the getProp that follows
	orig instruction
}

func (r *regGetProp) exec(vm *vm) {
	if v, ok := r.recv.get(vm); ok {
		if res, ok := r.ic.loadFast(v); ok {
			vm.push(res)
			vm.pc += 2
			return
		}
		if res, ok := r.ic.loadStrPrim(v, vm.r); ok {
			vm.push(res)
			vm.pc += 2
			return
		}
	}
	r.orig.exec(vm)
}

type regGetPropDup struct {
	recv regSrc
	ic   *propIC
	orig instruction
}

func (r *regGetPropDup) exec(vm *vm) {
	if v, ok := r.recv.get(vm); ok {
		if res, ok := r.ic.loadFast(v); ok {
			vm.stack.expand(vm.sp + 1)
			vm.stack[vm.sp] = v
			vm.stack[vm.sp+1] = res
			vm.sp += 2
			vm.pc += 3
			return
		}
		if res, ok := r.ic.loadStrPrim(v, vm.r); ok {
			vm.stack.expand(vm.sp + 1)
			vm.stack[vm.sp] = v
			vm.stack[vm.sp+1] = res
			vm.sp += 2
			vm.pc += 3
			return
		}
	}
	r.orig.exec(vm)
}

type regGetPropNum struct {
	recv regSrc
	ic   *propIC
	orig instruction
	tmp  uint32
	skip int32 // the getPropNum's own skip
}

func (r *regGetPropNum) exec(vm *vm) {
	if v, ok := r.recv.get(vm); ok {
		if res, ok := r.ic.loadFast(v); ok {
			vm.setFusedTmp(r.tmp, numericTmp(res)) // pc++
			vm.pc += int(r.skip) + 1
			return
		}
		if res, ok := r.ic.loadStrPrim(v, vm.r); ok {
			vm.setFusedTmp(r.tmp, numericTmp(res)) // pc++
			vm.pc += int(r.skip) + 1
			return
		}
	}
	r.orig.exec(vm)
}

func fuseRegPropAt(code []instruction, i int) int {
	if i+1 >= len(code) {
		return 0
	}
	recv, ok := regRecvOf(code[i])
	if !ok {
		return 0
	}
	// Type assertions rather than a type switch: repr_guard_test caps the
	// type-switch spelling.
	if g, ok := code[i+1].(*getProp); ok {
		code[i] = &regGetProp{recv: recv, ic: &g.propIC, orig: code[i]}
		return 1
	}
	if g, ok := code[i+1].(*getPropNum); ok {
		code[i] = &regGetPropNum{recv: recv, ic: &g.propIC, orig: code[i], tmp: g.tmp, skip: int32(g.skip)}
		return 1
	}
	if code[i+1] == instruction(dup) && i+2 < len(code) {
		if g, ok := code[i+2].(*getProp); ok {
			code[i] = &regGetPropDup{recv: recv, ic: &g.propIC, orig: code[i]}
			return 2
		}
	}
	return 0
}

// Named reads of built-in objects (Issue #90 round 27).
//
// Built-in objects such as Math, JSON and the constructors are
// templatedObjects. They are always in dictionary mode, so the shape
// inline cache never applies and each `Math.sqrt` looked the name up in
// the property map. tmplEntry caches one own property of one such object,
// valid while the object's propGen is unchanged. propGen is bumped by
// every path that adds, replaces, redefines or deletes an own string-keyed
// property (propsChanged, the same hook the global load cache uses). A
// cached valueProperty is re-read on each hit, so in-place writes to its
// value are seen as well.

var enableTmplIC = true

type tmplEntry struct {
	obj  *templatedObject
	gen  uint64
	prop Value // the raw own property, a plain value or a *valueProperty
}

// templatedOf returns the templatedObject of a plain built-in object or a
// built-in function. templatedArrayObject (Array.prototype) is excluded:
// its length is computed on access.
func templatedOf(o *Object) *templatedObject {
	if t, ok := o.self.(*templatedObject); ok {
		return t
	}
	if f, ok := o.self.(*templatedFuncObject); ok {
		return &f.templatedObject
	}
	return nil
}

// tmplDataValue is icDataValue for a raw dictionary-mode property.
func tmplDataValue(p Value) (Value, bool) {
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

func (ic *propIC) loadTmpl(o *Object) (Value, bool) {
	e := ic.tcache.Load()
	if e == nil || !enableTmplIC {
		return Value{}, false
	}
	t := templatedOf(o)
	if t != e.obj || t.propGen != e.gen {
		return Value{}, false
	}
	return tmplDataValue(e.prop)
}

// recordTmpl caches an own data property of a built-in object after a
// slow-path read, which has materialised it.
func (ic *propIC) recordTmpl(o *Object) {
	if !enableTmplIC {
		return
	}
	t := templatedOf(o)
	if t == nil {
		return
	}
	if e := ic.tcache.Load(); e != nil && e.obj == t && e.gen == t.propGen {
		return
	}
	if ic.misses.Load() >= icMaxMisses {
		return
	}
	ic.misses.Add(1)
	p, exists := t.ownGet(ic.name)
	if !exists {
		return
	}
	if _, ok := tmplDataValue(p); !ok {
		return
	}
	ic.tcache.Store(&tmplEntry{obj: t, gen: t.propGen, prop: p})
}
