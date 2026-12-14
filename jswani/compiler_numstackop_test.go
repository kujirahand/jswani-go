package jswani

import "testing"

// numStackSeq builds the four-instruction sequence the numeric compiler emits for
// `d = a <op> b` on stack variables.
func numStackSeq(op instruction, a, b, d int, pop bool) []instruction {
	return []instruction{
		loadNumStack{tmp: 0, idx: a},
		loadNumStack{tmp: 1, idx: b},
		op,
		storeNumStack{tmp: 0, idx: d, pop: pop},
	}
}

func TestNumStackBinFusesPattern(t *testing.T) {
	for _, op := range []instruction{_nAdd{idx: 0}, _nSub{idx: 0}, _nMul{idx: 0}, _nDiv{idx: 0}} {
		code := numStackSeq(op, 1, 2, 1, true)
		if n := fuseNumStackBinAt(code, 0); n != 3 {
			t.Fatalf("%T: skip = %d, want 3", op, n)
		}
		if _, ok := code[0].(*numStackBin); !ok {
			t.Fatalf("%T: code[0] is %T, want *numStackBin", op, code[0])
		}
		// Only the first instruction is replaced.
		if _, ok := code[1].(loadNumStack); !ok {
			t.Fatalf("code[1] changed to %T", code[1])
		}
	}
	// stack1 forms and a nonzero tmp window.
	code := []instruction{
		loadNumStack1{tmp: 2, idx: 1},
		loadNumStack{tmp: 3, idx: 2},
		_nAdd{idx: 2},
		storeNumStack1{tmp: 2, idx: 3, pop: true},
	}
	if n := fuseNumStackBinAt(code, 0); n != 3 {
		t.Fatalf("mixed forms: skip = %d, want 3", n)
	}
}

func TestNumStackBinDoesNotFire(t *testing.T) {
	cases := map[string][]instruction{
		"non-popping store": numStackSeq(_nAdd{idx: 0}, 1, 2, 1, false),
		"wrong operator tmp": {
			loadNumStack{tmp: 0, idx: 1}, loadNumStack{tmp: 1, idx: 2}, _nAdd{idx: 1}, storeNumStack{tmp: 0, idx: 1, pop: true},
		},
		"second load tmp not t+1": {
			loadNumStack{tmp: 0, idx: 1}, loadNumStack{tmp: 2, idx: 2}, _nAdd{idx: 0}, storeNumStack{tmp: 0, idx: 1, pop: true},
		},
		"store of another tmp": {
			loadNumStack{tmp: 0, idx: 1}, loadNumStack{tmp: 1, idx: 2}, _nAdd{idx: 0}, storeNumStack{tmp: 1, idx: 1, pop: true},
		},
		"comparison instead of arithmetic": {
			loadNumStack{tmp: 0, idx: 1}, loadNumStack{tmp: 1, idx: 2}, _nCmp{idx: 0, op: nCmpLT}, storeNumStack{tmp: 0, idx: 1, pop: true},
		},
		"unary operator": {
			loadNumStack{tmp: 0, idx: 1}, loadNumStack{tmp: 1, idx: 2}, _nNeg{idx: 0}, storeNumStack{tmp: 0, idx: 1, pop: true},
		},
		"truncated": numStackSeq(_nAdd{idx: 0}, 1, 2, 1, true)[:3],
	}
	for name, code := range cases {
		first := code[0]
		if n := fuseNumStackBinAt(code, 0); n != 0 {
			t.Errorf("%s: fused (skip %d)", name, n)
		}
		if code[0] != first {
			t.Errorf("%s: code[0] was modified", name)
		}
	}
}

