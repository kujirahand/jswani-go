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

// loadFast is load extended with the array length.
func (ic *propIC) loadFast(v Value) (Value, bool) {
	if res, ok := ic.load(v); ok {
		return res, true
	}
	if ic.isLength && enableArrayLengthFast {
		if o, ok := asObject(v); ok {
			if a, ok := o.self.(*arrayObject); ok {
				return intToValue(int64(a.length)), true
			}
		}
	}
	return Value{}, false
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
