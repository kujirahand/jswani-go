package jswani

import "testing"

// Issue #121: numericBlockViable must never reject a candidate that
// buildNumericBlock would accept. A wrong rejection is invisible in results
// (the original instructions still run), so these tests pin block formation
// itself, and they pin that rejected candidates allocate nothing.

// compileViableTest compiles src with numeric blocks on and Stage E set as
// given, restoring the package switches afterwards.
func compileViableTest(t *testing.T, src string, stageE bool) *Program {
	t.Helper()
	priorStageE, priorBlocks := enableStageE, enableNumericBlocks
	enableStageE, enableNumericBlocks = stageE, true
	defer func() { enableStageE, enableNumericBlocks = priorStageE, priorBlocks }()
	p, err := Compile("numeric-block-viable.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestNumericBlockViableSources compiles sources that the existing numeric
// block tests show to form blocks and checks that they still do. The exact
// shape of each exit kind is pinned by TestNumericBlockViableShapes.
func TestNumericBlockViableSources(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		stageE    bool
	}{
		{"parameter captures", `function f(x,y){var a=x*x-y*y+x;return a} f(1.5,2.25)`, false},
		{"slot store chain with constants", `var calls=0; function f(y){var a=2;a=a*a+1;var b=a*y+2;return [a,b,calls].join(',')} f(3)`, false},
		{"loop", `function f(x,y){for(;;){var a=x*x+y*y+x;x=a*a+y*y}}`, false},
		{"stage E immediate first", `function f(x){var a=x*x;a=40-a/2;var b=1.0/(a*(a+1.0));return [a,b].join(',')} [f(2),f(-0),f(3)].join('|')`, true},
		{"stage E assignment chain", `var calls=0; function f(y){var a=2;a=a*a+1;var b=a*y+2;return [a,b,calls].join(',')} f(3)`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if blockCount(compileViableTest(t, tc.src, tc.stageE)) == 0 {
				t.Fatal("no numeric block formed")
			}
		})
	}
}

// slotSum returns loadNumSlot(3) followed by n additions of slot 3 and end.
// Slot 3 is one shared input, so the chain uses n+1 registers and 2n+2
// instructions.
func slotSum(n int, end instruction) []instruction {
	code := []instruction{loadNumSlot{tmp: 0, abs: 3}}
	for range n {
		code = append(code, loadNumSlot{tmp: 1, abs: 3}, _nAdd{idx: 0})
	}
	return append(code, end)
}

// mulAdd returns s3*s4+s5 into tmp 0 followed by tail.
func mulAdd(tail ...instruction) []instruction {
	code := []instruction{
		loadNumSlot{tmp: 0, abs: 3},
		loadNumSlot{tmp: 1, abs: 4},
		_nMul{idx: 0},
		loadNumSlot{tmp: 1, abs: 5},
		_nAdd{idx: 0},
	}
	return append(code, tail...)
}

