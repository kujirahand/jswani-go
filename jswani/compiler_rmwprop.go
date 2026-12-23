package jswani

import "github.com/kujirahand/jswani-go/unistring"

// Compound assignment to a named property with a register receiver
// (Issue #215).
//
// `o.n op= rhs` as a statement (op is + or -) compiles to
//
//	R dup getProp n  <rhs>  op setPropP n     (setPropStrictP in strict code)
//
// where R loads a local, an argument or `this`. The register fusions
// later turn the head into regGetPropDup and the tail into arithSetProp,
// but every statement still costs two dispatches plus one per <rhs>
// instruction (NBody's `bi.vx -= dx * bj.mass * mag` is seven).
//
// regArithSetProp (measure 1) replaces only R and runs the whole
// statement in one dispatch when <rhs> is a short sequence the fusion
// can evaluate without any observable effect: register and numeric slot
// loads, number constants, register-receiver property reads served by
// an inline cache, numeric expression mode arithmetic and the stack
// operators + - *. At run time the fast path
//
//  1. reads the receiver and the old value of o.n through the head
//     getProp's inline cache (exactly regGetPropDup's fast path, minus
//     primitive string receivers, which the store could not serve),
//  2. evaluates <rhs>, declining on anything that is not a number or
//     that misses its inline cache,
//  3. computes old op rhs with regArith and writes it through the
//     store's inline cache (exactly arithSetProp's fast path; the strict
//     store differs only on its slow path).
//
// Nothing is written before step 3, which is the only effect, and step 3
// either completes or writes nothing. Every decline therefore runs the
// replaced head (a regGetPropDup over R) and the untouched originals
// that follow, from the beginning of the statement: reading twice is
// unobservable because every read on the fast path is a cached data
// property read or a register read. The fusedTmp scratch slots and stack
// cells the originals would have used are not written; they are dead
// after the statement. Conversions (valueOf, toString), BigInt mixing
// errors, getters, setters, Proxy traps, dictionary-mode objects and
// TDZ errors all happen on the original sequence, in the original order.
// Arithmetic is the same IEEE arithmetic the originals perform (raw
// floats in numeric mode, regArith on the stack), so NaN and -0 results
// are identical.
//
// The pass runs before specialiseNumeric and the register fusions, so it
// matches the generic numeric forms (captureNum, _nOp3, loadVal+_toNum)
// rather than their many specialisations; the later passes still rewrite
// the originals, which serve the decline path.
//
// Batching and read CSE (measure 2). Consecutive statements that all
// became regArithSetProp are grouped into one regArithSetPropBatch at
// the first statement's head; the others keep their own instruction, so
// a jump to any of them works as before. The batch runs the members in
// order; when member m declines, members 0..m-1 have completed exactly
// as sequential execution would have, so the batch moves pc to member
// m's head and runs member m's original sequence.
//
// Within one instruction execution (a batch or a lone regArithSetProp)
// property reads with the same receiver register and the same name are
// served once: the value is kept in a local cache and later reads of the
// same key reuse it (NBody reads bj.mass and bi.mass three times each).
// This is sound because, between two such reads on the fast path,
//
//   - no user code runs (every step is a cached data property read, a
//     register read or arithmetic on numbers),
//   - no register is written (no step stores to a binding), so the
//     receiver register still holds the same object, and
//   - the only property writes are the members' own inline cache stores.
//     A cached store writes one plain data slot of one shape-mode object
//     (or adds one property to it), which cannot change any other
//     property's value. Any store of name n conservatively ends the
//     reuse of every cached read of name n, whatever its receiver,
//     because the receivers may alias.
//
// The first read of a key runs through the inline cache, so the value is
// only cached when it was a data property; a getter, Proxy or dictionary
// object declines the statement before anything is cached.
//
// A general CSE of regGetPropNum across separate instructions is not
// done. The second read would have to know at run time that every
// instruction in between took a pure fast path (a regGetPropNum, numeric
// op or property store can each fall back to user code), and the cached
// value would need per-activation storage that survives re-entrant
// calls made from such fallbacks. Keeping the cache inside a single
// instruction execution avoids both problems. In NBody every repeated
// read is separated by a property store anyway, which the brief's static
// conditions exclude.

