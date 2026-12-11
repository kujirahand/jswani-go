package jswani

import "testing"

// fusedKinds walks a program and any nested function programs and
// reports which tmp-form fused instructions were emitted:
// mulToTmp+tmpAdd (add), mulToTmp+tmpSub (sub),
// mulToTmp+tmpAddMul (addMul), mulToTmp+tmpSubMul (subMul).
// Within each single program it also verifies the pairing invariant:
// every combine instruction's idx must have been written by an
// earlier _mulToTmp with the same idx in the same program (a combine
// reading a slot nobody wrote would read a stale fusedSpare value).
func fusedKinds(t *testing.T, prg *Program) (hasMulAdd, hasMulSub, hasMulAddMul, hasMulSubMul bool) {
	seen := map[*Program]bool{}
	var hasMulToTmp, hasTmpAdd, hasTmpSub, hasTmpAddMul, hasTmpSubMul bool
	var walk func(p *Program)
	walk = func(p *Program) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		written := map[uint32]bool{}
		for _, ins := range p.code {
			switch i := ins.(type) {
			case _mulToTmp:
				hasMulToTmp = true
				written[i.idx] = true
			case _tmpAdd:
				hasTmpAdd = true
				if !written[i.idx] {
					t.Errorf("_tmpAdd{%d} without preceding _mulToTmp{%d} in the same program", i.idx, i.idx)
				}
			case _tmpSub:
				hasTmpSub = true
				if !written[i.idx] {
					t.Errorf("_tmpSub{%d} without preceding _mulToTmp{%d} in the same program", i.idx, i.idx)
				}
			case _tmpAddMul:
				hasTmpAddMul = true
				if !written[i.idx] {
					t.Errorf("_tmpAddMul{%d} without preceding _mulToTmp{%d} in the same program", i.idx, i.idx)
				}
			case _tmpSubMul:
				hasTmpSubMul = true
				if !written[i.idx] {
					t.Errorf("_tmpSubMul{%d} without preceding _mulToTmp{%d} in the same program", i.idx, i.idx)
				}
			}
			if nf, ok := ins.(newFuncInstruction); ok {
				walk(nf.getPrg())
			}
		}
	}
	walk(prg)
	hasMulAdd = hasMulToTmp && hasTmpAdd
	hasMulSub = hasMulToTmp && hasTmpSub
	hasMulAddMul = hasMulToTmp && hasTmpAddMul
	hasMulSubMul = hasMulToTmp && hasTmpSubMul
	return
}

func TestFusedMulAddEmission(t *testing.T) {
	// Numeric expression mode (Issue #21) takes precedence over the
	// fused forms for arithmetic trees, so disable it here to test
	// fused emission in isolation.
	saved := enableNumericExpr
	enableNumericExpr = false
	defer func() { enableNumericExpr = saved }()

	// The tmp form preserves generic evaluation order exactly, so
	// fusion applies to every (a*b)+/-X shape, including impure
	// trailing operands and script-level code.
	fn := func(body string) string {
		return "function f() { var a = 1, b = 2, c = 3, d = 4; " + body + " } f();"
	}
	tests := []struct {
		src                      string
		add, sub, addMul, subMul bool
	}{
		{fn("return a*b+c"), true, false, false, false},
		{fn("return a*b-c"), false, true, false, false},
		{fn("return a*b+c*d"), false, false, true, false},
		{fn("return a*b-c*d"), false, false, false, true},
		{fn("return a*b+3"), true, false, false, false},
		// impure trailing operands fuse too (order is preserved)
		{fn("function g(){return 4} return a*b+g()"), true, false, false, false},
		{fn("var obj={x:1}; return a*b+obj.x"), true, false, false, false},
		{fn("let l=5; return a*b+l"), true, false, false, false},
		{fn("return a*b+undeclared"), true, false, false, false},
		{fn("function g(){return 4} return a*b+c*g()"), false, false, true, false},
		{fn("function g(){return 4} return a*b-g()"), false, true, false, false},
		// script level fuses as well
		{"var a = 1, b = 2, c = 3; a*b+c", true, false, false, false},
		// non-pattern shapes stay generic
		{fn("return a+b*c"), false, false, false, false},
		{fn("return a+b"), false, false, false, false},
		{fn("return a-b*c"), false, false, false, false},
	}
	for _, tc := range tests {
		prg := MustCompile("test.js", tc.src, false)
		add, sub, addMul, subMul := fusedKinds(t, prg)
		if add != tc.add || sub != tc.sub || addMul != tc.addMul || subMul != tc.subMul {
			t.Errorf("%q: got add=%v sub=%v addMul=%v subMul=%v, want add=%v sub=%v addMul=%v subMul=%v",
				tc.src, add, sub, addMul, subMul, tc.add, tc.sub, tc.addMul, tc.subMul)
		}
	}
}
