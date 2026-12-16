package jswani

// Stack-form peephole fusions (Issue #133, items from the Ekuma study).
//
// Fusions in the style of numStackBin (compiler_numstackop.go): the
// fused instruction replaces the FIRST instruction of the sequence and the
// remaining originals stay in place, so no pc moves and a jump into the
// middle of the sequence runs the untouched originals. These passes run at
// the end of fuseRegOps, over code that register fusion has finalised, so
// they only see stack-form sequences that survive it — the same sequences
// the opcount build measures at run time.
//
// setElemLocalK fuses `loadVal; setElemLocal`, the shape of a constant
// element store such as `flags[i] = true`. In nsieve the pair accounts for
// every loadVal and setElemLocal execution (7,674,208 each). Discarded stores can
// skip the stack for existing data elements. All observable slow paths
// restore the original stack and store pc before invoking user code.
//
// loadStackPair fuses `loadStack; loadStack` (4,464,785 executions in
// fannkuch-redux). loadStack cannot throw or call user code, so the fused
// exec replicates the two pushes directly and advances pc by two.

var enableSetElemLocalK = true
var enableLoadStackPair = true

type setElemLocalK struct {
	orig *setElemLocal
	v    Value
}

func (s *setElemLocalK) exec(vm *vm) {
	s.orig.storeValue(vm, s.v)
}

// The first instruction cannot throw. Move to the store pc before any
// lexical read or conversion that may throw.
func (orig *setElemLocal) storeValue(vm *vm, v Value) {
	vm.pc++

	if !orig.pop {
		vm.push(v)
		orig.exec(vm)
		return
	}
	recv, ok := loadLocalSlot(vm, orig.recv)
	if !ok {
		return
	}
	key, ok := loadLocalSlot(vm, orig.idx)
	if !ok {
		return
	}
	if arr, i, ok := plainArrayElem(recv, key); ok {
		arr.values[i] = v
		vm.pc++
		return
	}
	vm.push(v)
	orig.storeSlow(vm, recv, key, v)
}

func fuseSetElemLocalKAt(code []instruction, i int) int {
	if i+1 >= len(code) {
		return 0
	}
	lv, ok := code[i].(loadVal)
	if !ok {
		return 0
	}
	sel, ok := code[i+1].(*setElemLocal)
	if !ok {
		return 0
	}
	code[i] = &setElemLocalK{orig: sel, v: lv.v}
	return 1
}

// fuseSetElemLocalK runs over finalised code; fuseRegOps calls it once per
// Program.
func (p *Program) fuseSetElemLocalK() {
	if !enableSetElemLocalK {
		return
	}
	code := p.code
	for i := 0; i < len(code); {
		i += 1 + fuseSetElemLocalKAt(code, i)
	}
}

type loadStackPair struct {
	a, b loadStack
}

func stackOperand(vm *vm, l loadStack) Value {
	// Mirror loadStack.exec without pushing or advancing pc.
	if l > 0 {
		return nilSafe(vm.stack[vm.sb+vm.args+int(l)])
	}
	return vm.stack[vm.sb]
}

func (s loadStackPair) exec(vm *vm) {
	vm.push(stackOperand(vm, s.a))
	vm.push(stackOperand(vm, s.b))
	vm.pc += 2
}

func fuseLoadStackPairAt(code []instruction, i int) int {
	if i+1 >= len(code) {
		return 0
	}
	a, ok := code[i].(loadStack)
	if !ok {
		return 0
	}
	b, ok := code[i+1].(loadStack)
	if !ok {
		return 0
	}
	code[i] = loadStackPair{a: a, b: b}
	return 1
}

// fuseLoadStackPair runs over finalised code; fuseRegOps calls it once per
// Program.
func (p *Program) fuseLoadStackPair() {
	if !enableLoadStackPair {
		return
	}
	code := p.code
	for i := 0; i < len(code); {
		i += 1 + fuseLoadStackPairAt(code, i)
	}
}

// Keep the original second instruction intact for jumps into the pair.
type stackCallee struct {
	recv loadStack
	get  *getPropCallee
}

func (s stackCallee) exec(vm *vm) {
	vm.push(stackOperand(vm, s.recv))
	vm.pc++
	s.get.exec(vm)
}