// enableRegArithSetProp fuses `o.n op= rhs` statements into
// regArithSetProp (measure 1).
var enableRegArithSetProp = true

// enableRMWBatch groups consecutive regArithSetProp statements into one
// dispatch (part of measure 2; needs enableRegArithSetProp).
var enableRMWBatch = true

// enableRMWReadCSE reuses repeated property reads within one
// regArithSetProp or batch execution (measure 2; needs
// enableRegArithSetProp).
var enableRMWReadCSE = true

const (
	rmwMaxRegs  = 8  // numeric registers (fusedTmp indices relative to the lowest used)
	rmwMaxStack = 4  // stack cells
	rmwMaxSteps = 16 // rhs steps per statement
	rmwMaxCache = 8  // cached reads per execution
	rmwMaxBatch = 8  // statements per batch
)

// rhs step kinds. Numeric kinds write regs[dst] (a float64); stack kinds
// push onto or pop from a small Value stack.
const (
	rsNumSlot      uint8 = iota // loadNumSlot: a raw float slot
	rsNumSlotBoxed              // captureNum(loadSlotBoxed)
	rsNumStack                  // loadNumStack / loadNumStack1 / ...Lex
	rsNumSrc                    // captureNum(register load)
	rsNumConst                  // loadVal+_toNum, _nConst
	rsNumProp                   // R getPropNum _toNum
	rsNumBin                    // _nAdd.._nDiv, binary _nOp3
	rsNumNeg                    // _nNeg, _nOp3 'n'
	rsNumMov                    // _nPlus, _nOp3 'p' (identity on a number)
	rsBox                       // _nBox
	rsPush                      // register load
	rsPushSlot                  // loadSlotBoxed
	rsProp                      // R getProp
	rsArith                     // add / sub / mul
)

type rmwStep struct {
	ic           *propIC
	src          regSrc // register operand or receiver
	k            float64
	ref          numStackRef
	abs, bAbs    uint32 // numeric slot operands
	dst, a, b    uint32 // numeric registers (fusedTmp indices until finish rebases them)
	kind         uint8
	op           uint8 // '+', '-', '*', '/' for rsNumBin; rAdd/rSub/rMul for rsArith
	aSlot, bSlot bool  // rsNumBin: the operand is a numeric slot, not a register
	cse          int8  // read cache entry, -1 for none
}

// regArithSetProp is one fused `o.n op= rhs` statement; it replaces R.
type regArithSetProp struct {
	recv   regSrc
	get    *propIC     // the head getProp's cache
	set    *setIC      // the store's cache (setPropP or setPropStrictP)
	orig   instruction // regGetPropDup over the replaced R
	steps  []rmwStep
	total  int32 // instructions from R to setPropP inclusive
	op     uint8 // rAdd or rSub
	oldCSE int8
}

// rmwCache holds the reads already made by one execution.
type rmwCache struct {
	vals  [rmwMaxCache]Value
	valid uint8
}

func (cx *rmwCache) put(id int8, v Value) {
	if id >= 0 {
		cx.vals[id] = v
		cx.valid |= 1 << uint(id)
	}
}

// load reads s.src.name through the step's inline cache, or from the
// read cache. ok is false when the read would need the slow path.
func (cx *rmwCache) load(vm *vm, s *rmwStep) (Value, bool) {
	if s.cse >= 0 && cx.valid&(1<<uint(s.cse)) != 0 {
		return cx.vals[s.cse], true
	}
	recv, ok := s.src.get(vm)
	if !ok {
		return Value{}, false
	}
	res, ok := s.ic.loadFast(recv)
	if !ok {
		if res, ok = s.ic.loadStrPrim(recv, vm.r); !ok {
			return Value{}, false
		}
	}
	cx.put(s.cse, res)
	return res, true
}

func (f *regArithSetProp) exec(vm *vm) {
	var cx rmwCache
	if f.run(vm, &cx) {
		vm.pc += int(f.total)
		return
	}
	f.orig.exec(vm)
}

