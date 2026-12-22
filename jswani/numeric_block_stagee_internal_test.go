package jswani

import "testing"

// compileStageEBlockTest compiles src with Stage E and numeric blocks both
// switched to on, restoring the package switches afterwards.
func compileStageEBlockTest(t *testing.T, src string, on bool) *Program {
	t.Helper()
	priorStageE, priorBlocks := enableStageE, enableNumericBlocks
	enableStageE, enableNumericBlocks = on, on
	defer func() { enableStageE, enableNumericBlocks = priorStageE, priorBlocks }()
	p, err := Compile("numeric-block-stagee.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// stageEBlockShape reports whether p contains a numeric block with merged
// writes, how many Stage E immediates remain reachable outside blocks, and
// the op count of the largest block.
func stageEBlockShape(p *Program) (merged bool, loose, ops int) {
	p.walkPrograms(func(q *Program) {
		for i := 0; i < len(q.code); i++ {
			switch ins := q.code[i].(type) {
			case *numericBlock:
				if len(ins.writes) > 0 {
					merged = true
				}
				ops = max(ops, len(ins.ops))
				i += ins.skip
			case *stageEImmediate:
				loose++
				i += ins.skip
			}
		}
	})
	return merged, loose, ops
}

func runStageEBlockTest(t *testing.T, src string, on bool) string {
	t.Helper()
	r := New()
	v, err := r.RunProgram(compileStageEBlockTest(t, src, on))
	if err != nil {
		t.Fatal(err)
	}
	return v.String()
}

func TestNumericBlockStageEChain(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		allConsumed bool
	}{
		{"assignment chain", `var calls=0; function f(y){
 var a=2;
 a=a*a+1;
 var b=a*y+2;
 return [a,b,calls].join(',');
 } [f(3), f({valueOf(){calls++;return 3}}), f(0.5)].join('|')`, true},
		{"immediate first", `function f(x){
 var a=x*x;
 a=40-a/2;
 var b=1.0/(a*(a+1.0));
 return [a,b].join(',');
 } [f(2), f(-0), f(3)].join('|')`, true},
		// The inner loop of benchmarks/mandelbrot.js: tr (4 ops) and ti (3 ops,
		// starting with the immediate 2.0*zr) only form a 7-op block when the
		// immediate is consumed.
		{"mandelbrot", `function mandelbrot(size) {
 var maxIter = 50, limit = 4.0, checksum = 0;
 for (var y = 0; y < size; y++) {
  var ci = (2.0 * y) / size - 1.0;
  for (var x = 0; x < size; x++) {
   var cr = (2.0 * x) / size - 1.5;
   var zr = 0.0;
   var zi = 0.0;
   var n = 0;
   for (var i = 0; i < maxIter; i++) {
    var tr = zr * zr - zi * zi + cr;
    var ti = 2.0 * zr * zi + ci;
    zr = tr;
    zi = ti;
    if (zr * zr + zi * zi > limit) {
     break;
    }
    n++;
   }
   checksum = (checksum * 31 + n) % 1000000007;
  }
 }
 return checksum;
 }
 [mandelbrot(16), mandelbrot(24)].join(',')`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileStageEBlockTest(t, tc.src, true)
			merged, loose, ops := stageEBlockShape(p)
			if !merged {
				t.Fatal("expected a merged numeric block with Stage E enabled")
			}
			if tc.allConsumed && loose != 0 {
				t.Fatalf("%d Stage E immediates split the chain", loose)
			}
			if !tc.allConsumed && ops < 7 {
				t.Fatalf("largest block has %d ops; the immediate split the chain", ops)
			}
			want := runStageEBlockTest(t, tc.src, false)
			if got := runStageEBlockTest(t, tc.src, true); got != want {
				t.Fatalf("off=%q on=%q", want, got)
			}
		})
	}
}

// TestNumericBlockStageEShadowDeclined pins the duplicate-pointer guard:
// fuseNumericOps leaves a srcSlot stageEImmediate in two adjacent slots
// (the absorbed load position and the operator position), and only the
// first owns the skip count. A block must never start at the second copy.
func TestNumericBlockStageEShadowDeclined(t *testing.T) {
	imm := &stageEImmediate{op: '+', dst: 0, src: 5, imm: 1, srcSlot: true, skip: 1, store: -1}
	code := []instruction{
		imm,
		imm, // shadow copy left by fuseNumericOps
		_nNeg{idx: 0},
		_nNeg{idx: 0},
		storeNumSlot{abs: 7, tmp: 0, pop: true},
	}
	if b := buildNumericBlock(code, 1); b != nil {
		t.Fatal("block built from the shadow stageEImmediate copy")
	}
	if b := buildNumericBlock(code, 0); b == nil {
		t.Fatal("no block built from the owning stageEImmediate")
	}
}