type stackStore struct {
	src loadStack
	dst *setElemLocal
}

func (s stackStore) exec(vm *vm) {
	s.dst.storeValue(vm, stackOperand(vm, s.src))
}

type elemJumpFalse struct {
	get  *getElemLocal
	jump jneP
}

func (s elemJumpFalse) exec(vm *vm) {
	if v, ok := s.get.read(vm); ok {
		if v.ToBoolean() {
			vm.pc += 2
		} else {
			vm.pc += 1 + int(s.jump)
		}
	}
}

type elemInit struct {
	get *getElemLocal
	dst initStackP
}

func (s elemInit) exec(vm *vm) {
	if v, ok := s.get.read(vm); ok {
		vm.initStackValue(int(s.dst), v)
		vm.pc += 2
	}
}

func (p *Program) fuseStackConsumers() {
	code := p.code
	for i := 0; i+1 < len(code); i++ {
		if ec, ok := code[i].(*elemCopy); ok {
			i += ec.totalSlots - 1 // The span's slots stay untouched.
			continue
		}
		if _, paired := code[i].(loadStackPair); paired {
			i++ // Preserve the second load for jumps into the pair.
			continue
		}
		if src, ok := code[i].(loadStack); ok {
			if get, ok := code[i+1].(*getPropCallee); ok {
				code[i] = stackCallee{src, get}
			} else if dst, ok := code[i+1].(*setElemLocal); ok {
				code[i] = stackStore{src, dst}
			}
		} else if get, ok := code[i].(*getElemLocal); ok {
			if jump, ok := code[i+1].(jneP); ok {
				code[i] = elemJumpFalse{get, jump}
			} else if dst, ok := code[i+1].(initStackP); ok {
				code[i] = elemInit{get, dst}
			}
		} else if dst, ok := code[i+1].(*setPropP); ok {
			if op, ok := regOpOf(code[i]); ok && (op == rAdd || op == rSub) {
				code[i] = &arithSetProp{code[i], dst, op}
			}
		} else if jump, ok := code[i+1].(jneP); ok {
			if op, ok := regOpOf(code[i]); ok && isRegCompare(op) {
				code[i] = &stackCmpFalse{orig: code[i], jump: jump, op: op}
			}
		}
	}
}

// Keep the comparison pc and both operands intact for coercions that
// can invoke user code. The original branch remains at pc+1.
type stackCmpFalse struct {
	orig instruction
	jump jneP
	op   uint8
}

func (s *stackCmpFalse) exec(vm *vm) {
	sp := vm.sp
	result, ok := regCompare(s.op, vm.stack[sp-2], vm.stack[sp-1])
	if !ok {
		s.orig.exec(vm)
		return
	}
	vm.sp = sp - 2
	if result {
		vm.pc += 2
	} else {
		vm.pc += 1 + int(s.jump)
	}
}

// Use the original write cache, including its shape and descriptor guards.
// On a miss execute the first instruction only. This preserves the original
// pc and stack for setters and coercions.
type arithSetProp struct {
	orig instruction
	dst  *setPropP
	op   uint8
}

func (s *arithSetProp) exec(vm *vm) {
	sp := vm.sp
	if v, ok := regArith(s.op, vm.stack[sp-2], vm.stack[sp-1]); ok && s.dst.store(vm.stack[sp-3], v) {
		vm.sp = sp - 3
		vm.pc += 2
		return
	}
	s.orig.exec(vm)
}

// enableElemCopy gates the elemCopy fusion so it can be A/B tested.
var enableElemCopy = true

// elemCopy fuses the element copy statement `dst[d] = src[s]`, compiled as
// `<dst recv> <dst idx> <SRC> setElemP|setElemStrictP` where SRC is a
// getElemLocal or a regGetElem. The fused instruction replaces the first
// slot of the sequence; the remaining originals stay in place for jumps
// into the middle.
//
// Correctness: the destination operand reads have no side effects and
// happen in the same order as in the generic sequence. Both plainArrayElem
// guards run before any store. The source fast path runs no user code, so
// checking the destination's plainness before reading the source is
// unobservable. Every non-plain case deoptimises to the untouched original
// sequence (orig) before anything is mutated, so getters, setters, proxies
// and coercions observe the generic evaluation order.
type elemCopy struct {
	pair       bool
	pa, pb     loadStack // destination operands, pair form
	ra, rb     regSrc    // destination operands, single form
	srcLocal   *getElemLocal
	srcReg     *regGetElem
	orig       instruction
	totalSlots int
}