// TestNumericBlockViableShapes hand-assembles each accepted shape and checks
// the pre-scan, the builder result, the exit kind and the skip count.
func TestNumericBlockViableShapes(t *testing.T) {
	shadow := &stageEImmediate{op: '+', dst: 0, src: 5, imm: 1, srcSlot: true, skip: 1, store: -1}
	for _, c := range []struct {
		name    string
		code    []instruction
		finish  byte
		skip    int
		index   int
		ops     int
		push    bool
		compare nCmpOp
		check   func(t *testing.T, b *numericBlock)
	}{
		{
			name:   "slot store",
			code:   mulAdd(storeNumSlot{abs: 7, tmp: 0, pop: true}),
			finish: blockStoreSlot, skip: 5, index: 7, ops: 2,
		},
		{
			name:   "stack store",
			code:   mulAdd(storeNumStack{tmp: 0, idx: 2, pop: true}),
			finish: blockStoreStack, skip: 5, index: 2, ops: 2,
		},
		{
			name:   "stack1 store",
			code:   mulAdd(storeNumStack1{tmp: 0, idx: 6, pop: true}),
			finish: blockStoreStack1, skip: 5, index: 6, ops: 2,
		},
		{
			name:   "nCmp",
			code:   mulAdd(loadNumSlot{tmp: 1, abs: 6}, _nCmp{idx: 0, op: nCmpGT}),
			finish: blockCompare, skip: 6, ops: 2, push: true, compare: nCmpGT,
		},
		{
			// s3*s4 + s5*s6 > s7 as fuseNumericOps leaves it: each fused entry
			// is followed by the entries it absorbed.
			name: "nCmp3",
			code: []instruction{
				_nOp3{op: '*', dst: 0, aKind: nSrcSlot, aIdx: 3, bKind: nSrcSlot, bIdx: 4, store: -1, skip: 2},
				loadNumSlot{tmp: 1, abs: 4},
				_nMul{idx: 0},
				_nOp3{op: '*', dst: 1, aKind: nSrcSlot, aIdx: 5, bKind: nSrcSlot, bIdx: 6, store: -1, skip: 2},
				loadNumSlot{tmp: 2, abs: 6},
				_nMul{idx: 1},
				_nAdd{idx: 0},
				_nCmp3{op: nCmpGT, aKind: nSrcTmp, aIdx: 0, bKind: nSrcSlot, bIdx: 7, skip: 1},
				_nCmp{idx: 0, op: nCmpGT},
			},
			finish: blockCompare, skip: 8, ops: 3, push: true, compare: nCmpGT,
		},
		{
			name: "nOp3 store",
			code: []instruction{
				loadNumSlot{tmp: 0, abs: 3},
				loadNumSlot{tmp: 1, abs: 4},
				_nMul{idx: 0},
				_nOp3{op: '+', dst: 0, aKind: nSrcTmp, aIdx: 0, bKind: nSrcSlot, bIdx: 5, store: 7, skip: 2},
				_nAdd{idx: 0},
				storeNumSlot{abs: 7, tmp: 0, pop: true},
			},
			finish: blockStoreSlot, skip: 5, index: 7, ops: 2,
		},
		{
			name:   "stageEImmediate slot operand",
			code:   []instruction{shadow, shadow, _nNeg{idx: 0}, _nNeg{idx: 0}, storeNumSlot{abs: 7, tmp: 0, pop: true}},
			finish: blockStoreSlot, skip: 4, index: 7, ops: 3,
		},
		{
			name: "stageEImmediate store",
			code: []instruction{
				loadNumSlot{tmp: 0, abs: 3},
				loadNumSlot{tmp: 1, abs: 4},
				_nAdd{idx: 0},
				&stageEImmediate{op: '*', dst: 0, src: 0, imm: 2, immFirst: true, store: 7, skip: 1},
				storeNumSlot{abs: 7, tmp: 0, pop: true},
			},
			finish: blockStoreSlot, skip: 4, index: 7, ops: 2,
			check: func(t *testing.T, b *numericBlock) {
				// The immediate comes first: left is the constant input.
				imm := b.inputs[len(b.inputs)-1]
				if imm.kind != blockConstant || imm.constant != 2 || b.ops[1].left != imm.reg || b.ops[1].right != b.ops[0].dst {
					t.Fatalf("immediate operand order: inputs %+v ops %+v", b.inputs, b.ops)
				}
			},
		},
		{
			name: "captureNum",
			code: []instruction{
				captureNum{inner: loadStack(0), tmp: 0}, _toNum{idx: 0},
				loadVal{v: intToValue(2)}, _toNum{idx: 1},
				_nMul{idx: 0},
				loadVal{v: intToValue(3)}, _toNum{idx: 1},
				_nAdd{idx: 0},
				storeNumStack1{idx: 6, tmp: 0, pop: true},
			},
			finish: blockStoreStack1, skip: 8, index: 6, ops: 2,
		},
		{
			name: "loadVal constant",
			code: []instruction{
				loadVal{v: intToValue(2)}, _toNum{idx: 0},
				captureNum{inner: loadStack1(1), tmp: 1}, _toNum{idx: 1},
				_nMul{idx: 0},
				loadVal{v: intToValue(3)}, _toNum{idx: 1},
				_nSub{idx: 0},
				storeNumSlot{abs: 7, tmp: 0, pop: true},
			},
			finish: blockStoreSlot, skip: 8, index: 7, ops: 2,
			check: func(t *testing.T, b *numericBlock) {
				if in := b.inputs[0]; in.kind != blockConstant || in.constant != 2 {
					t.Fatalf("first input %+v", in)
				}
			},
		},
		{
			// 64 instructions and 32 registers: both limits are reached exactly.
			name:   "long chain",
			code:   slotSum(31, storeNumSlot{abs: 7, tmp: 0, pop: true}),
			finish: blockStoreSlot, skip: numericBlockWindow - 1, index: 7, ops: numericBlockRegisters - 1,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !numericBlockViable(c.code, 0) {
				t.Fatal("pre-scan rejected an accepted shape")
			}
			b := buildNumericBlock(c.code, 0)
			if b == nil {
				t.Fatal("no block")
			}
			if b.finish != c.finish || b.skip != c.skip || b.index != c.index || len(b.ops) != c.ops || b.push != c.push || b.compare != c.compare {
				t.Fatalf("got finish %d skip %d index %d ops %d push %v compare %d, want %d %d %d %d %v %d",
					b.finish, b.skip, b.index, len(b.ops), b.push, b.compare,
					c.finish, c.skip, c.index, c.ops, c.push, c.compare)
			}
			if c.check != nil {
				c.check(t, b)
			}
		})
	}
}