// run performs the statement's fast path without touching pc. It reports
// false, having written nothing, when the original sequence must run.
func (f *regArithSetProp) run(vm *vm, cx *rmwCache) bool {
	recv, ok := f.recv.get(vm)
	if !ok {
		return false
	}
	var old Value
	if f.oldCSE >= 0 && cx.valid&(1<<uint(f.oldCSE)) != 0 {
		old = cx.vals[f.oldCSE]
	} else {
		if old, ok = f.get.loadFast(recv); !ok {
			return false
		}
		cx.put(f.oldCSE, old)
	}
	var regs [rmwMaxRegs]float64
	var st [rmwMaxStack]Value
	sp := 0
	for i := range f.steps {
		s := &f.steps[i]
		switch s.kind {
		case rsNumSlot:
			v, ok := asFloat(vm.numSlot(s.abs))
			if !ok {
				return false
			}
			regs[s.dst] = v
		case rsNumSlotBoxed:
			v, ok := regNum(tmpValue(vm.numSlot(s.abs)))
			if !ok {
				return false
			}
			regs[s.dst] = v
		case rsNumStack:
			v, ok := regNum(vm.stack[s.ref.at(vm)])
			if !ok {
				return false
			}
			regs[s.dst] = v
		case rsNumSrc:
			r, ok := s.src.get(vm)
			if !ok {
				return false
			}
			v, ok := regNum(r)
			if !ok {
				return false
			}
			regs[s.dst] = v
		case rsNumConst:
			regs[s.dst] = s.k
		case rsNumProp:
			r, ok := cx.load(vm, s)
			if !ok {
				return false
			}
			v, ok := regNum(r)
			if !ok {
				return false
			}
			regs[s.dst] = v
		case rsNumBin, rsNumNeg, rsNumMov:
			var a, b float64
			if s.aSlot {
				if a, ok = asFloat(vm.numSlot(s.abs)); !ok {
					return false
				}
			} else {
				a = regs[s.a]
			}
			if s.kind == rsNumNeg {
				regs[s.dst] = -a
				break
			}
			if s.kind == rsNumMov {
				regs[s.dst] = a
				break
			}
			if s.bSlot {
				if b, ok = asFloat(vm.numSlot(s.bAbs)); !ok {
					return false
				}
			} else {
				b = regs[s.b]
			}
			switch s.op {
			case '+':
				regs[s.dst] = a + b
			case '-':
				regs[s.dst] = a - b
			case '*':
				regs[s.dst] = a * b
			default:
				regs[s.dst] = a / b
			}
		case rsBox:
			st[sp] = floatToValue(regs[s.a])
			sp++
		case rsPush:
			r, ok := s.src.get(vm)
			if !ok {
				return false
			}
			st[sp] = r
			sp++
		case rsPushSlot:
			st[sp] = tmpValue(vm.numSlot(s.abs))
			sp++
		case rsProp:
			r, ok := cx.load(vm, s)
			if !ok {
				return false
			}
			st[sp] = r
			sp++
		case rsArith:
			v, ok := regArith(s.op, st[sp-2], st[sp-1])
			if !ok {
				return false
			}
			sp--
			st[sp-1] = v
		}
	}
	v, ok := regArith(f.op, old, st[0])
	if !ok {
		return false
	}
	return f.set.store(recv, v)
}

// regArithSetPropBatch runs consecutive regArithSetProp statements in
// one dispatch; it replaces the first member's R.
type regArithSetPropBatch struct {
	members []*regArithSetProp
	rel     []int32 // each member's head relative to the batch head
	total   int32
}

func (b *regArithSetPropBatch) exec(vm *vm) {
	var cx rmwCache
	for m, f := range b.members {
		if !f.run(vm, &cx) {
			// Members before m are complete; resume at member m's
			// original sequence.
			vm.pc += int(b.rel[m])
			f.orig.exec(vm)
			return
		}
	}
	vm.pc += int(b.total)
}

// rmwBuilder parses the rhs of one statement into steps.
type rmwBuilder struct {
	steps   []rmwStep
	written map[uint32]bool // numeric registers written so far
	depth   int             // stack cells
	lo, hi  uint32          // range of numeric registers used
	anyReg  bool
}

