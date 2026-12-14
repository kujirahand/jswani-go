package jswani

import (
	"sync"
	"testing"
)

func compileLoopTest(t *testing.T, src string, on bool) *Program {
	t.Helper()
	old := enableNumericLoopFusion
	enableNumericLoopFusion = on
	defer func() { enableNumericLoopFusion = old }()
	p, err := Compile("numeric-loop.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func loopCount(p *Program) int {
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*numericLoop); ok {
				n++
			}
		}
	})
	return n
}

// mandelbrotBody is the canonical eligible loop body: numeric slot
// assignments followed by one escape comparison with a flag store.
const mandelbrotBody = `
	var zr = 0.0, zi = 0.0, escaped = false;
	for (var i = 0; i < n; i++) {
		var tr = zr * zr - zi * zi + 0.3;
		var ti = 2.0 * zr * zi + 0.1;
		zr = tr; zi = ti;
		if (zr * zr + zi * zi > 4.0) { escaped = true; break; }
	}
	return [i, escaped, zr, zi].join(",");`

func TestNumericLoopEmission(t *testing.T) {
	src := `function f(n){` + mandelbrotBody + `} f(50)`
	if n := loopCount(compileLoopTest(t, src, false)); n != 0 {
		t.Fatalf("fusion off: %d loops", n)
	}
	p := compileLoopTest(t, src, true)
	if n := loopCount(p); n != 1 {
		t.Fatalf("fusion on: %d loops, want 1", n)
	}
	// The body's ten SSA operations must collapse into wide operations.
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if l, ok := ins.(*numericLoop); ok && len(l.wops) >= len(l.block.ops) {
				t.Fatalf("wops %d not smaller than ops %d", len(l.wops), len(l.block.ops))
			}
		}
	})
}

func TestNumericLoopEmissionNegative(t *testing.T) {
	cases := map[string]string{
		"call in body": `function g(x){return x} function f(n){ var a=0.0; for(var i=0;i<n;i++){ a=g(a)+1.0; var b=a*a; if(b>4.0){a=-1;break;} } return a } f(5)`,
		"continue":     `function f(n){ var a=0.0; for(var i=0;i<n;i++){ a=a+1.0; if(a>2.0){continue;} var b=a*a; if(b>4.0){a=-1;break;} } return a } f(5)`,
		"property":     `function f(n){ var o={v:1.0}; var a=0.0; for(var i=0;i<n;i++){ a=a+o.v; var b=a*a; if(b>4.0){a=-1;break;} } return a } f(5)`,
		"two escapes":  `function f(n){ var a=0.0; for(var i=0;i<n;i++){ a=a+1.0; var b=a*a; if(b>4.0){a=-1;break;} if(b>2.0){a=-2;break;} } return a } f(5)`,
		"nested loop":  `function f(n){ var a=0.0; for(var i=0;i<n;i++){ for(var j=0;j<3;j++){ a=a+1.0; } var b=a*a; if(b>4.0){a=-1;break;} } return a } f(5)`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if n := loopCount(compileLoopTest(t, src, true)); n != 0 {
				t.Fatalf("%d loops fused, want 0", n)
			}
		})
	}
}

