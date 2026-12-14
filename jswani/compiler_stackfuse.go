package jswani

// Stack-form peephole fusions (Issue #133, items from the Ekuma study).
//
// Two fusions in the style of numStackBin (compiler_numstackop.go): the
// fused instruction replaces the FIRST instruction of the sequence and the
// remaining originals stay in place, so no pc moves and a jump into the
// middle of the sequence runs the untouched originals. Both passes run at
// the end of fuseRegOps, over code that register fusion has finalised, so
// they only see stack-form sequences that survive it — the same sequences
// the opcount build measures at run time.
//
// setElemLocalK fuses `loadVal; setElemLocal`, the shape of a constant
// element store such as `flags[i] = true`. In nsieve the pair accounts for
// every loadVal and setElemLocal execution (7,674,208 each). The fused
// exec reproduces the original stack state exactly: it pushes the constant
// (what loadVal did), steps pc onto the setElemLocal slot (so a throw
// inside the store reports the same pc as the unfused code) and runs the
// original setElemLocal, which reads the value back off the stack top,
// stores, pops when asked and advances pc past itself.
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
	vm.push(s.v)
	vm.pc++
	s.orig.exec(vm)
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

func pushLoadStack(vm *vm, l loadStack) {
	// Identical to loadStack.exec, without the pc step.
	if l > 0 {
		vm.push(nilSafe(vm.stack[vm.sb+vm.args+int(l)]))
	} else {
		vm.push(vm.stack[vm.sb])
	}
}

func (s loadStackPair) exec(vm *vm) {
	pushLoadStack(vm, s.a)
	pushLoadStack(vm, s.b)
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
