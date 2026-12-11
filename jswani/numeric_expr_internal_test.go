package jswani

import "testing"

// numericKinds walks a program and any nested function programs and
// reports which numeric-mode instructions were emitted.
func numericKinds(prg *Program) (hasNumeric, hasCmp, hasFused bool) {
	seen := map[*Program]bool{}
	var walk func(p *Program)
	walk = func(p *Program) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, ins := range p.code {
			switch ins.(type) {
			case _nAdd, _nSub, _nMul, _nDiv, _nNeg, _nPlus, _nBox, _toNum:
				hasNumeric = true
			case _nCmp:
				hasCmp = true
			case _mulToTmp:
				hasFused = true
			}
			if nf, ok := ins.(newFuncInstruction); ok {
				walk(nf.getPrg())
			}
		}
	}
	walk(prg)
	return
}

func TestNumericExprEmission(t *testing.T) {
	tests := []struct {
		src          string
		numeric, cmp bool
	}{
		// Mandelbrot inner-loop shapes enter numeric mode.
		{"function f(zr,zi,cr){ return zr*zr - zi*zi + cr } f(1,2,3);", true, false},
		{"function f(zr,zi,limit){ return zr*zr + zi*zi > limit } f(1,2,3);", true, true},
		// A single operator stays on the generic path.
		{"function f(a,b){ return a*b } f(1,2);", false, false},
		{"function f(a,b){ return a+b } f(1,2);", false, false},
		// A plain comparison without arithmetic stays generic.
		{"function f(a,b){ return a > b } f(1,2);", false, false},
		// String literal trees stay generic (concatenation chains).
		{"function f(a){ return 'x' + a + 'y' } f(1);", false, false},
	}
	for _, tc := range tests {
		prg := MustCompile("test.js", tc.src, false)
		numeric, cmp, _ := numericKinds(prg)
		if numeric != tc.numeric || cmp != tc.cmp {
			t.Errorf("%q: got numeric=%v cmp=%v, want numeric=%v cmp=%v",
				tc.src, numeric, cmp, tc.numeric, tc.cmp)
		}
	}
}