// TestNumericLoopDifferential runs each program with loop fusion off
// and on and requires identical results (or identical errors).
func TestNumericLoopDifferential(t *testing.T) {
	cases := []string{
		`function f(n){` + mandelbrotBody + `} f(50)`,
		`function f(n){` + mandelbrotBody + `} f(5)`,
		`function f(n){` + mandelbrotBody + `} f(0)`,
		`function f(n){` + mandelbrotBody + `} [f(50), f(50)].join("|")`,
		// Escape without a flag store.
		`function f(n){ var a=0.0; for(var i=0;i<n;i++){ a=a+0.5; var b=a*a; if(b>4.0){break;} } return [i,a].join(",") } f(50)`,
		// Countdown with a > test and i--.
		`function f(n){ var zr=0.0, zi=0.0, esc=false; for(var i=n;i>0;i--){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr,zi].join(",") } f(50)`,
		// <= and >= tests.
		`function f(n){ var a=0.0; for(var i=0;i<=n;i++){ a=a+1.0; var b=a*a; if(b>1e20){a=-1;break;} } return [i,a].join(",") } f(10)`,
		`function f(n){ var a=0.0; for(var i=n;i>=0;i--){ a=a+1.0; var b=a*a; if(b>1e20){a=-1;break;} } return [i,a].join(",") } f(10)`,
		// NaN bound: the loop never runs.
		`function f(n){` + mandelbrotBody + `} f(NaN)`,
		// NaN in the body: the escape comparison is always false.
		`function f(){ var zr=NaN, zi=0.0, esc=false; for(var i=0;i<7;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,String(zr)].join(",") } f()`,
		// Division by zero producing Infinity, then NaN.
		`function f(){ var a=1.0, esc=false; for(var i=0;i<6;i++){ a=a/0.0; var b=a-a; if(b>4.0){esc=true;break;} } return [i,esc,String(a),String(b)].join(",") } f()`,
		// -0 must survive the register round trip.
		`function f(){ var zr=-0.0, zi=0.0, esc=false; for(var i=0;i<3;i++){ var tr=zr*1.0-zi*zi+0.0; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return Object.is(zr,-0)+","+Object.is(zi,-0) } f()`,
		// Induction variable at the 2^53 boundary (int path).
		`function f(){ var a=0.0; for(var i=9007199254740990;i<9007199254740992;i++){ a=a+1.0; var b=a*a; if(b>1e30){a=-1;break;} } return [i,a].join(",") } f()`,
		// Fractional float induction.
		`function f(){ var a=0.0; for(var i=0.5;i<3.25;i+=1.0){ a=a+1.0; var b=a*a; if(b>1e30){a=-1;break;} } return [i,a].join(",") } f()`,
		// Non-numeric bound (string): the fused loop must deoptimise.
		`function f(n){` + mandelbrotBody + `} f("5")`,
		// Non-numeric body value: coercions happen on the original path.
		`function f(){ var zr="0.5", zi=0.0, esc=false; for(var i=0;i<3;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr].join(",") } f()`,
		// BigInt bound: deoptimise.
		`function f(){ var a=0.0; for(var i=0;i<5n;i++){ a=a+1.0; var b=a*a; if(b>4.0){a=-1;break;} } return a } try{f()}catch(e){e.name}`,
		// TDZ: a let used by the body before its declaration line.
		`function f(){ var a=1.0; for(var i=0;i<3;i++){ a=a+z; var b=a*a; if(b>10.0){a=0;break;} } let z=5; return a } try{f()}catch(e){e.name}`,
		// Zero iterations leave every slot untouched.
		`function f(){ var a=7.0; for(var i=0;i<0;i++){ a=a+1.0; var b=a*a; if(b>4.0){a=-1;break;} } return [i,a].join(",") } f()`,
		// Long loop: exercises chunked write-back (chunk = 1024).
		`function f(){ var a=0.0; for(var i=0;i<5000;i++){ a=a+1.0; var b=a*2.0; if(b>1e18){a=-1;break;} } return [i,a].join(",") } f()`,
		// The loop variable is read after the loop and the flag matters.
		`function f(n){ var s=0; for(var y=0;y<3;y++){ var zr=0.0, zi=0.0, esc=false; for(var i=0;i<n;i++){ var tr=zr*zr-zi*zi+0.25; var ti=2.0*zr*zi+0.5; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } if(!esc){s++} } return s } f(50)`,
		// A generator containing an eligible loop.
		`function* f(n){ var a=0.0; for(var i=0;i<n;i++){ a=a+1.0; var b=a*a; if(b>4.0){a=-1;break;} } yield a; return a } var g=f(10); [g.next().value, g.next().value].join(",")`,
		// Fractional induction start with i++ (this shape does not
		// currently fuse; differential coverage only).
		`function f(){ var a=0.0; for(var i=0.5;i<3.25;i++){ a=a+1.0; var b=a*a; if(b>1e30){a=-1;break;} } return [i,a].join(",") } f()`,
		// NaN induction start: the test is false immediately.
		`function f(){ var a=0.0; for(var i=NaN;i<3;i++){ a=a+1.0; var b=a*a; if(b>4.0){a=-1;break;} } return [String(i),a].join(",") } f()`,
		// Infinity bound with an escape.
		`function f(){ var a=0.0; for(var i=0;i<Infinity;i++){ a=a+1.0; var b=a*a; if(b>4.0){a=-1;break;} } return [i,a].join(",") } f()`,
		// Carried slot undefined at entry (parameter used directly as a
		// body input; this shape does not fuse, differential only).
		`function f(zr){ var zi=0.0, esc=false; for(var i=0;i<3;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,String(zr)].join(",") } f()`,
		// Missing bound argument: the loop fuses and must deoptimise,
		// then the original test fails and the loop never runs.
		`function f(n){` + mandelbrotBody + `} f()`,
		// Carried slot holding a string at entry (via a local initialised
		// from an argument): the loop fuses and must deoptimise.
		`function f(x){ var zr=x, zi=0.0, esc=false; for(var i=0;i<3;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr].join(",") } f("0.5")`,
		// Countdown whose induction variable is a float at runtime
		// (i = n with n = 50.5): fuses and exercises the float
		// write-back path of the fused loop.
		`function f(n){ var zr=0.0, zi=0.0, esc=false; for(var i=n;i>0;i--){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr,zi].join(",") } f(50.5)`,
		// Swap patterns (these shapes do not currently fuse; kept as
		// differential regression cases for the carried-copy semantics).
		`function f(){ var a=1.0, b=3.0, s=0.0; for(var i=0;i<4;i++){ var t=a; a=b; b=t; s=s+a*10.0+b; var c=s*s; if(c>1e30){s=-1;break;} } return [a,b,s].join(",") } f()`,
		`function f(){ var a=1.0, b=3.0, s=0.0; for(var i=0;i<4;i++){ a=b; b=a; s=s+a*10.0+b; var c=s*s; if(c>1e30){s=-1;break;} } return [a,b,s].join(",") } f()`,
	}
	for i, src := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			run := func(on bool) string {
				r := New()
				v, err := r.RunProgram(compileLoopTest(t, src, on))
				if err != nil {
					return "err:" + err.Error()
				}
				return v.String()
			}
			off, on := run(false), run(true)
			if off != on {
				t.Fatalf("off=%q on=%q\nsrc: %s", off, on, src)
			}
		})
	}
}