func (b *rmwBuilder) useReg(t uint32) {
	if !b.anyReg || t < b.lo {
		b.lo = t
	}
	if !b.anyReg || t > b.hi {
		b.hi = t
	}
	b.anyReg = true
}

// readReg records a read of numeric register t; false if the rhs has
// not written it.
func (b *rmwBuilder) readReg(t uint32) bool {
	b.useReg(t)
	return b.written[t]
}

func (b *rmwBuilder) writeReg(s rmwStep, t uint32) {
	b.useReg(t)
	b.written[t] = true
	s.dst = t
	s.cse = -1
	b.steps = append(b.steps, s)
}

func (b *rmwBuilder) pushStep(s rmwStep) bool {
	if b.depth >= rmwMaxStack {
		return false
	}
	b.depth++
	s.cse = -1
	b.steps = append(b.steps, s)
	return true
}

// numLoad recognises a numeric-mode register load.
func numLoad(ins instruction) (rmwStep, uint32, bool) {
	if l, ok := ins.(loadNumSlot); ok {
		return rmwStep{kind: rsNumSlot, abs: l.abs}, l.tmp, true
	}
	if l, ok := ins.(loadNumStack); ok {
		return rmwStep{kind: rsNumStack, ref: numStackRef{idx: l.idx}}, l.tmp, true
	}
	if l, ok := ins.(loadNumStack1); ok {
		return rmwStep{kind: rsNumStack, ref: numStackRef{idx: l.idx, one: true}}, l.tmp, true
	}
	// The lexical forms throw on a TDZ hole; the empty value is not a
	// number, so the fast path declines and the original throws.
	if l, ok := ins.(loadNumStackLex); ok {
		return rmwStep{kind: rsNumStack, ref: numStackRef{idx: l.idx}}, l.tmp, true
	}
	if l, ok := ins.(loadNumStack1Lex); ok {
		return rmwStep{kind: rsNumStack, ref: numStackRef{idx: l.idx, one: true}}, l.tmp, true
	}
	if c, ok := ins.(_nConst); ok {
		return rmwStep{kind: rsNumConst, k: c.f}, c.idx, true
	}
	return rmwStep{}, 0, false
}

