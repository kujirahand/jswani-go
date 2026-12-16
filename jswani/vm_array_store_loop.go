package jswani

import (
	"math"
	"sync/atomic"
)

// arrayStoreLoopChunk bounds the iterations one arrayStoreLoop
// execution runs before it writes the induction variable back and
// returns to the run loop, keeping interrupt and profiler polling
// latency bounded like the dispatch loop (see numericLoopChunk).
const arrayStoreLoopChunk = 1024

// arrayStoreLoopMinIters is the smallest estimated iteration count
// for which entering the fused loop pays for its entry guards. The
// dominant guard is the prototype-chain walk in
// protoChainNoIdxProps, whose cost grows with the chain depth
// (measured at roughly 11ns per level), while one fused iteration
// saves roughly 50ns over the generic store path (the NSieve A/B
// delta spread over its fused stores). A threshold of 32 therefore
// covers chains of well over a hundred levels, and the loops it
// turns away are short enough that running them on the generic
// path — the only path before this fusion existed — costs under a
// microsecond per entry anyway. Without the threshold, a deep
// prototype chain combined with a short loop overwriting existing
// elements regressed by more than 10x, because the generic
// overwrite path never walks the chain (Issue #162).
const arrayStoreLoopMinIters = 32

// arrayStoreLoop is a whole constant-element-store loop fused into one
// instruction (Issue #162, extending the numeric loop fusion of
// Issue #139 to array element stores). It replaces the loop's
// regCmpJump head; every original instruction stays in place, so any
// guard failure delegates to the replaced test instruction and the
// original sequence runs unchanged.
//
// The fused body is a single `a[i] = <constant>` store. Element writes
// go directly into the array's dense backing slice as the loop runs —
// they are the same writes the generic path performs — so the loop
// can hand control back to the original instructions at any iteration
// (after writing the induction variable back) and the generic path
// continues seamlessly. Nothing observable runs inside the loop: the
// entry guards establish that no setter can intercept the stores (the
// prototype chain carries no indexed properties), no element is a
// property cell, and the array is extensible, so a store within the
// array's length is exactly the final write of arrayObject._setOwnIdx.
type arrayStoreLoop struct {
	test      instruction // the replaced regCmpJump / regCmpJumpK (deopt path)
	indSrc    regSrc
	indDst    regDst // form A (regIncDec update) write-back target
	bound     regSrc
	recv      localSlotRef // the array variable's slot
	value     Value        // the stored constant
	op        uint8        // rLt, rLte, rGt or rGte
	formB     bool         // update is a numStackBin stack-slot-stride add
	formC     bool         // update is an _nOp3 numeric-slot-stride add (Issue #164)
	strideIdx int32        // form B: the stride operand's stack slot
	strideAbs uint32       // form C: the stride operand's numeric slot
	delta     int8         // form A update step (+1 or -1)
	exitOff   int32        // exit pc relative to the loop head pc

	// fusedIters counts the iterations the fused body itself has
	// executed across all entries, as opposed to entries that
	// deopted to the original instructions. The fused and generic
	// paths are semantically identical, so no result-based test
	// can tell whether the body ran; this counter exists so tests
	// can pin that it did (a guard mutation that deopts every
	// entry is otherwise invisible — the review of Issue #164
	// found exactly that). It is atomic because a Program, and
	// with it this instruction, is shared between concurrent
	// Runtimes.
	fusedIters atomic.Int64
}

// storeLoopEstimate estimates how many iterations the loop will
// still run from the current induction value, assuming the bound
// and the step stay as they are (the matcher guarantees the loop
// body writes neither). The bound need not be integral, so the
// strict comparisons round the quotient up while the inclusive
// ones round it down and add the final iteration. The estimate
// only steers the entry decision in exec — the fused and generic
// paths are semantically identical — so it does not need to be
// exact.
func storeLoopEstimate(op uint8, ind, bound, step float64) float64 {
	dist := bound - ind
	if step < 0 {
		dist = -dist
	}
	n := dist / math.Abs(step)
	if math.IsNaN(n) {
		// Only reachable with an infinite bound and an infinite
		// (form B) step: the quotient is undefined, so claim no
		// iterations and let the generic path run the loop.
		return 0
	}
	if op == rLt || op == rGt {
		return math.Ceil(n)
	}
	return math.Floor(n) + 1
}

// storeLoopStrideOK reports whether a stride read at fused entry
// is a monotone index step for a loop tested with op: a finite,
// non-zero integer whose sign agrees with the comparison
// direction. Anything else — zero, a fraction, an infinity, or a
// step against the test — makes the generic update do something
// the fused model does not (coercion, named-property stores, a
// non-monotone walk), so exec deopts. The finiteness check is
// explicit: an infinite stride would otherwise pass the
// integrality check (math.Trunc(+Inf) is +Inf), and its rejection
// would rest on the estimate gate returning 0 for the undefined
// quotient alone.
func storeLoopStrideOK(op uint8, sf float64) bool {
	if sf == 0 || math.IsInf(sf, 0) || sf != math.Trunc(sf) {
		return false
	}
	if op == rLt || op == rLte {
		return sf > 0
	}
	return sf < 0
}

func storeLoopTest(op uint8, ind, bound float64) bool {
	switch op {
	case rLt:
		return ind < bound
	case rLte:
		return ind <= bound
	case rGt:
		return ind > bound
	default: // rGte
		return ind >= bound
	}
}