type numericBlockReject struct {
	name    string
	code    []instruction
	start   int
	prescan bool // rejected by numericBlockViable rather than by the builder
}

// numericBlockRejects lists candidates buildNumericBlock must reject, both
// ones the pre-scan already rejects and ones only the builder rejects.
func numericBlockRejects() []numericBlockReject {
	shadow := &stageEImmediate{op: '+', dst: 0, src: 5, imm: 1, srcSlot: true, skip: 1, store: -1}
	// 16 constant additions need 33 registers within 50 instructions.
	registers := []instruction{loadNumSlot{tmp: 0, abs: 3}}
	for range 16 {
		registers = append(registers, loadVal{v: intToValue(1)}, _toNum{idx: 1}, _nAdd{idx: 0})
	}
	registers = append(registers, storeNumSlot{abs: 7, tmp: 0, pop: true})
	return []numericBlockReject{
		{name: "box exit", code: mulAdd(_nBox{idx: 0}), prescan: true},
		{name: "one operator", code: slotSum(1, storeNumSlot{abs: 7, tmp: 0, pop: true}), prescan: true},
		{name: "pushing slot store", code: mulAdd(storeNumSlot{abs: 7, tmp: 0, pop: false}), prescan: true},
		{name: "pushing stack store", code: mulAdd(storeNumStack{tmp: 0, idx: 2, pop: false}), prescan: true},
		{name: "pushing nOp3 store", code: []instruction{
			loadNumSlot{tmp: 0, abs: 3},
			loadNumSlot{tmp: 1, abs: 4},
			_nMul{idx: 0},
			_nOp3{op: '+', dst: 0, aKind: nSrcTmp, aIdx: 0, bKind: nSrcSlot, bIdx: 5, store: 7, push: true, skip: 2},
			_nAdd{idx: 0},
			storeNumSlot{abs: 7, tmp: 0, pop: false},
		}, prescan: true},
		{name: "loadVal without toNum", code: []instruction{loadVal{v: intToValue(1)}, loadVal{v: intToValue(2)}, _toNum{idx: 0}}, prescan: true},
		{name: "beyond window", code: slotSum(32, storeNumSlot{abs: 7, tmp: 0, pop: true}), prescan: true},
		{name: "unregistered operand", code: []instruction{
			loadNumSlot{tmp: 0, abs: 3},
			_nMul{idx: 0}, // tmp 1 was never loaded
			loadNumSlot{tmp: 1, abs: 4},
			_nAdd{idx: 0},
			storeNumSlot{abs: 7, tmp: 0, pop: true},
		}},
		{name: "non-root start", code: []instruction{
			loadNumSlot{tmp: 1, abs: 4},
			loadNumSlot{tmp: 2, abs: 5},
			_nMul{idx: 1},
			_nAdd{idx: 0},
			storeNumSlot{abs: 7, tmp: 0, pop: true},
		}},
		{name: "nCmp3 without tmp 0", code: mulAdd(_nCmp3{op: nCmpLT, aKind: nSrcSlot, aIdx: 3, bKind: nSrcSlot, bIdx: 4})},
		{name: "shadow stageEImmediate", code: []instruction{shadow, shadow, _nNeg{idx: 0}, _nNeg{idx: 0}, storeNumSlot{abs: 7, tmp: 0, pop: true}}, start: 1},
		{name: "register limit", code: registers},
	}
}

func TestNumericBlockViableRejects(t *testing.T) {
	for _, c := range numericBlockRejects() {
		t.Run(c.name, func(t *testing.T) {
			if got := numericBlockViable(c.code, c.start); got == c.prescan {
				t.Fatalf("numericBlockViable = %v, want %v", got, !c.prescan)
			}
			if b := buildNumericBlock(c.code, c.start); b != nil {
				t.Fatalf("candidate accepted: %+v", b)
			}
		})
	}
}

// TestNumericBlockRejectAllocs checks that rejected candidates allocate
// nothing, both when the pre-scan rejects them and when only the builder
// does. The code is assembled before measuring.
func TestNumericBlockRejectAllocs(t *testing.T) {
	for _, c := range numericBlockRejects() {
		t.Run(c.name, func(t *testing.T) {
			code, start := c.code, c.start
			var b *numericBlock
			allocs := testing.AllocsPerRun(100, func() {
				b = buildNumericBlock(code, start)
			})
			if b != nil {
				t.Fatal("candidate accepted")
			}
			if allocs != 0 {
				t.Fatalf("rejected candidate allocates %.1f times per call", allocs)
			}
		})
	}
}