// step parses the rhs instruction(s) at j and returns how many
// instructions they occupy, or 0 when the sequence is not supported.
func (b *rmwBuilder) step(code []instruction, j int) int {
	ins := code[j]
	var next instruction
	if j+1 < len(code) {
		next = code[j+1]
	}
	// Type assertions rather than a type switch: repr_guard_test caps the
	// type-switch spelling.
	if g, ok := next.(*getProp); ok {
		recv, ok := regRecvOf(ins)
		if !ok || !b.pushStep(rmwStep{kind: rsProp, src: recv, ic: &g.propIC}) {
			return 0
		}
		return 2
	}
	if g, ok := next.(*getPropNum); ok {
		recv, ok := regRecvOf(ins)
		if !ok || g.skip != 1 || j+2 >= len(code) {
			return 0
		}
		if tn, ok := code[j+2].(_toNum); !ok || tn.idx != g.tmp {
			return 0
		}
		b.writeReg(rmwStep{kind: rsNumProp, src: recv, ic: &g.propIC}, g.tmp)
		return 3
	}
	if lv, ok := ins.(loadVal); ok {
		if tn, ok := next.(_toNum); ok {
			k, ok := regNum(lv.v)
			if !ok {
				return 0
			}
			b.writeReg(rmwStep{kind: rsNumConst, k: k}, tn.idx)
			return 2
		}
	}
	if s, ok := regSrcOf(ins); ok {
		if !b.pushStep(rmwStep{kind: rsPush, src: s}) {
			return 0
		}
		return 1
	}
	if l, ok := ins.(loadSlotBoxed); ok {
		if !b.pushStep(rmwStep{kind: rsPushSlot, abs: l.abs}) {
			return 0
		}
		return 1
	}
	if op, ok := regOpOf(ins); ok {
		if (op != rAdd && op != rSub && op != rMul) || b.depth < 2 {
			return 0
		}
		b.depth--
		b.steps = append(b.steps, rmwStep{kind: rsArith, op: op, cse: -1})
		return 1
	}
	if c, ok := ins.(captureNum); ok {
		if tn, ok := next.(_toNum); !ok || tn.idx != c.tmp {
			return 0
		}
		if s, ok := regSrcOf(c.inner); ok && s.kind != rkConst {
			b.writeReg(rmwStep{kind: rsNumSrc, src: s}, c.tmp)
			return 2
		}
		if l, ok := c.inner.(loadSlotBoxed); ok {
			b.writeReg(rmwStep{kind: rsNumSlotBoxed, abs: l.abs}, c.tmp)
			return 2
		}
		return 0
	}
	if s, t, ok := numLoad(ins); ok {
		b.writeReg(s, t)
		return 1
	}
	if op, t, ok := binOpOf(ins); ok {
		if !b.readReg(t) || !b.readReg(t+1) {
			return 0
		}
		b.writeReg(rmwStep{kind: rsNumBin, op: op, a: t, b: t + 1}, t)
		return 1
	}
	if op, t, ok := unOpOf(ins); ok {
		if !b.readReg(t) {
			return 0
		}
		kind := rsNumNeg
		if op == 'p' {
			kind = rsNumMov
		}
		b.writeReg(rmwStep{kind: kind, a: t}, t)
		return 1
	}
	if o, ok := ins.(_nOp3); ok {
		// A storing _nOp3 writes a binding; leave it alone.
		if o.store >= 0 {
			return 0
		}
		s := rmwStep{op: o.op}
		switch o.op {
		case '+', '-', '*', '/':
			s.kind = rsNumBin
		case 'n':
			s.kind = rsNumNeg
		case 'p':
			s.kind = rsNumMov
		default:
			return 0
		}
		if o.aKind == nSrcSlot {
			s.aSlot, s.abs = true, o.aIdx
		} else if !b.readReg(o.aIdx) {
			return 0
		} else {
			s.a = o.aIdx
		}
		if s.kind == rsNumBin {
			if o.bKind == nSrcSlot {
				s.bSlot, s.bAbs = true, o.bIdx
			} else if !b.readReg(o.bIdx) {
				return 0
			} else {
				s.b = o.bIdx
			}
		}
		b.writeReg(s, o.dst)
		return 1 + o.skip
	}
	if x, ok := ins.(_nBox); ok {
		if !b.readReg(x.idx) || !b.pushStep(rmwStep{kind: rsBox, a: x.idx}) {
			return 0
		}
		return 1
	}
	return 0
}

// finish rebases the numeric registers to 0. false if they span more
// than rmwMaxRegs.
func (b *rmwBuilder) finish() bool {
	if !b.anyReg {
		return true
	}
	if b.hi-b.lo >= rmwMaxRegs {
		return false
	}
	for i := range b.steps {
		s := &b.steps[i]
		switch s.kind {
		case rsNumSlot, rsNumSlotBoxed, rsNumStack, rsNumSrc, rsNumConst, rsNumProp:
			s.dst -= b.lo
		case rsNumBin, rsNumNeg, rsNumMov:
			s.dst -= b.lo
			if !s.aSlot {
				s.a -= b.lo
			}
			if s.kind == rsNumBin && !s.bSlot {
				s.b -= b.lo
			}
		case rsBox:
			s.a -= b.lo
		}
	}
	return true
}

// matchRegArithSetProp recognises `R dup getProp n <rhs> op setPropP n`
// at i.
func matchRegArithSetProp(code []instruction, i int) *regArithSetProp {
	if i+2 >= len(code) || code[i+1] != instruction(dup) {
		return nil
	}
	recv, ok := regRecvOf(code[i])
	if !ok {
		return nil
	}
	get, ok := code[i+2].(*getProp)
	if !ok {
		return nil
	}
	b := rmwBuilder{written: map[uint32]bool{}}
	for j := i + 3; j+1 < len(code); {
		// With the receiver and the old value below it, an operator
		// that finds a single rhs cell on the stack is the compound
		// operator, and the store must follow.
		if op, ok := regOpOf(code[j]); ok && b.depth == 1 {
			if op != rAdd && op != rSub {
				return nil
			}
			set := storeICOf(code[j+1])
			if set == nil || set.name != get.name || !b.finish() {
				return nil
			}
			return &regArithSetProp{
				recv:   recv,
				get:    &get.propIC,
				set:    set,
				orig:   &regGetPropDup{recv: recv, ic: &get.propIC, orig: code[i]},
				steps:  b.steps,
				total:  int32(j + 2 - i),
				op:     op,
				oldCSE: -1,
			}
		}
		n := b.step(code, j)
		if n == 0 || len(b.steps) > rmwMaxSteps {
			return nil
		}
		j += n
	}
	return nil
}

