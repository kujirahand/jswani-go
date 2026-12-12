package jswani

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func numSpecRun(t *testing.T, src string, on bool) string {
	t.Helper()
	defer func(old bool) { enableNumSpecialize = old }(enableNumSpecialize)
	enableNumSpecialize = on
	p, err := Compile("numspec.js", src, false)
	if err != nil {
		t.Fatalf("compile (numSpecialize=%v): %v", on, err)
	}
	v, err := New().RunProgram(p)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("%s:%s", v.ExportType(), v.String())
}

// Every script must behave identically with and without the specialised
// numeric instructions (Issue #90 round 23).
func TestNumSpecDifferential(t *testing.T) {
	operands := []string{"0", "-0", "1", "-1", "2.5", "-3.75", "1e308", "-1e308",
		"5e-324", "NaN", "Infinity", "-Infinity", "9007199254740993", `""`, `"4"`,
		`"x"`, "true", "null", "undefined", "10n",
		`{valueOf: function () { log += "v"; return 3; }}`}
	var scripts []string
	for _, a := range operands {
		for _, b := range operands {
			// The numeric expression compiler needs two or more arithmetic
			// operators and var locals; the shapes cover every operand
			// kind (tmp/slot), destination (tmp/slot/slot+push), operator,
			// comparison and constant.
			scripts = append(scripts, fmt.Sprintf(`
			var log = "";
			(function () {
				function show(r) { return Object.is(r, -0) ? "-0" : typeof r + " " + r; }
				function f(a, b) {
					var x = a, y = b, z, w, out = [];
					z = x * y + x;           out.push(show(z));
					z = x * y - y * x;       out.push(show(z));
					w = (x + y) * (x - y);   out.push(show(w));
					w = x / y + y / x;       out.push(show(w));
					z = x * x * y;           out.push(show(z));
					out.push(show((w = x + y * 2) + 0.5));
					z = x - 1.5 * y + 3;     out.push(show(z));
					out.push(x * y < x + y, x + y <= x * y, x * 2 > y - 1, x - y >= y * x);
					var n = 0;
					while (x * x + y * y <= 4.0 && n < 3) { var t = x * x - y * y + 0.25; y = 2 * x * y + 0.5; x = t; n++; }
					out.push(n, show(x), show(y));
					return out.join(",");
				}
				try { return f(%s, %s) + " " + log; } catch (e) { return e.name + ": " + e.message + " " + log; }
			})()`, a, b))
		}
	}
	scripts = append(scripts,
		// An uninitialised numeric slot reads as undefined.
		`(function () { var r = [], i; for (i = 0; i < 2; i++) { var q; r.push(q * 2 + 1); q = i * 3 + 0.5; } return r.join(); })()`,
		// Recursion and closures keep separate numeric slots.
		`(function () { function g(n) { var a = n * 1.5 + 0.25; if (n > 0) { a = a + g(n - 1) * 0.5; } return a * 2 - n; } return g(5); })()`,
		// Generators suspend inside numeric code.
		`(function () { function* g() { var x = 0.5; for (var i = 0; i < 3; i++) { x = x * 2 + 0.25; yield x * x - 1; } } return [...g()].join(); })()`,
	)
	for i, src := range scripts {
		off, on := numSpecRun(t, src, false), numSpecRun(t, src, true)
		if off != on {
			t.Errorf("script %d differs:\noff: %s\non:  %s\nscript:\n%s", i, off, on, src)
		}
	}
}

// The specialised instructions must actually be selected.
func TestNumSpecEmitted(t *testing.T) {
	p, err := Compile("numspec.js", `
	(function () {
		function esc(cr, ci) {
			var zr = 0, zi = 0, n = 0;
			while (zr * zr + zi * zi <= 4.0 && n < 50) {
				var tr = zr * zr - zi * zi + cr;
				zi = 2 * zr * zi + ci;
				zr = tr;
				n++;
			}
			if (zi * 2 < zr) { n = n + 0.5; }
			return n;
		}
		return esc(-0.5, 0.1);
	})()`, false)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			name := fmt.Sprintf("%T", ins)
			if strings.Contains(name, "_nOp3") || strings.Contains(name, "_nCmp3") || strings.Contains(name, "_nConstSkip") {
				seen[name]++
			}
		}
	})
	if seen["jswani._nOp3"] != 0 || seen["jswani._nCmp3"] != 0 {
		t.Fatalf("generic forms left: %v", seen)
	}
	var ops, cmps, consts int
	for name, n := range seen {
		switch {
		case strings.HasPrefix(name, "*jswani._nOp3"):
			ops += n
		case strings.HasPrefix(name, "*jswani._nCmp3"):
			cmps += n
		case name == "*jswani._nConstSkip":
			consts += n
		}
	}
	if ops < 3 || cmps < 1 || consts < 1 {
		t.Fatalf("specialised forms: %v", seen)
	}
}

// numSpecState is what a numeric instruction can change.
type numSpecState struct {
	tmp   []string
	gen   []uint32
	stack []string
	pc    int
	panic string
	calls int64
}

