package jswani

import (
	"fmt"
	"sync/atomic"
	"testing"
)

// lowerTestScripts exercise nested functions, classes, generators, async
// code, exceptions and constant folding. Each evaluates to a string.
var lowerTestScripts = []struct{ name, src string }{
	{"nestedFuncs", `
function outer(a) { function mid(b) { return function inner(c) { return a + b + c; }; } return mid(2)(3); }
String(outer(1))`},
	{"closureLoop", `
var fs = []; for (let i = 0; i < 3; i++) fs.push(() => i * 2);
fs.map(f => f()).join(",")`},
	{"class", `
class A { #p = 1; x = 2; static s = 3; static { A.t = 4; } constructor(v) { this.v = v; } get g() { return this.#p + this.x; } m() { return this.v; } }
class B extends A { y = 5; constructor() { super(7); } m() { return super.m() + this.y; } }
var b = new B(); [b.m(), b.g, A.s, A.t].join(",")`},
	{"generator", `
function* g() { var x = yield 1; try { yield x * 2; } finally { yield 99; } }
var it = g(); var r = [it.next().value, it.next(5).value, it.return(0).value, it.next().done]; r.join(",")`},
	{"exceptions", `
function f() { try { throw new Error("boom"); } catch (e) { return e.message; } finally { } }
var r = f(); try { null.x; } catch (e) { r += "|" + (e instanceof TypeError); } r`},
	{"stackTrace", `
function a() {
  return b();
}
function b() {
  return new Error("x").stack;
}
a().split("\n").slice(0, 3).join("|")`},
	{"evalAndConst", `
var s = 1 + 2 * 3 + (4 > 3 ? 10 : 20) + "a".length;
s += eval("var z = 2 * 21; z + (1 + 1)");
if (false) { s = -1; }
String(s) + ":" + String(typeof z)`},
	{"switchLabels", `
var o = 0; outer: for (var i = 0; i < 4; i++) { switch (i) { case 1: continue outer; case 3: break outer; default: o += i; } } String(o)`},
	{"destructure", `
var {a, b: [c, ...d], ...e} = {a: 1, b: [2, 3, 4], f: 5, g: 6}; [a, c, d.length, Object.keys(e).join("")].join(",")`},
}

// collectPrograms returns p and every Program reachable through it.
func collectPrograms(p *Program) []*Program {
	var res []*Program
	seen := map[*Program]bool{}
	var walk func(p *Program)
	walk = func(p *Program) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		res = append(res, p)
		for _, ins := range p.code {
			switch f := ins.(type) {
			case newFuncInstruction:
				walk(f.getPrg())
			case *newClass:
				walk(f.ctor)
				walk(f.initFields)
			case *newDerivedClass:
				walk(f.ctor)
				walk(f.initFields)
			case *newStaticFieldInit:
				walk(f.initFields)
			}
		}
	}
	walk(p)
	return res
}

func TestLowerOpsLength(t *testing.T) {
	for _, tc := range lowerTestScripts {
		t.Run(tc.name, func(t *testing.T) {
			prg, err := Compile(tc.name, tc.src, false)
			if err != nil {
				t.Fatal(err)
			}
			progs := collectPrograms(prg)
			for i, p := range progs {
				if p.ops == nil {
					t.Errorf("program %d (%q) was not lowered", i, p.funcName)
					continue
				}
				if len(p.ops) != len(p.code) {
					t.Errorf("program %d (%q): len(ops)=%d, len(code)=%d", i, p.funcName, len(p.ops), len(p.code))
				}
				anyNative := false
				for _, w := range p.ops {
					if w.op != opGeneric {
						anyNative = true
					}
				}
				if p.hasNativeOps != anyNative {
					t.Errorf("program %d (%q): hasNativeOps=%v, anyNative=%v", i, p.funcName, p.hasNativeOps, anyNative)
				}
			}
			if tc.name == "class" && len(progs) < 4 {
				t.Errorf("expected nested class programs, found %d", len(progs))
			}
		})
	}
}

