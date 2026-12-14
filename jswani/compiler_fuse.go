package jswani

var enableNumericFusion = true

// fuseNumericOps rewrites loadNumSlot/_n*/storeNumSlot sequences in the
// finalised code into _nOp3/_nCmp3 instructions. The fused instruction
// replaces the FIRST instruction of the sequence and skips the rest via
// its skip count, so no pc positions change and jump targets / srcMap
// stay valid. Patterns only match the exact sequences the numeric
// expression compiler emits (see emitNumericRec / tryEmitNumericAssign /
// tryEmitNumericCompoundAssign); skipped positions are always inside a
// numeric tree, never branch targets.
func (p *Program) fuseNumericOps() {
	if !enableNumericFusion {
		return
	}
	code := p.code
	for i := 0; i < len(code); {
		i += 1 + fuseAt(code, i)
	}
}

// binOpOf returns the operator and tmp index of a binary _n* instruction.
func binOpOf(ins instruction) (op byte, idx uint32, ok bool) {
	switch v := ins.(type) {
	case _nAdd:
		return '+', v.idx, true
	case _nSub:
		return '-', v.idx, true
	case _nMul:
		return '*', v.idx, true
	case _nDiv:
		return '/', v.idx, true
	}
	return 0, 0, false
}

// unOpOf returns the operator and tmp index of _nNeg/_nPlus.
func unOpOf(ins instruction) (op byte, idx uint32, ok bool) {
	switch v := ins.(type) {
	case _nNeg:
		return 'n', v.idx, true
	case _nPlus:
		return 'p', v.idx, true
	}
	return 0, 0, false
}

// fuseAt tries to fuse a sequence starting at code[i]; it returns the skip
// count (0 when nothing was fused).
func fuseAt(code []instruction, i int) int {
	at := func(j int) instruction {
		if j < len(code) {
			return code[j]
		}
		return nil
	}
	// finish completes o, whose operator sits at position j, absorbing an
	// optional storeNumSlot that follows it.
	finish := func(o _nOp3, j int) int {
		o.store = -1
		skip := j - i
		if s, ok := at(j + 1).(storeNumSlot); ok && s.tmp == o.dst {
			o.store = int32(s.abs)
			o.push = !s.pop
			skip++
		}
		o.skip = skip
		code[i] = o
		return skip
	}

	stageEFinish := func(o *stageEImmediate, j int) int {
		o.skip = j - i
		if s, ok := at(j + 1).(storeNumSlot); ok && s.tmp == o.dst {
			o.store = int32(s.abs)
			o.push = !s.pop
			o.skip++
		}
		code[i] = o
		return o.skip
	}
	switch first := code[i].(type) {
	case *stageEImmediate:
		return stageEFinish(first, i)

	// Numeric capture fusion (Issue #5 candidate 2): a load or call
	// directly followed by _toNum captures its result into the numeric
	// tmp, absorbing the _toNum. The load is the last instruction of a
	// numeric-mode leaf, never a branch target.
	case *getElemLocal:
		if tn, ok := at(i + 1).(_toNum); ok {
			code[i] = &getElemLocalNum{recv: first.recv, idx: first.idx, recvBinding: first.recvBinding, idxBinding: first.idxBinding, tmp: tn.idx, skip: 1}
			return 1
		}
	case _getElem:
		if tn, ok := at(i + 1).(_toNum); ok {
			code[i] = getElemNum{tmp: tn.idx, skip: 1}
			return 1
		}
	case *getProp:
		if tn, ok := at(i + 1).(_toNum); ok {
			// Copy atomic contents rather than copying the atomic containers.
			next := &getPropNum{tmp: tn.idx, skip: 1}
			next.name, next.isLength = first.name, first.isLength
			next.cache.Store(first.cache.Load())
			next.misses.Store(first.misses.Load())
			next.tcache.Store(first.tcache.Load())
			code[i] = next
			return 1
		}
	case call:
		if tn, ok := at(i + 1).(_toNum); ok {
			code[i] = callNum{numargs: first, tmp: tn.idx}
			return 1
		}
	case loadStack, loadStack1, loadStackLex, loadStack1Lex, loadStash, loadStashLex, loadSlotBoxed:
		if tn, ok := at(i + 1).(_toNum); ok {
			code[i] = captureNum{inner: code[i], tmp: tn.idx}
			return 1
		}
	case loadNumSlot:
		t := first.tmp
		if op, ok := at(i + 1).(*stageEImmediate); ok && op.src == t {
			op.src, op.srcSlot = first.abs, true
			return stageEFinish(op, i+1)
		}
		// Variable-to-variable copy fusion (Issue #5 candidate 4): a
		// loadNumSlot directly followed by a storeNumSlot of the same
		// tmp is the plain copy `dst = src` emitted by
		// tryEmitNumericAssign; copy slot to slot in one instruction.
		if s, ok := at(i + 1).(storeNumSlot); ok && s.tmp == t {
			code[i] = copyNumSlot{src: first.abs, dst: s.abs, push: !s.pop, skip: 1}
			return 1
		}
		if second, ok := at(i + 1).(loadNumSlot); ok {
			if second.tmp != t+1 {
				return 0
			}
			if op, idx, ok := binOpOf(at(i + 2)); ok && idx == t {
				return finish(_nOp3{op: op, dst: t, aKind: nSrcSlot, aIdx: first.abs, bKind: nSrcSlot, bIdx: second.abs}, i+2)
			}
			if c, ok := at(i + 2).(_nCmp); ok && c.idx == t {
				code[i] = _nCmp3{op: c.op, aKind: nSrcSlot, aIdx: first.abs, bKind: nSrcSlot, bIdx: second.abs, skip: 2}
				return 2
			}
			return 0
		}
		if op, idx, ok := unOpOf(at(i + 1)); ok && idx == t {
			return finish(_nOp3{op: op, dst: t, aKind: nSrcSlot, aIdx: first.abs}, i+1)
		}
		if op, idx, ok := binOpOf(at(i + 1)); ok && idx+1 == t {
			return finish(_nOp3{op: op, dst: idx, aKind: nSrcTmp, aIdx: idx, bKind: nSrcSlot, bIdx: first.abs}, i+1)
		}
		if c, ok := at(i + 1).(_nCmp); ok && c.idx+1 == t {
			code[i] = _nCmp3{op: c.op, aKind: nSrcTmp, aIdx: c.idx, bKind: nSrcSlot, bIdx: first.abs, skip: 1}
			return 1
		}
	case _nAdd, _nSub, _nMul, _nDiv:
		op, idx, _ := binOpOf(first)
		if s, ok := at(i + 1).(storeNumSlot); ok && s.tmp == idx {
			code[i] = _nOp3{op: op, dst: idx, aKind: nSrcTmp, aIdx: idx, bKind: nSrcTmp, bIdx: idx + 1, store: int32(s.abs), push: !s.pop, skip: 1}
			return 1
		}
	case _nNeg, _nPlus:
		op, idx, _ := unOpOf(first)
		if s, ok := at(i + 1).(storeNumSlot); ok && s.tmp == idx {
			code[i] = _nOp3{op: op, dst: idx, aKind: nSrcTmp, aIdx: idx, store: int32(s.abs), push: !s.pop, skip: 1}
			return 1
		}
	}
	return 0
}
