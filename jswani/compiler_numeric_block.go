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

func buildNumericBlock(code []instruction, start int) *numericBlock {
	switch code[start].(type) {
	case loadNumSlot, loadNumStack, loadNumStack1, captureNum, loadVal, _nOp3, *stageEImmediate:
	default:
		return nil
	}
	b := &numericBlock{first: code[start]}
	regs := make(map[uint32]uint8)
	next := 0
	haveRoot := false
	input := func(kind byte, index int, constant float64) (uint8, bool) {
		if kind != blockConstant {
			for _, in := range b.inputs {
				if in.kind == kind && in.index == index {
					return in.reg, true
				}
			}
		}
		if next >= numericBlockRegisters {
			return 0, false
		}
		r := uint8(next)
		next++
		b.inputs = append(b.inputs, numericBlockInput{kind: kind, index: index, constant: constant, reg: r})
		return r, true
	}
	source := func(kind byte, index uint32) (uint8, bool) {
		if kind == nSrcSlot {
			return input(blockSlot, int(index), 0)
		}
		r, ok := regs[index]
		return r, ok
	}
	finish := func(pc int, result uint8, kind byte, index int, push bool, tmp uint32) *numericBlock {
		// Boxing-only exits are not profitable for small, frequently called
		// arithmetic functions; retain the specialised original instructions.
		// Only whole expressions in window zero are eligible. A nested
		// assignment may need to preserve an outer expression's parked Values.
		if len(b.ops) < 2 || kind == blockBox || !haveRoot || tmp != 0 || (push && kind != blockCompare) {
			return nil
		}
		b.result, b.finish, b.index, b.push, b.skip = result, kind, index, push, pc-start
		return b
	}
	for pc := start; pc < len(code) && pc-start < 64; pc++ {
		var tmp uint32
		var r uint8
		var ok bool
		switch t := code[pc].(type) {
		case loadNumSlot:
			tmp = t.tmp
			r, ok = input(blockSlot, int(t.abs), 0)
		case loadNumStack:
			tmp = t.tmp
			r, ok = input(blockStack, t.idx, 0)
		case loadNumStack1:
			tmp = t.tmp
			r, ok = input(blockStack1, t.idx, 0)
		case captureNum:
			tmp = t.tmp
			switch l := t.inner.(type) {
			case loadStack:
				if l <= 0 {
					r, ok = input(blockStack1, 0, 0)
				} else {
					r, ok = input(blockStack, int(l), 0)
				}
			case loadStackLex:
				if l <= 0 {
					r, ok = input(blockArgument, -int(l), 0)
				} else {
					r, ok = input(blockStack, int(l), 0)
				}
			case loadStack1:
				index := int(l)
				if index < 0 {
					index = 0
				}
				r, ok = input(blockStack1, index, 0)
			case loadStack1Lex:
				r, ok = input(blockStack1, int(l), 0)
			case loadSlotBoxed:
				r, ok = input(blockSlot, int(l.abs), 0)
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
			r, ok = input(blockConstant, 0, f)
			pc++
		case _nOp3:
			l, yes := source(t.aKind, t.aIdx)
			if !yes {
				return nil
			}
			right := l
			if t.op != 'n' && t.op != 'p' {
				right, yes = source(t.bKind, t.bIdx)
				if !yes {
					return nil
				}
			}
			if next >= numericBlockRegisters {
				return nil
			}
			r = uint8(next)
			next++
			b.ops = append(b.ops, numericBlockOp{op: t.op, dst: r, left: l, right: right})
			pc += t.skip
			if t.store >= 0 {
				return finish(pc, r, blockStoreSlot, int(t.store), t.push, t.dst)
			}
			tmp, ok = t.dst, true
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
				src, yes = source(nSrcSlot, t.src)
			} else {
				src, yes = regs[t.src]
			}
			if !yes {
				return nil
			}
			imm, yes := input(blockConstant, 0, t.imm)
			if !yes {
				return nil
			}
			l, right := src, imm
			if t.immFirst {
				l, right = imm, src
			}
			if next >= numericBlockRegisters {
				return nil
			}
			r = uint8(next)
			next++
			b.ops = append(b.ops, numericBlockOp{op: t.op, dst: r, left: l, right: right})
			if t.store >= 0 {
				return finish(pc+t.skip, r, blockStoreSlot, int(t.store), t.push, t.dst)
			}
			pc += t.skip
			tmp, ok = t.dst, true
		case _nAdd, _nSub, _nMul, _nDiv, _nNeg, _nPlus:
			op, idx, yes := binOpOf(t)
			if !yes {
				op, idx, yes = unOpOf(t)
			}
			if !yes {
				return nil
			}
			l, yes := regs[idx]
			if !yes {
				return nil
			}
			right := l
			if op != 'n' && op != 'p' {
				right, yes = regs[idx+1]
				if !yes {
					return nil
				}
			}
			if next >= numericBlockRegisters {
				return nil
			}
			r = uint8(next)
			next++
			b.ops = append(b.ops, numericBlockOp{op: op, dst: r, left: l, right: right})
			tmp, ok = idx, true
		case storeNumSlot:
			r, ok = regs[t.tmp]
			if !ok {
				return nil
			}
			return finish(pc, r, blockStoreSlot, int(t.abs), !t.pop, t.tmp)
		case storeNumStack:
			r, ok = regs[t.tmp]
			if !ok {
				return nil
			}
			return finish(pc, r, blockStoreStack, t.idx, !t.pop, t.tmp)
		case storeNumStack1:
			r, ok = regs[t.tmp]
			if !ok {
				return nil
			}
			return finish(pc, r, blockStoreStack1, t.idx, !t.pop, t.tmp)
		case _nBox:
			r, ok = regs[t.idx]
			if !ok {
				return nil
			}
			return finish(pc, r, blockBox, 0, true, t.idx)
		case _nCmp:
			l, yes := regs[t.idx]
			if !yes {
				return nil
			}
			right, yes := regs[t.idx+1]
			if !yes {
				return nil
			}
			b.right, b.compare = right, t.op
			return finish(pc, l, blockCompare, 0, true, t.idx)
		case _nCmp3:
			if !((t.aKind == nSrcTmp && t.aIdx == 0) || (t.bKind == nSrcTmp && t.bIdx == 0)) {
				return nil
			}
			l, yes := source(t.aKind, t.aIdx)
			if !yes {
				return nil
			}
			right, yes := source(t.bKind, t.bIdx)
			if !yes {
				return nil
			}
			b.right, b.compare = right, t.op
			return finish(pc+t.skip, l, blockCompare, 0, true, 0)
		default:
			return nil
		}
		if !ok {
			return nil
		}
		if !haveRoot {
			if tmp != 0 {
				return nil
			}
			haveRoot = true
		}
		regs[tmp] = r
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