// execNumStackBin runs the fused op for `d = a op b` on a hand-built frame:
// slot 0 is `this`, slots 1..3 are var0..var2 (args = 0, sb = 0).
func execNumStackBin(t *testing.T, op instruction, a, b Value) (*vm, *numStackBin) {
	t.Helper()
	code := numStackSeq(op, 1, 2, 3, true)
	if fuseNumStackBinAt(code, 0) != 3 {
		t.Fatal("pattern did not fuse")
	}
	v := New().vm
	v.prg = &Program{code: code}
	v.fusedTmp = make([]Value, 4)
	v.stack = make(valueStack, 8)
	v.stack[1], v.stack[2], v.stack[3] = a, b, intToValue(-1)
	v.sb, v.args, v.sp, v.pc = 0, 0, 4, 0
	f := code[0].(*numStackBin)
	f.exec(v)
	return v, f
}

func TestNumStackBinFastPath(t *testing.T) {
	v, _ := execNumStackBin(t, _nAdd{idx: 0}, intToValue(40), intToValue(2))
	if v.pc != 4 {
		t.Fatalf("pc = %d, want 4", v.pc)
	}
	if i, ok := asInt(v.stack[3]); !ok || i != 42 {
		t.Fatalf("result = %v, want int 42", v.stack[3])
	}
	// Division yields a float, and the sum of two floats normalises to an int.
	v, _ = execNumStackBin(t, _nDiv{idx: 0}, intToValue(7), intToValue(2))
	if f, ok := asFloat(v.stack[3]); !ok || f != 3.5 {
		t.Fatalf("7/2 = %v, want 3.5", v.stack[3])
	}
	v, _ = execNumStackBin(t, _nAdd{idx: 0}, floatToValue(0.5), floatToValue(1.5))
	if i, ok := asInt(v.stack[3]); !ok || i != 2 {
		t.Fatalf("0.5+1.5 = %v, want int 2", v.stack[3])
	}
	// 0 * -1 is -0, as in the unfused sequence.
	v, _ = execNumStackBin(t, _nMul{idx: 0}, intToValue(0), intToValue(-1))
	if f, ok := asFloat(v.stack[3]); !ok || 1/f > 0 {
		t.Fatalf("0*-1 = %v, want -0", v.stack[3])
	}
}

func TestNumStackBinDeoptimises(t *testing.T) {
	str := valStr(stringValueFromRaw("5"))
	for name, ops := range map[string][2]Value{
		"string left":  {str, intToValue(3)},
		"string right": {intToValue(3), str},
		"undefined":    {_undefined, intToValue(3)},
	} {
		v, _ := execNumStackBin(t, _nAdd{idx: 0}, ops[0], ops[1])
		// The replaced loadNumStack ran: pc moved onto the second load and
		// the destination is untouched.
		if v.pc != 1 {
			t.Errorf("%s: pc = %d, want 1", name, v.pc)
		}
		if i, ok := asInt(v.stack[3]); !ok || i != -1 {
			t.Errorf("%s: destination was written: %v", name, v.stack[3])
		}
	}
}

// runNumStackJS runs src with the fusion on or off and returns the string
// form of the completion value.
func runNumStackJS(t *testing.T, src string, fuse bool) string {
	t.Helper()
	saved := enableNumStackBin
	enableNumStackBin = fuse
	defer func() { enableNumStackBin = saved }()
	res, err := New().RunProgram(MustCompile("numstackbin.js", src, false))
	if err != nil {
		t.Fatalf("fuse=%v: %v\n%s", fuse, err, src)
	}
	return res.String()
}

// Each program keeps its variables in non-numeric contexts (sink(...)) so
// they stay on the frame stack, as in the nsieve benchmark.
const numStackPrelude = `function sink(x) {}
`

func TestNumStackBinSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"int sum loop", `(function () {
			var k = 0, i = 3;
			for (var n = 0; n < 1000; n++) { k += i; }
			sink(k); sink(i);
			return k;
		})()`, "3000"},
		{"sub mul div", `(function () {
			var a = 7, b = 2, r = "";
			a -= b; r += a;
			a *= b; r += "," + a;
			a /= b; r += "," + a;
			a = a / 2; r += "," + a;
			sink(a); sink(b);
			return r;
		})()`, "5,10,5,2.5"},
		{"same slot both operands", `(function () {
			var k = 21;
			k += k;
			sink(k);
			return k;
		})()`, "42"},
		{"destination is second operand", `(function () {
			var k = 5, i = 8;
			i = k + i;
			sink(k); sink(i);
			return i;
		})()`, "13"},
		{"negative zero", `(function () {
			var k = 0, i = -1;
			k *= i;
			sink(k); sink(i);
			return 1 / k;
		})()`, "-Infinity"},
		{"beyond 2^53", `(function () {
			var k = 9007199254740992, i = 2;
			k += i;
			sink(k); sink(i);
			return k;
		})()`, "9007199254740994"},
		{"string concatenation", `(function () {
			var k = "5", i = 3;
			k += i;
			sink(k); sink(i);
			return k;
		})()`, "53"},
		{"undefined operand", `(function () {
			var k, i = 1;
			k += i;
			sink(k); sink(i);
			return k;
		})()`, "NaN"},
		{"valueOf runs once, in order", `(function () {
			var log = "";
			var k = { valueOf: function () { log += "k"; return 4; } };
			var i = { valueOf: function () { log += "i"; return 5; } };
			k += i;
			sink(k); sink(i);
			return log + k;
		})()`, "ki9"},
		{"bigint", `(function () {
			var k = 1n, i = 2n;
			k += i;
			sink(k); sink(i);
			return String(k);
		})()`, "3"},
		{"mixed bigint throws and writes nothing", `(function () {
			var k = 1n, i = 2, r;
			try { k += i; } catch (e) { r = e instanceof TypeError; }
			sink(k); sink(i);
			return r + ":" + String(k);
		})()`, "true:1"},
		{"value of the assignment is used", `(function () {
			var k = 1, i = 2;
			var r = (k += i);
			sink(k); sink(i);
			return r + ":" + k;
		})()`, "3:3"},
		{"TDZ", `(function () {
			var r;
			try { k += i; } catch (e) { r = e instanceof ReferenceError; }
			let k = 1, i = 2;
			sink(k); sink(i);
			return r;
		})()`, "true"},
		{"sieve", `(function () {
			function nsieve(m) {
				var flags = new Array(m + 1);
				var i;
				for (i = 2; i <= m; i++) { flags[i] = true; }
				var count = 0;
				for (i = 2; i <= m; i++) {
					if (flags[i]) {
						for (var k = i + i; k <= m; k += i) { flags[k] = false; }
						count++;
					}
				}
				return count;
			}
			return nsieve(10000);
		})()`, "1229"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := numStackPrelude + tc.src
			on := runNumStackJS(t, src, true)
			off := runNumStackJS(t, src, false)
			if on != tc.want {
				t.Errorf("fused = %q, want %q", on, tc.want)
			}
			if off != tc.want {
				t.Errorf("unfused = %q, want %q", off, tc.want)
			}
		})
	}
}

// The nsieve inner loop `k += i` must compile to the fused op.
func TestNumStackBinFiresOnSieve(t *testing.T) {
	const src = `function nsieve(m) {
		var flags = new Array(m + 1);
		var i;
		for (i = 2; i <= m; i++) { flags[i] = true; }
		var count = 0;
		for (i = 2; i <= m; i++) {
			if (flags[i]) {
				for (var k = i + i; k <= m; k += i) { flags[k] = false; }
				count++;
			}
		}
		return count;
	}`
	count := func(fuse bool) int {
		saved := enableNumStackBin
		enableNumStackBin = fuse
		defer func() { enableNumStackBin = saved }()
		n := 0
		MustCompile("sieve.js", src, false).walkPrograms(func(p *Program) {
			for _, ins := range p.code {
				if _, ok := ins.(*numStackBin); ok {
					n++
				}
			}
		})
		return n
	}
	if n := count(true); n == 0 {
		t.Fatal("no numStackBin emitted for the nsieve inner loop")
	}
	if n := count(false); n != 0 {
		t.Fatalf("numStackBin emitted with the fusion disabled: %d", n)
	}
}