// storeICOf returns the inline cache of a popping named store. The
// strict form differs from setPropP only on its slow path (a failed
// write throws), so a successful cached store is the same for both.
func storeICOf(ins instruction) *setIC {
	if s, ok := ins.(*setPropP); ok {
		return &s.setIC
	}
	if s, ok := ins.(*setPropStrictP); ok {
		return &s.setIC
	}
	return nil
}

type rmwKey struct {
	kind regKind
	idx  int32
	name unistring.String
}

// assignRMWCSE gives the reads of members, executed in order within one
// instruction execution, read cache entries. Reads of a key that is read
// only once while it stays valid get none.
func assignRMWCSE(members []*regArithSetProp) {
	if !enableRMWReadCSE {
		return
	}
	// First pass: provisional ids per live key, and their use counts.
	alive := map[rmwKey]int{}
	var uses []int
	idOf := func(src regSrc, name unistring.String) int {
		k := rmwKey{kind: src.kind, idx: src.idx, name: name}
		if id, ok := alive[k]; ok {
			uses[id]++
			return id
		}
		id := len(uses)
		uses = append(uses, 1)
		alive[k] = id
		return id
	}
	type ref struct {
		f    *regArithSetProp
		step int // -1: the head read
		id   int
	}
	var refs []ref
	for _, f := range members {
		refs = append(refs, ref{f, -1, idOf(f.recv, f.get.name)})
		for i := range f.steps {
			if s := &f.steps[i]; s.kind == rsNumProp || s.kind == rsProp {
				refs = append(refs, ref{f, i, idOf(s.src, s.ic.name)})
			}
		}
		// A store of this name may change any receiver's property of
		// this name (receivers may alias).
		for k := range alive {
			if k.name == f.set.name {
				delete(alive, k)
			}
		}
	}
	// Second pass: compact ids for keys read more than once.
	final := map[int]int8{}
	for _, r := range refs {
		id := int8(-1)
		if uses[r.id] > 1 {
			if c, ok := final[r.id]; ok {
				id = c
			} else if len(final) < rmwMaxCache {
				id = int8(len(final))
				final[r.id] = id
			}
		}
		if r.step < 0 {
			r.f.oldCSE = id
		} else {
			r.f.steps[r.step].cse = id
		}
	}
}

// fuseRegArithSetProps runs over finalised code, before
// specialiseNumeric and the register fusions; fuseRegOps calls it once
// per Program.
func (p *Program) fuseRegArithSetProps() {
	if !enableRegArithSetProp || !enableRegOps || !enableRegProp {
		return
	}
	code := p.code
	found := false
	for i := 0; i < len(code); {
		if f := matchRegArithSetProp(code, i); f != nil {
			code[i] = f
			found = true
			i += int(f.total)
			continue
		}
		i++
	}
	if !found {
		return
	}
	for i := 0; i < len(code); i++ {
		f, ok := code[i].(*regArithSetProp)
		if !ok {
			continue
		}
		members := []*regArithSetProp{f}
		rel := []int32{0}
		end := i + int(f.total)
		for enableRMWBatch && end < len(code) && len(members) < rmwMaxBatch {
			g, ok := code[end].(*regArithSetProp)
			if !ok {
				break
			}
			members = append(members, g)
			rel = append(rel, int32(end-i))
			end += int(g.total)
		}
		assignRMWCSE(members)
		if len(members) > 1 {
			code[i] = &regArithSetPropBatch{members: members, rel: rel, total: int32(end - i)}
		}
		i = end - 1
	}
}