// TestNumericLoopDeoptEmitted pins the deopt coverage of the
// differential suite: each program below must actually fuse (one
// numericLoop), so running it necessarily passes through the fused
// instruction's guard failure and delegation to the original test.
// Without this assertion a differential case could silently stop
// exercising the deopt path if the matcher stopped matching its shape.
func TestNumericLoopDeoptEmitted(t *testing.T) {
	cases := map[string]string{
		"string bound":    `function f(n){` + mandelbrotBody + `} f("5")`,
		"string body":     `function f(){ var zr="0.5", zi=0.0, esc=false; for(var i=0;i<3;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr].join(",") } f()`,
		"missing bound":   `function f(n){` + mandelbrotBody + `} f()`,
		"carried string":  `function f(x){ var zr=x, zi=0.0, esc=false; for(var i=0;i<3;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr].join(",") } f("0.5")`,
		"float countdown": `function f(n){ var zr=0.0, zi=0.0, esc=false; for(var i=n;i>0;i--){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return [i,esc,zr,zi].join(",") } f(50.5)`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if n := loopCount(compileLoopTest(t, src, true)); n != 1 {
				t.Fatalf("%d loops fused, want 1 (deopt coverage lost)", n)
			}
		})
	}
}

func TestNumericLoopInterrupt(t *testing.T) {
	r := New()
	started := make(chan struct{})
	done := make(chan struct{})
	if err := r.Set("notify", func() { close(started) }); err != nil {
		t.Fatal(err)
	}
	src := `notify(); function f(){ var zr=0.0, zi=0.0, esc=false; for(var i=0;i<1000000000;i++){ var tr=zr*zr-zi*zi+0.3; var ti=2.0*zr*zi+0.1; zr=tr; zi=ti; if(zr*zr+zi*zi>4.0){esc=true;break;} } return i } f()`
	p := compileLoopTest(t, src, true)
	if loopCount(p) == 0 {
		t.Fatal("no loop fused")
	}
	go func() { defer close(done); <-started; r.Interrupt("numeric-loop-interrupt") }()
	_, err := r.RunProgram(p)
	<-done
	if e, ok := err.(*InterruptedError); !ok || e.Value() != "numeric-loop-interrupt" {
		t.Fatalf("unexpected interrupt: %v", err)
	}
}

func TestNumericLoopSharedProgram(t *testing.T) {
	p := compileLoopTest(t, `function f(n){`+mandelbrotBody+`} f(50)`, true)
	if loopCount(p) == 0 {
		t.Fatal("no loop fused")
	}
	want, err := New().RunProgram(compileLoopTest(t, `function f(n){`+mandelbrotBody+`} f(50)`, false))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				r := New()
				v, err := r.RunProgram(p)
				if err != nil {
					t.Errorf("run: %v", err)
					return
				}
				if v.String() != want.String() {
					t.Errorf("got %q want %q", v, want)
					return
				}
			}
		}()
	}
	wg.Wait()
	got, err := New().RunProgram(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != want.String() {
		t.Fatalf("got %q want %q", got, want)
	}
}