// runLowerScript returns the script result or the error text, so exceptions
// are compared as well.
// With lowered set, the ops loop is forced and the test fails if it was not
// entered; otherwise the plain loop is forced.
func runLowerScript(t *testing.T, src string, lowered bool) string {
	t.Helper()
	savedUse, savedForce := useLoweredOps, forceOpsLoop
	useLoweredOps, forceOpsLoop = lowered, lowered
	defer func() { useLoweredOps, forceOpsLoop = savedUse, savedForce }()
	before := atomic.LoadInt64(&opsLoopEntries)
	r := New()
	v, err := r.RunString(src)
	entered := atomic.LoadInt64(&opsLoopEntries) - before
	if lowered && entered == 0 {
		t.Errorf("ops loop was not entered")
	}
	if !lowered && entered != 0 {
		t.Errorf("ops loop was entered %d times in legacy mode", entered)
	}
	if err != nil {
		return "ERR: " + err.Error()
	}
	return v.String()
}

func TestLowerOpsEquivalence(t *testing.T) {
	scripts := append([]struct{ name, src string }{}, lowerTestScripts...)
	scripts = append(scripts, []struct{ name, src string }{
		{"uncaught", "function f() {\n  throw new RangeError(\"r\");\n}\nf()"},
		{"uncaughtLine", "var a = 1;\n\nfunction f() {\n  return undefinedVar + 1;\n}\nf()"},
		{"asyncAwait", `
var log = [];
async function f(x) { log.push("f" + x); await null; log.push("g" + x); return x; }
f(1).then(v => log.push("t" + v)); f(2); log.push("sync");
Promise.resolve().then(() => {}).then(() => {});
"queued"`},
	}...)
	for _, tc := range scripts {
		t.Run(tc.name, func(t *testing.T) {
			legacy := runLowerScript(t, tc.src, false)
			lowered := runLowerScript(t, tc.src, true)
			if legacy != lowered {
				t.Fatalf("results differ:\n legacy:  %s\n lowered: %s", legacy, lowered)
			}
			if tc.name == "stackTrace" || tc.name == "uncaughtLine" {
				t.Logf("%s", lowered)
			}
		})
	}
}

// TestLowerOpsAsyncOrder checks that async job ordering (observable only
// after the microtask queue has drained) matches between both modes.
func TestLowerOpsAsyncOrder(t *testing.T) {
	const src = `
var log = [];
async function f(x) { log.push("f" + x); await null; log.push("g" + x); return x; }
async function* ag() { yield 1; await null; yield 2; }
f(1).then(v => log.push("t" + v)); f(2);
(async () => { for await (var v of ag()) log.push("ag" + v); })();
log.push("sync");`
	run := func(lowered bool) string {
		savedUse, savedForce := useLoweredOps, forceOpsLoop
		useLoweredOps, forceOpsLoop = lowered, lowered
		defer func() { useLoweredOps, forceOpsLoop = savedUse, savedForce }()
		before := atomic.LoadInt64(&opsLoopEntries)
		r := New()
		if lowered {
			defer func() {
				if atomic.LoadInt64(&opsLoopEntries) == before {
					t.Errorf("ops loop was not entered")
				}
			}()
		}
		if _, err := r.RunString(src); err != nil {
			return "ERR: " + err.Error()
		}
		v, err := r.RunString(`log.join(",")`)
		if err != nil {
			return "ERR: " + err.Error()
		}
		return v.String()
	}
	a, b := run(false), run(true)
	if a != b {
		t.Fatalf("async order differs:\n legacy:  %s\n lowered: %s", a, b)
	}
	t.Logf("order: %s", a)
}

