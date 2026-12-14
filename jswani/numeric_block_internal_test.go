package jswani

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestNumericBlockInterrupt(t *testing.T) {
	r := New()
	started := make(chan struct{})
	done := make(chan struct{})
	if err := r.Set("notify", func() { close(started) }); err != nil {
		t.Fatal(err)
	}
	p := compileBlockTest(t, `notify();function f(x,y){for(;;){var a=x*x+y*y+x;x=a*a+y*y}}f(1,2)`, true)
	if blockCount(p) == 0 {
		t.Fatal("no blocks emitted")
	}
	go func() { defer close(done); <-started; r.Interrupt("numeric-block-interrupt") }()
	_, err := r.RunProgram(p)
	<-done
	if e, ok := err.(*InterruptedError); !ok || e.Value() != "numeric-block-interrupt" {
		t.Fatalf("unexpected interrupt: %v", err)
	}
}

func TestNumericBlockInputLayouts(t *testing.T) {
	for _, c := range []struct {
		load instruction
		want int64
	}{
		{loadStack(0), 9}, {loadStack(-1), 9}, {loadStack(1), 25},
		{loadStack1(0), 9}, {loadStack1(-1), 9}, {loadStack1(1), 13},
		{loadStackLex(0), 9}, {loadStackLex(-1), 13}, {loadStackLex(-2), 17}, {loadStackLex(1), 25},
		{loadStack1Lex(1), 13},
	} {
		t.Run(fmt.Sprintf("%T/%v", c.load, c.load), func(t *testing.T) {
			code := []instruction{captureNum{inner: c.load, tmp: 0}, _toNum{idx: 0}, loadVal{v: intToValue(2)}, _toNum{idx: 1}, _nMul{idx: 0}, loadVal{v: intToValue(3)}, _toNum{idx: 1}, _nAdd{idx: 0}, storeNumStack1{idx: 6, tmp: 0, pop: true}}
			b := buildNumericBlock(code, 0)
			if b == nil {
				t.Fatal("no block")
			}
			r := New()
			v := r.vm
			v.sb, v.args = 2, 2
			v.stack = make(valueStack, 20)
			v.stack[2], v.stack[3], v.stack[4], v.stack[5] = intToValue(3), intToValue(5), intToValue(7), intToValue(11)
			b.exec(v)
			if got := v.stack[8]; !got.StrictEquals(intToValue(c.want)) || v.pc != len(code) {
				t.Fatalf("got %v pc %d", got, v.pc)
			}
		})
	}
}

func compileBlockTest(t *testing.T, src string, on bool) *Program {
	t.Helper()
	old := enableNumericBlocks
	enableNumericBlocks = on
	defer func() { enableNumericBlocks = old }()
	p, err := Compile("numeric-block.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func blockCount(p *Program) int {
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*numericBlock); ok {
				n++
			}
		}
	})
	return n
}

func TestNumericBlockEmission(t *testing.T) {
	src := `function f(x,y){var a=x*x-y*y+x;return a} f(1.5,2.25)`
	if n := blockCount(compileBlockTest(t, src, false)); n != 0 {
		t.Fatal(n)
	}
	if n := blockCount(compileBlockTest(t, src, true)); n == 0 {
		t.Fatal("no numeric blocks emitted")
	}
	if n := blockCount(compileBlockTest(t, `function f(x,y){return x*x-y*y+x}f(1.5,2.25)`, true)); n != 0 {
		t.Fatal("boxing-only expression was converted")
	}
}

