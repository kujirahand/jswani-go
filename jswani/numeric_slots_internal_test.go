package jswani

import "testing"

// slotKinds walks a program and any nested function programs and
// reports whether numeric slot instructions were emitted, and
// whether any numeric access point placeholder survived finalise
// (which would panic at run time).
func slotKinds(t *testing.T, prg *Program) (hasSlot bool) {
	seen := map[*Program]bool{}
	var walk func(p *Program)
	walk = func(p *Program) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, ins := range p.code {
			switch ins.(type) {
			case loadSlotBoxed, storeSlot, storeSlotP, loadNumSlot, storeNumSlot:
				hasSlot = true
			case loadNumVar, storeNumVar:
				t.Errorf("numeric access point placeholder was not rewritten: %T", ins)
			}
			if nf, ok := ins.(newFuncInstruction); ok {
				walk(nf.getPrg())
			}
		}
	}
	walk(prg)
	return
}

func TestNumericSlotEmission(t *testing.T) {
	tests := []struct {
		src  string
		slot bool
	}{
		// Mandelbrot inner-loop shape: slots.
		{"function f(zr,zi,cr,ci){ var tr = zr*zr - zi*zi + cr; var ti = 2*zr*zi + ci; zr = tr; zi = ti; return zr*zr + zi*zi } f(1,2,3,4);", true},
		// A += accumulator is numeric since PR-3: it slots.
		{"function f(){ var s = 0; for (var i = 0; i < 3; i++) { s += i * 1.5 } return s } f();", true},
		// A closure-captured var lives in the stash: no slot.
		{"function f(){ var a = 1*2 + 3; var g = function(){ return a }; return g() } f();", false},
		// A var read mostly generically (one numeric read in a
		// comparison, three generic reads) stays on the stack.
		{"function f(){ var k = 1; var o = {s: ''}; for (k = 1; k <= 3; k++) { o.s += String(k) } if (k * 2 > 5) { o.s += 'x' } return o.s } f();", false},
		// A var used as an array index stays on the stack even
		// when its other accesses are numeric: the index load is
		// generic and runs in the innermost loop (NSieve shape).
		{"function f(i){ var a = [0,0,0,0,0,0,0,0,0,0,0]; var k = 0; for (k = i + i; k <= 10; k += i) { a[k] = 1 } return a[4] } f(2);", false},
	}
	for _, tc := range tests {
		prg := MustCompile("test.js", tc.src, false)
		if slot := slotKinds(t, prg); slot != tc.slot {
			t.Errorf("%q: got slot=%v, want %v", tc.src, slot, tc.slot)
		}
	}
}
