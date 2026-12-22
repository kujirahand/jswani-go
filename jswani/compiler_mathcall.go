package jswani

// stackMathCall fuses a call to a pure Math method whose receiver
// is the global Math binding (Issue #180, C1):
//
//	loadGlobalCached("Math"); getPropCallee(name); argLoads...; call(n)   (or callNum)
//
// When the global read is served by the plain cached value, the
// callee resolves (through the same inline caches getPropCallee
// uses) to one of the standard Math method objects, and every
// absorbed argument reads purely, the call runs through evalMathPure
// directly, skipping the callee push, the call instruction, the
// context push/pop and the FunctionCall plumbing. Every other case
// executes the original first instruction and continues with the
// untouched sequence, so the fusion is invisible unless it fires.
// As with the other stack fusions, only the first instruction is
// replaced; the originals stay in place, so a jump into the middle
// of the sequence runs them unchanged.
//
// The absorbed argument instructions are restricted to the same
// side-effect free loads as stackStrCall. A lexical load that hits
// the temporal dead zone starts the throw exactly like the original
// load would; the fused instruction then returns without touching
// the stack or the program counter.

import (
	"sync/atomic"
)

var enableStackMathCall = true

type stackMathCall struct {
	orig   *loadGlobalCached
	get    *getPropCallee
	args   []strCallArg
	argc   int
	numTmp int32
	span   int
	memo   atomic.Pointer[mathCallMemo]
}

type mathCallMemo struct {
	obj  *Object
	kind mathFuncKind
}

func (s *stackMathCall) methodKind(r *Runtime, callee Value) (mathFuncKind, bool) {
	obj, ok := asObject(callee)
	if !ok {
		return mathFuncNone, false
	}
	if m := s.memo.Load(); m != nil && m.obj == obj {
		return m.kind, true
	}
	kind, ok := r.mathMethodKindOf(s.get.name, callee)
	if ok {
		s.memo.Store(&mathCallMemo{obj: obj, kind: kind})
	}
	return kind, ok
}

func (s *stackMathCall) exec(vm *vm) {
	recv, ok := s.orig.readCached(vm)
	if !ok {
		s.orig.exec(vm)
		return
	}

	callee, ok := s.get.loadFast(recv)
	if !ok {
		callee, ok = s.get.loadStrPrim(recv, vm.r)
	}
	if !ok {
		s.orig.exec(vm)
		return
	}

	kind, ok := s.methodKind(vm.r, callee)
	if !ok {
		s.orig.exec(vm)
		return
	}

	var argv [4]Value
	for i := range s.args {
		v, st := s.args[i].read(vm)
		if st == strReadThrew {
			return
		}
		if st != strReadOK {
			s.orig.exec(vm)
			return
		}
		argv[i] = v
	}

	res, done := evalMathPure(kind, argv[:s.argc])
	if !done {
		s.orig.exec(vm)
		return
	}

	countMathCall()
	vm.push(res)
	vm.pc += s.span
	if s.numTmp >= 0 {
		vm.numCapture = 0
	}
}

func fuseStackMathCallAt(code []instruction, i int) {
	head, ok := code[i].(*loadGlobalCached)
	if !ok || head.name != "Math" || i+1 >= len(code) {
		return
	}

	get, ok := code[i+1].(*getPropCallee)
	if !ok || !mathFuncNameSet[get.name] {
		return
	}

	j := i + 2
	var args []strCallArg
	for j < len(code) && len(args) < 4 {
		// `slot - c` / `slot + c` (e.g. Math.pow(x, k - 1)) is one
		// argument over three slots; try it before the single
		// loadSlotBoxed absorption claims its first slot.
		if arg, ok := absorbSlotBinConst(code, j); ok {
			args = append(args, arg)
			j += 3
			continue
		}
		arg, slots, ok := absorbStrCallArg(code[j])
		if !ok || len(args)+len(arg) > 4 {
			break
		}
		args = append(args, arg...)
		j += slots
	}

	if j >= len(code) {
		return
	}

	numTmp := int32(-1)
	// Type assertions rather than a type switch: repr_guard_test
	// caps the type-switch spelling.
	if c, ok := code[j].(call); ok {
		if int(c) != len(args) {
			return
		}
	} else if c, ok := code[j].(callNum); ok {
		if int(c.numargs) != len(args) {
			return
		}
		numTmp = int32(c.tmp)
	} else {
		return
	}

	code[i] = &stackMathCall{
		orig:   head,
		get:    get,
		args:   args,
		argc:   len(args),
		numTmp: numTmp,
		span:   j - i + 1,
	}
}

func (p *Program) fuseStackMathCalls() {
	if !enableStackMathCall {
		return
	}
	for i := 0; i+1 < len(p.code); i++ {
		fuseStackMathCallAt(p.code, i)
	}
}