// writeBack commits the induction variable with the same store
// semantics the replaced update instruction uses: regIncDec's int /
// raw-float rule for form A, and the floatToValue stack store both
// stride forms end in (numStackBin directly, the _nOp3 form through
// its trailing storeNumStack, whose tmpValue normalises the raw
// float result the same way).
func (l *arrayStoreLoop) writeBack(vm *vm, ind float64, indInt bool) {
	if l.formB || l.formC {
		// The induction slot is addressed like the numStackBin
		// destination: sb+args+idx of the head's rkLocal operand.
		vm.stack[vm.sb+vm.args+int(l.indSrc.idx)] = floatToValue(ind)
		return
	}
	if p, ok := l.indDst.slot(vm); ok {
		if indInt && ind >= -maxInt && ind <= maxInt {
			*p = intToValue(int64(ind))
		} else {
			*p = valFloatRaw(ind)
		}
	}
}

func (l *arrayStoreLoop) exec(vm *vm) {
	deopt := func() { l.test.exec(vm) }
	indVal, ok := l.indSrc.get(vm)
	if !ok {
		deopt()
		return
	}
	ind, ok := regNum(indVal)
	if !ok || ind != math.Trunc(ind) || ind < 0 || ind >= 4294967296.0 {
		// A non-numeric or non-integral induction variable makes the
		// store a named-property write, not an element write.
		deopt()
		return
	}
	boundVal, ok := l.bound.get(vm)
	if !ok {
		deopt()
		return
	}
	bound, ok := regNum(boundVal)
	if !ok {
		deopt()
		return
	}
	if !storeLoopTest(l.op, ind, bound) {
		deopt()
		return
	}
	var step float64
	if l.formB || l.formC {
		// The stride is read once, at the point the first update
		// would read it: form B from the frame stack slot the
		// numStackBin reads, form C from the numeric slot the
		// _nOp3 reads (numSlot applies the activation's epoch
		// check, so an unwritten slot reads as undefined and
		// deopts, exactly like the generic update's coercion
		// path). Nothing in the loop body can write either
		// storage — the body is the single element store, whose
		// operands are the receiver and induction slots — so the
		// value stays valid for the whole fused run; chunk
		// re-entry reads it afresh.
		var sv Value
		if l.formC {
			sv = vm.numSlot(l.strideAbs)
		} else {
			sv = vm.stack[vm.sb+vm.args+int(l.strideIdx)]
		}
		sf, ok := numericFloat(sv)
		if !ok || !storeLoopStrideOK(l.op, sf) {
			// The generic update coerces or moves against the test;
			// either way it is not a monotone index walk.
			deopt()
			return
		}
		step = sf
	} else {
		step = float64(l.delta)
	}
	if storeLoopEstimate(l.op, ind, bound, step) < arrayStoreLoopMinIters {
		// Too few iterations remain to pay for the entry guards
		// (above all the prototype-chain walk); run the original
		// instructions instead.
		deopt()
		return
	}
	recv, ok := loadLocalSlot(vm, l.recv)
	if !ok {
		// loadLocalSlot already threw (TDZ); return without
		// advancing the pc, exactly like setElemLocal.
		return
	}
	recvObj, ok := asObject(recv)
	if !ok {
		deopt()
		return
	}
	arr, ok := recvObj.self.(*arrayObject)
	if !ok || !arr.extensible || arr.propValueCount != 0 ||
		!vm.r.protoChainNoIdxProps(arr) {
		deopt()
		return
	}
	_, indInt := asInt(indVal)
	values := arr.values
	iter := 0
	// Every exit past this point — normal completion, chunk
	// re-entry and the mid-loop hand-overs — has run the fused
	// body for iter iterations; record them so tests can tell a
	// fused run from an entry deopt (see the fusedIters field).
	defer func() {
		if iter > 0 {
			l.fusedIters.Add(int64(iter))
		}
	}()
	for storeLoopTest(l.op, ind, bound) {
		if ind < 0 || ind >= float64(arr.length) {
			// The generic loop would extend the array or write a
			// named property here. The stores so far are exactly
			// the generic ones, so commit the induction variable
			// and let the original head test route control.
			l.writeBack(vm, ind, indInt)
			l.test.exec(vm)
			return
		}
		idx := uint32(ind)
		if idx < uint32(len(values)) {
			if isEmptyValue(values[idx]) {
				arr.objCount++
			}
			values[idx] = l.value
		} else {
			// An extension write: mirror the density rule of
			// arrayObject.expand — if the generic path would
			// migrate the array to sparse storage, hand over.
			if idx > 4096 && (arr.objCount == 0 || idx/uint32(arr.objCount) > 10) {
				l.writeBack(vm, ind, indInt)
				l.test.exec(vm)
				return
			}
			values = append(values, make([]Value, int(idx)+1-len(values))...)
			arr.values = values
			arr.objCount++
			values[idx] = l.value
		}
		ind += step
		iter++
		if iter >= arrayStoreLoopChunk {
			// The loop is not finished: commit the induction
			// variable and re-enter through the run loop so
			// interrupts and profiling stay live. The element
			// writes are already in place.
			l.writeBack(vm, ind, indInt)
			return
		}
	}
	l.writeBack(vm, ind, indInt)
	vm.pc += int(l.exitOff)
}