// TestLowerOpsNilOps runs a program whose ops are nil (never lowered) and a
// script that uses evalConst-style constant folding during compilation.
func TestLowerOpsNilOps(t *testing.T) {
	// Force the ops loop so its nil/short-ops fallback (not just the
	// legacy loop selected by the hasNativeOps gate) is exercised.
	defer func(prevUse, prevForce bool) { useLoweredOps, forceOpsLoop = prevUse, prevForce }(useLoweredOps, forceOpsLoop)
	useLoweredOps, forceOpsLoop = true, true
	prg, err := Compile("nilops", `var x = 1 + 2; var y = [1, 2, 3].length * 2; String(x) + ":" + String(y) + ":" + String(eval("x * y"))`, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range collectPrograms(prg) {
		p.ops = nil
	}
	r := New()
	v, err := r.RunProgram(prg)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "3:6:18" {
		t.Fatalf("got %q", got)
	}

	// Mixed: the outer program lowered, a nested function not.
	prg2, err := Compile("mixed", `function f(a) { return a * 2; } String(f(21))`, false)
	if err != nil {
		t.Fatal(err)
	}
	progs := collectPrograms(prg2)
	if len(progs) < 2 {
		t.Fatalf("expected a nested program, got %d", len(progs))
	}
	progs[1].ops = nil
	v, err = New().RunProgram(prg2)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(v); got != "42" {
		t.Fatalf("got %q", got)
	}
}

// TestNativeOpsSemantics pins the behaviour of the instructions
// converted to native opcodes in PR-2 (jump family, stack load/store
// family, loadVal): each script runs through both the legacy loop
// and the ops loop and must produce the fixed expected value.
func TestNativeOpsSemantics(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"condJumpBoth", `function f(x){ if (x) { return "t"; } return "f"; } f(true) + f(false) + f(0) + f(1)`, "tfft"},
		{"backwardLoop", `var s = 0; for (var i = 0; i < 10; i++) { s += i; } String(s)`, "45"},
		{"nestedBreakContinue", `var s = ""; outer: for (var i = 0; i < 3; i++) { for (var j = 0; j < 3; j++) { if (j === 1) { continue; } if (i === 2 && j === 2) { break outer; } s += i + "" + j + ","; } } s`, "00,02,10,12,20,"},
		{"closureLex", `var fns = []; for (let i = 0; i < 3; i++) { fns.push(function() { return i; }); } fns.map(function(f) { return f(); }).join(",")`, "0,1,2"},
		{"argRewrite", `function f(a, b) { a = a + b; b = a * 2; return a + ":" + b; } f(3, 4)`, "7:14"},
		{"storePopChain", `var a, b; a = b = 5; String(a + b)`, "10"},
		{"loadValKinds", `[42, "str", true, false, null, undefined].map(function(v) { return typeof v; }).join(",")`, "number,string,boolean,boolean,object,undefined"},
		{"nullishJumps", `var a = null, b = undefined, c = 0; (a ?? "A") + (b ?? "B") + (c ?? "C")`, "AB0"},
		{"definedJumps", `function f(o) { return o.x !== undefined ? "def" : "undef"; } f({x: 1}) + f({})`, "defundef"},
		{"tryCatchJump", `var s = ""; try { throw new Error("x"); } catch (e) { s += "caught"; } finally { s += ":fin"; } s`, "caught:fin"},
		{"numericTreeCmpEquality", `function f(a, b) { return a * a + b * b < 4 ? "in" : "out"; } f(0, 2) + "/" + f(0, 1)`, "out/in"},
		{"switchFall", `function f(x) { switch (x) { case 1: return "one"; case 2: return "two"; default: return "other"; } } f(1) + f(2) + f(9)`, "onetwoother"},
		{"recursiveStack", `function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); } String(fib(10))`, "55"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prg, err := Compile(tc.name, tc.src, false)
			if err != nil {
				t.Fatal(err)
			}
			anyNative := false
			for _, p := range collectPrograms(prg) {
				anyNative = anyNative || p.hasNativeOps
			}
			if !anyNative {
				t.Errorf("no native opcodes were generated for this script")
			}
			if got := runLowerScript(t, tc.src, false); got != tc.want {
				t.Errorf("legacy: got %q, want %q", got, tc.want)
			}
			if got := runLowerScript(t, tc.src, true); got != tc.want {
				t.Errorf("ops: got %q, want %q", got, tc.want)
			}
		})
	}
}

// isArithOp reports whether op is one of the arithmetic, comparison,
// numeric (Issue #21) or fused opcodes converted in PR-3.
func isArithOp(op uint16) bool {
	return op >= opAdd && op <= opTmpSubMul
}

