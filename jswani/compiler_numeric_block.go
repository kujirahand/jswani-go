package jswani

import "os"

// A process-level switch permits interleaved comparisons of the same binary.
var enableNumericBlocks = os.Getenv("JSWANI_NUMERIC_BLOCKS") != "0"

const numericBlockRegisters = 32

const (
	blockConstant byte = iota
	blockSlot
	blockStack
	blockStack1
	blockArgument
)

const (
	blockStoreSlot byte = iota
	blockStoreStack
	blockStoreStack1
	blockBox
	blockCompare
)

type numericBlockInput struct {
	constant float64
	index    int
	kind     byte
	reg      uint8
}

type numericBlockOp struct {
	op               byte
	dst, left, right uint8
}

type blockWrite struct {
	slot uint32
	reg  uint8
}

type numericBlock struct {
	writes        []blockWrite
	inputs        []numericBlockInput
	ops           []numericBlockOp
	first         instruction
	index         int
	skip          int
	result, right uint8
	finish        byte
	compare       nCmpOp
	push          bool
}

// fuseNumericBlocks runs only after all enclosing scopes have finalised their
// bindings. Instructions inside a pure expression cannot call JS or branch.
// Only the entry is replaced; the original stream remains usable on a guard
// miss, including its source positions and lexical checks.
func (p *Program) fuseNumericBlocks() {
	if !enableNumericBlocks || !enableNumericFusion {
		return
	}
	var head *numericBlock
	end := -1
	for i := 0; i < len(p.code); i++ {
		if i == end && head.finish == blockStoreSlot {
			if c, ok := p.code[i].(copyNumSlot); ok && !c.push && len(head.writes) < numericBlockRegisters {
				if reg, found := head.writtenSlot(int(c.src)); found {
					head.saveResult()
					head.index, head.result = int(c.dst), reg
					head.skip += 1 + c.skip
					i += c.skip
					end = i + 1
					continue
				}
			}
		}
		if b := buildNumericBlock(p.code, i); b != nil {
			// Keep every interior entry intact for branches and guard misses.
			p.code[i] = b
			if i != end || !head.appendBlock(b) {
				head = b
			}
			end = i + b.skip + 1
			i += b.skip
		}
	}
}

// numericBlockWindow bounds how many instructions one candidate may scan.
const numericBlockWindow = 64

type numericBlockReg struct {
	tmp uint32
	reg uint8
}

// numericBlockScratch holds a candidate's working state. It lives on the
// stack, so a rejected candidate allocates nothing; only an accepted block is
// copied to the heap. Every register is either an input or an operator, so
// inputs and ops are bounded by numericBlockRegisters. Each scanned
// instruction defines at most one temporary, so regs is bounded by the window.
type numericBlockScratch struct {
	inputs   [numericBlockRegisters]numericBlockInput
	ops      [numericBlockRegisters]numericBlockOp
	regs     [numericBlockWindow]numericBlockReg
	nInputs  int
	nOps     int
	nRegs    int
	first    instruction
	start    int
	right    uint8
	compare  nCmpOp
	haveRoot bool
}

// alloc returns the next free register without claiming it.
func (s *numericBlockScratch) alloc() (uint8, bool) {
	next := s.nInputs + s.nOps
	if next >= numericBlockRegisters {
		return 0, false
	}
	return uint8(next), true
}

func (s *numericBlockScratch) input(kind byte, index int, constant float64) (uint8, bool) {
	if kind != blockConstant {
		for i := range s.inputs[:s.nInputs] {
			if in := &s.inputs[i]; in.kind == kind && in.index == index {
				return in.reg, true
			}
		}
	}
	r, ok := s.alloc()
	if !ok {
		return 0, false
	}
	s.inputs[s.nInputs] = numericBlockInput{kind: kind, index: index, constant: constant, reg: r}
	s.nInputs++
	return r, true
}

func (s *numericBlockScratch) op(op byte, left, right uint8) (uint8, bool) {
	r, ok := s.alloc()
	if !ok {
		return 0, false
	}
	s.ops[s.nOps] = numericBlockOp{op: op, dst: r, left: left, right: right}
	s.nOps++
	return r, true
}

