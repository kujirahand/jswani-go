package jswani

import "testing"

// lexSlotPrograms returns prg and every nested function program.
func lexSlotPrograms(prg *Program) []*Program {
	var out []*Program
	seen := map[*Program]bool{}
	var walk func(p *Program)
	walk = func(p *Program) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
		for _, ins := range p.code {
			if nf, ok := ins.(newFuncInstruction); ok {
				walk(nf.getPrg())
			}
		}
	}
	walk(prg)
	return out
}

// usesNumSlot reports whether p contains an instruction that reads or
// writes a numeric local slot. It fails the test when a numeric access
// point placeholder survived finaliseVarAlloc.
func usesNumSlot(t *testing.T, p *Program) bool {
	found := false
	for _, ins := range p.code {
		switch i := ins.(type) {
		case loadNumSlot, storeNumSlot, storeSlot, storeSlotP, loadSlotBoxed, copyNumSlot:
			found = true
		case _nOp3:
			if i.store >= 0 || i.aKind == nSrcSlot || i.bKind == nSrcSlot {
				found = true
			}
		case captureNum:
			if _, ok := i.inner.(loadSlotBoxed); ok {
				found = true
			}
		case *numericBlock:
			if len(i.writes) > 0 || i.finish == blockStoreSlot {
				found = true
			}
			for _, in := range i.inputs {
				if in.kind == blockSlot {
					found = true
				}
			}
		case loadNumVar, storeNumVar:
			t.Errorf("numeric access point placeholder was not rewritten: %T", ins)
		}
	}
	return found
}

func hasSlottedFunction(t *testing.T, src string) bool {
	t.Helper()
	prg, err := Compile("test.js", src, false)
	if err != nil {
		t.Fatalf("%q: compile error: %v", src, err)
	}
	for _, p := range lexSlotPrograms(prg) {
		if !p.noNumSlots && usesNumSlot(t, p) {
			return true
		}
	}
	return false
}

// TestNumericLexSlotEmission checks that let/const bindings get numeric
// local slots like var bindings (Issue #217 item (a)).
func TestNumericLexSlotEmission(t *testing.T) {
	letSrc := "function f(n){ let a=0.0; for(let k=1;k<=n;k++){ a+=1.0/k; } return a; } f(10);"
	varSrc := "function f(n){ var a=0.0; for(var k=1;k<=n;k++){ a+=1.0/k; } return a; } f(10);"
	if !hasSlottedFunction(t, letSrc) {
		t.Errorf("let accumulator: no numeric slot emitted")
	}
	if !hasSlottedFunction(t, varSrc) {
		t.Errorf("var accumulator: no numeric slot emitted")
	}

	// A TDZ-violating shape must still compile; the read before the
	// initialisation keeps the binding off numeric slots.
	for _, src := range []string{
		"function f(){ let a = a; }",
		"function f(){ let a = a * 2.0 + 1.0; a += 1.5; return a; }",
	} {
		prg, err := Compile("test.js", src, false)
		if err != nil {
			t.Fatalf("%q: compile error: %v", src, err)
		}
		for _, p := range lexSlotPrograms(prg) {
			if usesNumSlot(t, p) {
				t.Errorf("%q: binding read before its declaration was slotted", src)
			}
		}
	}
}