func TestNumericBlockDifferential(t *testing.T) {
	cases := []string{
		`function f(x){var a=x*x+1;var b=a*a+2;a=b*b+3;var c=a*a+b;return [a,b,c].join()}f(2)`,
		`function f(x){var a=x*x+1;var b=x*x+2;a=b;if(a*a+b*b>5)return a;return b}f(2)`,
		`function f(x){var a=2;try{a=a*a+1;var b=a*x+2}catch(e){return e.name+a}}f(Symbol())`,
		`function f(){var a=2;try{a=a*a+1;var b=a*x+2;let x=3}catch(e){return e.name+a}}f()`,
		`function f(x){var a=2;if(x)a=a*a+1;var b=a*a+2;return b} [f(true),f(false)].join()`,
		`function f(x){var a=x*x+1;` + strings.Repeat("a=a*a-1;", 40) + `return a}f(0)`,
		`function f(x,y){var a=x*x-y*y+x;return a} f(1.5,2.25)`,
		`function f(x,y){var a=x*x-y*y+x;return String(a)} [f(3),f(3,2,99)].join('|')`,
		`function f(){'use strict';var a=this*this+2*this;return a}f.call(3)`,
		`function f(x,y){var a=2*x-(y/3+5);return a} [f(-0,0),f(NaN,Infinity),f(Infinity,0)].map(x=>Object.is(x,-0)?'-0':String(x)).join('|')`,
		`function f(x){var a=x*0+0/0;return Number.isNaN(a)} f(-0)`,
		`function f(x){var a=1e16+x-1e16;return a} f(1)`,
		`function f(x,y){var a=x+y+2;return a} f('a',3)`,
		`function f(x,y){var a=x*y+y*x;return a} f('2','3')`,
		`function f(x,y){var a=x+y+2n;return a} f(1n,3n)`,
		`function f(x,y){var a=x+y+2;return a} try{f(1n,3n)}catch(e){e.name}`,
		`function f(x,y){var a=x*y-y/x;return a} try{f(Symbol(),3)}catch(e){e.name}`,
		`function f(x){var a=x*x+2*x;return a}f({valueOf(){return f(2)}})`,
		`var trace=[];function f(){var x={valueOf(){trace.push('x');y=7;return 2}},y=3;var a=x*y+y*x;return [a,trace.join(',')].join('|')} f()`,
		`var trace=[];function f(){var x={valueOf(){trace.push('x');return 2}};var a=x*2+uninit*3;let uninit=1;return a}try{f()}catch(e){trace.push(e.name)}trace.join('|')`,
		`function f(x){var a=2*x+(x/3);var b;var c=a+b*2;return String(c)} f(3)`,
		`function f(x){var a=x*x+2*x;return [a=(a*2+a/3),a].join('|')}f(3)`,
		`function f(){var a=10,b=1,c=3;a+=(b=c*2+1);return [a,b].join('|')}f()`,
		`function f(){var a=10,b=1,c=3;a+=(b=c*2+1,b);return [a,b].join('|')}f()`,
		`function outer(x){return function(y){var a=x*y+y*y;return a}}outer(2)(3)`,
		`function f(x){var a=2*x+x/3;function g(){return a}return g()}f(3)`,
		`function f(x){var a=2*x+x/3;eval('a=4');return a*2+a/3}f(3)`,
		`function f(x){var a;with({x:4}){a=x*x+2*x}return a}f(3)`,
		`function* f(x){var a=x*x+2*x;yield a;return a*a+2*a}var g=f(3);[g.next().value,g.next().value].join('|')`,
		`async function f(x){var a=x*x+2*x;await 0;return a*a+2*a}var out;f(3).then(x=>out=x);`,
		`function f(x){var a=x*x+2*x;try{return a*a+2*a}finally{a=0}}f(3)`,
		`function f(x){var a=x*x+2*x;return arguments[0]+a}f(3)`,
	}
	for i, src := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			var expected string
			for _, on := range []bool{false, true} {
				r := New()
				v, err := r.RunProgram(compileBlockTest(t, src, on))
				if err != nil {
					t.Fatal(err)
				}
				got := v.String()
				if out := r.Get("out"); !isEmptyValue(out) && !isUndefinedValue(out) {
					got += "|" + out.String()
				}
				if on {
					if got != expected {
						t.Fatalf("off=%q on=%q", expected, got)
					}
				} else {
					expected = got
				}
			}
		})
	}
}

func TestNumericBlockSharedProgram(t *testing.T) {
	p := compileBlockTest(t, `function f(x){var a=x*x+2*x;return a}f(3)`, true)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				v, err := New().RunProgram(p)
				if err != nil || v.String() != "15" {
					t.Errorf("%v %v", v, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestNumericBlockBound(t *testing.T) {
	src := `function f(x){var a=` + strings.Repeat("x*2+", 80) + `x;return a}f(1)`
	for _, on := range []bool{false, true} {
		v, err := New().RunProgram(compileBlockTest(t, src, on))
		if err != nil || v.String() != "161" {
			t.Fatalf("on=%v: %v %v", on, v, err)
		}
	}
}

func TestNumericBlockChain(t *testing.T) {
	// Stage E immediates are not consumed by numeric blocks (#119), so pin it
	// off to keep this test independent of JSWANI_STAGE_E.
	prior := enableStageE
	enableStageE = false
	defer func() { enableStageE = prior }()

	for _, tc := range []struct{ arg, want string }{
		{"3", "5,17,0"},
		{"{valueOf(){calls++;return 3}}", "5,17,1"},
	} {
		src := `var calls=0; function f(y){
 var a=2;
 a=a*a+1;
 var b=a*y+2;
 return [a,b,calls].join(',');
 } f(` + tc.arg + `)`
		p := compileBlockTest(t, src, true)
		merged := false
		p.walkPrograms(func(q *Program) {
			for _, ins := range q.code {
				if b, ok := ins.(*numericBlock); ok && len(b.writes) > 0 {
					merged = true
				}
			}
		})
		if !merged {
			t.Fatal("expected a merged assignment")
		}
		got, err := New().RunProgram(p)
		if err != nil || got.String() != tc.want {
			t.Fatalf("%s: got %v, %v", tc.arg, got, err)
		}
	}
}