// reg returns the register currently bound to a numeric temporary.
func (s *numericBlockScratch) reg(tmp uint32) (uint8, bool) {
	for _, e := range s.regs[:s.nRegs] {
		if e.tmp == tmp {
			return e.reg, true
		}
	}
	return 0, false
}

// setReg rebinds a temporary, replacing any earlier binding. The capacity
// check cannot fail within the scan window; it only guards the bound.
func (s *numericBlockScratch) setReg(tmp uint32, r uint8) bool {
	for i := range s.regs[:s.nRegs] {
		if s.regs[i].tmp == tmp {
			s.regs[i].reg = r
			return true
		}
	}
	if s.nRegs == len(s.regs) {
		return false
	}
	s.regs[s.nRegs] = numericBlockReg{tmp: tmp, reg: r}
	s.nRegs++
	return true
}

func (s *numericBlockScratch) source(kind byte, index uint32) (uint8, bool) {
	if kind == nSrcSlot {
		return s.input(blockSlot, int(index), 0)
	}
	return s.reg(index)
}

func (s *numericBlockScratch) finish(pc int, result uint8, kind byte, index int, push bool, tmp uint32) *numericBlock {
	// Boxing-only exits are not profitable for small, frequently called
	// arithmetic functions; retain the specialised original instructions.
	// Only whole expressions in window zero are eligible. A nested
	// assignment may need to preserve an outer expression's parked Values.
	if s.nOps < 2 || kind == blockBox || !s.haveRoot || tmp != 0 || (push && kind != blockCompare) {
		return nil
	}
	return &numericBlock{
		inputs:  append([]numericBlockInput(nil), s.inputs[:s.nInputs]...),
		ops:     append([]numericBlockOp(nil), s.ops[:s.nOps]...),
		first:   s.first,
		index:   index,
		skip:    pc - s.start,
		result:  result,
		right:   s.right,
		finish:  kind,
		compare: s.compare,
		push:    push,
	}
}

// numericBlockViable is a type-only pre-scan that runs before any scratch
// state is set up. It follows the builder's reading rules exactly (captureNum
// and loadVal absorb the following entry, fused operators advance by their
// skip count), so both visit the same instructions. It reports false only
// where buildNumericBlock would also return nil: an unsupported instruction
// before any exit, a loadVal without its _toNum, a boxing exit, an exit the
// finish conditions reject (a pushed non-compare result or a non-root
// temporary), or fewer than two operators at the exit. Operand checks the
// pre-scan does not model are left to the builder, so its operator count
// never undercounts and no accepted candidate is filtered out.
func numericBlockViable(code []instruction, start int) bool {
	ops := 0
	for pc := start; pc < len(code) && pc-start < numericBlockWindow; pc++ {
		switch t := code[pc].(type) {
		case loadNumSlot, loadNumStack, loadNumStack1:
		case captureNum:
			pc++
		case loadVal:
			if pc+1 >= len(code) {
				return false
			}
			if _, ok := code[pc+1].(_toNum); !ok {
				return false
			}
			pc++
		case _nOp3:
			ops++
			pc += t.skip
			if t.store >= 0 {
				return ops >= 2 && !t.push && t.dst == 0
			}
		case *stageEImmediate:
			ops++
			if t.store >= 0 {
				return ops >= 2 && !t.push && t.dst == 0
			}
			pc += t.skip
		case _nAdd, _nSub, _nMul, _nDiv, _nNeg, _nPlus:
			ops++
		case storeNumSlot:
			return ops >= 2 && t.pop && t.tmp == 0
		case storeNumStack:
			return ops >= 2 && t.pop && t.tmp == 0
		case storeNumStack1:
			return ops >= 2 && t.pop && t.tmp == 0
		case _nBox:
			return false
		case _nCmp:
			return ops >= 2 && t.idx == 0
		case _nCmp3:
			return ops >= 2
		default:
			return false
		}
	}
	return false
}

