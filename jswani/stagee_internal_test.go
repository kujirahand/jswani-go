package jswani

import "testing"

const stageEArithmetic = `function f(x,y) { var z = 2*x - (y/3 + 5); return z; } f(12,6);`

func setStageEMode(t *testing.T, on, fus bool) {
	t.Helper()
	prior, priorFusion := enableStageE, enableNumericFusion
	t.Cleanup(func() {
		enableStageE, enableNumericFusion = prior, priorFusion
	})
	enableStageE, enableNumericFusion = on, fus
}

func stageECompiled(p *Program) (ops, width int) {
	for i := 0; i < len(p.code); i++ {
		ins := p.code[i]
		if op, ok := ins.(*stageEImmediate); ok {
			ops++
			i += op.skip
		}
		if nf, ok := ins.(newFuncInstruction); ok {
			n, w := stageECompiled(nf.getPrg())
			ops += n
			width = max(width, w)
		}
	}
	return ops, max(width, p.numTmpDepth)
}

func TestStageERegisterAllocation(t *testing.T) {
	setStageEMode(t, false, true)
	off := MustCompile("fixed.js", stageEArithmetic, false)
	n, oldWidth := stageECompiled(off)
	if n != 0 {
		t.Fatal("Stage E emitted when disabled")
	}
	enableStageE = true
	on := MustCompile("fixed.js", stageEArithmetic, false)
	n, newWidth := stageECompiled(on)
	if n != 3 || newWidth >= oldWidth {
		t.Fatalf("emitted %d immediate operands; register width %d -> %d", n, oldWidth, newWidth)
	}
	// A nested call in the tree requires the original expression path.
	fallback := MustCompile("fallback.js", `function f(x,g){var z=2*x-g();return z} f(3,()=>2);`, false)
	if n, _ := stageECompiled(fallback); n != 0 {
		t.Fatal("lowered a tree that contains a call")
	}
}

func TestStageEDifferential(t *testing.T) {
	setStageEMode(t, false, true)
	cases := []struct{ name, src, want string }{
		{"width", stageEArithmetic, "17"},
		{"immediates on both sides", `function f(x) {var z=40 - x/2; return z;} f(6)`, "37"},
		{"minus zero and NaN", `function f(x) {var y=0*x; var z=x/0; return [Object.is(y,-0), Number.isNaN(z), 1/y].join("|")} f(-0)`, "true|true|-Infinity"},
		{"float order", `function f(x) {var y=(1e16+x)-1e16; return y;} f(1)`, "0"},
		{"string and object", `function f(x) {var y=1+x+2; return y;} f({valueOf(){return 'a'}})`, "1a2"},
		{"BigInt conversion", `function f(x) {var y=2+x; return y;} try {f(1n)} catch(e) {e.name}`, "TypeError"},
		{"TDZ in right subtree", `var out=[]; function f(x) {var y=2*x - (a/3); let a=0; return y;} try {f({valueOf(){out.push('left');return 1;}})}catch(e){out.push(e.name)} out.join("|")`, "left|ReferenceError"},
		{"getter and coercion order", `var trace=[];
		Object.defineProperty(globalThis,"left",{get(){trace.push("get left");return {valueOf(){trace.push("coerce left");return 8;}};}});
		Object.defineProperty(globalThis,"right",{get(){trace.push("get right");return {valueOf(){trace.push("coerce right");return 4;}};}});
		function f(){var v=12-left/2 + (2*right);return v;}
		f()+"|"+trace.join(",")`, "16|get left,coerce left,get right,coerce right"},
		{"left identifier snapshot", `function f(){var a=7;var b={valueOf(){a=20;return 1;}};var c=a-(2*b);return [a,c].join("|");} f()`, "20|5"},
		{"recursive conversion", `function f(x) {var y=2*(x-1)+3; return y;} f({valueOf(){return f(3);}})`, "15"},
		{"fused local assignment result", `function f(a) {var x=1,y=2; x=a+1; return [y=(x-2),x,y].join("|")} f(10)`, "9|11|9"},
		{"nested compound", `function f(x){var y=4; y += (3-x/2); return y;} f(4)`, "5"},
		{"non-lexical var before assign", `function f(){var y=1+x; var x=9; return Number.isNaN(y)} f()`, "true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []struct{ stageE, fusion bool }{{false, true}, {true, true}, {true, false}} {
				enableStageE, enableNumericFusion = mode.stageE, mode.fusion
				v, err := New().RunString(tc.src)
				if err != nil {
					t.Fatal(err)
				}
				if got := v.String(); got != tc.want {
					t.Fatalf("stage E=%v fusion=%v: got %q, want %q", mode.stageE, mode.fusion, got, tc.want)
				}
			}
		})
	}
}

func TestStageEFusedOperatorPosition(t *testing.T) {
	setStageEMode(t, true, true)
	const src = `function f(a) {
		var x = a;
		var y = 2 - x;
		return y;
	}
	f(Symbol("cannot convert"))`
	prog := MustCompile("operator.js", src, false)
	var fused bool
	for _, ins := range prog.code {
		if nf, ok := ins.(newFuncInstruction); ok {
			for _, ins := range nf.getPrg().code {
				if op, ok := ins.(*stageEImmediate); ok && op.srcSlot && op.store >= 0 {
					fused = true
				}
			}
		}
	}
	if !fused {
		t.Fatal("test did not emit the fused local-to-local instruction")
	}
	_, err := New().RunProgram(prog)
	ex, ok := err.(*Exception)
	if !ok {
		t.Fatalf("expected a JS exception, got %v", err)
	}
	for _, frame := range ex.Stack() {
		if frame.FuncName() == "f" {
			if pos := frame.Position(); pos.Line != 3 {
				t.Fatalf("exception should point to line 3 (operator), got %v", pos)
			}
			return
		}
	}
	t.Fatalf("missing arithmetic frame: %v", err)
}
