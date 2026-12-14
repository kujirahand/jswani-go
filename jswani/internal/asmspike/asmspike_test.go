package asmspike

import (
	"math"
	"math/rand"
	"testing"
)

// sameFloat reports whether a and b are bit-identical, treating two
// NaNs as equal (their payloads may legitimately be compared via bits
// for the operations used here, and both implementations use the same
// IEEE 754 operations, so results must in fact be bit-identical; the
// NaN case is compared by class to keep the test robust).
func sameFloat(a, b float64) bool {
	if math.IsNaN(a) && math.IsNaN(b) {
		return true
	}
	return math.Float64bits(a) == math.Float64bits(b)
}

func runBoth(t *testing.T, name string, code []uint64, consts []float64, nregs int) (float64, []float64, []float64) {
	t.Helper()
	regsGo := make([]float64, nregs)
	got := RunGo(code, consts, regsGo)
	regsAsm := make([]float64, nregs)
	gotAsm := RunAsm(code, consts, regsAsm)
	if !sameFloat(got, gotAsm) {
		t.Errorf("%s: result mismatch: go=%v (bits %#x) asm=%v (bits %#x)",
			name, got, math.Float64bits(got), gotAsm, math.Float64bits(gotAsm))
	}
	for i := range regsGo {
		if !sameFloat(regsGo[i], regsAsm[i]) {
			t.Errorf("%s: reg %d mismatch: go=%v asm=%v", name, i, regsGo[i], regsAsm[i])
		}
	}
	return got, regsGo, regsAsm
}

// arithProgram builds r0 = a OP b (or -a for OpNeg) and returns it.
func arithProgram(op int, a, b float64) ([]uint64, []float64) {
	consts := []float64{a, b}
	code := []uint64{
		Encode(OpLoadConst, 0, 0, 0, 0),
		Encode(OpLoadConst, 1, 0, 0, 1),
		Encode(op, 2, 0, 1, 0),
		Encode(OpRet, 2, 0, 0, 0),
	}
	if op == OpNeg {
		code[2] = Encode(OpNeg, 2, 0, 0, 0)
	}
	return code, consts
}

func TestArithmeticEquivalence(t *testing.T) {
	vals := []float64{
		0, math.Copysign(0, -1), 1, -1, 2.5, -2.5, 1e308, -1e308,
		1e-308, math.Inf(1), math.Inf(-1), math.NaN(),
		math.MaxFloat64, math.SmallestNonzeroFloat64, 123456789.25,
	}
	ops := []int{OpAdd, OpSub, OpMul, OpDiv}
	for _, op := range ops {
		for _, a := range vals {
			for _, b := range vals {
				code, consts := arithProgram(op, a, b)
				runBoth(t, "arith", code, consts, 3)
			}
		}
	}
	for _, a := range vals {
		code, consts := arithProgram(OpNeg, a, 0)
		got, _, _ := runBoth(t, "neg", code, consts, 3)
		if want := -a; !sameFloat(got, want) {
			t.Errorf("neg(%v) = %v, want %v", a, got, want)
		}
	}
}

// TestSpecialValues pins down the IEEE 754 edge cases that JS float64
// semantics depend on, against both implementations.
func TestSpecialValues(t *testing.T) {
	cases := []struct {
		name string
		op   int
		a, b float64
		want float64
	}{
		{"div 1/0", OpDiv, 1, 0, math.Inf(1)},
		{"div -1/0", OpDiv, -1, 0, math.Inf(-1)},
		{"div 1/-0", OpDiv, 1, math.Copysign(0, -1), math.Inf(-1)},
		{"div 0/0 NaN", OpDiv, 0, 0, math.NaN()},
		{"mul inf*0 NaN", OpMul, math.Inf(1), 0, math.NaN()},
		{"add inf + -inf NaN", OpAdd, math.Inf(1), math.Inf(-1), math.NaN()},
		{"sub -0 - 0 = -0", OpSub, math.Copysign(0, -1), 0, math.Copysign(0, -1)},
		{"add -0 + 0 = +0", OpAdd, math.Copysign(0, -1), 0, 0},
		{"neg +0 = -0", OpNeg, 0, 0, math.Copysign(0, -1)},
		{"neg -0 = +0", OpNeg, math.Copysign(0, -1), 0, 0},
	}
	for _, c := range cases {
		code, consts := arithProgram(c.op, c.a, c.b)
		got, _, _ := runBoth(t, c.name, code, consts, 3)
		if !sameFloat(got, c.want) {
			t.Errorf("%s: got %v (bits %#x), want %v (bits %#x)",
				c.name, got, math.Float64bits(got), c.want, math.Float64bits(c.want))
		}
	}
}

// branchProgram returns 1.0 if the conditional branch is taken, else 2.0.
func branchProgram(op int, a, b float64) ([]uint64, []float64) {
	consts := []float64{a, b, 1, 2}
	code := []uint64{
		Encode(OpLoadConst, 0, 0, 0, 0), // r0 = a
		Encode(OpLoadConst, 1, 0, 0, 1), // r1 = b
		Encode(op, 0, 0, 1, 2),          // if cond goto idx 5
		Encode(OpLoadConst, 2, 0, 0, 3), // r2 = 2 (not taken)
		Encode(OpRet, 2, 0, 0, 0),
		Encode(OpLoadConst, 2, 0, 0, 2), // r2 = 1 (taken)
		Encode(OpRet, 2, 0, 0, 0),
	}
	return code, consts
}