func buildNumericBlock(code []instruction, start int) *numericBlock {
	switch code[start].(type) {
	case loadNumSlot, loadNumStack, loadNumStack1, captureNum, loadVal, _nOp3, *stageEImmediate:
	default:
		return nil
	}
	if !numericBlockViable(code, start) {
		return nil
	}
	var s numericBlockScratch
	s.first, s.start = code[start], start
	for pc := start; pc < len(code) && pc-start < numericBlockWindow; pc++ {
		var tmp uint32
		var r uint8
		var ok bool
		switch t := code[pc].(type) {
		case loadNumSlot:
			tmp = t.tmp
			r, ok = s.input(blockSlot, int(t.abs), 0)
		case loadNumStack:
			tmp = t.tmp
			r, ok = s.input(blockStack, t.idx, 0)
		case loadNumStack1:
			tmp = t.tmp
			r, ok = s.input(blockStack1, t.idx, 0)
		case captureNum:
			tmp = t.tmp
			switch l := t.inner.(type) {
			case loadStack:
				if l <= 0 {
					r, ok = s.input(blockStack1, 0, 0)
				} else {
					r, ok = s.input(blockStack, int(l), 0)
				}
			case loadStackLex:
				if l <= 0 {
					r, ok = s.input(blockArgument, -int(l), 0)
				} else {
					r, ok = s.input(blockStack, int(l), 0)
				}
			case loadStack1:
				index := int(l)
				if index < 0 {
					index = 0
				}
				r, ok = s.input(blockStack1, index, 0)
			case loadStack1Lex:
				r, ok = s.input(blockStack1, int(l), 0)
			case loadSlotBoxed:
				r, ok = s.input(blockSlot, int(l.abs), 0)
			default:
				return nil
			}
			pc++ // captureNum absorbs the following _toNum.
		case loadVal:
			if pc+1 >= len(code) {
				return nil
			}
			n, yes := code[pc+1].(_toNum)
			if !yes {
				return nil
			}
			f, yes := numericFloat(t.v)
			if !yes {
				return nil
			}
			tmp = n.idx
			r, ok = s.input(blockConstant, 0, f)
			pc++
		case _nOp3:
			l, yes := s.source(t.aKind, t.aIdx)
			if !yes {
				return nil
			}
			right := l
			if t.op != 'n' && t.op != 'p' {
				right, yes = s.source(t.bKind, t.bIdx)
				if !yes {
					return nil
				}
			}
			if r, ok = s.op(t.op, l, right); !ok {
				return nil
			}
			pc += t.skip
			if t.store >= 0 {
				return s.finish(pc, r, blockStoreSlot, int(t.store), t.push, t.dst)
			}
			tmp = t.dst
		case *stageEImmediate:
			var src uint8
			var yes bool
			if t.srcSlot {
				// fuseNumericOps leaves the same instruction in the absorbed
				// operator position; only the entry that owns the skip count
				// may be consumed.
				if pc+1 >= len(code) || code[pc+1] != code[pc] {
					return nil
				}
				src, yes = s.source(nSrcSlot, t.src)
			} else {
				src, yes = s.reg(t.src)
			}
			if !yes {
				return nil
			}
			imm, yes := s.input(blockConstant, 0, t.imm)
			if !yes {
				return nil
			}
			l, right := src, imm
			if t.immFirst {
				l, right = imm, src
			}
			if r, ok = s.op(t.op, l, right); !ok {
				return nil
			}
			if t.store >= 0 {
				return s.finish(pc+t.skip, r, blockStoreSlot, int(t.store), t.push, t.dst)
			}
			pc += t.skip
			tmp = t.dst
		case _nAdd, _nSub, _nMul, _nDiv, _nNeg, _nPlus:
			op, idx, yes := binOpOf(t)
			if !yes {
				op, idx, yes = unOpOf(t)
			}
			if !yes {
				return nil
			}
			l, yes := s.reg(idx)
			if !yes {
				return nil
			}
			right := l
			if op != 'n' && op != 'p' {
				right, yes = s.reg(idx + 1)
				if !yes {
					return nil
				}
			}
			if r, ok = s.op(op, l, right); !ok {
				return nil
			}
			tmp = idx
		case storeNumSlot:
			r, ok = s.reg(t.tmp)
			if !ok {
				return nil
			}
			return s.finish(pc, r, blockStoreSlot, int(t.abs), !t.pop, t.tmp)
		case storeNumStack:
			r, ok = s.reg(t.tmp)
			if !ok {
				return nil
			}
			return s.finish(pc, r, blockStoreStack, t.idx, !t.pop, t.tmp)
		case storeNumStack1:
			r, ok = s.reg(t.tmp)
			if !ok {
				return nil
			}
			return s.finish(pc, r, blockStoreStack1, t.idx, !t.pop, t.tmp)
		case _nBox:
			r, ok = s.reg(t.idx)
			if !ok {
				return nil
			}
			return s.finish(pc, r, blockBox, 0, true, t.idx)
		case _nCmp:
			l, yes := s.reg(t.idx)
			if !yes {
				return nil
			}
			right, yes := s.reg(t.idx + 1)
			if !yes {
				return nil
			}
			s.right, s.compare = right, t.op
			return s.finish(pc, l, blockCompare, 0, true, t.idx)
		case _nCmp3:
			if !((t.aKind == nSrcTmp && t.aIdx == 0) || (t.bKind == nSrcTmp && t.bIdx == 0)) {
				return nil
			}
			l, yes := s.source(t.aKind, t.aIdx)
			if !yes {
				return nil
			}
			right, yes := s.source(t.bKind, t.bIdx)
			if !yes {
				return nil
			}
			s.right, s.compare = right, t.op
			return s.finish(pc+t.skip, l, blockCompare, 0, true, 0)
		default:
			return nil
		}
		if !ok {
			return nil
		}
		if !s.haveRoot {
			if tmp != 0 {
				return nil
			}
			s.haveRoot = true
		}
		if !s.setReg(tmp, r) {
			return nil
		}
	}
	return nil
}

