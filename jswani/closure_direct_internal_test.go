package jswani

import "testing"

// Issue #147: a plain function whose first instruction is enterFunc
// (it allocates a stash for captured variables) must expose that
// instruction as the program's directEnterFunc, mirroring the
// enterFuncStashless/directEnter pairing of Issue #78. The two direct
// enters must never both be set, and each must be the same object as
// code[0].

func collectPrograms(t *testing.T, src string) []*Program {
	t.Helper()
	prg, err := Compile("test.js", src, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	seen := map[*Program]bool{}
	var out []*Program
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

func checkDirectEnterInvariants(t *testing.T, prgs []*Program) (sawFunc, sawStashless bool) {
	t.Helper()
	for _, p := range prgs {
		if p.directEnter != nil && p.directEnterFunc != nil {
			t.Fatal("directEnter and directEnterFunc are both set")
		}
		if p.directEnterFunc != nil {
			sawFunc = true
			ef, ok := p.code[0].(*enterFunc)
			if !ok {
				t.Fatalf("directEnterFunc set but code[0] is %T", p.code[0])
			}
			if p.directEnterFunc != ef {
				t.Fatal("directEnterFunc must be the same object as code[0]")
			}
		}
		if p.directEnter != nil {
			sawStashless = true
			efs, ok := p.code[0].(*enterFuncStashless)
			if !ok {
				t.Fatalf("directEnter set but code[0] is %T", p.code[0])
			}
			if p.directEnter != efs {
				t.Fatal("directEnter must be the same object as code[0]")
			}
		}
	}
	return
}

func TestDirectEnterFuncForStashingFactory(t *testing.T) {
	prgs := collectPrograms(t, `(function () {
		function make(a) {
			let x = a;
			return function () { return x; };
		}
		return make(1)();
	})()`)
	sawFunc, sawStashless := checkDirectEnterInvariants(t, prgs)
	if !sawFunc {
		t.Fatal("no program with directEnterFunc found; the stashing factory must have one")
	}
	// The returned inner function only reads its stash: stashless enter.
	if !sawStashless {
		t.Fatal("no program with directEnter found; the inner function must have one")
	}
}

func TestDirectEnterForStashlessOnly(t *testing.T) {
	prgs := collectPrograms(t, `(function () {
		function add(a, b) { return a + b; }
		return add(1, 2);
	})()`)
	sawFunc, sawStashless := checkDirectEnterInvariants(t, prgs)
	if sawFunc {
		t.Fatal("directEnterFunc set for a program with no stashing function")
	}
	if !sawStashless {
		t.Fatal("no program with directEnter found")
	}
}