// TestNativeNumericOpsSemantics pins the behaviour of the arithmetic,
// comparison, numeric-expression and fused instructions converted to native
// opcodes in PR-3. Each script runs through both the legacy loop and the ops
// loop and must produce the fixed expected value. Evaluation order (valueOf
// side effects) is covered because Issue #21 found ordering bugs here.
func TestNativeNumericOpsSemantics(t *testing.T) {
	const objHelper = `var l = []; function o(n, v) { return {valueOf: function() { l.push(n); return v; }}; } `
	cases := []struct{ name, src, want string }{
		{"orderMulAdd", objHelper + `var r = o("a", 2) * o("b", 3) + o("c", 4) * o("d", 5); l.join("") + ":" + r`, "abcd:26"},
		{"orderMulAddTail", objHelper + `var r = o("a", 2) * o("b", 3) + o("c", 4); l.join("") + ":" + r`, "abc:10"},
		{"orderMulSub", objHelper + `var r = o("x", 1) - o("y", 2) * o("z", 3); l.join("") + ":" + r`, "yzx:-5"},
		{"orderAddSub", objHelper + `var r = o("a", 1) + o("b", 2) - o("c", 3); l.join("") + ":" + r`, "abc:0"},
		{"orderCompare", objHelper + `var r = [o("a", 1) < o("b", 2), o("c", 1) > o("d", 2), o("e", 2) <= o("f", 2), o("g", 1) >= o("h", 2)]; l.join("") + ":" + r.join(",")`, "abcdefgh:true,false,true,false"},
		{"intFloatMix", `function f(a, b, c, d) { return [a + b, c / 2, a * 0.25, c - b, c % d].join(","); } f(1, 0.5, 7, 2.5)`, "1.5,3.5,0.25,6.5,2"},
		{"largeIntegers", `function f(a, b) { return a + b; } f(2147483647, 1) + "," + f(9007199254740991, 1) + "," + f(-2147483648, -1)`, "2147483648,9007199254740992,-2147483649"},
		{"nanInfinity", `function f(x, y) { return [x + y, x * y, x / y, x - y, x % y].join(","); } f(Infinity, 0) + "|" + f(NaN, 1) + "|" + f(1, 0)`, "Infinity,NaN,Infinity,Infinity,NaN|NaN,NaN,NaN,NaN,NaN|1,0,Infinity,1,NaN"},
		{"negativeZero", `function f(a, b) { return 1 / (a * b) + "," + 1 / (a % b) + "," + 1 / (-a); } f(0, -1) + "|" + f(-4, 2)`, "-Infinity,Infinity,-Infinity|-0.125,-Infinity,0.25"},
		{"stringPlus", `function f(a, b) { return a + b; } function h(a, b) { return a - b; } f("a", 1) + "," + f(1, "a") + "," + f(1, 2) + "," + f("1", 2) + "," + f(1.5, "x") + "," + f(null, 1) + "," + f(undefined, 1) + "," + f(true, 1) + "," + h("5", 2) + "," + h("a", 2)`, "a1,1a,3,12,1.5x,1,NaN,2,3,NaN"},
		{"stringInTree", `function g(a, b, c) { return a * b + c; } g(2, 3, "x") + "," + g("2", "3", 1)`, "6x,7"},
		{"fusedMulTmp", `function f(a, b, c, d) { return [a * b + c, a * b - c, a * b + c * d, a * b - c * d].join(","); } f(2, 3, 4, 5) + "|" + f(0.5, 3, "x", 2) + "|" + f(46341, 46341, 1, 1) + "|" + f(4294967296, 4294967296, 1, 1)`,
			"10,2,26,-14|1.5x,NaN,NaN,NaN|2147488282,2147488280,2147488282,2147488280|18446744073709552000,18446744073709552000,18446744073709552000,18446744073709552000"},
		{"unary", `function f(a) { return [-a * 2 + 1, +a / 2].join(","); } f(3) + "|" + f("4") + "|" + f(0) + "|" + f(1.5) + "|" + f(true)`, "-5,1.5|-7,2|1,0|-2,0.75|-1,0.5"},
		{"bigintArith", `function f(a, b) { return [a + b, a - b, a * b, a / b, a % b].join(","); } function g(a, b) { try { return a / b; } catch (e) { return e.name; } } f(7n, 2n) + "|" + f(-7n, 2n) + "|" + (function() { try { return f(1n, 1); } catch (e) { return e.name; } })() + "|" + g(1n, 0n)`, "9,5,14,3,1|-5,-9,-14,-3,-1|TypeError|RangeError"},
		{"compoundAssign", `function f() { var s = 10; s += 5; s -= 3; s *= 2; s /= 4; s %= 4; var t = "a"; t += 1; t += 2; var u = 1.5; u *= 2; u += 0.5; return s + "," + t + "," + u; } f()`, "2,a12,3.5"},
		{"compoundAssignGlobal", `var s = 10; s += 5; s -= 3; s *= 2; s /= 4; s %= 4; var t = "a"; t += 1; t += 2; s + "," + t`, "2,a12"},
		{"increment", `function f() { var i = 5; var a = i++; var b = ++i; var c = i--; var d = --i; var x = 1.5; x++; var n = "3"; n++; var m = null; m++; var u; u++; return [a, b, c, d, i, x, n, m, u].join(","); } f()`, "5,7,7,5,5,2.5,4,1,NaN"},
		{"incrementObject", `function g() { var cnt = 0; var o = {valueOf: function() { cnt++; return 10; }}; var old = o++; return old + "," + o + "," + cnt; } g()`, "10,11,1"},
		{"incrementBigInt", `function f() { var b = 5n; b++; ++b; b--; return String(b); } f()`, "6"},
		{"compareBoundary", `function f(a, b) { return [a < b, a <= b, a > b, a >= b].join(","); } [f(1, 2), f(2, 2), f(3, 2), f(NaN, 1), f(1, NaN), f(NaN, NaN), f(1.5, 1.5), f(-0, 0), f("10", 9), f("a", "b"), f(null, 0), f(undefined, 0)].join("|")`,
			"true,true,false,false|false,true,false,true|false,false,true,true|false,false,false,false|false,false,false,false|false,false,false,false|false,true,false,true|false,true,false,true|false,false,true,true|true,true,false,false|false,true,false,true|false,false,false,false"},
		{"loopAccumulate", `function f(n) { var s = 0; for (var i = 1; i <= n; i++) { s += i * 0.5 - i / 4 + i % 3; } return s; } String(f(10))`, "23.75"},
	}
	arith := false
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prg, err := Compile(tc.name, tc.src, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range collectPrograms(prg) {
				for _, w := range p.ops {
					arith = arith || isArithOp(w.op)
				}
			}
			if got := runLowerScript(t, tc.src, false); got != tc.want {
				t.Errorf("legacy: got %q, want %q", got, tc.want)
			}
			if got := runLowerScript(t, tc.src, true); got != tc.want {
				t.Errorf("ops: got %q, want %q", got, tc.want)
			}
		})
	}
	if !arith {
		t.Errorf("no arithmetic/numeric native opcodes were generated by any case")
	}
}