// Only raw numeric slots can be forwarded without a boxing boundary.
// Stack layouts may alias one another, so stack stores terminate a chain.
func (b *numericBlock) writtenSlot(slot int) (uint8, bool) {
	if b.index == slot {
		return b.result, true
	}
	for i := len(b.writes) - 1; i >= 0; i-- {
		if int(b.writes[i].slot) == slot {
			return b.writes[i].reg, true
		}
	}
	return 0, false
}

func (b *numericBlock) saveResult() {
	b.writes = append(b.writes, blockWrite{uint32(b.index), b.result})
}

func (b *numericBlock) appendBlock(next *numericBlock) bool {
	if b.finish != blockStoreSlot || len(b.writes) >= numericBlockRegisters || len(b.inputs)+len(b.ops)+len(next.inputs)+len(next.ops) > numericBlockRegisters {
		return false
	}
	b.saveResult()
	var remap [numericBlockRegisters]uint8
	for _, in := range next.inputs {
		old := in.reg
		if in.kind == blockSlot {
			if reg, ok := b.writtenSlot(in.index); ok {
				remap[old] = reg
				continue
			}
		}
		in.reg = uint8(len(b.inputs) + len(b.ops))
		for _, prev := range b.inputs {
			if in.kind != blockConstant && prev.kind == in.kind && prev.index == in.index {
				in.reg = prev.reg
				break
			}
		}
		remap[old] = in.reg
		if int(in.reg) == len(b.inputs)+len(b.ops) {
			b.inputs = append(b.inputs, in)
		}
	}
	for _, op := range next.ops {
		dst := uint8(len(b.inputs) + len(b.ops))
		remap[op.dst] = dst
		b.ops = append(b.ops, numericBlockOp{op.op, dst, remap[op.left], remap[op.right]})
	}
	b.result, b.right = remap[next.result], remap[next.right]
	b.index, b.finish, b.compare, b.push = next.index, next.finish, next.compare, next.push
	b.skip += 1 + next.skip
	return true
}