func TestBranchEquivalence(t *testing.T) {
	vals := []float64{0, math.Copysign(0, -1), 1, -1, 2.5, math.Inf(1), math.Inf(-1), math.NaN()}
	for _, op := range []int{OpJumpLT, OpJumpGE, OpJumpEq} {
		for _, a := range vals {
			for _, b := range vals {
				code, consts := branchProgram(op, a, b)
				runBoth(t, "branch", code, consts, 3)
			}
		}
	}
	// NaN comparisons are always false in JS: no branch may be taken.
	for _, op := range []int{OpJumpLT, OpJumpGE, OpJumpEq} {
		code, consts := branchProgram(op, math.NaN(), 1)
		got, _, _ := runBoth(t, "nan-branch", code, consts, 3)
		if got != 2 {
			t.Errorf("op %d with NaN operand: branch taken, want not taken", op)
		}
	}
}

func TestLoopSum(t *testing.T) {
	for _, n := range []float64{0, 1, 10, 1000} {
		code, consts := LoopSumProgram(n)
		got, _, _ := runBoth(t, "loopsum", code, consts, 6)
		want := 1.5 * n * (n - 1) / 2
		if got != want {
			t.Errorf("LoopSum(%v) = %v, want %v", n, got, want)
		}
		_, count := RunGoCounted(code, consts, make([]float64, 6))
		wantCount := int64(5 + 5*n + 1)
		if n == 0 {
			wantCount = 7 // setup + one guard check + return
		}
		if count != wantCount {
			t.Errorf("LoopSum(%v) executed %d instructions, want %d", n, count, wantCount)
		}
	}
}

func TestMandelbrot(t *testing.T) {
	cases := []struct{ cr, ci, max float64 }{
		{0, 0, 100}, {-1, 0, 100}, {2, 0, 100}, {-0.5, 0.6, 50}, {0.3, 0.5, 20},
	}
	for _, c := range cases {
		code, consts := MandelbrotProgram(c.cr, c.ci, c.max)
		got, _, _ := runBoth(t, "mandelbrot", code, consts, 13)
		// Reference escape-time loop in plain Go.
		zr, zi, iter := 0.0, 0.0, 0.0
		for iter < c.max && zr*zr+zi*zi < 4 {
			zr, zi = zr*zr-zi*zi+c.cr, 2*zr*zi+c.ci
			iter++
		}
		if got != iter {
			t.Errorf("Mandelbrot(%v,%v) = %v, want %v", c.cr, c.ci, got, iter)
		}
	}
}

// TestRandomProgramsEquivalence runs random straight-line arithmetic
// programs and random loop programs through both implementations.
func TestRandomProgramsEquivalence(t *testing.T) {
	rng := rand.New(rand.NewSource(132))
	arithOps := []int{OpAdd, OpSub, OpMul, OpDiv, OpNeg, OpMov}
	for trial := 0; trial < 200; trial++ {
		consts := make([]float64, 8)
		for i := range consts {
			consts[i] = rng.NormFloat64() * 10
		}
		var code []uint64
		for i := 0; i < 4; i++ {
			code = append(code, Encode(OpLoadConst, i, 0, 0, i))
		}
		for i := 0; i < 40; i++ {
			op := arithOps[rng.Intn(len(arithOps))]
			code = append(code, Encode(op, rng.Intn(8), rng.Intn(8), rng.Intn(8), 0))
		}
		code = append(code, Encode(OpRet, 0, 0, 0, 0))
		runBoth(t, "random", code, consts, 8)
	}
	for trial := 0; trial < 50; trial++ {
		n := float64(rng.Intn(500))
		code, consts := LoopSumProgram(n)
		runBoth(t, "random-loop", code, consts, 6)
	}
}

func TestFallbackConsistency(t *testing.T) {
	// On amd64 this compares the generated assembly against the Go
	// reference; on other architectures RunAsm is the fallback and this
	// still exercises the public entry points end to end.
	code, consts := MandelbrotProgram(-0.5, 0.6, 50)
	if RunAsm(code, consts, make([]float64, 13)) != RunGo(code, consts, make([]float64, 13)) {
		t.Fatal("RunAsm and RunGo disagree")
	}
}

var benchSink float64

func BenchmarkLoopSumGo(b *testing.B) {
	code, consts := LoopSumProgram(1000)
	regs := make([]float64, 6)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSink = RunGo(code, consts, regs)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/5006, "ns/instr")
}

func BenchmarkLoopSumAsm(b *testing.B) {
	code, consts := LoopSumProgram(1000)
	regs := make([]float64, 6)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSink = RunAsm(code, consts, regs)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/5006, "ns/instr")
}

func BenchmarkMandelbrotKernelGo(b *testing.B) {
	code, consts := MandelbrotProgram(-0.5, 0.6, 100)
	regs := make([]float64, 13)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSink = RunGo(code, consts, regs)
	}
}

func BenchmarkMandelbrotKernelAsm(b *testing.B) {
	code, consts := MandelbrotProgram(-0.5, 0.6, 100)
	regs := make([]float64, 13)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSink = RunAsm(code, consts, regs)
	}
}