func TestNumericBlockStageEDifferential(t *testing.T) {
	const fmtNum = `function show(v){return Object.is(v,-0)?'-0':String(v)}`
	cases := []string{
		// Ordinary immediate chains.
		`function f(x,y){var a=x*2+1;var b=a*y-3;a=b/4+a;return [a,b].join()} [f(1,2),f(3,4),f(0.5,-1),f(1,2)].join('|')`,
		`function f(x){var a=x+1;a=a*2;a=a-3;a=a/4;var b=a*a+0.5;return b} [f(1),f(2),f(3),f(4)].join('|')`,
		`function f(x){var a=x*x+1;var b=a*a+2;a=b*b+3;return [a,b].join()} [f(1),f(2),f(1),f(2)].join('|')`,
		// Immediate on the left.
		`function f(x){var z=40-x/2;var w=1-z;return [z,w].join()} [f(6),f(-6),f(0),f(6)].join('|')`,
		`function f(k){var s=0;var t=1.0/(k*(k+1.0));s=s+t;var u=2/k-s;return [s,u].join()} [f(1),f(2),f(3),f(4)].join('|')`,
		`function f(n){var s=0;for(var k=1;k<=n;k++){var t=1.0/(k*(k+1.0));s=s+t}return s} [f(10),f(100),f(10)].join('|')`,
		// String operands: + concatenates, others coerce.
		`function f(x){var a=x+1;var b=a*2;return [a,b].join()} [f(1),f('2'),f('a'),f(1)].join('|')`,
		`function f(x){var a=x*x;var b=a+1;var c=b*3;return [a,b,c].join()} [f(2),f('3'),f(2)].join('|')`,
		`function f(x){var a=2-x;var b=a*a+1;return b} [f(1),f('5'),f(1)].join('|')`,
		// valueOf in an immediate chain, including the call order.
		`var calls=0;function f(x){var a=x*2+1;var b=a*a-1;return [a,b,calls].join()} [f(3),f({valueOf(){calls++;return 3}}),f(3)].join('|')`,
		`var calls=0;function f(x){var a=1+x;var b=10-a;return [a,b,calls].join()} [f(1),f({valueOf(){calls++;return 'x'}}),f(1)].join('|')`,
		`var calls=0;function f(y){var a=2;a=a*a+1;var b=a*y+2;a=b/2-1;return [a,b,calls].join()} [f(3),f({valueOf(){calls++;return 4}}),f(3)].join('|')`,
		// BigInt mixing must throw TypeError.
		`function f(x){var a=x*2+1;return a} var out=[f(1)];try{f(1n)}catch(e){out.push(e.name)}out.push(f(2));out.join('|')`,
		`function f(x){var a=x*x;var b=1-a;return b} var out=[f(1)];try{f(2n)}catch(e){out.push(e.name)}out.push(f(3));out.join('|')`,
		// Assignment expressions in value context (the store also pushes):
		// a block must not swallow the push.
		`function f(x){var a=x;var b=(a=a*a+1);var c=(a=a+2)*3;return [a,b,c].join()} [f(3),f(4),f(3)].join('|')`,
		`function f(x){var a=x;var b=(a=a*a+1)+(a=a-2);return [a,b].join()} [f(3),f(5),f(3)].join('|')`,
		// -0, NaN and Infinity propagation.
		fmtNum + `function f(x){var a=x*1;var b=a-0;var c=0*a;return [show(a),show(b),show(c)].join()} [f(-0),f(0),f(-1),f(-0)].join('|')`,
		fmtNum + `function f(x){var a=x/0;var b=a*0+1;var c=-1/a;return [show(a),show(b),show(c)].join()} [f(-0),f(1),f(-1),f(NaN),f(-0)].join('|')`,
		fmtNum + `function f(x){var a=x+1;var b=a-Infinity;var c=2*b;return [show(a),show(b),show(c)].join()} [f(Infinity),f(-Infinity),f(NaN),f(1)].join('|')`,
		fmtNum + `function f(x){var a=-0-x;var b=0/a;return [show(a),show(b)].join()} [f(0),f(-0),f(1),f(0)].join('|')`,
	}
	for i, src := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			want := runStageEBlockTest(t, src, false)
			if got := runStageEBlockTest(t, src, true); got != want {
				t.Fatalf("off=%q on=%q", want, got)
			}
		})
	}
}