// TestNativeNumericOpsGenerated asserts that the numeric instruction
// lowering actually fires for representative scripts: if a future
// change silently dropped an instruction back to opGeneric, the
// semantics tests above would still pass (both loops agree), so the
// generated opcode sets are pinned here.
func TestNativeNumericOpsGenerated(t *testing.T) {
	collectOps := func(src string) map[uint16]bool {
		prg, err := Compile("gen", src, false)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[uint16]bool{}
		for _, p := range collectPrograms(prg) {
			for _, w := range p.ops {
				seen[w.op] = true
			}
		}
		return seen
	}
	tree := collectOps(`function f(a, b) { return a * a + b * b < 4 ? "in" : "out"; } f(0, 2)`)
	for _, want := range []uint16{opToNum, opNMul, opNAdd, opNCmp} {
		if !tree[want] {
			t.Errorf("numeric tree: opcode %d was not generated", want)
		}
	}
	box := collectOps(`function g(a, b, c) { return a * b + c; } g(1, 2, 3)`)
	for _, want := range []uint16{opNMul, opNAdd, opNBox} {
		if !box[want] {
			t.Errorf("boxed result: opcode %d was not generated", want)
		}
	}
	slots := collectOps(`function h(n) { var s = 0; for (var i = 0; i < n; i++) { s += i * 2; } return s; } h(10)`)
	if !slots[opLoadNumSlot] {
		t.Errorf("numeric slots: opLoadNumSlot was not generated")
	}
	if !slots[opStoreNumSlot] && !slots[opStoreNumSlotP] {
		t.Errorf("numeric slots: no numeric slot store was generated")
	}
}
