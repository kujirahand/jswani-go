package jswani

// Stack-variable binary statement fusion (Issue #122 spike).
//
// A statement such as `k += i` or `k = a * b` on var bindings that live on
// the frame stack compiles to four instructions:
//
//	loadNumStack{tmp: t, a}; loadNumStack{tmp: t+1, b}; _nAdd{t}; storeNumStack{tmp: t, d, pop}
//
// (the stack1 forms are accepted too, and _nSub/_nMul/_nDiv for _nAdd). A
// numericBlock only takes expressions with at least two operators, so these
// one-operator statements stay as four dispatches. numStackBin replaces the
// FIRST instruction and skips the other three, as the neighbouring fusions
// do, so no pc moves and a jump into the middle of the sequence runs the
// untouched originals.
//
// Semantics: the fast path runs only when both operands are already ints or
// floats, where the original sequence cannot call user code, throw or
// allocate; it computes exactly what numericBinaryVals and storeNumStack
// compute (raw IEEE arithmetic, then floatToValue). Anything else runs the
// replaced loadNumStack and returns, so the remaining originals execute as
// before (coercions, string concatenation, BigInt errors and their
// positions). Both operands are read before the destination is written, so
// a deoptimisation has written nothing and `k += k` / `i = k + i` behave
// as in the original. The fusedTmp slots t and t+1 are not written: the
// store consumes them and they are always rewritten before being read.
// Only the popping store form is fused, since the other form pushes the
// assigned value.

var enableNumStackBin = true

// numStackRef addresses a frame stack slot the way loadNumStack (relative to
// sb+args) and loadNumStack1 (relative to sb) do.
type numStackRef struct {
	idx int
	one bool
}

func (r numStackRef) at(vm *vm) int {
	if r.one {
		return vm.sb + r.idx
	}
	return vm.sb + vm.args + r.idx
}

type numStackBin struct {
	orig instruction // the replaced first loadNumStack (deopt)
	a, b numStackRef
	dst  numStackRef
	op   byte // '+', '-', '*', '/'
}

func (n *numStackBin) exec(vm *vm) {
	if a, ok := numericFloat(vm.stack[n.a.at(vm)]); ok {
		if b, ok := numericFloat(vm.stack[n.b.at(vm)]); ok {
			var f float64
			switch n.op {
			case '+':
				f = a + b
			case '-':
				f = a - b
			case '*':
				f = a * b
			default:
				f = a / b
			}
			vm.stack[n.dst.at(vm)] = floatToValue(f)
			vm.pc += 4
			return
		}
	}
	n.orig.exec(vm)
}

func numStackLoadOf(ins instruction) (r numStackRef, tmp uint32, ok bool) {
	// Type assertions rather than a type switch: repr_guard_test caps the
	// type-switch spelling.
	if v, ok := ins.(loadNumStack); ok {
		return numStackRef{idx: v.idx}, v.tmp, true
	}
	if v, ok := ins.(loadNumStack1); ok {
		return numStackRef{idx: v.idx, one: true}, v.tmp, true
	}
	return numStackRef{}, 0, false
}

// numStackStoreOf recognises a popping store from fusedTmp[tmp].
func numStackStoreOf(ins instruction) (r numStackRef, tmp uint32, ok bool) {
	if v, ok := ins.(storeNumStack); ok && v.pop {
		return numStackRef{idx: v.idx}, v.tmp, true
	}
	if v, ok := ins.(storeNumStack1); ok && v.pop {
		return numStackRef{idx: v.idx, one: true}, v.tmp, true
	}
	return numStackRef{}, 0, false
}

// fuseNumStackBinAt fuses the sequence starting at code[i]; it returns the
// skip count (0 when nothing was fused).
func fuseNumStackBinAt(code []instruction, i int) int {
	if i+3 >= len(code) {
		return 0
	}
	a, t, ok := numStackLoadOf(code[i])
	if !ok {
		return 0
	}
	b, tb, ok := numStackLoadOf(code[i+1])
	if !ok || tb != t+1 {
		return 0
	}
	op, idx, ok := binOpOf(code[i+2])
	if !ok || idx != t {
		return 0
	}
	dst, ts, ok := numStackStoreOf(code[i+3])
	if !ok || ts != t {
		return 0
	}
	code[i] = &numStackBin{orig: code[i], a: a, b: b, dst: dst, op: op}
	return 3
}

// fuseNumStackBin runs over finalised code; fuseRegOps calls it once per
// Program.
func (p *Program) fuseNumStackBin() {
	if !enableNumStackBin {
		return
	}
	code := p.code
	for i := 0; i < len(code); {
		i += 1 + fuseNumStackBinAt(code, i)
	}
}