// TestNumSpecEachType runs every specialised _nOp3/_nCmp3 type against the
// generic instruction it replaces, from identical VM states, over raw
// floats, int-kind values, non-numbers, an uninitialised slot and a
// destination too short to write without growing (review of PR #94).
func TestNumSpecEachType(t *testing.T) {
	r := New()
	obj, err := r.RunString(`globalThis.calls = 0; ({valueOf: function () { calls++; return 3; }})`)
	if err != nil {
		t.Fatal(err)
	}
	calls := func() int64 { return r.Get("calls").ToInteger() }
	big, err := r.RunString(`10n`)
	if err != nil {
		t.Fatal(err)
	}
	type operand struct {
		name   string
		v      Value
		uninit bool // a slot operand whose epoch does not match
	}
	operands := []operand{
		{"0", valFloatRaw(0), false}, {"-0", valFloatRaw(math.Copysign(0, -1)), false},
		{"1.5", valFloatRaw(1.5), false}, {"-2.5", valFloatRaw(-2.5), false},
		{"NaN", valFloatRaw(math.NaN()), false}, {"+Inf", valFloatRaw(math.Inf(1)), false},
		{"-Inf", valFloatRaw(math.Inf(-1)), false}, {"1e308", valFloatRaw(1e308), false},
		{"5e-324", valFloatRaw(5e-324), false}, {"int 3", intToValue(3), false},
		{"string", valStr(newStringValue("4")), false}, {"undefined", _undefined, false},
		{"null", _null, false}, {"bool", valueTrue, false}, {"bigint", big, false},
		{"object", obj, false}, {"uninit", valFloatRaw(7), true},
	}
	const aTmp, bTmp, aSlot, bSlot, dstTmp, dstSlot = 0, 1, 2, 3, 4, 5

	// run executes ins from a fixed state and reports what changed.
	run := func(ins instruction, a, b operand, short bool) (s numSpecState) {
		vm := r.vm
		n := 8
		if short {
			n = 4 // dstTmp and dstSlot need growth
		}
		vm.fusedTmp = make([]Value, n)
		vm.slotGen = make([]uint32, n)
		vm.slotEpoch = 1
		for _, o := range []struct {
			op       operand
			tmp, slt uint32
		}{{a, aTmp, aSlot}, {b, bTmp, bSlot}} {
			vm.fusedTmp[o.tmp] = numericTmp(o.op.v)
			vm.fusedTmp[o.slt] = numericTmp(o.op.v)
			if !o.op.uninit {
				vm.slotGen[o.slt] = 1
			}
		}
		vm.sp, vm.pc = 0, 0
		r.Set("calls", 0)
		func() {
			defer func() {
				if p := recover(); p != nil {
					s.panic = fmt.Sprint(p)
				}
			}()
			ins.exec(vm)
		}()
		s.calls = calls()
		s.tmp = numSpecDescribe(vm.fusedTmp)
		s.gen = append([]uint32(nil), vm.slotGen...)
		s.stack = numSpecDescribe(vm.stack[:vm.sp])
		s.pc = vm.pc
		return s
	}
	compare := func(name string, gen, spec instruction) {
		for _, a := range operands {
			for _, b := range operands {
				for _, short := range []bool{false, true} {
					want, got := run(gen, a, b, short), run(spec, a, b, short)
					if !reflect.DeepEqual(want, got) {
						t.Errorf("%s(%s, %s, short=%v):\ngeneric:     %+v\nspecialised: %+v", name, a.name, b.name, short, want, got)
					}
				}
			}
		}
	}

	place := func(k byte, tmp, slot uint32) uint32 {
		if k == nSrcSlot {
			return slot
		}
		return tmp
	}
	seen := map[string]bool{}
	for _, op := range []byte{'+', '-', '*', '/'} {
		for _, ak := range []byte{nSrcTmp, nSrcSlot} {
			for _, bk := range []byte{nSrcTmp, nSrcSlot} {
				for _, d := range []struct {
					store int32
					push  bool
				}{{-1, false}, {dstSlot, false}, {dstSlot, true}} {
					o := _nOp3{op: op, dst: dstTmp, aKind: ak, aIdx: place(ak, aTmp, aSlot),
						bKind: bk, bIdx: place(bk, bTmp, bSlot), store: d.store, push: d.push, skip: 2}
					spec := specialiseNOp3(o)
					if spec == nil {
						t.Fatalf("no specialised form for %+v", o)
					}
					name := fmt.Sprintf("%T", spec)
					seen[name] = true
					compare(name, o, spec)
				}
			}
		}
	}
	for _, op := range []nCmpOp{nCmpLT, nCmpLE, nCmpGT, nCmpGE} {
		for _, ak := range []byte{nSrcTmp, nSrcSlot} {
			for _, bk := range []byte{nSrcTmp, nSrcSlot} {
				c := _nCmp3{op: op, aKind: ak, aIdx: place(ak, aTmp, aSlot), bKind: bk, bIdx: place(bk, bTmp, bSlot), skip: 2}
				spec := specialiseNCmp3(c)
				if spec == nil {
					t.Fatalf("no specialised form for %+v", c)
				}
				name := fmt.Sprintf("%T", spec)
				seen[name] = true
				compare(name, c, spec)
			}
		}
	}
	if len(seen) != 48+16 {
		t.Fatalf("covered %d specialised types, want 64", len(seen))
	}
}

// numSpecDescribe renders values exactly but by value, so that two equal
// results allocated separately (a BigInt, say) compare equal: floats by
// their bits, other kinds by kind and string form.
func numSpecDescribe(vs []Value) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		switch f, isF := asFloat(v); {
		case isEmptyValue(v):
			out[i] = "empty"
		case isF:
			out[i] = fmt.Sprintf("float %#x", math.Float64bits(f))
		default:
			out[i] = fmt.Sprintf("kind %d %s", kindOf(v), v.String())
		}
	}
	return out
}