func (c *elemCopy) exec(vm *vm) {
	var recv, key Value
	if c.pair {
		recv, key = stackOperand(vm, c.pa), stackOperand(vm, c.pb)
	} else {
		var ok bool
		if recv, ok = c.ra.get(vm); !ok {
			c.orig.exec(vm)
			return
		}
		if key, ok = c.rb.get(vm); !ok {
			c.orig.exec(vm)
			return
		}
	}
	dst, di, ok := plainArrayElem(recv, key)
	if !ok {
		c.orig.exec(vm)
		return
	}
	var val Value
	pcAdj := 0
	if s := c.srcLocal; s != nil {
		// Move to the source slot before any lexical read that may
		// throw, so a TDZ ReferenceError is attributed to src[s] as in
		// the generic sequence (mirrors setElemLocal.storeValue). A
		// failed load returns with pc left there, as getElemLocal.exec
		// does; a deopt first moves pc back to the sequence head.
		vm.pc += 2
		pcAdj = 2
		sr, ok := loadLocalSlot(vm, s.recv)
		if !ok {
			return // exception pending (TDZ)
		}
		sk, ok := loadLocalSlot(vm, s.idx)
		if !ok {
			return
		}
		arr, i, ok := plainArrayElem(sr, sk)
		if !ok {
			vm.pc -= 2
			c.orig.exec(vm)
			return
		}
		val = arr.values[i]
	} else {
		s := c.srcReg
		sr, ok := s.recv.get(vm)
		if !ok {
			c.orig.exec(vm)
			return
		}
		sk, ok := s.idx.get(vm)
		if !ok {
			c.orig.exec(vm)
			return
		}
		arr, i, ok := plainArrayElem(sr, sk)
		if !ok {
			c.orig.exec(vm)
			return
		}
		val = arr.values[i]
	}
	dst.values[di] = val
	vm.pc += c.totalSlots - pcAdj
}

func fuseElemCopyAt(code []instruction, i int) int {
	c := &elemCopy{orig: code[i]}
	if pair, ok := code[i].(loadStackPair); ok {
		c.pair, c.pa, c.pb = true, pair.a, pair.b
	} else {
		if i+1 >= len(code) {
			return 0
		}
		ra, ok := regSrcOf(code[i])
		if !ok || ra.kind == rkConst {
			return 0
		}
		rb, ok := regSrcOf(code[i+1])
		if !ok {
			return 0
		}
		c.ra, c.rb = ra, rb
	}
	j := i + 2 // a loadStackPair stands for two original slots
	if j >= len(code) {
		return 0
	}
	// Written with assertions rather than a type switch so the
	// representation guard (repr_guard_test.go) count is unchanged.
	if s, ok := code[j].(*getElemLocal); ok {
		c.srcLocal = s
		j++
	} else if s, ok := code[j].(*regGetElem); ok {
		c.srcReg = s
		j += int(s.skip) + 1
	} else {
		return 0
	}
	if j >= len(code) {
		return 0
	}
	// Both statement terminators match: on the fast path (an existing
	// plain data element) setElemP and setElemStrictP behave alike, and
	// every strict-only failure deoptimises to the original terminator.
	if code[j] != instruction(setElemP) && code[j] != instruction(setElemStrictP) {
		return 0
	}
	c.totalSlots = j + 1 - i
	code[i] = c
	return c.totalSlots - 1
}

// fuseElemCopy runs over finalised code; fuseRegOps calls it once per
// Program.
func (p *Program) fuseElemCopy() {
	if !enableElemCopy {
		return
	}
	code := p.code
	for i := 0; i < len(code); {
		n := fuseElemCopyAt(code, i)
		if n == 0 {
			if _, paired := code[i].(loadStackPair); paired {
				// The pair's second slot is a shadow loadStack; it
				// must not be treated as a sequence head.
				i += 2
				continue
			}
		}
		i += 1 + n
	}
}
